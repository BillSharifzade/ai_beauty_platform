package skin

import (
	"context"
	"fmt"
	"sort"
	"strings"
)

/*
 * What to take instead.
 *
 * A compatibility check that ends at «разнесите по времени» has answered
 * the question and left the person with the same two bottles. The useful
 * half is the next sentence: a product of the same kind, on the shelf now,
 * that does not clash with what they are keeping. Same kind is a stem match
 * on product_type, «on the shelf» is stock, «does not clash» is read from
 * the candidate's own composition against the table — and the ordering is
 * by meaning, the replaced product's embedding against each candidate's, so
 * a night serum is replaced by a night serum before by an eye serum.
 */

// Option is one product that could replace another.
type Option struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Brand    string   `json:"brand,omitempty"`
	ImageURL string   `json:"image_url,omitempty"`
	Price    float64  `json:"price"`
	Actives  []string `json:"actives"`
	// Why it fits, written from the fields: what it lacks and what it keeps.
	Why string `json:"why"`
}

// Alternative is the answer for one product that clashed.
type Alternative struct {
	InsteadOfID int64    `json:"instead_of_id"`
	InsteadOf   string   `json:"instead_of"`
	Keep        []string `json:"keep"`
	Options     []Option `json:"options"`
	// The one line the card shows when there are no options.
	Note string `json:"note,omitempty"`
}

// Alternatives finds replacements for one product that fit the rest.
//
// forbidden is every active the rest of the set must not meet; keepNames is
// what the rest is called, for the sentence.
func (s *Service) Alternatives(
	ctx context.Context, cat *Catalogue, sourceID int16,
	replaced Composition, keep []Composition, limit int,
) (Alternative, error) {
	alt := Alternative{InsteadOfID: replaced.ProductID, InsteadOf: replaced.Name, Options: []Option{}}
	var keepActives []Active
	// What is already on the table is not a replacement for any of it.
	excluded := []int64{replaced.ProductID}
	for _, k := range keep {
		alt.Keep = append(alt.Keep, k.Name)
		keepActives = append(keepActives, k.Actives...)
		excluded = append(excluded, k.ProductID)
	}
	forbidden := cat.ConflictsWith(keepActives)
	if limit <= 0 {
		limit = 3
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''),
		       p.price::float8, COALESCE(p.ingredients, ''), COALESCE(p.actives::text, '[]')
		  FROM products p, products r
		 WHERE r.id = $1
		   AND p.source = $2 AND p.deleted_at IS NULL AND p.stock > 0
		   AND NOT (p.id = ANY($3::bigint[])) AND p.is_decorative = false
		   AND (
		        (COALESCE(r.product_type, '') <> ''
		         AND left(lower(split_part(COALESCE(p.product_type, ''), ' ', 1)), 5)
		             = left(lower(split_part(r.product_type, ' ', 1)), 5))
		     OR (COALESCE(r.product_type, '') = ''
		         AND p.embedding IS NOT NULL AND r.embedding IS NOT NULL
		         AND (p.embedding <=> r.embedding) < 0.45)
		   )
		 ORDER BY CASE WHEN p.embedding IS NULL OR r.embedding IS NULL THEN 1.0
		               ELSE (p.embedding <=> r.embedding) END,
		          p.price
		 LIMIT 40`, replaced.ProductID, sourceID, excluded)
	if err != nil {
		return alt, fmt.Errorf("alternatives: %w", err)
	}
	defer rows.Close()

	type scored struct {
		opt   Option
		known bool
	}
	var found []scored
	for rows.Next() {
		var (
			o                 Option
			ingredients, blob string
		)
		if err := rows.Scan(&o.ID, &o.Name, &o.Brand, &o.ImageURL, &o.Price, &ingredients, &blob); err != nil {
			return alt, err
		}
		comp := cat.Read(o.ID, o.Name, ingredients, blob)
		clash := false
		for _, a := range comp.Actives {
			if contains(forbidden, a.INCI) {
				clash = true
				break
			}
		}
		if clash {
			continue
		}
		o.Actives = []string{}
		for _, a := range comp.Actives {
			o.Actives = append(o.Actives, a.RU)
		}
		o.Why = explainOption(cat, comp, replaced, forbidden, keepActives)
		found = append(found, scored{opt: o, known: comp.Recorded || len(comp.Actives) > 0})
	}
	if err := rows.Err(); err != nil {
		return alt, err
	}

	// Known compositions first, in the order meaning gave them. A candidate
	// nobody has read is offered last and says so in its own line.
	sort.SliceStable(found, func(i, j int) bool { return found[i].known && !found[j].known })
	for _, f := range found {
		alt.Options = append(alt.Options, f.opt)
		if len(alt.Options) == limit {
			break
		}
	}
	if len(alt.Options) == 0 {
		alt.Note = "Того же вида без конфликтующих веществ сейчас на полке не вижу."
	}
	return alt, nil
}

// explainOption writes the reason from the fields: what the replaced product
// had that this one lacks, and that nothing in it is known to clash.
func explainOption(cat *Catalogue, comp, replaced Composition, forbidden []string, keep []Active) string {
	var dropped []string
	for _, a := range replaced.Actives {
		if contains(forbidden, a.INCI) {
			dropped = append(dropped, a.RU)
		}
	}
	keepNames := map[string]bool{}
	var keepList []string
	for _, k := range keep {
		if !keepNames[k.RU] {
			keepNames[k.RU] = true
			keepList = append(keepList, k.RU)
		}
	}

	// Names stay in the nominative, in quotes, so no case ending has to be
	// guessed for an active the table may add tomorrow.
	var b strings.Builder
	b.WriteString("тот же вид")
	if len(dropped) > 0 {
		fmt.Fprintf(&b, "; без «%s»", strings.Join(dropped, "», «"))
	}
	switch {
	case len(comp.Actives) > 0 && len(keepList) > 0:
		fmt.Fprintf(&b, "; с «%s» известного конфликта нет", strings.Join(keepList, "», «"))
	case len(comp.Actives) > 0:
		b.WriteString("; известных конфликтов нет")
	case comp.Recorded:
		b.WriteString("; из перечня активов в нём ничего нет")
	default:
		b.WriteString("; состав не записан, судить можно только по названию")
	}
	return b.String()
}

func joinRU(items []string) string {
	switch len(items) {
	case 0:
		return ""
	case 1:
		return items[0]
	}
	return strings.Join(items[:len(items)-1], ", ") + " и " + items[len(items)-1]
}
