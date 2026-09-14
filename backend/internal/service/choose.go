package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/profile"
)

// The chooser: the one model call that reads the cards.
//
// The card query orders a shelf by fit and the price picks the middle of the
// best tier. That is deterministic and usually right, and it cannot say why —
// and it cannot see across positions: a retinol serum and an acid toner are
// two good picks and one bad routine. So once per proposal the light model
// reads the buyer's profile and the top cards of every care position, settles
// each with a reason the card prints, and may say that nothing on the shelf
// fits. Its choices are written into the plan as picks, so the approval
// assembles the bottles the card showed rather than choosing again.
//
// The chooser is not the resolver. It never sees a product the card query did
// not rank, and a failure of the call leaves the fit-based pick standing.

const chooserTimeout = 25 * time.Second

const chooserPrompt = `Ты консультант магазина косметики. Тебе дают профиль покупателя и список позиций ухода; под каждой позицией — несколько товаров с полки с их карточками. Для каждой позиции выбери ОДИН товар из её кандидатов, который лучше всего подходит этому человеку, или скажи, что не подходит ни один.

Правила:
- Выбирай только из кандидатов позиции, по их product_id. Ничего не выдумывай.
- Тип кожи и задачи покупателя важнее цены. Средство «для сухой кожи» жирной коже не предлагай; «для любой кожи» — можно.
- Смотри на набор целиком: не больше одного сильного актива (ретинол, кислоты) на список; ретинол и кислоты вместе не ставь; при чувствительной коже или покраснениях — мягкое очищение без кислот.
- Бюджет назван на весь список: если сумма выбранного заметно выше, бери более дешёвые из подходящих.
- Компоненты из «избегает» — ни в одном выборе.
- Одно и то же средство в разных объёмах — это один товар: выбери один объём, разумный для бюджета (обычный, не пробник и не самый большой без нужды).
- «Слова покупателя» при позиции — самое важное: «в командировку» — компактное и простое, «краснею после умывания» — без кислот и спирта, «хочу сияние» — не матирующее, «мужу, ничего сложного» — одно средство вместо трёх ступеней.
- reason — до 12 слов по-русски, о товаре, а не о человеке: «матирует, салициловая кислота под поры и чёрные точки». Без марки, без «идеально».
- Если среди кандидатов позиции нет подходящего — product_id "" и в reason коротко почему. Это честнее, чем подсунуть похожее.`

var chooserSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"items": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"index":      map[string]any{"type": "integer"},
					"product_id": map[string]any{"type": "string"},
					"reason":     map[string]any{"type": "string"},
				},
				"required":             []string{"index", "product_id", "reason"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"items"},
	"additionalProperties": false,
}

