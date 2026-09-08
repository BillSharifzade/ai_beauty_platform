package skin

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// The beauty_actives table, read from the one place that reads it.
//
// Two callers wanted the same two facts — which of a set of ingredients must
// not be layered, and how each one is used — and both wrote their own SQL for
// it. The conflict join in particular existed twice, character for character,
// in a package about diaries and a package about consultations. Duplicated SQL
// is not merely repetition: the two copies disagreed about nothing today and
// would have disagreed about something the first time either was corrected,
// and the disagreement would have been between what the routine warns about
// and what the assistant says when asked. That is the worst place for two
// answers.
//
// So the queries live here, next to the package that owns the domain, and the
// service layer calls them rather than re-deriving them.

// Querier is the slice of pgx a read needs. Satisfied by *pgxpool.Pool, by a
// pgx.Conn and by a transaction, so a caller inside a transaction reads the
// same rows it is about to write against.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// conflictPairSQL is the canonical form of the question "which of these must
// not be applied together".
//
// The `a.inci < b.inci` is what makes each pair appear once rather than twice.
// It also means a pair recorded on only one side is found only half the time —
// depending on which ingredient the buyer happened to name first — which is
// why every conflict seeded in a migration is written from both sides.
const conflictPairSQL = `
	SELECT a.name_ru, b.name_ru
	  FROM beauty_actives a
	  JOIN beauty_actives b ON b.inci = ANY(a.conflicts)
	 WHERE a.inci = ANY($1::text[])
	   AND b.inci = ANY($1::text[])
	   AND a.inci < b.inci`

// ConflictPair is two actives that should not go on in the same application,
// named as a buyer would hear them.
type ConflictPair struct {
	A string `json:"a"`
	B string `json:"b"`
}

// ConflictPairs reports which of these INCI names conflict with each other.
//
// Closed over the set it is given: it answers about pairs among `inci` and
// says nothing about the wider table. Fewer than two ingredients cannot make a
// pair, and the query is skipped rather than run to return nothing.
func ConflictPairs(ctx context.Context, q Querier, inci []string) ([]ConflictPair, error) {
	if len(inci) < 2 {
		return nil, nil
	}

	rows, err := q.Query(ctx, conflictPairSQL, inci)
	if err != nil {
		return nil, fmt.Errorf("conflicts: %w", err)
	}
	defer rows.Close()

	var out []ConflictPair
	for rows.Next() {
		var p ConflictPair
		if err := rows.Scan(&p.A, &p.B); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Usage is how one active is used: when in the day, how often, and the one
// constraint on applying it that is worth saying out loud.
//
// Every field can be empty, and an empty field means the table does not say —
// which is an answer, and a different one from a guess. The prompt that reads
// these is told to report the gap rather than fill it.
type Usage struct {
	INCI      string `json:"-"`
	Name      string `json:"name"`
	When      string `json:"when,omitempty"`
	Frequency string `json:"frequency,omitempty"`
	Note      string `json:"note,omitempty"`

	// Strong marks an active a person builds up to rather than starts on. Read
	// from the table rather than from a list in Go, so a correction lands where
	// the rest of the claim lives.
	Strong bool `json:"-"`
}

// whenRU renders usage_time in the words a buyer reads. The column is a code
// because a check constraint cannot police a sentence; the sentence is built
// here because three callers would otherwise build three of them.
func whenRU(code string) string {
	switch code {
	case "morning":
		return "утром"
	case "evening":
		return "вечером"
	case "any":
		return "утром или вечером"
	}
	return ""
}

// Usages reads how each of these actives is used.
//
// Returned in the order the table gives them rather than the order asked, and
// silently short when an INCI name is not in the vocabulary: an ingredient we
// have never recorded is one we have nothing to say about, and inventing a row
// for it is exactly the failure the closed vocabulary exists to prevent.
func Usages(ctx context.Context, q Querier, inci []string) ([]Usage, error) {
	if len(inci) == 0 {
		return nil, nil
	}

	rows, err := q.Query(ctx, `
		SELECT inci, name_ru, usage_time, usage_frequency, usage_note, strong
		  FROM beauty_actives
		 WHERE inci = ANY($1::text[])
		 ORDER BY inci`, inci)
	if err != nil {
		return nil, fmt.Errorf("usage: %w", err)
	}
	defer rows.Close()

	var out []Usage
	for rows.Next() {
		var (
			u    Usage
			when string
		)
		if err := rows.Scan(&u.INCI, &u.Name, &when, &u.Frequency, &u.Note, &u.Strong); err != nil {
			return nil, err
		}
		u.When = whenRU(when)
		out = append(out, u)
	}
	return out, rows.Err()
}
