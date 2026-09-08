package service

import (
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// Amending a list the buyer already has.
//
// «Добавь пожалуйста туда шампунь» produced a second goal holding one shampoo,
// left the original untouched, and answered «Добавил шампунь к вашему списку».
// Three things had to be true at once for that, and each of them is checked
// here: the planner could not see the list, its new name for the same task was
// treated as a new task, and an approval that moved nothing still claimed it
// had added something.

func goal(id int64, name string) sqlc.CartGoal {
	return sqlc.CartGoal{ID: id, Goal: name}
}

func TestMatchGoalByItems(t *testing.T) {
	const gift = "Подарок маме — уход за кожей до 3000 сомон"

	cases := []struct {
		name     string
		existing []goalPositions
		planned  []string
		want     int64
	}{
		{
			// The live defect: the model kept every position and renamed the
			// task, so string equality missed and a second goal appeared.
			name: "renamed task, one position added",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"крем для лица", "сыворотка", "маска"}},
			},
			planned: []string{"крем для лица", "сыворотка", "маска", "шампунь"},
			want:    1,
		},
		{
			// A position dropped on the buyer's request: two of three, which
			// is still the same task being edited.
			name: "renamed task, one position removed",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"крем для лица", "сыворотка", "маска"}},
			},
			planned: []string{"крем для лица", "сыворотка"},
			want:    1,
		},
		{
			name: "genuinely new task",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"крем для лица", "сыворотка", "маска"}},
			},
			planned: []string{"парфюмерная вода", "крем для рук"},
			want:    0,
		},
		{
			// Exactly half. It reuses, deliberately: a buyer who replaces two
			// of four positions is still working on one list, and the cost of
			// being wrong here is a position filed under a neighbouring task
			// rather than a second copy of the whole list.
			name: "half the positions repeated",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"крем", "сыворотка", "маска", "тоник"}},
			},
			planned: []string{"крем", "сыворотка", "шампунь"},
			want:    1,
		},
		{
			name: "less than half the positions repeated",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"крем", "сыворотка", "маска", "тоник"}},
			},
			planned: []string{"крем", "шампунь", "гель для душа"},
			want:    0,
		},
		{
			// Case and spacing come from two different turns of a model
			// writing free text, and they are not two different positions.
			name: "same positions, different spelling",
			existing: []goalPositions{
				{goal: goal(1, gift), items: []string{"Крем  для лица", " СЫВОРОТКА"}},
			},
			planned: []string{"крем для лица", "сыворотка", "шампунь"},
			want:    1,
		},
		{
			// Two tasks in one basket. The one the plan actually repeats wins,
			// not the one that happens to be first.
			name: "picks the task the plan repeats",
			existing: []goalPositions{
				{goal: goal(1, "Уход за жирной кожей"), items: []string{"гель для умывания", "тоник"}},
				{goal: goal(2, gift), items: []string{"крем для лица", "сыворотка", "маска"}},
			},
			planned: []string{"крем для лица", "сыворотка", "маска", "шампунь"},
			want:    2,
		},
		{
			// A goal with nothing in it has no positions to share, so it can
			// never be matched by them — otherwise every empty goal would
			// swallow the next plan.
			name: "empty goal is not a match",
			existing: []goalPositions{
				{goal: goal(1, gift)},
			},
			planned: []string{"шампунь"},
			want:    0,
		},
		{
			name:     "no goals at all",
			existing: nil,
			planned:  []string{"шампунь"},
			want:     0,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			matched, ok := matchGoalByItems(c.existing, c.planned)

			if c.want == 0 {
				if ok {
					t.Fatalf("reused %q for a plan that shares too little with it", matched.Goal)
				}
				return
			}
			if !ok {
				t.Fatalf("no goal was reused; the plan would have started a second list")
			}
			if matched.ID != c.want {
				t.Errorf("reused goal %d (%q), want %d", matched.ID, matched.Goal, c.want)
			}
		})
	}
}

