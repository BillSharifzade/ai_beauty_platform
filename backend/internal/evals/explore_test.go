package evals

import (
	"context"
	"os"
	"strings"
	"testing"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
)

// Exploratory, not an assertion. Run with EXPLORE=1 to see what the cart's
// matcher actually returns for a term before writing a case about it — a test
// written from a guess pins the guess, not the behaviour.
func TestExplore(t *testing.T) {
	if os.Getenv("EXPLORE") == "" {
		t.Skip("set EXPLORE=1")
	}

	terms := strings.Split(os.Getenv("TERMS"), "|")
	for _, term := range terms {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		rows, err := evalStore(t).PriceCandidates(context.Background(), sqlc.PriceCandidatesParams{
			Source:       evalSource(t),
			Terms:        []string{term},
			ConceptTerms: []string{term},
			RowLimit:     priceCandidatesLimit,
		})
		if err != nil {
			t.Fatalf("%s: %v", term, err)
		}
		t.Logf("=== %q -> %d", term, len(rows))
		for i, r := range rows {
			if i == 6 {
				break
			}
			t.Logf("      byName=%v  %s", r.ByName, r.Name)
		}
	}
}

// The same exploration one layer up: /search rather than the cart's query.
func TestExploreSearch(t *testing.T) {
	if os.Getenv("EXPLORE") == "" {
		t.Skip("set EXPLORE=1")
	}
	for _, term := range strings.Split(os.Getenv("TERMS"), "|") {
		term = strings.TrimSpace(term)
		if term == "" {
			continue
		}
		syn := []string{}
		if s := os.Getenv("SYN"); s != "" {
			syn = strings.Split(s, ",")
		}
		g := searchOne(t, dto.SearchItem{Query: term, Synonyms: syn, Role: dto.RoleCore})
		t.Logf("=== %q -> %s (%d matches, %d substitutes)",
			term, g.Status, len(g.Matches), len(g.Substitutes))
		for i, n := range namesOf(g) {
			if i == 5 {
				break
			}
			t.Logf("      %s", n)
		}
	}
}
