package evals

import (
	"beauty-ai/internal/db"
	"beauty-ai/internal/dto"
	"context"
	"os"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// The catalogue the evals run against, read rather than written down.
//
// The first version of this suite named its fixtures: «крем для век» because
// the shop stocked no eye cream, «лак для ногтей» because it carried no nail
// polish, «Loya» and «Sanoro» as the brands an answer must not recite, 43 and
// 44 as the shop ids. Every one of those was true of the catalogue on the day
// it was written and false the day the catalogue changed — first when a
// re-seed renumbered the shops, then for good when the invented goods were
// replaced by Hayat Beauty's real ones, which do stock eye cream, nail polish
// and children's shampoo, and whose brands are Maybelline and CeraVe. The
// whole suite failed on a database that was working perfectly, which is the
// one thing an eval suite must never do: after that, nobody reads it.
//
// So nothing here is written down. The shop under test is whichever live shop
// has the most on its shelves (or EVAL_SOURCE). The kinds a request must find
// are the kinds that shop stocks, most-stocked first. The requests that must
// come back empty are drawn from a list of plausible things a cosmetics shop
// might not carry, filtered to the ones this shop actually does not. The
// brands an answer may not recite are the brands on the shelf. A case is
// derived from the data and skipped, with the reason printed, when the data
// cannot support it — never failed for the shop being a different shop.
//
// What stays fixed is the property under test, because a property does not
// depend on the catalogue: a request for a kind returns that kind; a modifier
// («для рук») selects and excludes; a kind the shop lacks comes back empty
// rather than as the nearest thing that shares a word.

// priceCandidatesLimit mirrors the limit service.candidatesFor uses, so the
// eval sees the same slice of the ranking the buyer does.
const priceCandidatesLimit int32 = 20

var (
	storeOnce sync.Once
	store     *db.Store
	storeErr  error
)

func evalStore(t *testing.T) *db.Store {
	t.Helper()

	storeOnce.Do(func() {
		dsn := strings.TrimSpace(os.Getenv("EVAL_DB"))
		if dsn == "" {
			dsn = "postgres://postgres:postgres@localhost:5533/beauty_ai?sslmode=disable"
		}
		pool, err := pgxpool.New(context.Background(), dsn)
		if err != nil {
			storeErr = err
			return
		}
		if err := pool.Ping(context.Background()); err != nil {
			storeErr = err
			return
		}
		store = db.NewStore(pool)
	})

	if storeErr != nil {
		t.Fatalf("eval harness cannot reach the database: %v\n"+
			"run it in a container: docker compose --profile tools run --rm evals", storeErr)
	}
	return store
}

// The shops under test, resolved once.
//
// The shop is the live one with the most products in stock, because that is
// the shelf a buyer is most likely to be served from and the one with enough
// on it to derive cases. EVAL_SOURCE overrides it by code. The other shop is
// the next such shop, for the cases that check a rule holds across branches;
// a single-shop catalogue skips those.
var (
	shopsOnce sync.Once
	shopUnder string
	shopOther string
	shopIDs   = map[string]int16{}
)

func resolveShops(t *testing.T) {
	t.Helper()

	shopsOnce.Do(func() {
		rows, err := evalStore(t).Pool().Query(context.Background(), `
			SELECT s.id, s.code, count(p.id) FILTER (WHERE p.stock > 0 AND p.deleted_at IS NULL)
			  FROM sources s
			  LEFT JOIN products p ON p.source = s.id
			 WHERE s.status = 'live'
			 GROUP BY s.id, s.code
			HAVING count(p.id) FILTER (WHERE p.stock > 0 AND p.deleted_at IS NULL) > 0
			 ORDER BY 3 DESC, s.id`)
		if err != nil {
			storeErr = err
			return
		}
		defer rows.Close()

		type live struct {
			id    int16
			code  string
			stock int64
		}
		var shops []live
		for rows.Next() {
			var l live
			if err := rows.Scan(&l.id, &l.code, &l.stock); err != nil {
				storeErr = err
				return
			}
			shops = append(shops, l)
			shopIDs[l.code] = l.id
		}

		if want := strings.TrimSpace(os.Getenv("EVAL_SOURCE")); want != "" {
			if _, ok := shopIDs[want]; ok {
				shopUnder = want
			}
		}
		for _, l := range shops {
			if shopUnder == "" {
				shopUnder = l.code
				continue
			}
			if l.code != shopUnder && shopOther == "" {
				shopOther = l.code
			}
		}
	})

	if storeErr != nil {
		t.Fatalf("eval harness cannot read the shops: %v", storeErr)
	}
	if shopUnder == "" {
		t.Fatal("no live shop has anything in stock, so there is nothing to evaluate")
	}
}

// evalSourceCode is the code of the shop under test.
func evalSourceCode(t *testing.T) string {
	t.Helper()
	resolveShops(t)
	return shopUnder
}

// otherShopCode is a second live shop, or "" when the catalogue has only one.
func otherShopCode(t *testing.T) string {
	t.Helper()
	resolveShops(t)
	return shopOther
}

func sourceID(t *testing.T, code string) int16 {
	t.Helper()
	resolveShops(t)
	id, ok := shopIDs[code]
	if !ok {
		t.Fatalf("shop %q is not a live shop with stock in this database", code)
	}
	return id
}

func evalSource(t *testing.T) int16 { return sourceID(t, evalSourceCode(t)) }

// requireOtherShop skips a cross-branch case on a one-shop catalogue.
func requireOtherShop(t *testing.T) int16 {
	t.Helper()
	code := otherShopCode(t)
	if code == "" {
		t.Skip("this catalogue has one shop, so there is no other branch to check the rule in")
	}
	return sourceID(t, code)
}

// shelf is what the shop under test has on its shelves right now.
type shelf struct {
	kinds  []kindStock       // in stock, most stocked first
	stock  map[string]int    // kind → products in stock
	byExt  map[string]item   // ext_id → the product
	brands []string          // by products carried, most first
	text   map[string]string // ext_id → lower(name + kind), for fragment tests
}

type kindStock struct {
	Kind  string
	Stock int
}

type item struct {
	Name string
	Kind string
}

var (
	shelfOnce sync.Once
	theOne    *shelf
)

// theShelf reads the shop once.
func theShelf(t *testing.T) *shelf {
	t.Helper()

	shelfOnce.Do(func() {
		s := &shelf{
			stock: map[string]int{},
			byExt: map[string]item{},
			text:  map[string]string{},
		}

		rows, err := evalStore(t).Pool().Query(context.Background(), `
			SELECT ext_id, name, COALESCE(product_type, ''), COALESCE(brand, '')
			  FROM products
			 WHERE source = $1 AND deleted_at IS NULL AND stock > 0`, evalSource(t))
		if err != nil {
			storeErr = err
			return
		}
		defer rows.Close()

		brandCount := map[string]int{}
		for rows.Next() {
			var ext, name, kind, brand string
			if err := rows.Scan(&ext, &name, &kind, &brand); err != nil {
				storeErr = err
				return
			}
			s.byExt[ext] = item{Name: name, Kind: kind}
			s.text[ext] = strings.ToLower(name + " " + kind)
			if kind != "" {
				s.stock[kind]++
			}
			if brand != "" {
				brandCount[brand]++
			}
		}

		for kind, n := range s.stock {
			s.kinds = append(s.kinds, kindStock{Kind: kind, Stock: n})
		}
		sort.Slice(s.kinds, func(a, b int) bool {
			if s.kinds[a].Stock != s.kinds[b].Stock {
				return s.kinds[a].Stock > s.kinds[b].Stock
			}
			return s.kinds[a].Kind < s.kinds[b].Kind
		})

		for b := range brandCount {
			s.brands = append(s.brands, b)
		}
		sort.Slice(s.brands, func(a, b int) bool {
			if brandCount[s.brands[a]] != brandCount[s.brands[b]] {
				return brandCount[s.brands[a]] > brandCount[s.brands[b]]
			}
			return s.brands[a] < s.brands[b]
		})

		theOne = s
	})

	if storeErr != nil {
		t.Fatalf("eval harness cannot read the shelf: %v", storeErr)
	}
	if len(theOne.kinds) == 0 {
		t.Skip("nothing in this shop has been filed under a kind yet; let the worker finish")
	}
	return theOne
}

// topKinds are the n kinds with the most products in stock, of at least
// `atLeast` products each — a kind with two products is not a shelf a recall
// case can be built on.
func (s *shelf) topKinds(n, atLeast int) []string {
	out := make([]string, 0, n)
	for _, k := range s.kinds {
		if k.Stock < atLeast {
			break
		}
		out = append(out, k.Kind)
		if len(out) == n {
			break
		}
	}
	return out
}

func (s *shelf) stockOf(kind string) int { return s.stock[kind] }

// kindOf is what the shop filed a product under, by the id /search returns.
func (s *shelf) kindOf(extID string) (item, bool) {
	it, ok := s.byExt[extID]
	return it, ok
}

// carries reports whether any in-stock product's name or kind contains the
// fragment. It is how "the shop does not sell this" is decided.
func (s *shelf) carries(fragment string) bool {
	f := fold(fragment)
	if f == "" {
		return false
	}
	for _, text := range s.text {
		if strings.Contains(fold(text), f) {
			return true
		}
	}
	return false
}

// fold lowers a string and spells ё as е, the way the search dictionary does:
// the shop writes «щетка», a buyer writes «щётка», and both are the same word.
func fold(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(s)), "ё", "е")
}

