package service

import (
	"testing"

	"github.com/shopspring/decimal"
)

// A pharmacy writes the dose in the name and the pack size after a №, and
// neither looks like anything the grocery side of this catalogue produces.
// Reading them wrong is not a cosmetic error: "10 таб" against an unreadable
// pack meant ten boxes, which for paracetamol is a hundred tablets handed to
// somebody as a shopping list.
func TestPackOfPharmacyNames(t *testing.T) {
	cases := []struct {
		name       string
		product    string
		wantAmount float64
		wantKind   measure
		wantOK     bool
	}{
		{
			name:       "tablets, dose in the name, count after the number sign",
			product:    "Парацетамол таблетки 500 мг №10 Фармстандарт",
			wantAmount: 10,
			wantKind:   measureCount,
			wantOK:     true,
		},
		{
			name:       "number sign written tight against the digits",
			product:    "Ибупрофен таблетки 200 мг №20 Озон",
			wantAmount: 20,
			wantKind:   measureCount,
			wantOK:     true,
		},
		{
			// The dose is milligrams and must never be mistaken for a pack:
			// buying "500" of anything because the name said 500 мг is how a
			// basket runs away with itself.
			name:    "dose alone is not a pack size",
			product: "Аспирин Кардио 100 мг",
			wantOK:  false,
		},
		{
			// A syrup is sold by volume, and the volume wins: it is the real
			// pack, and №1 merely says the box holds one bottle.
			name:       "volume wins over the number sign",
			product:    "Сироп жаропонижающий детский 100 мл №1",
			wantAmount: 100,
			wantKind:   measureVolume,
			wantOK:     true,
		},
		{
			name:       "grocery names keep working",
			product:    "Рис Алянга круглозёрный Файз 500 г",
			wantAmount: 500,
			wantKind:   measureWeight,
			wantOK:     true,
		},
		{
			name:    "nothing readable at all",
			product: "Чеснок свежий Барака",
			wantOK:  false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := packOf(c.product)
			if ok != c.wantOK {
				t.Fatalf("packOf(%q) ok = %v, want %v", c.product, ok, c.wantOK)
			}
			if !c.wantOK {
				return
			}
			if got.amount != c.wantAmount || got.kind != c.wantKind {
				t.Errorf("packOf(%q) = %v %v, want %v %v",
					c.product, got.amount, got.kind, c.wantAmount, c.wantKind)
			}
		})
	}
}

// coverageFor turns "how much was asked for" into "how many to buy". The
// pharmacy case is the one that went wrong, and it went wrong quietly: the
// answer was ten boxes and the position was marked verified.
func TestCoverageForTablets(t *testing.T) {
	cases := []struct {
		name         string
		amount       float64
		unit         string
		product      string
		wantPacks    int32
		wantVerified bool
	}{
		{
			// The defect, in one line. Ten tablets from a box of ten is one
			// box; it used to be ten.
			name:   "ten tablets from a box of ten",
			amount: 10, unit: "таб",
			product:      "Парацетамол таблетки 500 мг №10 Фармстандарт",
			wantPacks:    1,
			wantVerified: true,
		},
		{
			// Even when the model keeps saying "шт", reading №10 is enough to
			// get the arithmetic right — the fix does not depend on the model
			// having learned the new unit.
			name:   "same, asked in pieces",
			amount: 10, unit: "шт",
			product:      "Парацетамол таблетки 500 мг №10 Фармстандарт",
			wantPacks:    1,
			wantVerified: true,
		},
		{
			name:   "twenty tablets from a box of ten",
			amount: 20, unit: "таб",
			product:      "Парацетамол таблетки 500 мг №10 Фармстандарт",
			wantPacks:    2,
			wantVerified: true,
		},
		{
			// Nothing readable: one pack, and say so rather than guess. An
			// unverified single box is a question for the buyer; ten boxes
			// presented as verified is a wrong answer.
			name:   "pack size unreadable",
			amount: 10, unit: "таб",
			product:      "Аспирин Кардио 100 мг",
			wantPacks:    1,
			wantVerified: false,
		},
		{
			name:   "grocery arithmetic is unchanged",
			amount: 1, unit: "кг",
			product:      "Рис Алянга круглозёрный Файз 500 г",
			wantPacks:    2,
			wantVerified: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := coverageFor(c.amount, c.unit, c.product)
			if got.Packs != c.wantPacks {
				t.Errorf("packs = %d, want %d (%s)", got.Packs, c.wantPacks, got.Text)
			}
			if got.Verified != c.wantVerified {
				t.Errorf("verified = %v, want %v (%s)",
					got.Verified, c.wantVerified, got.Text)
			}
		})
	}
}

