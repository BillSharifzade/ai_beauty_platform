package planner

import (
	"testing"

	"beauty-ai/internal/dto"
)

// The sum has to survive the window. «Подарок девушке за 100 сомон» is the
// first of seven messages by the time the list is assembled, and the planner
// sees the last six of them.
func TestBudgetSurvivesTheContextWindow(t *testing.T) {
	messages := said(
		"Подарок девушке за 100 сомон",
		"Уход",
		"Взрослая",
		"Без ограничений",
	)

	if got := budgetSaid(messages); got != 100 {
		t.Errorf("the budget from the first message reads as %v, want 100", got)
	}
}

func TestBudgetIn(t *testing.T) {
	cases := []struct {
		text string
		want float64
	}{
		{"подарок девушке за 100 сомон", 100},
		{"до 300 сомони", 300},
		{"бюджет 2000", 2000},
		{"бюджет — 2 000 сомони", 2000},
		{"в пределах 500", 500},
		{"не больше 250 сомони", 250},
		{"нужен крем", 0},

		// Numbers that measure something else. A budget read off a volume is
		// worse than no budget: it silently caps every pick on the shop's own
		// packaging.
		{"крем для лица 50 мл", 0},
		{"ей до 30 лет", 0},
		{"нужно до 3 штук", 0},
		{"крем с spf 50", 0},
		// A reading on a scale, not a price: the word before the number says so.
		{"SPF на сегодня: UV-индекс до 7 — что подойдёт", 0},
		{"уф-индекс до 9, что взять", 0},
		{"индексом до 5 и крем до 200", 200},

		// Both in one sentence, which is how people write.
		{"крем до 100 мл, подарок до 300 сомони", 300},

		// Talked themselves up: the sum they finished on is the sum.
		{"за 100, ну максимум 150", 150},
	}

	for _, c := range cases {
		if got := budgetIn(c.text); got != c.want {
			t.Errorf("«%s» → %v, want %v", c.text, got, c.want)
		}
	}
}

// A new sum replaces the old one. Arguing with somebody about their own money
// is not a service the shop offers.
func TestBudgetTakesTheNewestSum(t *testing.T) {
	messages := said("подарок девушке за 100 сомон", "Уход", "давайте до 300 сомони")

	if got := budgetSaid(messages); got != 300 {
		t.Errorf("the budget is %v after the buyer raised it to 300", got)
	}
}

// Only the buyer's own words. A price the assistant read out — «Zenkai крем для
// рук, 38 сомони» — is not somebody stating a budget of 38.
func TestBudgetIgnoresTheAssistant(t *testing.T) {
	messages := []dto.Message{
		{Role: dto.RoleUser, Content: "подарок девушке"},
		{Role: dto.RoleAssistant, Content: "Предвыбрано: Zenkai крем для рук — 38 сомони"},
	}

	if got := budgetSaid(messages); got != 0 {
		t.Errorf("a price from the assistant's own sentence became a budget of %v", got)
	}
}

// The model's own budget is refused when the number it read is, in the buyer's
// words, a forecast or an age — and kept when the same number was also money.
func TestBudgetDenied(t *testing.T) {
	user := func(text string) dto.Message { return dto.Message{Role: dto.RoleUser, Content: text} }

	cases := []struct {
		text string
		sum  float64
		want bool
	}{
		{"SPF на сегодня: UV-индекс до 7 — что подойдёт", 7, true},
		{"ей 30 лет, нужен крем", 30, true},
		{"крем 50 мл", 50, true},
		{"подарок за 300", 300, false},
		{"ей 30 лет, бюджет 30", 30, false},
		{"нужен крем", 200, false},
	}
	for _, c := range cases {
		if got := budgetDenied([]dto.Message{user(c.text)}, c.sum); got != c.want {
			t.Errorf("budgetDenied(«%s», %v) = %v, want %v", c.text, c.sum, got, c.want)
		}
	}
}
