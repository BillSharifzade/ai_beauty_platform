package skin

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"unicode"
)

/*
 * What a product is made of, as far as the shop can tell.
 *
 * Three sources, in order of trust: the actives the enrichment pass wrote
 * into products.actives; the INCI list a content manager pasted into
 * products.ingredients; and the words of the name — «сыворотка с ретинолом»,
 * «vitamin c12 serum», «AHA- и BHA- кислотами». The third is the one that
 * matters for a shop where fewer than one product in ten has been enriched:
 * a compatibility check that trusts only the enriched rows answers «known
 * composition, no conflict» about a retinol serum whose retinol is in its
 * name.
 *
 * Matching is by word, never by substring. The five-letter stem that the
 * consultation uses for the buyer's own words would read «glycerin» as
 * glycolic acid and find an acid in every cream on the shelf.
 */

// Active is one active as the table knows it.
type Active struct {
	INCI string `json:"inci"`
	RU   string `json:"name"`
	// Where the claim comes from: «состав», «этикетка» (the INCI list) or
	// «название». A reader that knows the retinol was read off the name can
	// say so.
	From string `json:"from,omitempty"`
}

// Composition is what one product is known to carry, and whether anything
// is known at all: a product with no actives, no INCI list and a name that
// says nothing has unknown composition, not an empty one.
type Composition struct {
	ProductID int64
	Name      string
	Actives   []Active
	// True when the shop has an INCI list or enriched actives for it. A
	// composition read from the name alone is partial by construction.
	Recorded bool
}

// activeMatcher is one row of beauty_actives compiled into the patterns that
// find it in a label or a name.
type activeMatcher struct {
	inci      string
	ru        string
	conflicts []string
	patterns  []*regexp.Regexp
}

// Catalogue is the actives table, compiled once per request.
type Catalogue struct {
	matchers []activeMatcher
	byINCI   map[string]activeMatcher
}

// latinLabels are what English-language names call the actives the table
// lists in INCI and Russian. «vitamin c» is on a hundred labels and in no
// INCI list.
var latinLabels = map[string][]string{
	"Ascorbic Acid":     {"vitamin c", "vit c", "vit. c", "ascorbyl", "витамин с", "витамин c"},
	"Retinol":           {"retinal", "retinoid", "ретиналь", "ретиноид"},
	"Glycolic Acid":     {"aha", "aha-", "аха"},
	"Salicylic Acid":    {"bha", "bha-", "бха"},
	"Hyaluronic Acid":   {"hyaluron", "hyaluronate", "гиалурон"},
	"Ceramide NP":       {"ceramide", "ceramides", "керамид"},
	"Centella Asiatica": {"cica", "centella", "центелл", "cica-"},
	"Niacinamide":       {"niacin", "ниацин"},
	"Squalane":          {"squalane", "сквалан"},
	"Panthenol":         {"panthenol", "пантенол", "d-panthenol"},
	"Zinc Oxide":        {"zinc oxide"},
	"Azelaic Acid":      {"azelaic", "азелаин"},
	"Benzoyl Peroxide":  {"benzoyl"},
}

