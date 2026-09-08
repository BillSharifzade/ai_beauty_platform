package service

import (
	"strings"
	"testing"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"

	"github.com/shopspring/decimal"
)

// The case this file was written for, from live QA.
//
// «Подарок девушке за 100 сомон» → крем для рук 38, крем для тела 66, маска 17
// — 121 сомони against a budget the assistant had asked for itself. The three
// products were fine; the sum was one nobody had agreed to.

func option(id int64, name string, price int64) sqlc.PriceCandidatesRow {
	return sqlc.PriceCandidatesRow{ID: id, Name: name, Price: decimal.NewFromInt(price)}
}

// position is one line of a list, pre-selected on the first of its options —
// which is what the catalogue's own ranking does.
func position(query string, options ...sqlc.PriceCandidatesRow) resolvedItem {
	entry := resolvedItem{
		item:    dto.SearchItem{Query: query, Qty: 1, Unit: "шт"},
		options: options,
	}
	entry.chosen = &entry.options[0]
	return entry
}

func totalOf(t *testing.T, resolved []resolvedItem) decimal.Decimal {
	t.Helper()
	out := decimal.Zero
	for _, entry := range resolved {
		if entry.chosen != nil {
			out = out.Add(entry.chosen.Price)
		}
	}
	return out
}

func TestBudgetRepicksTheListToFit(t *testing.T) {
	resolved := []resolvedItem{
		position("крем для рук",
			option(1, "Zenkai крем для рук сквалан, 100 мл", 38),
			option(2, "Loya крем для рук, 75 мл", 21),
		),
		position("крем для тела",
			option(3, "Zenkai крем для тела керамиды, 200 мл", 66),
			option(4, "Aqualine крем для тела, 150 мл", 40),
		),
		position("маска для лица",
			option(5, "Aqualine маска гиалуроновая кислота, 20 мл", 17),
			option(6, "Loya маска тканевая, 20 мл", 9),
		),
	}

	told := fitBudget(resolved, 100, false, false)

	total := totalOf(t, resolved)
	if total.GreaterThan(decimal.NewFromInt(100)) {
		t.Errorf("the list still costs %s against a budget of 100", total)
	}
	if told == "" {
		t.Error("the list was re-picked and the buyer was told nothing about it")
	}
	if !strings.Contains(told, "100") || !strings.Contains(told, total.String()) {
		t.Errorf("the note names neither the budget nor what it came to: %q", told)
	}
}

// On a shopping list a budget is a ceiling, not a target. Whatever is left over
// after the list fits stays unspent: nothing is ever swapped for something
// dearer than the pick relevance had already made, because that would be the
// assistant shopping with the change.
//
// A gift is the one exception, and it is the case immediately below. «Молоко,
// хлеб, до 500» and «подарок девушке за 500» say opposite things about the same
// number, which is why the flag is passed in rather than inferred here.
func TestBudgetNeverPicksDearerThanTheShelfDid(t *testing.T) {
	resolved := []resolvedItem{
		position("крем для рук",
			option(1, "Zenkai крем для рук, 100 мл", 38),
			option(2, "Loya крем для рук, 75 мл", 21),
			option(3, "Sanoro крем для рук, 150 мл", 90),
		),
		position("маска для лица",
			option(4, "Aqualine маска, 20 мл", 70),
			option(5, "Loya маска тканевая, 20 мл", 9),
		),
	}

	fitBudget(resolved, 100, false, false)

	// 38 + 9 = 47 fits, and 53 сомони of budget are left. The hand cream must
	// not climb to the 90 one on the strength of that.
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(38)) {
		t.Errorf("the position moved to %s; relevance had picked 38", got)
	}
	if got := resolved[1].chosen.Price; !got.Equal(decimal.NewFromInt(9)) {
		t.Errorf("the position costs %s; the only option under budget was 9", got)
	}
}