func TestRenderActiveList(t *testing.T) {
	const gift = "Подарок маме — уход за кожей до 3000 сомон"

	text := renderActiveList([]activeGroup{{
		Goal: gift,
		Items: []dto.PlanItem{
			{Query: "крем для лица", Qty: 1, Unit: "шт"},
			{Query: "сыворотка", Qty: 1, Unit: "шт"},
			// No amount: the planner refuses to invent one, and neither does
			// this — "маска — 1 шт" here would be a number nobody chose.
			{Query: "маска"},
		},
	}})

	// The name has to arrive intact, because the whole point is that the model
	// can repeat it back character for character.
	if !strings.Contains(text, gift) {
		t.Errorf("the goal name is not in the note verbatim:\n%s", text)
	}
	for _, query := range []string{"крем для лица", "сыворотка", "маска"} {
		if !strings.Contains(text, query) {
			t.Errorf("position %q is missing from the note:\n%s", query, text)
		}
	}
	if !strings.Contains(text, "крем для лица — 1 шт") {
		t.Errorf("the amount is missing:\n%s", text)
	}
	if strings.Contains(text, "маска — ") {
		t.Errorf("an amount was invented for a position that had none:\n%s", text)
	}

	// It must read as ours, not as the buyer's.
	if !strings.Contains(text, activeListHeading) {
		t.Errorf("the note is not headed as service context:\n%s", text)
	}
	if !strings.Contains(text, "не слова покупателя") {
		t.Errorf("the note does not disclaim being the buyer's words:\n%s", text)
	}
}

// Nothing on screen means nothing to say about it. An empty note would still
// be appended to the conversation, and the model would read a heading with no
// list under it as a list that is empty.
func TestRenderActiveListSaysNothingAboutNothing(t *testing.T) {
	if text := renderActiveList(nil); text != "" {
		t.Errorf("an empty list produced a note: %q", text)
	}
}

func TestApproveReply(t *testing.T) {
	cases := []struct {
		name      string
		added     int
		itemCount int
		want      string
	}{
		{
			// The defect: every position of the approved list was already in
			// the basket, and the buyer was told it had been added.
			name:      "nothing was added",
			added:     0,
			itemCount: 3,
			want:      assistantNothingNewReply,
		},
		{
			name:      "one position added to an existing list",
			added:     1,
			itemCount: 4,
			want:      assistantAddedReply,
		},
		{
			name:      "a fresh list",
			added:     3,
			itemCount: 3,
			want:      assistantFoundReply,
		},
		{
			// Out of stock everywhere. Nothing was added, but saying "уже есть
			// в списке" about an empty basket would be the wrong honesty.
			name:      "nothing is buyable",
			added:     0,
			itemCount: 0,
			want:      assistantNotFoundReply,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// No products: every one of these turns added positions that no
			// shop could price, which is the case that keeps the bare opening.
			built := assembled{Added: c.added}
			if got := approveReply(built, c.itemCount); got != c.want {
				t.Errorf("approveReply(%d, %d) = %q, want %q",
					c.added, c.itemCount, got, c.want)
			}
		})
	}

	if strings.Contains(assistantNothingNewReply, "Добавил") {
		t.Error("the reply for an unchanged basket still claims something was added")
	}
}

// The other half of the same defect: the reply named the position the buyer had
// just approved — "крем для тела 1 шт" — which is the same sentence whichever of
// the shop's body creams actually went in.
func TestApproveReplyNamesTheProducts(t *testing.T) {
	volume := decimal.NewFromInt(200)

	built := assembled{
		Added: 2,
		Bought: []boughtProduct{
			{
				Name:   "крем для тела масло ши",
				Brand:  "Sanoro",
				Volume: &volume,
				Price:  decimal.NewFromInt(145),
			},
			{
				Name:  "Loya сыворотка ниацинамид, 15 мл",
				Brand: "Loya",
				Price: decimal.RequireFromString("89.50"),
			},
		},
	}

	got := approveReply(built, 2)

	for _, want := range []string{
		"Sanoro крем для тела масло ши, 200 мл — 145 сомони",
		"Loya сыворотка ниацинамид, 15 мл — 89.50 сомони",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the reply does not name %q:\n%s", want, got)
		}
	}

	// The brand is already the first word of the second name. Printing it again
	// is what naive concatenation does.
	if strings.Contains(got, "Loya Loya") {
		t.Errorf("the brand was printed twice:\n%s", got)
	}
}

// The regression from live QA: a basket holding one «Dermavia парфюмерная вода
// древесные, 50 мл», «добавь мне 3 таких штук», a plan correctly proposing the
// same position at four — and an approval that added nothing, because the SKU
// was already taken, and said so. Nothing was added; something did change, and
// the reply has to be about that.
func TestApproveReplyTellsWhatItChanged(t *testing.T) {
	built := assembled{
		Updated: 1,
		Changed: []requantified{
			{Title: "Dermavia парфюмерная вода древесные, 50 мл", Qty: 4, Unit: "шт"},
		},
	}

	got := approveReply(built, 1)

	if !strings.Contains(got, "Dermavia парфюмерная вода древесные, 50 мл — теперь 4 шт") {
		t.Errorf("the reply does not say what the position now asks for:\n%s", got)
	}
	if strings.Contains(got, assistantNothingNewReply) {
		t.Errorf("an approval that raised a quantity claimed it had done nothing:\n%s", got)
	}
	if !strings.Contains(got, assistantUpdatedReply) {
		t.Errorf("the reply is not headed as a change:\n%s", got)
	}
}

