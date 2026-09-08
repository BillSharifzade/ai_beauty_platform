package service

import (
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"
)

/*
The last thing that looks at an answer before a person does.

Everything before this point decides by rule: a word is present or it is not, a
domain matches or it does not, a vector is near or far. Rules are fast, free and
repeatable, and they are the reason this system stopped offering laundry
detergent as a spice. What they cannot do is read. "Куркума молотая" is a
perfectly good stand-in for "специи для плова" and a poor one for "молотый
перец", and no rule expressible over those strings knows the difference.

So one model call reads the finished answer and says, for each product, whether
it is the thing that was asked for, something near it, or neither.

Three properties make this safe to put in front of a buyer:

  - It chooses from a closed list. Every verdict names a product id that came
    out of the database a moment earlier, so the judge cannot invent a product
    the shop does not sell. That is a structural guarantee, not a request in a
    prompt.

  - It only ever narrows. A verdict can demote a match to a substitute or drop
    it, never promote something the retrieval rules refused. The precision the
    deterministic gate bought cannot be spent here.

  - It is optional. If the model is unconfigured, slow, or wrong-shaped in its
    reply, the answer that was already assembled is served unchanged. The hard
    gate is the floor, and the floor holds on its own — which is also why the
    fast evals can cover it without ever calling a model.
*/

// judgeBatchLimit bounds how many products go into one call. Beyond this the
// reply grows past what is worth reading, and a shopping list rarely has more.
const judgeBatchLimit = 60

// judgeCandidatesPerItem is how deep into each position's results the judge
// looks. The buyer sees the first few; ruling on the twentieth is paying to
// sort a part of the list nobody reads.
const judgeCandidatesPerItem = 5

const judgePrompt = `Ты проверяешь, действительно ли подобранные товары отвечают
на запрос покупателя.

Тебе дают задачу покупателя, позиции его списка и товары, которые магазин
предложил на каждую позицию. Для КАЖДОГО товара вынеси вердикт.

- exact — это именно то, что просили.
  "Cerapure гель для умывания салициловая кислота 2%, 150 мл" на запрос
  "гель для умывания" — exact.
  "Loya сыворотка ниацинамид 11.8%, 15 мл" на запрос "сыворотка с
  ниацинамидом" — exact.
  "Zenkai солнцезащитный крем оксид цинка SPF 50, 30 мл" на запрос
  "солнцезащитный крем" — exact.
  Марка и объём НЕ ВЛИЯЮТ. "Крем для лица 75 мл" на запрос "крем для лица
  50 мл" — это exact: объём выбирают не здесь и не ты.
- substitute — это не то, что просили, но осмысленная замена в рамках задачи.
  "Пенка для умывания" на запрос "гель для умывания" — substitute: то же
  назначение, другая форма. "Сыворотка с азелаиновой кислотой" на запрос
  "сыворотка с салициловой кислотой" при задаче про высыпания — substitute.
- wrong — это не отвечает на запрос.
  "Крем для рук" на запрос "крем для лица" — wrong.
  "Шампунь" на запрос "гель для душа" — wrong.
  "Масло для тела" на запрос "масло для лица" — wrong.
  "Тоник для лица" в списке для окрашивания волос — wrong.

Правила:
- Суди товар по запросу И по задаче целиком. Товар может подходить под слово,
  но не подходить под задачу: масло — это масло, но масло для тела не отвечает
  на запрос про уход за лицом.
- Часть названия — не совпадение. В косметике одно и то же слово стоит на
  разных полках: "крем", "масло", "гель", "молочко", "тоник". Смотри, для чего
  средство, а не только на существительное.
- Если в запросе названо действующее вещество, а в товаре его нет — это не
  exact, даже если вид товара совпал. "Сыворотка с витамином C" на запрос
  "сыворотка с ретинолом" — substitute в лучшем случае, а если задача прямо
  про ретинол — wrong.
- Концентрация: если человек назвал процент, а у товара другой — это всё ещё
  exact по составу, но упомяни расхождение в reason. Решать, подходит ли ему
  10% вместо 5%, будет он сам.
- ОТТЕНКИ. Если запрос про цвет — оттенок помады, тон тонального крема, —
  и товар не тот же самый оттенок, это wrong, а не substitute. Два похожих по
  названию тона ложатся по-разному, и подобрать оттенок по описанию нельзя.
  Честное "нет" здесь полезнее любой замены.
- Ставь substitute ТОЛЬКО когда товар — другая вещь, чем просили, пусть и
  близкая. Если это то же средство другой марки или другого объёма — exact.
- Сомневаешься между substitute и wrong — ставь wrong. Показать лишнее хуже,
  чем не показать: покупатель уйдёт с ошибкой в корзине, а не без товара.
- Возвращай вердикт для каждого id, который тебе дали, и ни для какого другого.`

type judgeVerdict struct {
	ID      string `json:"id"`
	Verdict string `json:"verdict"`
	Reason  string `json:"reason"`
}

const (
	verdictExact      = "exact"
	verdictSubstitute = "substitute"
	verdictWrong      = "wrong"
)

func judgeSchema(ids []string) any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"verdicts": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						// The enum is the guarantee: a judge that can only name
						// products it was shown cannot hallucinate one.
						"id":      map[string]any{"type": "string", "enum": ids},
						"verdict": map[string]any{"type": "string", "enum": []string{verdictExact, verdictSubstitute, verdictWrong}},
						"reason":  map[string]any{"type": "string"},
					},
					"required":             []string{"id", "verdict", "reason"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"verdicts"},
		"additionalProperties": false,
	}
}