// The card must carry the range before anything can choose across it. Cheapest
// -last ordering plus a row limit had been handing every position the bottom of
// its category, so «подарок за 1000» was being answered off a shelf that
// stopped at 154 сомони.
func TestDearerOptionsSpreadTheRange(t *testing.T) {
	have := []sqlc.PriceCandidatesRow{option(1, "Loya парфюм, 30 мл", 127)}
	pool := []sqlc.PriceCandidatesRow{
		option(1, "Loya парфюм, 30 мл", 127),
		option(2, "Hanabi парфюм, 50 мл", 281),
		option(3, "Sanoro парфюм, 50 мл", 430),
		option(4, "Mirabel парфюм, 75 мл", 610),
		option(5, "Kyoto Atelier парфюм, 100 мл", 900),
		option(6, "Kyoto Atelier парфюм ветивер, 100 мл", 1600),
	}

	got := dearerOptions(pool, have, decimal.NewFromInt(127), decimal.NewFromInt(1000))

	if len(got) != giftAlternatives {
		t.Fatalf("got %d alternatives, want %d", len(got), giftAlternatives)
	}
	// The dearest that fits is the one the budget was about; the 1600 is not it.
	if last := got[len(got)-1].Price; !last.Equal(decimal.NewFromInt(900)) {
		t.Errorf("the dearest option offered is %s, want 900", last)
	}
	for _, o := range got {
		if !o.Price.GreaterThan(decimal.NewFromInt(127)) {
			t.Errorf("an option at %s is not dearer than the pick", o.Price)
		}
		if o.Price.GreaterThan(decimal.NewFromInt(1000)) {
			t.Errorf("an option at %s is over the budget", o.Price)
		}
		if o.ID == 1 {
			t.Error("the product already on the card was offered again")
		}
	}
}

// Nothing dearer within the sum: the card is left exactly as it was, rather
// than gaining a bottle nobody can afford.
func TestDearerOptionsAddsNothingWhenTheShelfIsCheap(t *testing.T) {
	have := []sqlc.PriceCandidatesRow{option(1, "Loya крем для рук, 75 мл", 21)}
	pool := []sqlc.PriceCandidatesRow{
		option(1, "Loya крем для рук, 75 мл", 21),
		option(2, "Sanoro крем для рук, 150 мл", 900),
	}

	if got := dearerOptions(pool, have, decimal.NewFromInt(21), decimal.NewFromInt(100)); len(got) != 0 {
		t.Errorf("offered %d options over the budget", len(got))
	}
}

// The live failure this half was written for.
//
// «Бюджет 1000 сомони, хочу сделать подарок девушке» → парфюм 281, крем для рук
// 38, маска 17. Every product fine, every rule satisfied, and a third of the
// money spent on a present somebody had set aside a thousand сомони for.
func TestGiftClimbsTowardsTheBudget(t *testing.T) {
	resolved := []resolvedItem{
		position("парфюмерная вода",
			option(1, "Hanabi парфюмерная вода восточные, 50 мл", 281),
			option(2, "Kyoto Atelier парфюмерная вода фужерные, 100 мл", 620),
		),
		position("крем для рук",
			option(3, "Mirabel крем для рук сквалан, 100 мл", 38),
			option(4, "Sanoro крем для рук ши, 150 мл", 115),
		),
	}

	told := fitBudget(resolved, 1000, true, false)

	total := totalOf(t, resolved)
	if total.GreaterThan(decimal.NewFromInt(1000)) {
		t.Errorf("the gift came to %s against a budget of 1000", total)
	}
	if !total.GreaterThan(decimal.NewFromInt(600)) {
		t.Errorf("a 1000-сомони gift still came to %s", total)
	}
	if told == "" {
		t.Error("the list was re-picked upwards and the buyer was told nothing")
	}
}

// The ceiling still holds in the direction that matters most. Climbing towards
// a budget must never cross it, however much better the dearer option is.
func TestGiftNeverCrossesTheBudget(t *testing.T) {
	resolved := []resolvedItem{
		position("парфюмерная вода",
			option(1, "Hanabi парфюмерная вода, 50 мл", 100),
			option(2, "Kyoto Atelier парфюмерная вода, 100 мл", 900),
		),
		position("крем для рук",
			option(3, "Mirabel крем для рук, 100 мл", 38),
			option(4, "Sanoro крем для рук, 150 мл", 300),
		),
	}

	fitBudget(resolved, 500, true, false)

	if total := totalOf(t, resolved); total.GreaterThan(decimal.NewFromInt(500)) {
		t.Errorf("the gift climbed to %s against a budget of 500", total)
	}
}

// A gift that already spends most of the money is left alone. The pass exists
// for the list at a third of the budget, not to round every present up to the
// last сомони — that would be the upsell the ceiling rule was written against.
func TestGiftNearTheBudgetIsLeftAlone(t *testing.T) {
	resolved := []resolvedItem{
		position("парфюмерная вода",
			option(1, "Hanabi парфюмерная вода, 50 мл", 281),
			option(2, "Kyoto Atelier парфюмерная вода, 100 мл", 340),
		),
	}

	if told := fitBudget(resolved, 350, true, false); told != "" {
		t.Errorf("a gift already at 80%% of the budget was re-picked: %q", told)
	}
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(281)) {
		t.Errorf("the pick moved to %s", got)
	}
}