// LoadCatalogue reads beauty_actives and compiles it.
func LoadCatalogue(ctx context.Context, q Querier) (*Catalogue, error) {
	rows, err := q.Query(ctx, `
		SELECT inci, name_ru, COALESCE(conflicts, '{}'), COALESCE(aliases, '{}')
		  FROM beauty_actives`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	c := &Catalogue{byINCI: map[string]activeMatcher{}}
	for rows.Next() {
		var m activeMatcher
		var aliases []string
		if err := rows.Scan(&m.inci, &m.ru, &m.conflicts, &aliases); err != nil {
			return nil, err
		}
		words := append([]string{m.inci, m.ru}, aliases...)
		words = append(words, latinLabels[m.inci]...)
		for _, w := range words {
			if p := wordPattern(w); p != nil {
				m.patterns = append(m.patterns, p)
			}
		}
		c.matchers = append(c.matchers, m)
		c.byINCI[m.inci] = m
	}
	return c, rows.Err()
}

// wordPattern finds a name at a word boundary, with Russian endings free:
// «ретинол» matches «ретинолом», «гликолевая кислота» matches «гликолевой
// кислотой». A Latin name matches whole, so «glycolic» never reads out of
// «glycerin».
func wordPattern(name string) *regexp.Regexp {
	name = strings.ToLower(strings.TrimSpace(name))
	if name == "" {
		return nil
	}
	parts := strings.Fields(name)
	for i, p := range parts {
		r := []rune(p)
		cyr := len(r) > 0 && unicode.Is(unicode.Cyrillic, r[0])
		switch {
		case cyr && len(r) >= 6:
			// The stem: the word without its last two letters, so that case
			// and gender endings all match («витамином» is «витам» + four).
			parts[i] = regexp.QuoteMeta(string(r[:len(r)-2])) + `[а-яё]{0,4}`
		case cyr:
			parts[i] = regexp.QuoteMeta(p) + `[а-яё]{0,2}`
		default:
			parts[i] = regexp.QuoteMeta(p)
		}
	}
	// (^|[^a-zа-яё0-9]) is a word start that works for Cyrillic, which \b
	// in Go's RE2 does not. The end allows a digit, for «vitamin c12» and
	// «retinol 1,5%».
	return regexp.MustCompile(`(?i)(^|[^a-zа-яё0-9])` + strings.Join(parts, `[\s\-]+`) + `($|[^a-zа-яё])`)
}

// Read is the composition of one product from its three sources.
func (c *Catalogue) Read(id int64, name, ingredients, activesJSON string) Composition {
	comp := Composition{ProductID: id, Name: name}
	seen := map[string]bool{}
	add := func(inci, from string) {
		if inci == "" || seen[inci] {
			return
		}
		m, ok := c.byINCI[inci]
		if !ok {
			return
		}
		seen[inci] = true
		comp.Actives = append(comp.Actives, Active{INCI: m.inci, RU: m.ru, From: from})
	}

	type entry struct {
		Ru   string `json:"ru"`
		Inci string `json:"inci"`
	}
	var entries []entry
	if activesJSON != "" {
		_ = json.Unmarshal([]byte(activesJSON), &entries)
	}
	for _, e := range entries {
		comp.Recorded = true
		if _, ok := c.byINCI[e.Inci]; ok {
			add(e.Inci, "состав")
			continue
		}
		for _, m := range c.matchers {
			if strings.EqualFold(m.ru, e.Ru) {
				add(m.inci, "состав")
			}
		}
	}

	if ing := strings.TrimSpace(ingredients); ing != "" {
		comp.Recorded = true
		for _, m := range c.matchers {
			for _, p := range m.patterns {
				if p.MatchString(ing) {
					add(m.inci, "этикетка")
					break
				}
			}
		}
	}

	for _, m := range c.matchers {
		for _, p := range m.patterns {
			if p.MatchString(name) {
				add(m.inci, "название")
				break
			}
		}
	}
	return comp
}

// Clash is two actives, one in each product, that the table says are not
// applied together.
type Clash struct {
	A, B Active
}

// Between lists the clashes between two compositions.
func (c *Catalogue) Between(x, y Composition) []Clash {
	var out []Clash
	for _, a := range x.Actives {
		m := c.byINCI[a.INCI]
		for _, b := range y.Actives {
			if contains(m.conflicts, b.INCI) || contains(c.byINCI[b.INCI].conflicts, a.INCI) {
				out = append(out, Clash{A: a, B: b})
			}
		}
	}
	return out
}

// ConflictsWith is every INCI the table says not to combine with any of
// these actives: what a replacement must not contain.
func (c *Catalogue) ConflictsWith(actives []Active) []string {
	seen := map[string]bool{}
	var out []string
	for _, a := range actives {
		for _, inci := range c.byINCI[a.INCI].conflicts {
			if !seen[inci] {
				seen[inci] = true
				out = append(out, inci)
			}
		}
		// And the other direction, for a pair recorded on one side only.
		for _, m := range c.matchers {
			if contains(m.conflicts, a.INCI) && !seen[m.inci] {
				seen[m.inci] = true
				out = append(out, m.inci)
			}
		}
	}
	return out
}

// Names is the Russian names of these INCI codes.
func (c *Catalogue) Names(inci []string) []string {
	out := make([]string, 0, len(inci))
	for _, code := range inci {
		if m, ok := c.byINCI[code]; ok {
			out = append(out, m.ru)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Compositions reads several products at once.
func (c *Catalogue) Compositions(ctx context.Context, q Querier, ids []int64) (map[int64]Composition, error) {
	out := make(map[int64]Composition, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := q.Query(ctx, `
		SELECT id, name, COALESCE(ingredients, ''), COALESCE(actives::text, '[]')
		  FROM products
		 WHERE id = ANY($1::bigint[])`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			id                      int64
			name, ingredients, blob string
		)
		if err := rows.Scan(&id, &name, &ingredients, &blob); err != nil {
			return nil, err
		}
		out[id] = c.Read(id, name, ingredients, blob)
	}
	return out, rows.Err()
}
