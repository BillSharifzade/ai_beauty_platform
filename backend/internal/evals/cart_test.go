package evals

import (
	"beauty-ai/internal/db/sqlc"
	"context"
	"fmt"
	"strings"
	"testing"
)

// The cart is served by a different retrieval path from /search.
//
// /sessions/{id}/messages does not call searchTerm at all: it goes through
// service.candidatesFor and cart.sql:PriceCandidates, which grew its own
// matching rules and its own history of regressions. Fixing the search path
// left the path the chat actually uses untouched, and the same buyer kept
// being shown the same washing powder.
//
// These evals reach the query directly rather than through HTTP. The cart
// needs a session and a signed-in user, and a planner call to fill it — all
// non-deterministic, all slow, none of it what is under test. The query is the
// thing that decides which product answers a request, so the query is what is
// asked.
//
// The cases are the Tier 1 cases, derived the same way from the same shelf,
// because the two paths have to agree: a rule the search keeps and the cart
// does not is a rule the buyer never sees.

// cartCase is one request put to the cart's own matcher.
type cartCase struct {
	id   string
	why  string
	term string

	// sourceCode defaults to the shop under test.
	sourceCode string

	// synonyms widen the names searched, exactly as candidatesFor does on its
	// second attempt. Concepts stay tied to the request itself.
	synonyms []string

	wantRows int // -1 means "do not care"

	everyMatchAnswers   string
	noMatchConflicts    string
	noMatchKindContains string

	// namedFirstAnswers is the request the first name match has to answer.
	// It is what pickForRequest reads, and where a request for chicken quietly
	// became something else.
	namedFirstAnswers string
}

