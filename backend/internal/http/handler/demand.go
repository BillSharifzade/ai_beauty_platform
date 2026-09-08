package handler

import (
	"net/http"
	"strconv"
	"time"

	"beauty-ai/internal/apperr"
)

// What the shop was asked for and did not have.
//
// The counting has been happening since the first migration and nobody could
// read it: search_misses is a table a purchaser would have to be shown by an
// engineer, and a number nobody reads changes no order. Everything below is
// that table, joined to the shop it belongs to and sorted the way the decision
// is actually made — most asked-for first.
//
// The one thing this screen must not do is flatter itself. Two honesty rules
// are built into the shape rather than into the copy:
//
//   - The count is lifetime, and the period narrows *which requests are shown*,
//     not what they are counted over. A row surviving the 7-day filter is one
//     somebody asked for this week; its number is still every time it has ever
//     been asked. Saying so on the screen is cheaper than a per-day event log
//     that would need its own retention rule, and it is the truth.
//   - A row is what the catalogue could not answer, which is not the same as
//     what the shop should stock. A request for something nobody sells in this
//     country counts exactly like a gap on a shelf, and only a person can tell
//     the two apart. The screen offers evidence, never a recommendation.

// demandListLimit caps one screen. Sorted by how often a thing was asked for,
// the tail is single requests — real, but not a purchasing decision.
const demandListLimit = 200

type demandRow struct {
	// Term is the normalised thing that was asked for: the grouping key, and
	// what a purchaser would type into a supplier's catalogue.
	Term string `json:"term"`
	Shop string `json:"shop,omitempty"`

	Hits      int64     `json:"hits"`
	FirstSeen time.Time `json:"first_seen_at"`
	LastSeen  time.Time `json:"last_seen_at"`

	// Examples are up to three of the sentences that produced this row,
	// freshest first. They carry everything the structured columns cannot: a
	// fragrance, a price ceiling, a brand somebody named.
	Examples []string `json:"examples"`

	// Attributes are the wishes the planner did resolve — skin type, domain.
	Attributes []string `json:"attributes"`
}

// Demand is the buyer's list of what the shelf owes the shop's customers.
func (a *Analytics) Demand(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// Zero means every request ever recorded. Anything else is a window on
	// recency: 7 and 30 are what the screen offers, and an arbitrary number is
	// accepted because a URL is allowed to be more precise than a button.
	days := 0
	if n, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil && n > 0 && n <= 3650 {
		days = n
	}

	out := struct {
		Days int         `json:"days"`
		Rows []demandRow `json:"rows"`
	}{Days: days, Rows: []demandRow{}}

	rows, err := a.pool.Query(ctx, `
		SELECT m.term, COALESCE(s.name, ''), m.hits,
		       m.first_seen_at, m.last_seen_at,
		       m.examples, m.attributes
		  FROM search_misses m
		  JOIN sources s ON s.id = m.source
		 WHERE s.tenant_id = $1
		   AND ($2::int = 0
		        OR m.last_seen_at >= now() - make_interval(days => $2::int))
		 ORDER BY m.hits DESC, m.last_seen_at DESC
		 LIMIT $3`, tenantID, days, demandListLimit)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать спрос", err))
		return
	}
	defer rows.Close()

	for rows.Next() {
		var x demandRow
		if err := rows.Scan(&x.Term, &x.Shop, &x.Hits,
			&x.FirstSeen, &x.LastSeen, &x.Examples, &x.Attributes); err != nil {
			WriteError(w, r, err)
			return
		}
		if x.Examples == nil {
			x.Examples = []string{}
		}
		if x.Attributes == nil {
			x.Attributes = []string{}
		}
		out.Rows = append(out.Rows, x)
	}
	if err := rows.Err(); err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать спрос", err))
		return
	}

	writeJSON(w, http.StatusOK, out)
}