// One plan, both things. A new cream went in and the perfume already there went
// from one to four; reporting either half alone is a sentence that disagrees
// with the basket under it.
func TestApproveReplyAddsAndUpdatesInOneSentence(t *testing.T) {
	built := assembled{
		Added:   1,
		Bought:  []boughtProduct{{Name: "крем для лица", Price: decimal.NewFromInt(120)}},
		Updated: 1,
		Changed: []requantified{
			{Title: "Dermavia парфюмерная вода древесные, 50 мл", Qty: 4, Unit: "шт"},
		},
	}

	got := approveReply(built, 3)

	for _, want := range []string{
		assistantAddedReply,
		"крем для лица — 120 сомони",
		assistantUpdatedReply,
		"Dermavia парфюмерная вода древесные, 50 мл — теперь 4 шт",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the reply does not carry %q:\n%s", want, got)
		}
	}
}

// A position the planner counted without naming a unit. «теперь 4 » is the
// blank showing through, and the number on its own is the honest version.
func TestApproveReplyPrintsAnAmountWithoutAUnit(t *testing.T) {
	built := assembled{
		Updated: 1,
		Changed: []requantified{{Title: "крем для лица", Qty: 2}},
	}

	if got := approveReply(built, 1); !strings.Contains(got, "крем для лица — теперь 2") {
		t.Errorf("the reply does not print the bare amount:\n%s", got)
	} else if strings.Contains(got, "теперь 2 \n") {
		t.Errorf("the reply left a unit-shaped blank:\n%q", got)
	}
}

// Five names, then a count. A reply that reads out a dozen products is the
// basket printed twice — it is on screen directly underneath.
func TestApproveReplyStopsNaming(t *testing.T) {
	built := assembled{Added: 7}
	for i := range 7 {
		built.Bought = append(built.Bought, boughtProduct{
			Name:  "крем " + string(rune('а'+i)),
			Price: decimal.NewFromInt(10),
		})
	}

	got := approveReply(built, 7)

	if strings.Count(got, "\n· ") != maxNamedProducts+1 {
		t.Errorf("expected %d named products and one tail line:\n%s",
			maxNamedProducts, got)
	}
	if !strings.Contains(got, "и ещё 2 позиции") {
		t.Errorf("the reply does not count what it did not name:\n%s", got)
	}
}

// The card is drawn from the same dedupe the button acts on.
//
// From live QA, one turn after the quantity defect above. A basket holding
// «Sanoro парфюмерная вода цветочные, 50 мл», «добавь мне 3 таких штук», and a
// card reading «Предвыбрано: Hanabi парфюмерная вода восточные — 281 сомони».
// A position with no product_ref is re-resolved on every pass, the catalogue's
// answer had moved on, and the pre-selection printed it — while approving that
// list raises the Sanoro and touches no Hanabi at all. The card is the one
// place the buyer decides from, and it was the only one naming the wrong
// bottle.
func TestCardNamesTheBottleInTheBasket(t *testing.T) {
	const (
		inTheBasket = "Sanoro парфюмерная вода цветочные, 50 мл"
		onTheShelf  = "Hanabi парфюмерная вода восточные, 50 мл"
	)

	const goalID int64 = 7
	held := []heldPosition{{
		ItemID:     1,
		GoalID:     goalID,
		Query:      "парфюмерная вода",
		Qty:        decimal.NewFromInt(1),
		Unit:       "шт",
		ProductIDs: []int64{101},
		Product: &boughtProduct{
			Name:  inTheBasket,
			Price: decimal.NewFromInt(127),
		},
	}}

	// Same position, asked for again, answered by a different SKU — which is
	// what makes the id check miss it and the query check catch it.
	entry := resolvedItem{
		item:   dto.SearchItem{Query: "Парфюмерная вода", Qty: 3, Unit: "шт"},
		chosen: &sqlc.PriceCandidatesRow{ID: 202, Name: onTheShelf, Price: decimal.NewFromInt(281)},
	}

	product, id := cardProduct(indexHeld(held, goalID), entry)

	if product == nil {
		t.Fatal("the card named nothing for a position that resolves to a product")
	}
	if product.Name != inTheBasket {
		t.Errorf("the card names %q; the button would raise the count on %q",
			product.Name, inTheBasket)
	}
	if id != 101 {
		t.Errorf("the sentence dedupes the line by %d, not by the basket's product", id)
	}
}