func (c cartCase) run(t *testing.T) {
	t.Helper()

	terms := append([]string{c.term}, c.synonyms...)

	code := c.sourceCode
	if code == "" {
		code = evalSourceCode(t)
	}
	byKind := code == evalSourceCode(t)
	shelf := theShelf(t)

	rows, err := evalStore(t).PriceCandidates(context.Background(), sqlc.PriceCandidatesParams{
		Source:       sourceID(t, code),
		ExcludeRx:    false,
		Terms:        terms,
		ConceptTerms: []string{c.term},
		RowLimit:     priceCandidatesLimit,
	})
	if err != nil {
		t.Fatalf("PriceCandidates: %v", err)
	}

	failed := false
	fail := func(format string, args ...any) {
		failed = true
		t.Errorf(format, args...)
	}

	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
	}

	if c.wantRows == 0 && len(rows) != 0 {
		fail("got %d candidates, want none:%s", len(rows), examples(names))
	}
	if c.wantRows > 0 && len(rows) < c.wantRows {
		fail("got %d candidates, want at least %d", len(rows), c.wantRows)
	}

	if byKind && c.everyMatchAnswers != "" {
		off := make([]string, 0)
		for _, r := range rows {
			it, ok := shelf.kindOf(r.ExtID)
			if !ok || !answers(c.everyMatchAnswers, it) {
				off = append(off, describe(r.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d candidates do not answer %q:%s",
				len(off), len(rows), c.everyMatchAnswers, examples(off))
		}
	}

	if byKind && c.noMatchConflicts != "" {
		off := make([]string, 0)
		for _, r := range rows {
			if it, ok := shelf.kindOf(r.ExtID); ok && conflicts(c.noMatchConflicts, it) {
				off = append(off, describe(r.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d candidates are the wrong sibling of %q:%s",
				len(off), len(rows), c.noMatchConflicts, examples(off))
		}
	}

	if byKind && c.noMatchKindContains != "" {
		off := make([]string, 0)
		for _, r := range rows {
			if it, ok := shelf.kindOf(r.ExtID); ok &&
				strings.Contains(strings.ToLower(it.Kind), c.noMatchKindContains) {
				off = append(off, describe(r.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d candidates are filed under a kind containing %q:%s",
				len(off), len(rows), c.noMatchKindContains, examples(off))
		}
	}

	if byKind && c.namedFirstAnswers != "" {
		for _, r := range rows {
			if !r.ByName {
				continue
			}
			it, _ := shelf.kindOf(r.ExtID)
			if !answers(c.namedFirstAnswers, it) {
				fail("first name match is %s, which does not answer %q",
					describe(r.Name, it), c.namedFirstAnswers)
			}
			break
		}
	}

	if failed && c.why != "" {
		t.Logf("why this case exists: %s", c.why)
	}
}

// TestCartCapability covers what the cart's matcher must refuse: a request
// the shop cannot meet comes back with nothing, never with the nearest thing
// that shares a word.
func TestCartCapability(t *testing.T) {
	shelf := theShelf(t)

	for _, a := range absentThings {
		if shelf.carries(a.query) {
			continue
		}
		c := cartCase{
			id: "T1-K/absent/" + a.query,
			why: fmt.Sprintf("This shop carries nothing called «%s». The cart's "+
				"matcher used to loosen to the head word when the phrase found "+
				"nothing, and the head word is stocked by the hundred.", a.query),
			term:     a.query,
			wantRows: 0,
		}
		t.Run(c.id, c.run)

		// And in another branch: every branch is searched when the preferred
		// one cannot answer, so a rule that holds in one shop only does not
		// hold at all.
		if other := otherShopCode(t); other != "" {
			c.id = "T1-K/absent-elsewhere/" + a.query
			c.sourceCode = other
			t.Run(c.id, c.run)
			break // one branch case is the property
		}
	}

	// A shelf is not a product: a request naming an aisle must not be answered
	// with twenty arbitrary things off it. The aisle words are the shop's own
	// top-level departments, which no price tag ever carries.
	for _, aisle := range []string{"уходовая косметика", "декоративная косметика", "средства для волос"} {
		if shelf.carries(aisle) {
			continue
		}
		c := cartCase{
			id: "T1-K/aisle/" + aisle,
			why: fmt.Sprintf("«%s» names a shelf, not something with a price tag. "+
				"The planner is supposed to break such a request into positions, "+
				"and the matcher must not paper over it when the planner does not.", aisle),
			term:     aisle,
			wantRows: 0,
		}
		t.Run(c.id, c.run)
		break
	}
}

// TestCartRegression pins what the cart must answer: the shop's own kinds,
// each with only that kind, and every modifier respected — the same
// properties Tier 1 pins on /search, on the path the chat actually uses.
func TestCartRegression(t *testing.T) {
	shelf := theShelf(t)

	for _, kind := range shelf.topKinds(8, 5) {
		c := cartCase{
			id: "T1-K/kind/" + kind,
			why: fmt.Sprintf("The shop stocks %d of «%s», and the cart has to reach "+
				"them by the kind's own name whatever language the box is printed in.",
				shelf.stockOf(kind), kind),
			term:              kind,
			wantRows:          min(int(priceCandidatesLimit), shelf.stockOf(kind)) / 2,
			everyMatchAnswers: kind,
			namedFirstAnswers: kind,
		}
		t.Run(c.id, c.run)
	}

	for _, pair := range shelf.siblingPairs() {
		for _, k := range [][2]string{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			ask, other := k[0], k[1]
			c := cartCase{
				id: "T1-K/modifier/" + ask,
				why: fmt.Sprintf("«%s» must select and exclude: none of «%s» may "+
					"reach the card, or pickForRequest falls back to price and "+
					"buys whichever is cheapest.", ask, other),
				term:              ask,
				wantRows:          1,
				everyMatchAnswers: ask,
				noMatchConflicts:  ask,
			}
			t.Run(c.id, c.run)
		}
	}

	for _, trap := range stemTraps {
		if !shelf.carries(trap.query) {
			continue
		}
		forbiddenStocked := false
		for _, k := range shelf.kinds {
			if strings.Contains(strings.ToLower(k.Kind), trap.forbiddenKind) {
				forbiddenStocked = true
				break
			}
		}
		if !forbiddenStocked {
			continue
		}
		c := cartCase{
			id: "T1-K/stem/" + trap.query,
			why: fmt.Sprintf("«%s» and «%s…» share a stem, and the shop stocks both.",
				trap.query, trap.forbiddenKind),
			term:                trap.query,
			wantRows:            -1,
			noMatchKindContains: trap.forbiddenKind,
		}
		t.Run(c.id, c.run)
	}

	// An active in the request narrows rather than empties. The planner is told
	// to keep the active in the query — it is the most useful part of the
	// request — and that only works if the longer phrase still matches.
	if kind := kindWithActive(t); !kind.isZero() {
		c := cartCase{
			id: "T1-K/active-narrows/" + kind.query,
			why: fmt.Sprintf("«%s» must find the %s that carry %s, not fall to "+
				"zero because no name contains the preposition.",
				kind.query, kind.kind, kind.active),
			term:              kind.query,
			wantRows:          1,
			everyMatchAnswers: kind.kind,
		}
		t.Run(c.id, c.run)
	}

	if other := otherShopCode(t); other != "" {
		for _, kind := range shelf.topKinds(1, 5) {
			c := cartCase{
				id:         "T1-K/other-branch/" + kind,
				why:        "Tightening the rule must not cost a branch the requests it is there to serve.",
				term:       kind,
				sourceCode: other,
				wantRows:   1,
			}
			t.Run(c.id, c.run)
		}
	}
}

// activeRequest is a kind asked for together with an active it is sold with.
type activeRequest struct {
	query, kind, active string
}

// kindWithActive finds a kind and an active that at least three of its
// products declare, read from the shelf rather than assumed.
func kindWithActive(t *testing.T) activeRequest {
	t.Helper()

	rows, err := evalStore(t).Pool().Query(context.Background(), `
		SELECT p.product_type, el->>'ru' AS active, count(*)
		  FROM products p, jsonb_array_elements(p.actives) el
		 WHERE p.source = $1 AND p.deleted_at IS NULL AND p.stock > 0
		   AND COALESCE(p.product_type, '') <> ''
		   AND COALESCE(el->>'ru', '') <> ''
		 GROUP BY 1, 2
		HAVING count(*) >= 3
		 ORDER BY 3 DESC
		 LIMIT 1`, evalSource(t))
	if err != nil {
		t.Fatalf("read actives: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var r activeRequest
		var n int
		if err := rows.Scan(&r.kind, &r.active, &n); err != nil {
			t.Fatalf("read actives: %v", err)
		}
		r.query = r.kind + " " + r.active
		return r
	}
	return activeRequest{}
}

func (r activeRequest) isZero() bool { return r.query == "" }
