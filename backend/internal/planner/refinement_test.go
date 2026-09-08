package planner

import "testing"

// onAllowedTopic is the gate every clarifying question passes through, and a
// question it rejects is never asked — silently, from the buyer's side. That
// makes it the one place where a change made for one language can switch the
// whole policy off for another.

func TestAllowedTopicsInRussian(t *testing.T) {
	allowed := []Refinement{
		{Question: "Кожа скорее сохнет или быстро жирнится?",
			Options: []string{"Сохнет", "Жирнится"}},
		{Question: "На какой бюджет ориентируемся?",
			Options: []string{"До 300 сомони", "До 1000 сомони"}},
		{Question: "Сколько лет получателю?",
			Options: []string{"До 25", "25–40", "Старше 40"}},
		{Question: "Есть ли что-то, чего стоит избегать?",
			Options: []string{"Аллергия на отдушки", "Ничего такого"}},
		{Question: "Чем мама уже пользуется?",
			Options: []string{"Только крем", "Целый уход", "Не знаю"}},
	}
	for _, r := range allowed {
		if !onAllowedTopic(&r) {
			t.Errorf("a legitimate question was dropped: %q", r.Question)
		}
	}
}

// The topics the prompt forbids and the model asks anyway. These are refusals,
// not omissions: whichever answer the buyer taps, the shop may not stock it.
func TestBannedTopicsStayBanned(t *testing.T) {
	banned := []Refinement{
		{Question: "Гель, пенка или мицеллярная вода?",
			Options: []string{"Гель", "Пенка", "Мицеллярная вода"}},
		{Question: "Какую марку предпочитаете?",
			Options: []string{"Loya", "Другую"}},
		{Question: "Какой объём упаковки нужен?",
			Options: []string{"30 мл", "50 мл"}},
		{Question: "Какая концентрация актива вам нужна?",
			Options: []string{"5%", "10%"}},
	}
	for _, r := range banned {
		if onAllowedTopic(&r) {
			t.Errorf("a forbidden question was let through: %q", r.Question)
		}
	}
}

// The prompt now answers in the language it was written to. Before the Tajik
// patterns were added, every one of these matched nothing in the whitelist and
// was thrown away — so a buyer writing in Tajik got a basket where a buyer
// writing in Russian got the question that was supposed to gate it.
func TestAllowedTopicsInTajik(t *testing.T) {
	allowed := []Refinement{
		{Question: "Навъи пӯсти шумо чӣ гуна аст?",
			Options: []string{"Хушк", "Равғанин"}},
		{Question: "Буҷети шумо чӣ қадар аст?",
			Options: []string{"То 300 сомонӣ", "То 1000 сомонӣ"}},
		{Question: "Гиранда чанд сола аст?",
			Options: []string{"То 25", "Аз 40 боло"}},
		// Written solid, and with options that carry no topic word at all —
		// the shape the model actually produced for "Ба модарам тӯҳфа".
		{Question: "Модаратон чандсолаанд?",
			Options: []string{"то 30", "30–45", "45+"}},
		{Question: "Тӯҳфа барои кӣ аст?",
			Options: []string{"Барои модар", "Барои дугона"}},
		{Question: "Кадом бӯй маъқул аст?",
			Options: []string{"Гулӣ", "Тоза"}},
	}
	for _, r := range allowed {
		if !onAllowedTopic(&r) {
			t.Errorf("a legitimate Tajik question was dropped: %q", r.Question)
		}
	}
}

// A single option is the answer pre-picked, not a choice, and tapping it agrees
// to something the buyer never considered.
func TestSingleOptionIsDropped(t *testing.T) {
	var plan modelPlan
	plan.Refinement.Question = "Кожа сухая?"
	plan.Refinement.Options = []string{"Да"}

	r := toRefinement(plan)
	if r == nil {
		t.Fatal("the question itself was thrown away")
	}
	if len(r.Options) != 0 {
		t.Errorf("a lone option survived: %v", r.Options)
	}
}