// A position the buyer pinned by name is theirs. However much room is left, the
// pass does not improve on a product somebody asked for.
func TestGiftLeavesAPinnedPositionAlone(t *testing.T) {
	pinned := option(9, "Loya крем для рук, 75 мл", 21)
	entry := resolvedItem{
		item:    dto.SearchItem{Query: "крем для рук", Qty: 1, Unit: "шт"},
		options: []sqlc.PriceCandidatesRow{pinned},
	}
	// Pinned rows are built for the position rather than taken out of the
	// option slice, which is what current == -1 stands for.
	entry.chosen = &pinned
	resolved := []resolvedItem{entry}

	if told := fitBudget(resolved, 1000, true, false); told != "" {
		t.Errorf("a pinned position was re-picked: %q", told)
	}
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(21)) {
		t.Errorf("the pinned product moved to %s", got)
	}
}

// forWhom is one line of a list that serves several people.
func forWhom(who, query string, options ...sqlc.PriceCandidatesRow) resolvedItem {
	entry := position(query, options...)
	entry.item.For = who
	return entry
}

// The failure the recipient axis was added for. Without a split, the upward
// pass walks the positions in planner order and spends the whole sum on
// whoever the planner happened to write first — a 893-сомони perfume for the
// girlfriend and whatever was left for the mother.
func TestBudgetIsSplitBetweenRecipients(t *testing.T) {
	resolved := []resolvedItem{
		forWhom("девушке", "парфюмерная вода",
			option(1, "Hanabi парфюмерная вода, 50 мл", 281),
			option(2, "Kyoto Atelier парфюмерная вода, 100 мл", 900),
		),
		forWhom("маме", "крем для лица",
			option(3, "Aqualine крем для лица, 30 мл", 83),
			option(4, "Sanoro крем для лица, 50 мл", 390),
		),
	}

	told := fitBudget(resolved, 1000, true, false)

	her := resolved[0].chosen.Price
	mum := resolved[1].chosen.Price

	if her.GreaterThan(decimal.NewFromInt(500)) {
		t.Errorf("the first recipient took %s of a 500 share", her)
	}
	if mum.GreaterThan(decimal.NewFromInt(500)) {
		t.Errorf("the second recipient took %s of a 500 share", mum)
	}
	// The mother's share must actually have been spent on her, not left over
	// because the girlfriend's line got there first.
	if !mum.GreaterThan(decimal.NewFromInt(83)) {
		t.Errorf("the second recipient stayed on the cheapest pick at %s", mum)
	}
	if !strings.Contains(told, "девушке") || !strings.Contains(told, "маме") {
		t.Errorf("the note does not name both people: %q", told)
	}
	if !strings.Contains(told, "поровну") {
		t.Errorf("the note does not say the sum was split: %q", told)
	}
}

// Each person's share is a ceiling of its own. One recipient's expensive half
// must not be paid for out of the other's.
func TestASharedBudgetIsTrimmedPerPerson(t *testing.T) {
	resolved := []resolvedItem{
		forWhom("девушке", "парфюмерная вода",
			option(1, "Kyoto Atelier парфюмерная вода, 100 мл", 900),
			option(2, "Hanabi парфюмерная вода, 50 мл", 120),
		),
		forWhom("маме", "крем для рук",
			option(3, "Mirabel крем для рук, 100 мл", 38),
		),
	}

	fitBudget(resolved, 400, true, false)

	// 200 each: the 900 bottle cannot stand, whatever the mother's half is
	// leaving unspent.
	if got := resolved[0].chosen.Price; got.GreaterThan(decimal.NewFromInt(200)) {
		t.Errorf("a position at %s survived a share of 200", got)
	}
}

// An unattributed line still has to be paid for out of somebody's share, not
// out of a fourth budget nobody named.
func TestUnattributedLinesJoinTheFirstRecipient(t *testing.T) {
	resolved := []resolvedItem{
		forWhom("девушке", "парфюмерная вода",
			option(1, "Hanabi парфюмерная вода, 50 мл", 281),
		),
		position("подарочный пакет",
			option(2, "Пакет подарочный", 12),
		),
		forWhom("маме", "крем для рук",
			option(3, "Mirabel крем для рук, 100 мл", 38),
		),
	}

	groups := recipientGroups(resolved)
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2", len(groups))
	}
	if len(groups[0].at) != 2 {
		t.Errorf("the unattributed line did not join the first recipient: %v", groups[0].at)
	}
}

