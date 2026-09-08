package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

/*
 * The brand list, in memory, scored in Go.
 *
 * Four hundred brands and their spellings are a few kilobytes; matching a
 * sentence against them is a few thousand trigram comparisons, which is
 * faster than the round trip to ask the database and, more to the point,
 * lets the score be the right one: word against word, in either script,
 * with the shop's own spelling and the buyers' spellings side by side.
 * SQL's word_similarity gave «Кря Кря» half marks for the word «крем».
 */

type brandForm struct {
	words []string
}

type brandEntry struct {
	Name     string
	Products int
	InStock  int
	forms    []brandForm
	// The shortest word in the name, in runes. A brand that is one short
	// word («Anua», «Q+A») matches too much by trigram and needs a closer
	// spelling.
	shortest int
}

type brandIndex struct {
	loaded  time.Time
	entries []brandEntry
	// Stems of the words the catalogue files products under: «крем»,
	// «тонер», «помад». A query word that names a kind is never a brand,
	// however close a brand's spelling happens to be («Тоника», «Prada»).
	kinds map[string]bool
}

const brandIndexTTL = 10 * time.Minute

var brandCache struct {
	mu   sync.Mutex
	byID map[int16]*brandIndex
}

// Invalidate drops the cached brand lists, after aliases were written.
func Invalidate() {
	brandCache.mu.Lock()
	brandCache.byID = nil
	brandCache.mu.Unlock()
}

