package profile

import (
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"beauty-ai/internal/llm"
)

// A second opinion, asked narrowly.
//
// The card schema asks seventeen things at once, and a model answering
// seventeen things gets the big one wrong now and then: a hair-dye
// developer filed by the shop under «эмульсия для лица» was read as the
// serum step of a face routine, with a confident card around it. The same
// model asked one question — is this something a person applies as a step
// of skincare, hair care or body care, and which — answers it well.
//
// Only the cards that contradict themselves are asked about: a step whose
// family disagrees with the model's own domain or with the shop's kind, or
// a card the rules could not read with confidence. Most batches have none,
// and the pass costs nothing.

const verifyPrompt = `Ты проверяешь карточки товаров магазина косметики. Для каждого товара по названию, виду из каталога и описанию ответь на два вопроса:

1. is_care — наносит ли это человек как шаг ухода за лицом, волосами или телом? Да — для средств ухода. Нет — для декоративной косметики (тональные, пудры, помады, тени, праймеры), красок для волос и окислителей, средств для укладки без ухода, парфюма, гигиены (дезодоранты, зубные пасты, прокладки), инструментов, бытовой химии, смешивающих жидкостей для макияжа.
2. step — если да, какой это шаг:
   лицо: cleanse (умывание, очищение, мицеллярная вода), tone (тоник, тонер, мист), exfoliate (пилинг, скраб для лица), treat (сыворотка, эссенция, ампула, эмульсия), moisturise (крем, гель-крем, флюид, масло для лица), eyes (кремы и патчи для глаз, сыворотки для ресниц и бровей), lips, mask, protect (SPF без тона);
   волосы: hair_wash (шампунь), hair_condition (кондиционер, бальзам), hair_mask, hair_treat (несмываемый уход, масло, сыворотка, термозащита), hair_style (лак, гель, воск, мусс);
   тело: body_wash (гель для душа, мыло), body_care (крем, лосьон, масло, скраб для тела), hands (для рук), feet (для ног);
   макияж (is_care = true и для него): makeup_base (праймер, база), makeup_face (тон, консилер, пудра, BB/CC, кушон), makeup_cheeks (румяна, бронзер, хайлайтер, скульптор), makeup_brows, makeup_eyes (тени, подводка, карандаш для глаз, тушь), makeup_lips (помада, блеск, тинт, карандаш для губ), makeup_fix (фиксатор).
   Если это не уход и не макияж — is_care = false и step "none".

Отвечай только по тексту. Название и вид из каталога могут ошибаться — описание точнее. В name повтори название дословно.`

var verifySchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"items": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"index":   map[string]any{"type": "integer"},
					"name":    map[string]any{"type": "string"},
					"is_care": map[string]any{"type": "boolean"},
					"step":    map[string]any{"type": "string", "enum": Steps},
				},
				"required":             []string{"index", "name", "is_care", "step"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"items"},
	"additionalProperties": false,
}

// suspicious reports whether a card is worth a second question.
func suspicious(c Card, r Raw) bool {
	if c.Step == StepNone {
		return false
	}
	switch Family(c.Step) {
	case FamilyFace:
		if c.Domain != "skincare" && c.Domain != "kids" {
			return true
		}
	case FamilyHair:
		if c.Domain != "haircare" && c.Domain != "kids" {
			return true
		}
	case FamilyBody, FamilyHands, FamilyFeet:
		if c.Domain != "bodycare" && c.Domain != "kids" && c.Domain != "hygiene" {
			return true
		}
	case FamilyMakeup:
		if c.Domain != "makeup" {
			return true
		}
	}
	if shop := Read(r.ProductType); shop.IsCare() && Family(shop.Step) != Family(c.Step) {
		return true
	}
	if c.Confidence < 0.6 && len([]rune(r.Description)) >= minGroundedText {
		return true
	}
	return false
}

// verify asks the narrow question about the suspicious cards of a batch and
// applies the answers in place. A failure of the call leaves the cards as
// the rules left them. Returns the indexes of the cards it settled.
func (p *Profiler) verify(ctx context.Context, cards []Card, raws []Raw) []int {
	var picked []int
	for i := range cards {
		if suspicious(cards[i], raws[i]) {
			picked = append(picked, i)
		}
	}
	if len(picked) == 0 {
		return nil
	}
	return p.verifyThese(ctx, cards, raws, picked)
}

