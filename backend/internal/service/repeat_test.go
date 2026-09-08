package service

import (
	"strings"
	"testing"

	"beauty-ai/internal/dto"
)

// The fallback wording is not decoration. It is what the buyer reads whenever
// the model is unreachable, and it is the ceiling on what the model is allowed
// to say — so the claims it makes are worth asserting rather than eyeballing.
func TestRenderNudgeStaysWithinTheFacts(t *testing.T) {
	text := renderNudge([]dto.RepeatNudge{{
		Product:      "шампунь ниацинамид, 500 мл",
		Brand:        "Cerapure",
		LastBought:   "2026-06-15",
		DaysSince:    35,
		IntervalDays: 35,
		Purchases:    11,
	}})

	if !strings.Contains(text, "Cerapure шампунь ниацинамид, 500 мл") {
		t.Errorf("the reminder must name the product that was actually bought: %q", text)
	}
	if !strings.Contains(text, "чекам") {
		t.Errorf("the reminder must say where the estimate comes from: %q", text)
	}
	if !strings.HasSuffix(text, "?") {
		t.Errorf("the reminder must end by offering, not by announcing: %q", text)
	}

	// The one claim the statistics cannot support. Nothing here knows how much
	// is left in the bottle, and a sentence that says otherwise is the failure
	// this whole feature is one step away from.
	for _, forbidden := range []string{"заканчива", "закончил", "кончил"} {
		if strings.Contains(strings.ToLower(text), forbidden) {
			t.Errorf("the reminder claims the product is running out: %q", text)
		}
	}
}

func TestRenderNudgeDoesNotRepeatABrandAlreadyInTheName(t *testing.T) {
	text := renderNudge([]dto.RepeatNudge{{
		Product:      "Loya крем для рук сквалан, 75 мл",
		Brand:        "Loya",
		DaysSince:    46,
		IntervalDays: 45,
	}})

	if strings.Count(text, "Loya") != 1 {
		t.Errorf("brand repeated: %q", text)
	}
}

func TestRenderNudgeListsSeveral(t *testing.T) {
	text := renderNudge([]dto.RepeatNudge{
		{Product: "шампунь", DaysSince: 50, IntervalDays: 45},
		{Product: "крем для рук", DaysSince: 46, IntervalDays: 45},
	})

	if !strings.Contains(text, "шампунь") || !strings.Contains(text, "крем для рук") {
		t.Errorf("both products must be named: %q", text)
	}
	if !strings.HasSuffix(text, "?") {
		t.Errorf("the reminder must end by offering: %q", text)
	}
}

func TestRenderNudgeSaysNothingAboutNothing(t *testing.T) {
	if text := renderNudge(nil); text != "" {
		t.Errorf("no due items must produce no sentence, got %q", text)
	}
}

func TestPhraseDays(t *testing.T) {
	cases := []struct {
		days int
		want string
	}{
		{0, "сегодня"},
		{1, "1 день"},
		{3, "3 дня"},
		{11, "11 дней"},
		{13, "13 дней"},
		// A fortnight and beyond is read in weeks: "раз в 47 дней" is
		// arithmetic said out loud, and its precision is false anyway.
		{14, "2 недели"},
		{35, "5 недель"},
		{50, "7 недель"},
		{21, "3 недели"},
	}
	for _, c := range cases {
		if got := phraseDays(c.days); got != c.want {
			t.Errorf("phraseDays(%d) = %q, want %q", c.days, got, c.want)
		}
	}
}

func TestPlural(t *testing.T) {
	cases := []struct {
		n    int
		want string
	}{
		{1, "день"}, {2, "дня"}, {4, "дня"}, {5, "дней"},
		{11, "дней"}, {12, "дней"}, {14, "дней"},
		{21, "день"}, {22, "дня"}, {25, "дней"}, {101, "день"}, {111, "дней"},
	}
	for _, c := range cases {
		if got := plural(c.n, "день", "дня", "дней"); got != c.want {
			t.Errorf("plural(%d) = %q, want %q", c.n, got, c.want)
		}
	}
}
