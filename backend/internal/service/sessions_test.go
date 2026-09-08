package service

import (
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
)

// The question budget is what ends the interrogation, and sameTask is what
// decides whether a turn is spending it or starting a fresh one. Both ways of
// getting this wrong are bad in a way the buyer feels: too eager to see a new
// task and the cap never binds, because the planner renames its goal as the
// list is refined; too reluctant and "добавь ещё лекарства" after a finished
// pilaf is answered without a single question.
func TestSameTask(t *testing.T) {
	cases := []struct {
		name string
		a, b string
		want bool
	}{
		{
			// The rename that actually happens: the planner calls the dish
			// "Плов" on the turn it asks how many people, and "Плов на 6" on
			// the turn the answer arrives.
			name: "goal refined mid-conversation",
			a:    "плов", b: "плов на 6",
			want: true,
		},
		{
			name: "goal reworded again",
			a:    "плов на 6", b: "плов на 6 человек",
			want: true,
		},
		{
			name: "genuinely new task",
			a:    "плов на 6", b: "лекарства от температуры",
			want: false,
		},
		{
			// Joining words and bare numbers must not make two tasks look
			// alike: "на" appears in almost every goal there is.
			name: "shares only joining words",
			a:    "подарок на день рождения", b: "продукты на неделю",
			want: false,
		},
		{
			name: "shares only a number",
			a:    "плов на 6", b: "торт на 6",
			want: false,
		},
		{
			name: "punctuation from a list read back",
			a:    "рис, морковь, лук", b: "рис морковь",
			want: true,
		},
		{
			// A session that has never budgeted anything: the stored goal is
			// empty, and the first real task must start a fresh budget rather
			// than inherit one.
			name: "empty stored goal",
			a:    "плов", b: "",
			want: false,
		},
		{
			name: "both empty",
			a:    "", b: "",
			want: true,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := sameTask(c.a, c.b); got != c.want {
				t.Errorf("sameTask(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
			}

			// The question is symmetric — which of the two names arrived first
			// says nothing about whether they are the same task.
			if got := sameTask(c.b, c.a); got != c.want {
				t.Errorf("sameTask(%q, %q) = %v, want %v (not symmetric)",
					c.b, c.a, got, c.want)
			}
		})
	}
}

// A list shown for approval must say when it carries no amounts. The planner
// leaves qty at zero rather than inventing a number it never computed, and a
// blank next to "рис" reads as "one" to anybody not looking for the
// difference — which would be an amount nobody chose, approved by a button.
func TestAmountsMissing(t *testing.T) {
	cases := []struct {
		name  string
		items []dto.SearchItem
		want  bool
	}{
		{
			name: "every position measured",
			items: []dto.SearchItem{
				{Query: "рис", Qty: 1, Unit: "кг"},
				{Query: "лук", Qty: 300, Unit: "г"},
			},
			want: false,
		},
		{
			name: "one position without an amount",
			items: []dto.SearchItem{
				{Query: "рис", Qty: 1, Unit: "кг"},
				{Query: "лук", Unit: "г"},
			},
			want: true,
		},
		{
			// What cutting the questions short produces: the planner had no
			// head count to scale by and refused to guess.
			name: "nothing measured at all",
			items: []dto.SearchItem{
				{Query: "рис", Unit: "кг"},
				{Query: "лук", Unit: "г"},
			},
			want: true,
		},
		{
			name:  "no positions",
			items: nil,
			want:  false,
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := amountsMissing(c.items); got != c.want {
				t.Errorf("amountsMissing() = %v, want %v", got, c.want)
			}
		})
	}
}