// judge re-reads a finished answer and narrows it.
//
// It never returns an error. Every failure here — no model, a timeout, a reply
// that does not line up with what was sent — ends with the groups served
// exactly as the deterministic pass built them, because that answer was already
// good enough to show.
func (s *Service) judge(ctx context.Context, goal string, groups []dto.SearchGroup) []dto.SearchGroup {
	if !s.light.Enabled() || len(groups) == 0 {
		return groups
	}

	ids, prompt := judgeRequest(goal, groups)
	if len(ids) == 0 {
		return groups
	}

	var reply struct {
		Verdicts []judgeVerdict `json:"verdicts"`
	}

	err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: judgePrompt},
		{Role: llm.RoleUser, Content: prompt},
	}, "product_verdicts", judgeSchema(ids), &reply)
	if err != nil {
		s.log.Warn("the answer was served unjudged", zap.Error(err))
		return groups
	}

	verdicts := make(map[string]string, len(reply.Verdicts))
	for _, v := range reply.Verdicts {
		switch v.Verdict {
		case verdictExact, verdictSubstitute, verdictWrong:
			verdicts[v.ID] = v.Verdict
		}
	}
	if len(verdicts) == 0 {
		return groups
	}

	return applyVerdicts(groups, verdicts, s.log)
}

// applyVerdicts rewrites the groups according to what the judge said.
//
// A product the judge did not rule on keeps its place. Silence is not a
// verdict, and treating it as one would let a truncated reply empty a basket.
func applyVerdicts(
	groups []dto.SearchGroup,
	verdicts map[string]string,
	log *zap.Logger,
) []dto.SearchGroup {
	out := make([]dto.SearchGroup, 0, len(groups))

	for _, group := range groups {
		matches := make([]dto.Product, 0, len(group.Matches))
		demoted := make([]dto.Product, 0)
		rejected := false

		for _, product := range group.Matches {
			switch verdicts[product.ID] {
			case verdictWrong:
				rejected = true
				log.Info("the judge removed a product",
					zap.String("query", group.Query),
					zap.String("product", product.Name),
				)
			case verdictSubstitute:
				demoted = append(demoted, product)
			default:
				matches = append(matches, product)
			}
		}

		// Substitutes are judged too, and a wrong one is worse than none: a
		// buyer offered laundry detergent as "something close" has still been
		// offered laundry detergent.
		substitutes := make([]dto.Product, 0, len(group.Substitutes)+len(demoted))
		substitutes = append(substitutes, demoted...)
		for _, product := range group.Substitutes {
			if verdicts[product.ID] == verdictWrong {
				log.Info("the judge removed a substitute",
					zap.String("query", group.Query),
					zap.String("product", product.Name),
				)
				continue
			}
			substitutes = append(substitutes, product)
		}

		// A position left with nothing is only honest when the judge actually
		// found something wrong. If every match merely got demoted, the judge
		// is being strict rather than right, and the deterministic pass had
		// already decided these answer the request.
		//
		// This is not politeness towards the model. Asked to rule on "морковь"
		// against "Морковь мытая Файз 2 кг", it called it a substitute — the
		// pack size read as a difference — and a shopping list came back saying
		// the shop had no carrots while offering carrots underneath. A judge
		// that can empty a position on its own is a judge that can invent a
		// shortage.
		if len(matches) == 0 && group.Status == dto.StatusFound {
			if rejected {
				group.Status = dto.StatusNotFound
				group.MatchedBy = ""
			} else {
				matches, substitutes = restoreDemoted(demoted, substitutes)
			}
		}

		group.Matches = matches
		group.Substitutes = substitutes

		out = append(out, group)
	}

	return out
}

// judgeRequest renders what the judge reads, and returns the closed list of
// ids it is allowed to name.
func judgeRequest(goal string, groups []dto.SearchGroup) ([]string, string) {
	var b strings.Builder

	if goal = strings.TrimSpace(goal); goal != "" {
		fmt.Fprintf(&b, "Задача покупателя: %s\n\n", goal)
	}

	ids := make([]string, 0, judgeBatchLimit)
	seen := make(map[string]struct{}, judgeBatchLimit)

	add := func(products []dto.Product, label string) {
		shown := 0
		for _, product := range products {
			if len(ids) == judgeBatchLimit || shown == judgeCandidatesPerItem {
				return
			}
			if _, dup := seen[product.ID]; dup {
				continue
			}
			seen[product.ID] = struct{}{}
			ids = append(ids, product.ID)
			shown++

			fmt.Fprintf(&b, "  - id=%s%s: %s\n", product.ID, label, product.Name)
		}
	}

	for _, group := range groups {
		if len(group.Matches) == 0 && len(group.Substitutes) == 0 {
			continue
		}
		fmt.Fprintf(&b, "Позиция: %s\n", group.Query)
		add(group.Matches, "")
		add(group.Substitutes, " (предложено как замена)")
		b.WriteString("\n")
	}

	return ids, b.String()
}

// restoreDemoted puts the demoted products back where they were.
//
// It runs only when the judge demoted every match of a position and rejected
// none of them, which is the shape of an over-strict verdict rather than a
// finding. The products go back in the order they arrived, because that order
// came from the retrieval ranking and the judge said nothing about it.
func restoreDemoted(demoted, substitutes []dto.Product) ([]dto.Product, []dto.Product) {
	kept := make([]dto.Product, 0, len(substitutes))
	restored := make(map[string]struct{}, len(demoted))
	for _, product := range demoted {
		restored[product.ID] = struct{}{}
	}
	for _, product := range substitutes {
		if _, moved := restored[product.ID]; moved {
			continue
		}
		kept = append(kept, product)
	}
	return demoted, kept
}