// Under budget already: the list is left exactly as the catalogue ranked it,
// and nothing is said. A budget that re-picks a list it did not have to is a
// budget that quietly downgrades every purchase.
func TestBudgetLeavesAListThatAlreadyFits(t *testing.T) {
	resolved := []resolvedItem{
		position("крем для рук",
			option(1, "Zenkai крем для рук, 100 мл", 38),
			option(2, "Loya крем для рук, 75 мл", 21),
		),
	}

	if told := fitBudget(resolved, 100, false, false); told != "" {
		t.Errorf("a list within budget was explained anyway: %q", told)
	}
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(38)) {
		t.Errorf("a list within budget was re-picked to %s", got)
	}
}

// No budget stated is the commonest case, and it must change nothing at all.
func TestBudgetUnstatedChangesNothing(t *testing.T) {
	resolved := []resolvedItem{
		position("крем для рук",
			option(1, "Zenkai крем для рук, 100 мл", 380),
			option(2, "Loya крем для рук, 75 мл", 21),
		),
	}

	if told := fitBudget(resolved, 0, false, false); told != "" {
		t.Errorf("a list with no budget was re-priced: %q", told)
	}
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(380)) {
		t.Errorf("the pick moved to %s without a budget to move it", got)
	}
}

// It does not fit at any price. Nothing is dropped — which position to give up
// is the buyer's call — and the note says the number out loud instead of
// leaving them to add the card up themselves.
func TestBudgetSaysSoWhenTheListCannotFit(t *testing.T) {
	resolved := []resolvedItem{
		position("крем для рук",
			option(1, "Zenkai крем для рук, 100 мл", 38),
			option(2, "Loya крем для рук, 75 мл", 30),
		),
		position("парфюмерная вода",
			option(3, "Hanabi парфюмерная вода, 50 мл", 281),
			option(4, "Mirabel парфюмерная вода, 30 мл", 190),
		),
	}

	told := fitBudget(resolved, 100, false, false)

	if len(resolved) != 2 {
		t.Fatalf("a position was dropped to make the arithmetic work: %d left", len(resolved))
	}
	if !strings.Contains(told, "220") {
		t.Errorf("the note does not say what the cheapest list actually costs: %q", told)
	}
	// Cheapest everywhere is the honest offer when nothing fits: it is the
	// closest the shop can get to what was asked for.
	if got := resolved[1].chosen.Price; !got.Equal(decimal.NewFromInt(190)) {
		t.Errorf("the over-budget list kept the dearer bottle at %s", got)
	}
}

// The amount is part of the price. «Добавь 3 таких» is one line at three times
// the money, and a budget that priced the line once would approve a basket at
// three times the sum it had just promised.
func TestBudgetCountsTheQuantity(t *testing.T) {
	entry := resolvedItem{
		item: dto.SearchItem{Query: "тканевая маска", Qty: 4, Unit: "шт"},
		options: []sqlc.PriceCandidatesRow{
			option(1, "Aqualine маска тканевая", 30),
			option(2, "Loya маска тканевая", 20),
		},
	}
	entry.chosen = &entry.options[0]
	resolved := []resolvedItem{entry}

	// 4 × 30 = 120 is over; 4 × 20 = 80 is not.
	if told := fitBudget(resolved, 100, false, false); told == "" {
		t.Fatal("four packs at 30 сомони passed a budget of 100")
	}
	if got := resolved[0].chosen.Price; !got.Equal(decimal.NewFromInt(20)) {
		t.Errorf("the position stayed on the %s option", got)
	}
}

// A buyer writing in Tajik is told about their budget in Tajik. A Russian
// paragraph appended to a Tajik answer undoes the language rule the prompt
// spends a section on.
func TestBudgetSpeaksTajik(t *testing.T) {
	resolved := []resolvedItem{
		position("крем барои даст",
			option(1, "Zenkai крем, 100 мл", 380),
			option(2, "Loya крем, 75 мл", 21),
		),
	}

	told := fitBudget(resolved, 100, false, true)
	if told == "" {
		t.Fatal("the list was re-picked and nothing was said")
	}
	if strings.Contains(told, "бюджет") {
		t.Errorf("a Tajik answer was explained in Russian: %q", told)
	}
}