// choose settles the card-answered positions of a resolved plan and writes
// its picks into the plan. It returns what it has to say to the buyer: the
// positions it found nothing for, with the reason.
func (s *Service) choose(ctx context.Context, plan *planner.Plan, resolved []resolvedItem) string {
	if s.light == nil || !s.light.Enabled() || len(plan.Items) != len(resolved) {
		return ""
	}

	type position struct {
		index int
		rows  []sqlc.PriceCandidatesRow
	}
	var positions []position
	var extIDs []string
	for i := range resolved {
		e := &resolved[i]
		if !e.viaCard || e.chosen == nil || len(e.options) == 0 {
			continue
		}
		positions = append(positions, position{index: i, rows: e.options})
		for _, r := range e.options {
			extIDs = append(extIDs, r.ExtID)
		}
	}
	if len(positions) == 0 {
		return ""
	}

	cards, err := profile.Load(ctx, s.store.Pool(), extIDs)
	if err != nil {
		s.log.Warn("chooser: cards", zap.Error(err))
		return ""
	}
	// Buyers' verdicts, one short line per product that has any: the one
	// thing a card written from the label cannot know.
	reviews := s.reviewLines(ctx, extIDs)

	var b strings.Builder
	b.WriteString("Покупатель: ")
	b.WriteString(buyerProfile(plan))
	b.WriteString("\n\n")
	for _, pos := range positions {
		item := plan.Items[pos.index]
		fmt.Fprintf(&b, "Позиция %d: «%s»", pos.index, item.Query)
		if item.SkinType != "" {
			fmt.Fprintf(&b, " (кожа: %s)", profile.SkinTypeRU[item.SkinType])
		}
		if item.Need != "" {
			fmt.Fprintf(&b, " — слова покупателя: «%s»", item.Need)
		}
		b.WriteString("\n")
		for _, r := range pos.rows {
			fmt.Fprintf(&b, "  - product_id %d | %s | %s сомони", r.ID, r.Name, trimDecimal(r.Price))
			if c, ok := cards[r.ExtID]; ok {
				b.WriteString(" | ")
				b.WriteString(c.Describe())
			}
			if line := reviews[r.ExtID]; line != "" {
				b.WriteString(" | отзывы покупателей: ")
				b.WriteString(line)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	var reply struct {
		Items []struct {
			Index     int    `json:"index"`
			ProductID string `json:"product_id"`
			Reason    string `json:"reason"`
		} `json:"items"`
	}
	cctx, cancel := context.WithTimeout(ctx, chooserTimeout)
	defer cancel()
	if err := s.light.Complete(cctx, []llm.Message{
		{Role: llm.RoleSystem, Content: chooserPrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, "chosen_products", chooserSchema, &reply); err != nil {
		s.log.Warn("chooser: model", zap.Error(err))
		return ""
	}

	var rejected []string
	for _, it := range reply.Items {
		var pos *position
		for i := range positions {
			if positions[i].index == it.Index {
				pos = &positions[i]
				break
			}
		}
		if pos == nil {
			continue
		}
		e := &resolved[pos.index]
		reason := strings.TrimSpace(strings.TrimRight(it.Reason, "."))

		id, _ := strconv.ParseInt(strings.TrimSpace(it.ProductID), 10, 64)
		if id <= 0 {
			// Nothing fits: the position stays open, and says why.
			e.chosen = nil
			e.reason = reason
			plan.Items[pos.index].Pick = pickNone
			plan.Items[pos.index].Reason = reason
			if reason != "" {
				rejected = append(rejected, fmt.Sprintf("«%s» — %s", plan.Items[pos.index].Query, reason))
			} else {
				rejected = append(rejected, "«"+plan.Items[pos.index].Query+"»")
			}
			continue
		}
		for k := range pos.rows {
			if pos.rows[k].ID == id {
				e.chosen = &pos.rows[k]
				e.reason = reason
				plan.Items[pos.index].Pick = id
				plan.Items[pos.index].Reason = reason
				break
			}
		}
	}

	if len(rejected) == 0 {
		return ""
	}
	return "Ничего подходящего не нашлось для: " + strings.Join(rejected, "; ") + "."
}

// pickNone is the chooser's «nothing here fits» written into a plan: a
// position that stays open at approval as it was open on the card.
const pickNone = -1

// buyerProfile is the buyer as the plan describes them, in one line.
func buyerProfile(plan *planner.Plan) string {
	var parts []string
	skin, concerns, avoid := "", []string{}, []string{}
	for _, it := range plan.Items {
		if skin == "" && it.SkinType != "" {
			skin = it.SkinType
		}
		for _, c := range it.Concerns {
			if !contains(concerns, c) {
				concerns = append(concerns, c)
			}
		}
		for _, a := range it.Avoid {
			if !contains(avoid, a) {
				avoid = append(avoid, a)
			}
		}
	}
	if skin != "" {
		parts = append(parts, "тип кожи: "+profile.SkinTypeRU[skin])
	}
	if len(concerns) > 0 {
		names := make([]string, 0, len(concerns))
		for _, c := range concerns {
			if ru := profile.ConcernRU[c]; ru != "" {
				names = append(names, ru)
			}
		}
		parts = append(parts, "задачи: "+strings.Join(names, ", "))
	}
	if len(avoid) > 0 {
		parts = append(parts, "избегает: "+strings.Join(avoid, ", "))
	}
	if plan.Budget > 0 {
		parts = append(parts, fmt.Sprintf("бюджет: %.0f сомони на весь список", plan.Budget))
	}
	if plan.Goal != "" {
		parts = append(parts, "цель: «"+plan.Goal+"»")
	}
	if len(parts) == 0 {
		return "ничего не сказал о себе"
	}
	return strings.Join(parts, "; ")
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