// planView is what the buyer reads before agreeing, so it has to carry the two
// things that change what a line means — the amount and whether the task
// survives without it — and none of the search machinery that does not.
func TestPlanView(t *testing.T) {
	view := planView(storedPlan{
		Goal: "Плов на 6",
		Items: []dto.SearchItem{
			{Query: "рис", Qty: 1.2, Unit: "кг", Role: dto.RoleCore,
				Synonyms: []string{"крупа"}, Domain: "food"},
			{Query: "барбарис", Qty: 10, Unit: "г", Role: dto.RoleOptional},
			// An unset role is core: the planner omits it more often than it
			// writes it, and a position defaulting to optional would quietly
			// drop out of the completeness check.
			{Query: "лук", Qty: 300, Unit: "г"},
		},
	})

	if view.Goal != "Плов на 6" {
		t.Errorf("goal = %q, want %q", view.Goal, "Плов на 6")
	}
	if len(view.Items) != 3 {
		t.Fatalf("got %d items, want 3", len(view.Items))
	}

	if view.Items[0].Optional {
		t.Error("core position marked optional")
	}
	if !view.Items[1].Optional {
		t.Error("optional position not marked optional")
	}
	if view.Items[2].Optional {
		t.Error("position with no role stated marked optional")
	}

	if view.Items[0].Qty != 1.2 || view.Items[0].Unit != "кг" {
		t.Errorf("amount = %v %q, want 1.2 \"кг\"",
			view.Items[0].Qty, view.Items[0].Unit)
	}
}

// A plan travels through the database as JSON, and everything the basket is
// assembled from has to survive the trip. Losing a synonym or a domain on the
// way would search for something narrower than what the buyer approved.
func TestPlanRoundTrip(t *testing.T) {
	original := storedPlan{
		Goal:   "Плов на 6",
		Source: dto.Source("yovar"),
		Items: []dto.SearchItem{
			{
				Query:    "растительное масло",
				Qty:      180,
				Unit:     "мл",
				Role:     dto.RoleCore,
				Synonyms: []string{"подсолнечное масло"},
				Domain:   "food",
			},
		},
	}

	encoded, err := encodePlan(&planner.Plan{
		Goal:   original.Goal,
		Source: original.Source,
		Items:  original.Items,
	})
	if err != nil {
		t.Fatalf("encodePlan: %v", err)
	}

	decoded, ok := decodePlan(encoded)
	if !ok {
		t.Fatal("decodePlan reported an empty plan")
	}

	if decoded.Goal != original.Goal || decoded.Source != original.Source {
		t.Errorf("goal/source = %q/%q, want %q/%q",
			decoded.Goal, decoded.Source, original.Goal, original.Source)
	}
	if len(decoded.Items) != 1 {
		t.Fatalf("got %d items, want 1", len(decoded.Items))
	}

	got, want := decoded.Items[0], original.Items[0]
	switch {
	case got.Query != want.Query:
		t.Errorf("query = %q, want %q", got.Query, want.Query)
	case got.Qty != want.Qty || got.Unit != want.Unit:
		t.Errorf("amount = %v %q, want %v %q", got.Qty, got.Unit, want.Qty, want.Unit)
	case got.Role != want.Role:
		t.Errorf("role = %q, want %q", got.Role, want.Role)
	case got.Domain != want.Domain:
		t.Errorf("domain = %q, want %q", got.Domain, want.Domain)
	case len(got.Synonyms) != 1 || got.Synonyms[0] != want.Synonyms[0]:
		t.Errorf("synonyms = %v, want %v", got.Synonyms, want.Synonyms)
	}
}