// unstocked keeps the phrases this shop does not carry in any form — no kind
// and no name contains them — so a case about an honest empty answer is only
// built on something the answer honestly is empty for.
func (s *shelf) unstocked(candidates []string) []string {
	out := make([]string, 0, len(candidates))
	for _, c := range candidates {
		if !s.carries(c) {
			out = append(out, c)
		}
	}
	return out
}

// siblingPairs are kinds that share a head and differ in what they are for:
// «крем для лица» and «крем для рук», «гель для умывания» and «гель для душа».
// They are the whole of the "modifier decides" property, and there is one
// pair per head — the two most stocked — because ten pairs of creams say
// nothing that one does not.
func (s *shelf) siblingPairs() [][2]string {
	byHead := map[string][]string{}
	for _, k := range s.kinds {
		if k.Stock < 3 || modifierOf(k.Kind) == "" {
			continue
		}
		byHead[headOf(k.Kind)] = append(byHead[headOf(k.Kind)], k.Kind)
	}

	heads := make([]string, 0, len(byHead))
	for h, kinds := range byHead {
		if len(kinds) >= 2 {
			heads = append(heads, h)
		}
	}
	sort.Strings(heads)

	out := make([][2]string, 0, len(heads))
	for _, h := range heads {
		out = append(out, [2]string{byHead[h][0], byHead[h][1]})
	}
	return out
}