// A shop of bottles and jars is counted in pieces, and the size in the name
// describes one of them. This is the ordinary case for this catalogue, and it
// was the one coverageFor could not do: «нужно 6 шт, продаётся по 250 мл»
// looked like two incomparable measures, so a basket raised to six bottles
// held one.
func TestCoverageForPieces(t *testing.T) {
	cases := []struct {
		name         string
		amount       float64
		unit         string
		product      string
		wantPacks    int32
		wantVerified bool
		wantText     string
	}{
		{
			// The defect, in one line.
			name:   "six of a bottle sold by volume",
			amount: 6, unit: "шт",
			product:      "Zenkai шампунь пантенол, 250 мл",
			wantPacks:    6,
			wantVerified: true,
			wantText:     "6 × 250 мл",
		},
		{
			name:   "one of the same bottle",
			amount: 1, unit: "шт",
			product:      "Zenkai шампунь пантенол, 250 мл",
			wantPacks:    1,
			wantVerified: true,
			wantText:     "1 × 250 мл",
		},
		{
			// A jar counted by pieces is the same case with weight in the name.
			name:   "three of a jar sold by weight",
			amount: 3, unit: "шт",
			product:      "Крем для рук Sanoro 50 г",
			wantPacks:    3,
			wantVerified: true,
			wantText:     "3 × 50 г",
		},
		{
			// «уп» is a count of packs by name, so it needs no conversion either.
			name:   "two packs",
			amount: 2, unit: "уп",
			product:      "Маска альгинатная 30 г",
			wantPacks:    2,
			wantVerified: true,
		},
		{
			// A carton holding one bottle is still one countable thing.
			name:   "a box of one is countable",
			amount: 4, unit: "шт",
			product:      "Сироп жаропонижающий детский 100 мл №1",
			wantPacks:    4,
			wantVerified: true,
		},
		{
			// The guard on the pharmacy fix. A weight readable in the name plus
			// a «№» saying twenty are inside means the pieces are the tablets,
			// not the boxes: twenty of these is one box, and since that cannot
			// be worked out from «шт» alone the honest answer is one and a note.
			name:   "a box that says how many are inside",
			amount: 20, unit: "шт",
			product:      "Витамин C 0,5 г №20",
			wantPacks:    1,
			wantVerified: false,
			wantText:     "нужно 20 шт, продаётся по 0.5 г — проверьте",
		},
		{
			// Tablets are never a count of packs, whatever the name says.
			name:   "tablets against a readable weight",
			amount: 10, unit: "таб",
			product:      "Аспирин 0,5 г",
			wantPacks:    1,
			wantVerified: false,
		},
		{
			// Comparable volumes are untouched: this is the arithmetic that
			// exists to be done, and pieces do not enter into it.
			name:   "half a litre from a 250 ml bottle",
			amount: 500, unit: "мл",
			product:      "Zenkai шампунь пантенол, 250 мл",
			wantPacks:    2,
			wantVerified: true,
			wantText:     "2 × 250 мл",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := coverageFor(c.amount, c.unit, c.product)
			if got.Packs != c.wantPacks {
				t.Errorf("packs = %d, want %d (%s)", got.Packs, c.wantPacks, got.Text)
			}
			if got.Verified != c.wantVerified {
				t.Errorf("verified = %v, want %v (%s)",
					got.Verified, c.wantVerified, got.Text)
			}
			if c.wantText != "" && got.Text != c.wantText {
				t.Errorf("text = %q, want %q", got.Text, c.wantText)
			}
		})
	}
}

