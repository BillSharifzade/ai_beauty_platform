package evals

import (
	"beauty-ai/internal/dto"
	"fmt"
	"strings"
	"testing"
)

// matchCase is one row of the Tier 1 table, graded against what the shop
// filed each product under rather than against the words in its name.
//
// The first version of this file asserted on names — "every match contains
// «сыворотка»" — which was fine while the generator wrote the kind into every
// name. The real catalogue names half its products in English («TOPFACE skin
// glow vegan collagen facial serum»), and a name rule fails those for being
// correct. What a match is answers is its kind, which the shelf knows and the
// name may not say; see answers in catalogue_test.go.
type matchCase struct {
	id   string
	why  string
	item dto.SearchItem

	// source is the shop to ask, defaulting to the one under test.
	source string

	// wantStatus is the verdict the buyer should see. Empty means the case
	// does not care.
	wantStatus dto.Status

	// everyMatchAnswers is the request every match has to be an answer to.
	// Empty means the case does not look.
	everyMatchAnswers string

	// noMatchConflicts is a request no match may be the wrong sibling of:
	// asked for «крем для рук», nothing filed as «крем для тела».
	noMatchConflicts string

	// noMatchKindContains is a fragment no match's kind may carry — the stem
	// trap, where «тоник» must not reach «тональный крем».
	noMatchKindContains string

	minMatches int

	// minSubstitutes asserts that something close was still offered. A case
	// that only checked the position reads not_found would be satisfied by a
	// search that found nothing at all, and could not tell the fix from an
	// outage.
	minSubstitutes int
}

// examplesShown bounds how many offending products a failure prints. Sixteen
// identical washing powders say nothing that three do not, and a harness
// nobody can read is a harness nobody runs.
const examplesShown = 3