// verifyThese asks about exactly these cards.
func (p *Profiler) verifyThese(ctx context.Context, cards []Card, raws []Raw, picked []int) []int {

	batch := make([]Raw, 0, len(picked))
	for _, i := range picked {
		batch = append(batch, raws[i])
	}
	var reply struct {
		Items []struct {
			Index  int    `json:"index"`
			Name   string `json:"name"`
			IsCare bool   `json:"is_care"`
			Step   string `json:"step"`
		} `json:"items"`
	}
	err := p.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: verifyPrompt},
		{Role: llm.RoleUser, Content: describe(batch)},
	}, "card_check", verifySchema, &reply)
	if err != nil {
		p.log.Warn("card check failed", zap.Int("cards", len(picked)), zap.Error(err))
		return nil
	}

	var settled []int
	for _, it := range reply.Items {
		at := matchByName(batch, it.Name, it.Index)
		if at < 0 {
			continue
		}
		c := &cards[picked[at]]
		settled = append(settled, picked[at])
		if !it.IsCare {
			c.Step = StepNone
			continue
		}
		step := strings.ToLower(strings.TrimSpace(it.Step))
		if step == "" || step == StepNone {
			continue
		}
		// Care, the narrow question says: whatever the box's makeup words
		// said, a tinted balm the model calls the lip step is offered as one.
		c.IsDecorative = false
		c.Step = step
		c.Clean()
		if c.Step == StepNone {
			// Clean dropped it: the step and the area disagree. The answer
			// is about the product; the area was the model's first guess.
			c.Step = step
			c.Area = stepArea(step)
		}
		switch Family(c.Step) {
		case FamilyHair:
			c.Domain = "haircare"
		case FamilyBody, FamilyHands, FamilyFeet:
			c.Domain = "bodycare"
		case FamilyFace:
			if c.Domain != "kids" {
				c.Domain = "skincare"
			}
		}
	}
	return settled
}

// VerifyPass asks the narrow question about every suspicious card that has
// not been asked about yet, and marks the answered ones. For a table whose
// cards were read before the question existed, or clobbered by a rules
// pass since.
func (p *Profiler) VerifyPass(ctx context.Context, progress func(asked, settled int)) (int, int, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT ON (f.ext_id) f.ext_id, p.name, coalesce(p.product_type, ''),
		       coalesce(p.description, ''), coalesce(p.ingredients, '')
		  FROM product_profiles f
		  JOIN products p ON p.ext_id = f.ext_id AND p.deleted_at IS NULL
		 WHERE NOT f.verified AND f.step <> 'none'
		 ORDER BY f.ext_id, p.stock DESC`)
	if err != nil {
		return 0, 0, fmt.Errorf("cards to verify: %w", err)
	}
	var all []Raw
	for rows.Next() {
		var n Raw
		if err := rows.Scan(&n.ExtID, &n.Name, &n.ProductType, &n.Description, &n.Ingredients); err != nil {
			rows.Close()
			return 0, 0, err
		}
		all = append(all, n)
	}
	rows.Close()

	// Which of them are worth the question.
	var raws []Raw
	var cards []Card
	for i := 0; i < len(all); i += 200 {
		end := min(i+200, len(all))
		ids := make([]string, 0, end-i)
		for _, n := range all[i:end] {
			ids = append(ids, n.ExtID)
		}
		loaded, err := Load(ctx, p.pool, ids)
		if err != nil {
			return 0, 0, err
		}
		for _, n := range all[i:end] {
			c, ok := loaded[n.ExtID]
			if ok && suspicious(c, n) {
				raws = append(raws, n)
				cards = append(cards, c)
			}
		}
	}

	asked, settledN := 0, 0
	for i := 0; i < len(cards); i += Batch {
		end := min(i+Batch, len(cards))
		picked := make([]int, 0, end-i)
		for k := i; k < end; k++ {
			picked = append(picked, k)
		}
		settled := p.verifyThese(ctx, cards, raws, picked)
		asked += len(picked)
		for _, k := range settled {
			c := cards[k]
			c.settleArea()
			if _, err := p.pool.Exec(ctx, `
				UPDATE product_profiles
				   SET step = $2, area = $3, domain = $4, card_text = $5, verified = true
				 WHERE ext_id = $1`,
				c.ExtID, c.Step, c.Area, c.Domain, c.Text()); err != nil {
				return asked, settledN, fmt.Errorf("write verified card %s: %w", c.ExtID, err)
			}
			settledN++
		}
		if progress != nil {
			progress(asked, settledN)
		}
	}
	return asked, settledN, nil
}