// coverageOfBasket is the same reading pointed at what is actually in the
// basket, and it drew the «проверьте» warning under every counted bottle for
// the same reason.
func TestCoverageOfBasketPieces(t *testing.T) {
	const bottle = "Zenkai шампунь пантенол, 250 мл"

	cases := []struct {
		name         string
		amount       float64
		unit         string
		product      string
		packs        int32
		wantVerified bool
		wantText     string
	}{
		{
			name:   "six asked for, six taken",
			amount: 6, unit: "шт", product: bottle, packs: 6,
			wantVerified: true,
			wantText:     "6 × 250 мл",
		},
		{
			// The buyer pressed «−» four times. That is short of the line, and
			// the note has to say so — but in the terms of the count, not as an
			// unreadable mismatch.
			name:   "six asked for, two taken",
			amount: 6, unit: "шт", product: bottle, packs: 2,
			wantVerified: false,
			wantText:     "нужно 6 шт, взято 2",
		},
		{
			name:   "comparable volumes are untouched",
			amount: 500, unit: "мл", product: bottle, packs: 2,
			wantVerified: true,
			wantText:     "2 × 250 мл = 500 мл",
		},
		{
			name:   "a box that says how many are inside still warns",
			amount: 20, unit: "шт", product: "Витамин C 0,5 г №20", packs: 1,
			wantVerified: false,
			wantText:     "нужно 20 шт, продаётся по 0.5 г — проверьте",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := coverageOfBasket(c.amount, c.unit, c.product, c.packs)
			if got.Verified != c.wantVerified {
				t.Errorf("verified = %v, want %v (%s)",
					got.Verified, c.wantVerified, got.Text)
			}
			if got.Text != c.wantText {
				t.Errorf("text = %q, want %q", got.Text, c.wantText)
			}
		})
	}
}

// sameAmount decides which of two duplicate positions is a repeat and which is
// a change of mind. Both answers are load-bearing: a false difference rewrites
// a basket the buyer asked to leave alone, and a missed one is «добавь мне 3
// таких штук» answered with «ничего не добавлял».
func TestSameAmount(t *testing.T) {
	cases := []struct {
		name     string
		haveQty  string
		haveUnit string
		wantQty  float64
		wantUnit string
		same     bool
	}{
		{
			// «ничего не меняй, оставь список как есть»: the plan repeats the
			// position exactly, and nothing may move.
			name:    "the same position asked for again",
			haveQty: "1", haveUnit: "шт",
			wantQty: 1, wantUnit: "шт",
			same: true,
		},
		{
			// The regression. One bottle in the basket, three more asked for,
			// the planner proposing the same position at four.
			name:    "three more of what is already there",
			haveQty: "1", haveUnit: "шт",
			wantQty: 4, wantUnit: "шт",
			same: false,
		},
		{
			// One amount written two ways. Rewriting the row for this would
			// report a change the buyer never asked for and cannot see.
			name:    "the same volume in different units",
			haveQty: "0.5", haveUnit: "л",
			wantQty: 500, wantUnit: "мл",
			same: true,
		},
		{
			name:    "units nobody can compare fall back to the number",
			haveQty: "2", haveUnit: "пачки",
			wantQty: 2, wantUnit: "штуки",
			same: true,
		},
		{
			name:    "a position that never had an amount, now counted",
			haveQty: "0", haveUnit: "",
			wantQty: 3, wantUnit: "шт",
			same: false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			have := decimal.RequireFromString(c.haveQty)
			if got := sameAmount(have, c.haveUnit, c.wantQty, c.wantUnit); got != c.same {
				t.Errorf("sameAmount(%s %s, %v %s) = %v, want %v",
					c.haveQty, c.haveUnit, c.wantQty, c.wantUnit, got, c.same)
			}
		})
	}
}