func (c matchCase) run(t *testing.T) {
	t.Helper()

	source := c.source
	if source == "" {
		source = evalSourceCode(t)
	}
	group := searchOneIn(t, source, c.item)
	shelf := theShelf(t)

	failed := false
	fail := func(format string, args ...any) {
		failed = true
		t.Errorf(format, args...)
	}

	if c.wantStatus != "" && group.Status != c.wantStatus {
		fail("status = %q, want %q", group.Status, c.wantStatus)
	}

	if len(group.Matches) < c.minMatches {
		fail("got %d matches, want at least %d", len(group.Matches), c.minMatches)
	}

	if len(group.Substitutes) < c.minSubstitutes {
		fail("got %d substitutes, want at least %d",
			len(group.Substitutes), c.minSubstitutes)
	}

	// Only the shop under test can be graded by kind: the shelf is read for
	// that shop, and a product in another branch is known here only by name.
	byKind := source == evalSourceCode(t)

	if byKind && c.everyMatchAnswers != "" {
		off := make([]string, 0)
		for _, m := range group.Matches {
			it, ok := shelf.kindOf(m.ID)
			if !ok || !answers(c.everyMatchAnswers, it) {
				off = append(off, describe(m.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d matches do not answer %q:%s",
				len(off), len(group.Matches), c.everyMatchAnswers, examples(off))
		}
	}

	if byKind && c.noMatchConflicts != "" {
		off := make([]string, 0)
		for _, m := range group.Matches {
			if it, ok := shelf.kindOf(m.ID); ok && conflicts(c.noMatchConflicts, it) {
				off = append(off, describe(m.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d matches are the wrong sibling of %q:%s",
				len(off), len(group.Matches), c.noMatchConflicts, examples(off))
		}
	}

	if byKind && c.noMatchKindContains != "" {
		off := make([]string, 0)
		for _, m := range group.Matches {
			if it, ok := shelf.kindOf(m.ID); ok &&
				strings.Contains(strings.ToLower(it.Kind), c.noMatchKindContains) {
				off = append(off, describe(m.Name, it))
			}
		}
		if len(off) > 0 {
			fail("%d of %d matches are filed under a kind containing %q:%s",
				len(off), len(group.Matches), c.noMatchKindContains, examples(off))
		}
	}

	// The explanation is worth reading exactly once, and only when something
	// is wrong.
	if failed {
		t.Logf("matched_by=%q, %d matches returned", group.MatchedBy, len(group.Matches))
		if c.why != "" {
			t.Logf("why this case exists: %s", c.why)
		}
	}
}

// describe prints a product with what it was filed under, which is what the
// failure is about.
func describe(name string, it item) string {
	if it.Kind == "" {
		return name
	}
	return fmt.Sprintf("%s  [%s]", name, it.Kind)
}

func examples(names []string) string {
	var b strings.Builder
	for i, n := range names {
		if i == examplesShown {
			fmt.Fprintf(&b, "\n    … and %d more", len(names)-examplesShown)
			break
		}
		fmt.Fprintf(&b, "\n    %s", n)
	}
	return b.String()
}

// absentThings are plausible requests a cosmetics shop might not carry.
//
// A list of candidates rather than of fixtures: each is used only if this
// shop carries nothing of it, in any name or kind. A shop that stocks eye
// cream makes «крем для век» a recall case somewhere else, not an honest
// empty answer here. Each carries the broad word a careless planner would
// hand over as a synonym — the trap that turns a request for eye cream into
// the eight hundred face creams the shop does stock.
var absentThings = []struct {
	query, trap string
}{
	{"крем для век", "крем"},
	{"лак для ногтей", "лак"},
	{"детский шампунь", "шампунь"},
	{"корм для кошек", "корм"},
	{"зубная щётка", "щётка"},
	{"крем для обуви", "крем"},
	{"средство для мытья посуды", "средство"},
	{"освежитель воздуха", "освежитель"},
	{"масло для двигателя", "масло"},
	{"гель для стирки", "гель"},
	{"свеча ароматическая", "свеча"},
	{"шампунь для собак", "шампунь"},
}

// stemTraps are pairs of Russian words that share a stem and name different
// things. Linguistic rather than catalogue knowledge, so they are written
// down — but a pair is only checked when the shop stocks both sides of it.
var stemTraps = []struct {
	query, forbiddenKind string
}{
	{"тоник", "тональн"},
	{"тонер", "тональн"},
	{"крем", "крем-краск"},
	{"масло", "масляная краск"},
}

// synonymTraps are alternative words for a kind that the shop's own text does
// not use: «серум» for «сыворотка». A request in the alternative word with the
// kind as its synonym has to come back not_found with the kind offered as a
// substitute — that is the honest reading of what the catalogue knows, and the
// right place to fix it for good is the shop's alias list, not the matcher.
var synonymTraps = []struct {
	alternative, kindFragment string
}{
	{"серум", "сыворотка"},
	{"кондишн", "кондиционер"},
	{"хайлайтер-стик", "хайлайтер"},
	{"мицеллярка", "мицеллярная вода"},
}

// TestTier1Capability pins the property that separates an honest answer from
// a plausible one: a request the catalogue cannot meet must come back
// not_found, with the near misses labelled as substitutes rather than passed
// off as matches.
func TestTier1Capability(t *testing.T) {
	shelf := theShelf(t)

	// Things the shop does not carry, each with its trap synonym. The trap
	// only bites when the broad word IS stocked: a shop with no cream at all
	// has nothing to wrongly hand over for an eye cream.
	absent := 0
	for _, a := range absentThings {
		if shelf.carries(a.query) {
			continue
		}
		absent++
		item := dto.SearchItem{Query: a.query, Role: dto.RoleCore}
		c := matchCase{
			id: "T1-C/absent/" + a.query,
			why: fmt.Sprintf("This shop carries nothing called «%s» in any name or "+
				"kind, so the honest answer is not_found — and never the nearest "+
				"thing that shares a word.", a.query),
			item:       item,
			wantStatus: dto.StatusNotFound,
		}
		if shelf.carries(a.trap) {
			c.item.Synonyms = []string{a.trap}
			c.why += fmt.Sprintf(" The synonym «%s» is stocked, so a matcher that "+
				"lets a synonym answer alone would hand over all of it.", a.trap)
			c.minSubstitutes = 1
		}
		t.Run(c.id, c.run)
	}
	if absent == 0 {
		t.Log("this shop carries everything on the absent list; no empty-answer case could be built")
	}

	// A synonym-only hit is a substitute, not a match.
	for _, s := range synonymTraps {
		if shelf.carries(s.alternative) || dto.HasKindAlias(s.alternative) {
			continue
		}
		kind := ""
		for _, k := range shelf.kinds {
			if strings.Contains(strings.ToLower(k.Kind), s.kindFragment) && k.Stock >= 3 {
				kind = k.Kind
				break
			}
		}
		if kind == "" {
			continue
		}
		c := matchCase{
			id: "T1-C/synonym-is-a-substitute/" + s.alternative,
			why: fmt.Sprintf("«%s» appears nowhere in this shop's text and «%s» is "+
				"stocked. The position reads not_found with the %s offered as "+
				"substitutes: the catalogue does not know the two are one thing, "+
				"and pretending it does would loosen the matcher for every request.",
				s.alternative, kind, kind),
			item: dto.SearchItem{
				Query:    s.alternative,
				Synonyms: []string{kind},
				Role:     dto.RoleCore,
			},
			wantStatus:     dto.StatusNotFound,
			minSubstitutes: 1,
		}
		t.Run(c.id, c.run)
		break // one is the property; four are the same property four times
	}
}

// TestTier1Regression pins what a shelf must answer: its own kinds, each
// with only that kind, and every modifier respected.
func TestTier1Regression(t *testing.T) {
	shelf := theShelf(t)

	// The most stocked kinds have to answer plainly and completely.
	for _, kind := range shelf.topKinds(8, 5) {
		c := matchCase{
			id: "T1-R/kind/" + kind,
			why: fmt.Sprintf("The shop stocks %d of «%s». A request for the kind by "+
				"its own name has to find them, whatever language the box is "+
				"printed in, and find nothing that is not one.",
				shelf.stockOf(kind), kind),
			item:              dto.SearchItem{Query: kind, Role: dto.RoleCore},
			wantStatus:        dto.StatusFound,
			everyMatchAnswers: kind,
			minMatches:        min(searchLimit, shelf.stockOf(kind)) / 2,
		}
		t.Run(c.id, c.run)
	}

	// The modifier selects and excludes. For each head with two kinds on the
	// shelf, asking for one must not return the other.
	for _, pair := range shelf.siblingPairs() {
		for _, k := range [][2]string{{pair[0], pair[1]}, {pair[1], pair[0]}} {
			ask, other := k[0], k[1]
			c := matchCase{
				id: "T1-R/modifier/" + ask,
				why: fmt.Sprintf("«%s» and «%s» share a head and differ in what "+
					"they are for. A matcher that lets the head carry the request "+
					"answers one with the other, and the buyer discovers the "+
					"substitution at home.", ask, other),
				item:              dto.SearchItem{Query: ask, Role: dto.RoleCore},
				wantStatus:        dto.StatusFound,
				everyMatchAnswers: ask,
				noMatchConflicts:  ask,
				minMatches:        1,
			}
			t.Run(c.id, c.run)
		}
	}

	// Words that share a stem and not a meaning.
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
		c := matchCase{
			id: "T1-R/stem/" + trap.query,
			why: fmt.Sprintf("«%s» and «%s…» share a stem in Russian and this shop "+
				"stocks both. Stemming too eagerly answers the one with the other.",
				trap.query, trap.forbiddenKind),
			item:                dto.SearchItem{Query: trap.query, Role: dto.RoleCore},
			noMatchKindContains: trap.forbiddenKind,
		}
		t.Run(c.id, c.run)
	}

	// The rules hold in every branch, not only the one the shelf was read for.
	// Another shop is graded by status alone, because its products are known
	// here only by name.
	if other := otherShopCode(t); other != "" {
		for _, kind := range shelf.topKinds(2, 5) {
			c := matchCase{
				id:         "T1-R/other-branch/" + kind,
				why:        "A rule that only holds in one shop does not hold at all.",
				item:       dto.SearchItem{Query: kind, Role: dto.RoleCore},
				source:     other,
				wantStatus: dto.StatusFound,
				minMatches: 1,
			}
			t.Run(c.id, c.run)
		}
	}
}