func (r *Retriever) brands(ctx context.Context, sourceID int16) (*brandIndex, error) {
	brandCache.mu.Lock()
	if brandCache.byID == nil {
		brandCache.byID = map[int16]*brandIndex{}
	}
	idx := brandCache.byID[sourceID]
	brandCache.mu.Unlock()
	if idx != nil && time.Since(idx.loaded) < brandIndexTTL {
		return idx, nil
	}

	rows, err := r.pool.Query(ctx, `
		WITH b AS (
		    SELECT brand,
		           count(*)::int                          AS products,
		           count(*) FILTER (WHERE stock > 0)::int AS in_stock
		      FROM products
		     WHERE source = $1 AND deleted_at IS NULL
		       AND brand IS NOT NULL AND length(brand) >= 2
		     GROUP BY brand
		)
		SELECT b.brand, b.products, b.in_stock,
		       COALESCE(array_agg(a.alias) FILTER (WHERE a.alias IS NOT NULL), '{}')
		  FROM b
		  LEFT JOIN brand_aliases a ON lower(a.brand) = lower(b.brand)
		 GROUP BY b.brand, b.products, b.in_stock`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("brands: %w", err)
	}
	defer rows.Close()

	fresh := &brandIndex{loaded: time.Now(), kinds: map[string]bool{}}
	for rows.Next() {
		var e brandEntry
		var aliases []string
		if err := rows.Scan(&e.Name, &e.Products, &e.InStock, &aliases); err != nil {
			return nil, err
		}
		e.shortest = 99
		for _, form := range append([]string{e.Name}, aliases...) {
			words := brandWords(form)
			if len(words) == 0 {
				continue
			}
			e.forms = append(e.forms, brandForm{words: words})
		}
		for _, w := range brandWords(e.Name) {
			if n := len([]rune(w)); n < e.shortest {
				e.shortest = n
			}
		}
		if len(e.forms) > 0 {
			fresh.entries = append(fresh.entries, e)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	kinds, err := r.pool.Query(ctx, `
		SELECT DISTINCT lower(split_part(product_type, ' ', 1))
		  FROM products
		 WHERE source = $1 AND deleted_at IS NULL AND COALESCE(product_type, '') <> ''`, sourceID)
	if err != nil {
		return nil, fmt.Errorf("kinds: %w", err)
	}
	for kinds.Next() {
		var k string
		if err := kinds.Scan(&k); err == nil {
			fresh.kinds[stem(k)] = true
		}
	}
	kinds.Close()
	for _, k := range []string{
		"крем", "тонер", "тоник", "помада", "сыворотка", "шампунь", "гель", "маска", "тушь",
		"лак", "духи", "парфюм", "мыло", "пенка", "лосьон", "спрей", "бальзам", "пудра", "тени",
		"кондиционер", "дезодорант", "патчи", "эссенция", "эмульсия", "флюид", "молочко",
	} {
		fresh.kinds[stem(k)] = true
	}

	brandCache.mu.Lock()
	brandCache.byID[sourceID] = fresh
	brandCache.mu.Unlock()
	return fresh, nil
}

// brandWords is a brand spelling as the words a buyer would type: lower and
// unaccented, with the same normalisation the query gets, so «SABÓ» and
// «sabo» are one word and «Dr.Althea» stays whole on both sides.
func brandWords(form string) []string {
	var out []string
	for _, w := range strings.Fields(splitJoiners(Normalize(form))) {
		if len([]rune(w)) < 2 {
			continue
		}
		out = append(out, w)
	}
	return out
}

// splitJoiners breaks «dr.althea» and «anti-age» into words: the buyer
// types «dr althea», and the retriever compares word against word.
func splitJoiners(s string) string {
	return strings.NewReplacer(".", " ", "-", " ", "'", " ", "&", " ", "+", " ").Replace(s)
}

/* ---- Trigrams, the way pg_trgm counts them --------------------------- */

func trigrams(word string) map[string]struct{} {
	r := []rune("  " + word + " ")
	set := make(map[string]struct{}, len(r))
	for i := 0; i+3 <= len(r); i++ {
		set[string(r[i:i+3])] = struct{}{}
	}
	return set
}

// similarity says how alike two words are, on 0..1.
//
// Two measures, and the better one counts. Trigram overlap is what the
// database uses and is fair to transpositions and to Cyrillic against
// Latin; it is harsh on a dropped vowel, giving «vivene» a third of
// «vivienne». Edit distance sees that as two letters out of eight. The
// edit measure is allowed only for words of four letters or more and only
// within a couple of edits, so «кря» never becomes «крем».
func similarity(a, b string) float64 {
	if a == b {
		return 1
	}
	ta, tb := trigrams(a), trigrams(b)
	shared := 0
	for t := range ta {
		if _, ok := tb[t]; ok {
			shared++
		}
	}
	union := len(ta) + len(tb) - shared
	tri := 0.0
	if union > 0 {
		tri = float64(shared) / float64(union)
	}

	ra, rb := []rune(a), []rune(b)
	shortest, longest := min(len(ra), len(rb)), max(len(ra), len(rb))
	if shortest < 4 {
		return tri
	}
	// One edit for a short word, two for a middling one, three only past
	// eight letters: «pomada» is two edits from «prada» and is not Prada.
	allowed := 1
	switch {
	case longest >= 9:
		allowed = 3
	case longest >= 6:
		allowed = 2
	}
	d := editDistance(ra, rb)
	if d > allowed {
		return tri
	}
	return max(tri, 1-float64(d)/float64(longest))
}

func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

/* ---- Detection --------------------------------------------------------- */

// stem is the first five letters of a word: what survives Russian endings.
func stem(w string) string {
	r := []rune(w)
	if len(r) > 5 {
		r = r[:5]
	}
	return string(r)
}

// queryWords is the words of a question in every spelling worth trying: as
// written and, for Cyrillic words, in plain Latin. Each entry remembers the
// word it came from, so the match can be reported in the buyer's own text.
type queryWord struct {
	text   string
	origin string
}

func queryWords(text string) []queryWord {
	var out []queryWord
	for _, w := range strings.Fields(splitJoiners(Normalize(text))) {
		if len([]rune(w)) < 2 || stopwords[w] {
			continue
		}
		out = append(out, queryWord{text: w, origin: w})
		if HasCyrillic(w) {
			out = append(out, queryWord{text: Translit(w), origin: w})
		}
	}
	return out
}

// scoreForm says how well one spelling of a brand is present in the words:
// each brand word finds its closest query word, weighted by length, so the
// long distinctive word («vivienne») counts for more than the short one.
func scoreForm(form brandForm, words []queryWord) (score float64, matched []string) {
	var total, weight float64
	for _, bw := range form.words {
		best, bestOrigin := 0.0, ""
		for _, qw := range words {
			if s := similarity(bw, qw.text); s > best {
				best, bestOrigin = s, qw.origin
			}
		}
		n := float64(len([]rune(bw)))
		total += best * n
		weight += n
		if best >= 0.4 && bestOrigin != "" {
			matched = append(matched, bestOrigin)
		}
	}
	if weight == 0 {
		return 0, nil
	}
	return total / weight, matched
}

const (
	brandAccept      = 0.55
	shortBrandAccept = 0.8
)

// DetectBrand finds the brand a text names, if any, in the shop's spelling.
func (r *Retriever) DetectBrand(ctx context.Context, sourceID int16, text string) (*BrandHit, error) {
	words := queryWords(text)
	if len(words) == 0 {
		return nil, nil
	}
	idx, err := r.brands(ctx, sourceID)
	if err != nil {
		return nil, err
	}
	return idx.detect(words), nil
}

// detect is the choice among the brands: the best-scoring spelling wins,
// and a longer brand that is fully present beats a short one that is
// merely similar («vivene sabo» is Vivienne Sabo, not Avene).
func (idx *brandIndex) detect(words []queryWord) *BrandHit {
	// The words that name a kind of product are not up for being a brand.
	kept := words[:0:0]
	for _, w := range words {
		if idx.kinds[stem(w.origin)] {
			continue
		}
		kept = append(kept, w)
	}
	words = kept
	if len(words) == 0 {
		return nil
	}

	var best *BrandHit
	for i := range idx.entries {
		e := &idx.entries[i]
		for _, form := range e.forms {
			// A one-word brand has one word to be recognised by, so the
			// spelling has to be close; a two-word brand is recognised by
			// the pair, and either word may be off.
			accept := brandAccept
			if len(form.words) == 1 {
				accept = shortBrandAccept
			}
			score, matched := scoreForm(form, words)
			if score < accept {
				continue
			}
			// Every word of a one- or two-word brand has to be there: «sabo»
			// alone is not Vivienne Sabo, and «lab» alone is not Round Lab.
			// A longer brand may lose one.
			if (len(form.words) <= 2 && len(matched) < len(form.words)) ||
				(len(form.words) > 2 && len(matched) < len(form.words)-1) {
				continue
			}
			// The words of the query the brand accounts for count too: two
			// matched words are a stronger claim than one.
			weighted := score + 0.05*float64(len(dedupe(append([]string(nil), matched...))))
			if best == nil || weighted > best.Score ||
				(weighted == best.Score && e.Products > best.Products) {
				sort.Strings(matched)
				best = &BrandHit{
					Name:     e.Name,
					Products: e.Products,
					InStock:  e.InStock,
					Score:    weighted,
					Matched:  strings.Join(dedupe(matched), " "),
				}
			}
		}
	}
	return best
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