// perfumeKind is whatever this shop calls perfume, or "" when it sells none.
func (s *shelf) perfumeKind() string {
	for _, k := range s.kinds {
		lower := strings.ToLower(k.Kind)
		if strings.Contains(lower, "парфюм") || strings.Contains(lower, "духи") ||
			strings.Contains(lower, "туалетная вода") {
			return k.Kind
		}
	}
	return ""
}

func perfumeKind(t *testing.T) string {
	t.Helper()
	kind := theShelf(t).perfumeKind()
	if kind == "" {
		t.Skip("this shop sells no perfume")
	}
	return kind
}

// headOf and modifierOf split a kind the way the shelf writes it: «крем для
// рук» is the head «крем» with the modifier «рук».
func headOf(kind string) string {
	head, _, _ := strings.Cut(strings.ToLower(kind), " для ")
	return strings.TrimSpace(head)
}

func modifierOf(kind string) string {
	_, mod, ok := strings.Cut(strings.ToLower(kind), " для ")
	if !ok {
		return ""
	}
	return strings.TrimSpace(mod)
}

// answers reports whether a product is an honest answer to a request for a
// kind — the property every recall case asserts.
//
// The product's own kind is the same kind, or shares its head with nobody's
// modifier in conflict: a product filed plainly as «крем» may answer «крем для
// рук», a hand cream may answer «крем», and «спрей и мист» — a kind whose head
// is its first word — may answer «спрей для тела». What may not happen is the
// other modifier: a body cream answering a request for a hand cream, unless
// the name itself says it is for hands too — «крем для рук и тела» — in which
// case the shop filed it under one of its two uses and the name is the
// tiebreak. A product whose name carries the request's head is allowed
// through as well, because a name is where a shop says what a thing is when
// its filing is loose.
//
// Modifiers are compared by stem, because the shop's own tree spells one
// «масло для тело» and a buyer spells it «для тела».
func answers(query string, it item) bool {
	q := fold(query)
	kind := fold(it.Kind)
	name := fold(it.Name)

	if kind == q {
		return true
	}

	// A kind the system itself reads as the same thing — «духи» asked for,
	// «парфюм» filed — answers the request under the same rules as the kind
	// itself. The bridge is dto.KindAliases, the one the retrieval uses.
	if aliasAnswers(q, it) {
		return true
	}

	qHead, qMod := headOf(q), modifierOf(q)

	if sameHead(qHead, kind) {
		kMod := modifierOf(kind)
		if qMod == "" || kMod == "" || sharesStem(kMod, qMod) {
			return true
		}
		return strings.Contains(name, stem(qMod))
	}

	// Loosely filed: the name says what it is.
	if len([]rune(qHead)) >= 3 && strings.Contains(name, stem(qHead)) {
		return true
	}
	return false
}

