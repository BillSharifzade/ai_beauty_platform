package evals

import (
	"context"
	"strings"
	"testing"

	"beauty-ai/internal/dto"
	"beauty-ai/internal/profile"
	"beauty-ai/internal/service"
)

// The card path: a care position answered from product cards.
//
// The name search that answers every other position cannot answer these —
// «тоник» resolved to a tinted foundation and «сыворотка для лица» to a hair
// serum by name similarity, then the cheapest-looking one was picked. The
// card query answers by the shop's own reading of what a product is: its
// step, whose skin it is for, what it addresses. These evals put the same
// question to the same query, against whatever cards the catalogue holds
// today, and check what a buyer would check: that every candidate is the
// kind that was asked for, that nothing decorative is offered as care, that
// a stated skin type is never contradicted in the top tier, and that a size
// variant or a re-listing is not shown as a choice against itself.
//
// Skipped, not failed, for a shop whose cards have not been written yet: the
// path falls through to the name search there, which Tier 1 covers.

type cardCase struct {
	id       string
	query    string
	skin     string
	concerns []string
	avoid    []string
	wantStep string
	wantArea string
}

func cardCases() []cardCase {
	return []cardCase{
		{"face/cleanse/oily", "гель для умывания", "oily", []string{"pores", "blackheads"}, nil, profile.StepCleanse, "face"},
		{"face/cleanse/foam", "пенка для умывания", "dry", []string{"dryness", "sensitivity"}, nil, profile.StepCleanse, "face"},
		{"face/tone", "тоник", "oily", []string{"pores"}, nil, profile.StepTone, "face"},
		{"face/treat", "сыворотка для лица", "combination", []string{"pigmentation"}, nil, profile.StepTreat, "face"},
		{"face/treat/avoid-retinol", "сыворотка для лица", "sensitive", []string{"redness"}, []string{"ретинол"}, profile.StepTreat, "face"},
		{"face/moisturise", "крем для лица", "dry", []string{"dryness", "barrier"}, nil, profile.StepMoisturise, "face"},
		{"face/protect", "солнцезащитный крем", "oily", nil, nil, profile.StepProtect, "face"},
		{"face/lips", "бальзам для губ", "", []string{"dryness"}, nil, profile.StepLips, "lips"},
		{"face/mask", "маска для лица", "", nil, nil, profile.StepMask, "face"},
		{"hair/wash", "шампунь", "", []string{"oily_scalp"}, nil, profile.StepHairWash, "hair"},
		{"hair/condition", "кондиционер для волос", "", []string{"damaged_hair"}, nil, profile.StepHairCondition, "hair"},
		{"hair/mask", "маска для волос", "", nil, nil, profile.StepHairMask, "hair"},
		{"body/wash", "гель для душа", "", nil, nil, profile.StepBodyWash, "body"},
		{"body/care", "крем для тела", "", []string{"dryness"}, nil, profile.StepBodyCare, "body"},
		{"hands", "крем для рук", "", []string{"dryness"}, nil, profile.StepHands, "hands"},
		{"makeup/base", "база под макияж", "", nil, nil, profile.StepMakeupBase, "face"},
		{"makeup/face", "тональный крем", "oily", nil, nil, profile.StepMakeupFace, "face"},
		{"makeup/eyes", "тушь", "", nil, nil, profile.StepMakeupEyes, "eyes"},
		{"makeup/lips", "помада", "", nil, nil, profile.StepMakeupLips, "lips"},
		{"makeup/lips/liner", "карандаш для губ", "", nil, nil, profile.StepMakeupLips, "lips"},
	}
}

