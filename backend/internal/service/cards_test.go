package service

import (
	"strings"
	"testing"

	"github.com/shopspring/decimal"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/profile"
)

func row(id int64, name string, price float64, stock int32) sqlc.PriceCandidatesRow {
	return sqlc.PriceCandidatesRow{ID: id, Name: name, Price: decimal.NewFromFloat(price), Stock: stock}
}

// The shop listed the serum twice; the buyer sees it once, and sees the one
// that is on the shelf.
func TestOneOfEachNameCollapsesRelistings(t *testing.T) {
	rows := []sqlc.PriceCandidatesRow{
		row(1, "CERAVE resurfacing retinol serum", 248, 0),
		row(2, "LIKATO akne killer serum", 66, 5),
		row(3, "CERAVE  resurfacing retinol serum ", 348, 10),
		row(4, "NIVEA creme крем универсальный, 75 мл", 33, 3),
		row(5, "NIVEA creme крем универсальный, 250 мл", 72, 34),
	}
	got := oneOfEachName(rows)
	if len(got) != 4 {
		t.Fatalf("want 4 rows, got %d: %+v", len(got), got)
	}
	if got[0].ID != 3 {
		t.Fatalf("the in-stock re-listing must win over the empty one, got id %d", got[0].ID)
	}
	if got[2].ID != 4 || got[3].ID != 5 {
		t.Fatalf("sizes are two names and must both stay: %+v", got[2:])
	}
}

// The name search is for positions that name a maker or a product; a kind
// on its own has nothing to be similar to.
func TestNamesProduct(t *testing.T) {
	cases := []struct {
		item dto.SearchItem
		want bool
	}{
		{dto.SearchItem{Query: "тоник"}, false},
		{dto.SearchItem{Query: "сыворотка для лица"}, false},
		{dto.SearchItem{Query: "сыворотка", Brand: "vivene sabo"}, true},
		{dto.SearchItem{Query: "anua тонер"}, true},
		{dto.SearchItem{Query: "dr althea 345"}, true},
	}
	for _, c := range cases {
		if got := namesProduct(c.item); got != c.want {
			t.Errorf("namesProduct(%+v) = %v, want %v", c.item, got, c.want)
		}
	}
}

// A plan the chooser has spoken about is left alone; one it has not gets the
// shelf's own picks frozen, so the approval resolves the same way the card did.
func TestFreezePicks(t *testing.T) {
	plan := &planner.Plan{Items: []dto.SearchItem{{Query: "тоник"}, {Query: "духи"}, {Query: "крем для лица"}}}
	chosen := row(7, "MIXIT тоник", 52, 10)
	resolved := []resolvedItem{
		{viaCard: true, chosen: &chosen},
		{viaCard: false, chosen: &chosen},
		{viaCard: true, chosen: nil},
	}
	if hasPicks(plan.Items) {
		t.Fatal("a fresh plan has no picks")
	}
	freezePicks(plan, resolved)
	if plan.Items[0].Pick != 7 {
		t.Fatalf("card position not frozen: %+v", plan.Items[0])
	}
	if plan.Items[1].Pick != 0 {
		t.Fatalf("a position the cards did not answer must not be frozen: %+v", plan.Items[1])
	}
	if plan.Items[2].Pick != 0 {
		t.Fatalf("an unanswered card position stays open: %+v", plan.Items[2])
	}
	if !hasPicks(plan.Items) {
		t.Fatal("the plan now carries picks")
	}
}

// What the chooser is told about the buyer: everything the positions carry,
// once each, in words.
func TestBuyerProfile(t *testing.T) {
	plan := &planner.Plan{
		Goal:   "Уход за жирной кожей",
		Budget: 1000,
		Items: []dto.SearchItem{
			{Query: "тоник", SkinType: "oily", Concerns: []string{"pores", "redness"}, Avoid: []string{"ретинол"}},
			{Query: "крем для лица", SkinType: "oily", Concerns: []string{"pores", "oiliness"}},
		},
	}
	got := buyerProfile(plan)
	for _, want := range []string{"жирная", "поры", "покраснения", "жирный блеск", "ретинол", "1000", "Уход за жирной кожей"} {
		if !strings.Contains(got, want) {
			t.Errorf("profile %q lacks %q", got, want)
		}
	}
	if strings.Count(got, "поры") != 1 {
		t.Fatalf("concerns repeated: %q", got)
	}
}

// The reaction guard yields to a purchase.
func TestAsksToBuy(t *testing.T) {
	if !AsksToBuy("подбер для меня уход 5 ступенчатый, у меня жирная кожа, покраснения после умывания, бюджет до 1000") {
		t.Fatal("a routine request with a budget asks to buy")
	}
	if AsksToBuy("кожа горит после крема, что делать") {
		t.Fatal("a plain complaint does not ask to buy")
	}
	if !DescribesReaction("подбер уход, после умывания покраснения") {
		t.Fatal("the reaction guard still reads the redness")
	}
}

// The best tier by fit, the middle of its prices: pick index arithmetic.
func TestNearestToAverage(t *testing.T) {
	rows := []sqlc.PriceCandidatesRow{row(1, "a", 10, 1), row(2, "b", 50, 1), row(3, "c", 100, 1)}
	if got := nearestToAverage(rows); got != 1 {
		t.Fatalf("want the 50, got index %d", got)
	}
	if got := nearestToAverage(nil); got != -1 {
		t.Fatalf("empty tier picks nothing, got %d", got)
	}
}

// A card's actives as the conflicts table is keyed: lower-case INCI.
func TestInciOf(t *testing.T) {
	c := profile.Card{Actives: []profile.Active{{INCI: "Retinol", RU: "ретинол"}, {INCI: " Glycolic Acid ", RU: "гликолевая кислота"}, {INCI: "", RU: "пусто"}}}
	got := inciOf(c)
	if len(got) != 2 || got[0] != "retinol" || got[1] != "glycolic acid" {
		t.Fatalf("got %v", got)
	}
}