// The proposal named a category and offered a product.
//
// Live QA: «какие духи подходят парням» → «свежий» came back as a list whose
// only line read "парфюмерная вода, 1 шт", while the card underneath had one
// specific bottle already pre-selected. Everything needed to say which one was
// resolved on the server that same turn; none of it reached the sentence, so
// the buyer was asked to approve a category and would have been handed a
// product. This is the sentence saying it out loud, in the same words the
// approval uses afterwards.
func TestProposeReplyNamesWhatIsPreselected(t *testing.T) {
	volume := decimal.NewFromInt(50)

	got := withPreselected("Предлагаю парфюмерную воду.", []boughtProduct{
		{
			Name:   "парфюмерная вода восточные",
			Brand:  "Hanabi",
			Volume: &volume,
			Price:  decimal.NewFromInt(281),
		},
	})

	for _, want := range []string{
		"Предлагаю парфюмерную воду.",
		preselectedHeading,
		"· Hanabi парфюмерная вода восточные, 50 мл — 281 сомони",
		preselectedFooter,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the proposal does not say %q:\n%s", want, got)
		}
	}

	// The planner's own sentence stays first. It is the only part of the turn
	// that can say what changed, and burying it under a machine-made list
	// would trade one unreadable proposal for another.
	if !strings.HasPrefix(got, "Предлагаю парфюмерную воду.\n\n") {
		t.Errorf("the assistant's sentence no longer opens the reply:\n%s", got)
	}

	// Present tense throughout: nothing is in the basket until the button is
	// pressed, and the recent fix to the planner's note exists so a proposal
	// stops claiming otherwise. The server's own half must not undo it.
	for _, forbidden := range []string{"Добавил", "Собрал корзину"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("the proposal claims work that has not happened yet (%q):\n%s",
				forbidden, got)
		}
	}
}

// Naming is what the proposal and the approval have to agree on, so they read
// the same row through the same function. A product named one way before the
// button and another way after it is the mismatch this whole change is about,
// only quieter.
func TestProposeAndApproveNameProductsAlike(t *testing.T) {
	volume := decimal.NewFromInt(200)
	bought := []boughtProduct{{
		Name:   "крем для тела масло ши",
		Brand:  "Sanoro",
		Volume: &volume,
		Price:  decimal.RequireFromString("145.50"),
	}}

	const line = "Sanoro крем для тела масло ши, 200 мл — 145.50 сомони"

	proposed := withPreselected("Предлагаю крем для тела.", bought)
	approved := approveReply(assembled{Added: 1, Bought: bought}, 1)

	if !strings.Contains(proposed, line) || !strings.Contains(approved, line) {
		t.Errorf("the two halves of the turn name the product differently:\nproposal: %s\napproval: %s",
			proposed, approved)
	}
}

// The same five-then-a-count bound as the approval. The cards are directly
// underneath the sentence, and reading a dozen of them out is the screen
// printed twice.
func TestProposeReplyStopsNaming(t *testing.T) {
	picked := make([]boughtProduct, 0, 7)
	for i := range 7 {
		picked = append(picked, boughtProduct{
			Name:  "духи " + string(rune('а'+i)),
			Price: decimal.NewFromInt(10),
		})
	}

	got := withPreselected("Предлагаю варианты.", picked)

	if strings.Count(got, "\n· ") != maxNamedProducts+1 {
		t.Errorf("expected %d named products and one tail line:\n%s",
			maxNamedProducts, got)
	}
	if !strings.Contains(got, "и ещё 2 позиции") {
		t.Errorf("the proposal does not count what it did not name:\n%s", got)
	}
}

// A position no shop could answer has no product to name, and a heading over
// an empty list would promise a choice that was never made. The positions are
// on screen with "не нашлось" against them, which is the honest version of the
// same news.
func TestProposeReplyStaysSilentWithoutProducts(t *testing.T) {
	const note = "Предлагаю парфюмерную воду."

	if got := withPreselected(note, nil); got != note {
		t.Errorf("the proposal invented a preselection out of nothing:\n%s", got)
	}
	if got := withPreselected(note, []boughtProduct{}); got != note {
		t.Errorf("the proposal invented a preselection out of nothing:\n%s", got)
	}
}

// decodePlan has to reject what it cannot use, because the caller turns a
// "yes" into a basket on the strength of it. An unreadable or empty plan must
// not become an empty basket presented as the thing that was agreed to.
func TestDecodePlanRejectsUnusable(t *testing.T) {
	cases := []struct {
		name string
		raw  []byte
	}{
		{name: "no column value", raw: nil},
		{name: "empty", raw: []byte("")},
		{name: "not json", raw: []byte("{oh dear")},
		{name: "no items", raw: []byte(`{"goal":"Плов на 6","items":[]}`)},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, ok := decodePlan(c.raw); ok {
				t.Error("accepted a plan nothing can be assembled from")
			}
		})
	}
}