// A position matching the basket by SKU — «добавь ещё три таких» with a
// product_ref — is named by the basket's own snapshot too, brand, volume and
// frozen price included, so the card and the reply after it read alike.
func TestCardNamesTheBasketSnapshotOnAnIDMatch(t *testing.T) {
	volume := decimal.NewFromInt(50)
	held := []heldPosition{{
		ItemID:     1,
		GoalID:     7,
		Query:      "парфюмерная вода",
		Qty:        decimal.NewFromInt(1),
		Unit:       "шт",
		ProductIDs: []int64{101},
		Product: &boughtProduct{
			Name:   "парфюмерная вода древесные",
			Brand:  "Dermavia",
			Volume: &volume,
			Price:  decimal.NewFromInt(470),
		},
	}}

	entry := resolvedItem{
		// A named product is exempt from the query test, so this can only be
		// caught by the id — which is the case being covered.
		item:   dto.SearchItem{Query: "духи", Qty: 4, Unit: "шт", ProductRef: 101},
		chosen: &sqlc.PriceCandidatesRow{ID: 101, Name: "парфюмерная вода древесные"},
	}

	product, _ := cardProduct(indexHeld(held, 7), entry)
	if product == nil {
		t.Fatal("the card named nothing for a position pinned to a product")
	}
	if got := productTitle(*product); got != "Dermavia парфюмерная вода древесные, 50 мл" {
		t.Errorf("the card does not name the basket's own snapshot: %q", got)
	}
}

// Everything else is the shelf's answer, exactly as before. A genuinely new
// position has no line in the basket to be named by, and a card that borrowed
// one would be the original defect with somebody else's product on it.
func TestCardNamesTheShelfForANewPosition(t *testing.T) {
	held := []heldPosition{{
		ItemID:     1,
		GoalID:     7,
		Query:      "парфюмерная вода",
		ProductIDs: []int64{101},
		Product:    &boughtProduct{Name: "Sanoro парфюмерная вода цветочные, 50 мл"},
	}}

	entry := resolvedItem{
		item:   dto.SearchItem{Query: "крем для лица", Qty: 1, Unit: "шт"},
		chosen: &sqlc.PriceCandidatesRow{ID: 303, Name: "Loya крем для лица, 30 мл"},
	}

	product, id := cardProduct(indexHeld(held, 7), entry)
	if product == nil || product.Name != "Loya крем для лица, 30 мл" || id != 303 {
		t.Errorf("a new position was not named by the shelf: %+v", product)
	}
}

// A position of another task is not this task's repeat — but the SKU is still
// the SKU, and the assembly dedupes by it across the whole basket. The card
// has to agree with that, or it promises a bottle the button will not add.
func TestCardSeesAnotherTaskByProduct(t *testing.T) {
	held := []heldPosition{{
		ItemID:     1,
		GoalID:     9,
		Query:      "крем для лица",
		Qty:        decimal.NewFromInt(1),
		Unit:       "шт",
		ProductIDs: []int64{101},
		Product:    &boughtProduct{Name: "Loya крем для лица, 30 мл"},
	}}

	entry := resolvedItem{
		item:   dto.SearchItem{Query: "крем для лица", Qty: 1, Unit: "шт"},
		chosen: &sqlc.PriceCandidatesRow{ID: 101, Name: "Loya крем для лица, 30 мл"},
	}

	// Filed under a different task, so the query index must not see it...
	index := indexHeld(held, 7)
	if _, duplicate := index.byQuery[normaliseQuery("крем для лица")]; duplicate {
		t.Error("another task's position was counted as this one's repeat")
	}
	// ...and the product index must.
	if _, id := cardProduct(index, entry); id != 101 {
		t.Error("the card ignored a SKU the basket already holds")
	}
}

// A proposal that would join a task the basket does not have yet indexes
// nothing by query: nothing has been asked for under a task that does not
// exist, and goal zero is "no task at all" rather than a task to match.
func TestNoTaskMatchesNothingByQuery(t *testing.T) {
	held := []heldPosition{{
		ItemID:     1,
		GoalID:     0,
		Query:      "крем для лица",
		ProductIDs: []int64{101},
	}}

	if index := indexHeld(held, 0); len(index.byQuery) != 0 {
		t.Errorf("a position filed under no task was indexed as one: %v", index.byQuery)
	}
}
