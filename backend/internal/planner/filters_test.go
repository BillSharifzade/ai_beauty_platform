package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"strings"
	"testing"

	"go.uber.org/zap"
)

// The list and the sentence beside it have to describe the same thing.
//
// Both filters here used to edit the list and leave the note alone, so the
// assistant wrote about "пару шампуней" over one line, and about "базовый уход"
// over a list with no базовый уход in it. Neither is a wrong list — the removals
// are right — and both read as the shop losing track of its own answer.

func TestDuplicatesAreRemovedAndSaidOutLoud(t *testing.T) {
	kept, told := dropDuplicateQueries([]dto.SearchItem{
		{Query: "шампунь"},
		{Query: "Шампунь"},
		{Query: "кондиционер"},
	}, false)

	if len(kept) != 2 {
		t.Fatalf("kept %d positions, want 2: %v", len(kept), kept)
	}
	if !strings.Contains(told, "«Шампунь»") {
		t.Errorf("the note does not name what was removed: %q", told)
	}
}

func TestNothingIsSaidWhenNothingWasRemoved(t *testing.T) {
	items := []dto.SearchItem{{Query: "шампунь"}, {Query: "кондиционер"}}

	if kept, told := dropDuplicateQueries(items, false); told != "" || len(kept) != 2 {
		t.Errorf("a clean list produced %q", told)
	}

	kept, told := dropCategories(context.Background(), stubVocabulary{},
		zap.NewNop(), items, false)
	if told != "" || len(kept) != 2 {
		t.Errorf("a clean list produced %q", told)
	}
}

func TestCategoriesAreRemovedAndSaidOutLoud(t *testing.T) {
	kept, told := dropCategories(context.Background(), stubVocabulary{}, zap.NewNop(),
		[]dto.SearchItem{{Query: "базовый уход"}, {Query: "шампунь"}}, false)

	if len(kept) != 1 || kept[0].Query != "шампунь" {
		t.Fatalf("kept %v", kept)
	}
	if !strings.Contains(told, "«базовый уход»") {
		t.Errorf("the note does not name the shelf it removed: %q", told)
	}
}

// A Russian paragraph appended to a Tajik answer undoes the language rule the
// prompt spends a section on.
func TestRemovalsSpeakTheBuyersLanguage(t *testing.T) {
	_, told := dropDuplicateQueries([]dto.SearchItem{
		{Query: "шампунь"}, {Query: "шампунь"},
	}, true)

	if !strings.ContainsAny(told, tajikLetters) {
		t.Errorf("a Tajik buyer was answered in Russian: %q", told)
	}
}

// product_ref carries an id the assistant itself put on screen. Anything else
// is no pin at all: a position that cannot be trusted to name a product is
// better searched for than pinned to garbage.
func TestProductRef(t *testing.T) {
	cases := map[string]int64{
		"4821":    4821,
		" 4821":   4821,
		"":        0,
		"не знаю": 0,
		"0":       0,
		"-3":      0,
		"4821.0":  0,
	}

	for raw, want := range cases {
		if got := productRef(raw); got != want {
			t.Errorf("productRef(%q) = %d, want %d", raw, got, want)
		}
	}
}