func (c cardCase) run(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	pool := evalStore(t).Pool()
	source := evalSource(t)

	ask := profile.Read(c.query)
	if ask.Step != c.wantStep || ask.Area != c.wantArea {
		t.Fatalf("Read(%q) = %+v, want step %s area %s", c.query, ask, c.wantStep, c.wantArea)
	}

	item := dto.SearchItem{Query: c.query, SkinType: c.skin, Concerns: c.concerns, Avoid: c.avoid}
	rows, pick, err := service.CardCandidates(ctx, pool, source, false, item, ask, nil, priceCandidatesLimit)
	if err != nil {
		t.Fatalf("CardCandidates: %v", err)
	}
	if len(rows) == 0 {
		var cards int
		_ = pool.QueryRow(ctx, `
			SELECT count(*) FROM product_profiles f
			  JOIN products p ON p.ext_id = f.ext_id AND p.source = $1 AND p.stock > 0
			 WHERE f.step = $2`, source, c.wantStep).Scan(&cards)
		if cards == 0 {
			t.Skipf("no in-stock %s cards in this shop yet", c.wantStep)
		}
		t.Fatalf("%d in-stock %s cards, and the query answered nothing", cards, c.wantStep)
	}
	if pick < 0 || pick >= len(rows) {
		t.Fatalf("pick %d out of %d rows", pick, len(rows))
	}

	ext := make([]string, 0, len(rows))
	for _, r := range rows {
		ext = append(ext, r.ExtID)
		if r.Stock <= 0 {
			t.Errorf("%s: out of stock on the shelf", r.Name)
		}
	}
	cards, err := profile.Load(ctx, pool, ext)
	if err != nil {
		t.Fatalf("cards: %v", err)
	}

	for i, r := range rows {
		card, ok := cards[r.ExtID]
		if !ok {
			t.Errorf("%s: answered without a card", r.Name)
			continue
		}
		if card.Step != c.wantStep {
			t.Errorf("%s: step %s, asked for %s", r.Name, card.Step, c.wantStep)
		}
		if card.IsDecorative != profile.IsMakeup(c.wantStep) {
			t.Errorf("%s: decorative=%v for a %s position", r.Name, card.IsDecorative, c.wantStep)
		}
		family := profile.Family(c.wantStep)
		if family == profile.FamilyMakeup {
			family = profile.FamilyFace
		}
		if profile.AreaFamily(card.Area) != family && card.Area != "any" &&
			!(c.wantArea == "hair" && card.Area == "scalp") {
			t.Errorf("%s: area %s for a %s position", r.Name, card.Area, c.wantStep)
		}
		for _, a := range c.avoid {
			for _, act := range card.Actives {
				if strings.Contains(strings.ToLower(act.RU), a) || strings.Contains(strings.ToLower(act.INCI), a) {
					t.Errorf("%s: carries %q the buyer asked to avoid", r.Name, a)
				}
			}
		}
		// The top row is the best tier: a product made for another skin must
		// not be there when the buyer said which skin they have.
		if i == 0 && c.skin != "" && len(card.SkinTypes) > 0 {
			for _, st := range card.SkinTypes {
				if st == c.skin {
					goto fits
				}
			}
			t.Errorf("%s: made for %v, ranked first for %s skin", r.Name, card.SkinTypes, c.skin)
		}
	fits:
	}
}

func TestCards(t *testing.T) {
	resolveShops(t)
	for _, c := range cardCases() {
		t.Run(c.id, c.run)
	}
}

// Two rows of one name are one product listed twice: the collapsed list the
// buyer sees must never carry the same name twice, and a size in the name is
// what makes two sizes two names.
func TestCardsNoDuplicateNames(t *testing.T) {
	resolveShops(t)
	ctx := context.Background()
	pool := evalStore(t).Pool()
	source := evalSource(t)

	var repeated int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM (
		  SELECT lower(name) FROM products
		   WHERE source = $1 AND deleted_at IS NULL AND coalesce(volume_ml, 0) > 0
		   GROUP BY lower(name)
		  HAVING count(DISTINCT volume_ml) > 1) t`, source).Scan(&repeated); err != nil {
		t.Fatalf("count: %v", err)
	}
	if repeated > 0 {
		t.Errorf("%d names shared by goods of different sizes: the size belongs in the name", repeated)
	}
}