// aliasAnswers reports whether the product's kind is, by the system's own
// alias list, another word for what was asked.
func aliasAnswers(query string, it item) bool {
	kind := fold(it.Kind)
	for _, alias := range dto.KindAliases(query) {
		a := fold(alias)
		if kind == a || sameHead(headOf(a), kind) {
			return true
		}
	}
	return false
}

// sameHead reports whether a kind is headed by the word. «крем для рук»,
// «кремы» and «крем-гель» are all headed by «крем»: the head is compared by
// stem, across the words and hyphen parts of the kind's own head, because the
// shop writes «фиксаторы для бровей» and «гель-фиксатор» for what a buyer
// asks for as «фиксатор».
func sameHead(head, kind string) bool {
	if head == "" {
		return false
	}
	parts := strings.FieldsFunc(headOf(kind), func(r rune) bool {
		return r == ' ' || r == '-'
	})
	for _, part := range parts {
		if sharesStem(part, head) {
			return true
		}
	}
	return false
}

// sharesStem reports whether two Russian words are the same word in different
// forms: one's stem is a prefix of the other's. «фиксатор» and «фиксаторы»,
// «тела» and «тело», «волос» and «волосы» share a stem; «тоник» and
// «тональный» do not.
func sharesStem(a, b string) bool {
	sa, sb := stem(a), stem(b)
	if sa == "" || sb == "" {
		return false
	}
	if len(sa) > len(sb) {
		sa, sb = sb, sa
	}
	return strings.HasPrefix(sb, sa)
}

// stem is the crude Russian stem this suite compares by: a word without its
// case ending — two letters off a long word, one off a short one — which is
// enough to match «тела» to «тело» and «волос» to «волосы» while keeping
// «тоник» apart from «тональный».
func stem(word string) string {
	r := []rune(fold(word))
	switch {
	case len(r) >= 6:
		return string(r[:len(r)-2])
	case len(r) >= 4:
		return string(r[:len(r)-1])
	default:
		return string(r)
	}
}

// conflicts reports whether a product is the wrong sibling: same head as the
// request, a different modifier, and a name that does not rescue it.
func conflicts(query string, it item) bool {
	q := fold(query)
	kind := fold(it.Kind)
	if aliasAnswers(q, it) {
		return false
	}
	if !sameHead(headOf(q), kind) {
		return false
	}
	qMod, kMod := modifierOf(q), modifierOf(kind)
	if qMod == "" || kMod == "" || sharesStem(qMod, kMod) {
		return false
	}
	return !strings.Contains(fold(it.Name), stem(qMod))
}
