package dto

import (
	"sort"
	"strings"
)

// Words a buyer uses for a kind the shop files under another word.
//
// A shop's vocabulary is its own. The retailer files a hundred and sixty
// bottles under «парфюм» and two under «духи», and a buyer who asks for духи —
// the ordinary word — was answered off those two: "свежих духов сейчас не
// вижу" over a shelf holding sixty-three fresh ones. No stemmer bridges
// «дух» and «парфюм», and no catalogue will ever spell every word its buyers
// use.
//
// So the bridge is written down, once, as language rather than as catalogue:
// this list says nothing about what any shop stocks, only which Russian words
// name the same kind of thing. Every retrieval path expands a request through
// it — the search, the cart's candidates, the consultation's shelf — so the
// three cannot disagree about what a word means. A word is expanded, never
// replaced: «духи» still matches a product filed as духи first.
//
// Deliberately short. An alias here turns a not_found into a found, and the
// honest answer to a word the shop has no product for is still not_found:
// only pairs that are the same thing to anybody who shops are listed.
var kindAliases = map[string][]string{
	// Perfume, in every form it is sold and asked for.
	"духи":             {"парфюм", "парфюмерная вода", "туалетная вода", "парфюмерия"},
	"парфюм":           {"духи", "парфюмерная вода", "туалетная вода", "парфюмерия"},
	"парфюмерная вода": {"парфюм", "духи", "парфюмерия"},
	"туалетная вода":   {"парфюм", "духи", "парфюмерия"},
	"аромат":           {"парфюм", "духи", "парфюмерная вода"},

	// The same product under the trade's word and the buyer's.
	"тоник":               {"тонер"},
	"тонер":               {"тоник"},
	"серум":               {"сыворотка"},
	"сыворотка":           {"серум"},
	"маскара":             {"тушь"},
	"тушь":                {"маскара"},
	"тоналка":             {"тональный крем", "тональная основа"},
	"тональный крем":      {"тональная основа", "тональный флюид"},
	"дезодорант":          {"антиперспирант"},
	"антиперспирант":      {"дезодорант"},
	"мицеллярка":          {"мицеллярная вода"},
	"мицеллярная вода":    {"мицеллярка"},
	"бальзам для волос":   {"кондиционер"},
	"кондиционер":         {"бальзам для волос"},
	"солнцезащитный крем": {"spf-средства", "крем солнцезащитный"},
	"spf":                 {"солнцезащитный крем", "spf-средства"},
}

// KindAliases returns the other words for whatever kinds the text names, for
// a request to be looked up under as well as under its own words. Empty when
// the text names nothing this list knows.
//
// Matched on whole words and on the longest phrases first, so «туалетная
// вода» is read as perfume and not as water.
func KindAliases(text string) []string {
	t := " " + strings.ToLower(strings.TrimSpace(text)) + " "
	if strings.TrimSpace(t) == "" {
		return nil
	}

	seen := map[string]bool{}
	var out []string
	for word, aliases := range kindAliases {
		if !strings.Contains(t, " "+word+" ") && !strings.Contains(t, " "+word+",") {
			continue
		}
		for _, a := range aliases {
			if !seen[a] && !strings.Contains(t, " "+a+" ") {
				seen[a] = true
				out = append(out, a)
			}
		}
	}
	sort.Strings(out)
	return out
}

// HasKindAlias reports whether the word is one this list would expand — for
// an eval that must not build a "synonym-only hit" case out of a word the
// system already understands.
func HasKindAlias(word string) bool {
	_, ok := kindAliases[strings.ToLower(strings.TrimSpace(word))]
	return ok
}
