package service

import (
	"strings"
	"testing"
)

// «Рекомендовал Sanoro, добавил Zenkai».
//
// The link between the two is this note: the planner cannot pin a position to
// the product the assistant just recommended unless it is told which product
// that was, and which number to write down for it.

func TestRecommendedNoteCarriesTheIDs(t *testing.T) {
	note := renderRecommended([]recommendedProduct{
		{ID: 4821, Name: "Sanoro крем для тела масло ши, 200 мл"},
		{ID: 4822, Name: "Zenkai крем для тела, 150 мл"},
	})

	for _, want := range []string{
		recommendedHeading,
		"Sanoro крем для тела масло ши, 200 мл — product_ref 4821",
		"product_ref 4822",
	} {
		if !strings.Contains(note, want) {
			t.Errorf("the note is missing %q:\n%s", want, note)
		}
	}

	// The model receives this next to the buyer's own sentences, and reading it
	// as something they said is how service context becomes a request.
	if !strings.Contains(note, "не слова покупателя") {
		t.Errorf("the note does not say who is speaking:\n%s", note)
	}
}

// Nothing recommended means no note at all. An empty heading would reach the
// model as a list of products that is empty, which is a claim about the shelf.
func TestRecommendedNoteSaysNothingAboutNothing(t *testing.T) {
	if note := renderRecommended(nil); note != "" {
		t.Errorf("an empty recommendation produced a note: %q", note)
	}
}
