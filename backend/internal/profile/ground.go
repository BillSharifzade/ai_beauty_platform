package profile

import (
	"strings"
	"unicode"
)

// What the source text does not say, the card may not say either.
//
// The model was told not to invent and did anyway: «IMAGIC Mix&Blend
// Duraline», a liquid that turns eyeshadow into eyeliner, came back as a
// hydrophilic oil with jojoba, soy, sesame and shea in it, confidence 0.9.
// Nothing in the name, the shop's kind or the description says oil, or
// jojoba, or cleansing. A card can be checked against the text it was read
// from, and that check is the last word on the actives and on how much the
// rest of the card is worth.

// minGroundedText is how much source text there has to be before its
// silence about the card's kind counts against the card. A name alone says
// little; a paragraph that never mentions the kind says a lot.
const minGroundedText = 80

// developerWords are hair-dye developers, bleaches and perms — «эмульсия»
// or «крем» to the shop and to the model, peroxide to the person who would
// put them on. Not a step of anything. Narrow on purpose: «оксид» is zinc
// oxide in every mineral sunscreen and «осветл» is what a vitamin C serum
// does to pigmentation, and a first version with both in it took the serum
// step away from a hundred cards.
var developerWords = []string{
	"окисля", "оксиген", "крем-краск", "краска для волос", "красящ",
	"developer", "oxidiz", "oxidant", "oxycream", "oxy cream", "bleach", "perm ",
}

// Ground keeps only the actives the source text names and demotes a card
// whose kind the text never mentions. Returns whether anything changed.
func Ground(c *Card, r Raw) bool {
	text := strings.ToLower(r.Name + " " + r.ProductType + " " + r.Description + " " + r.Ingredients)
	text = strings.ReplaceAll(text, "ё", "е")
	changed := false

	if c.Step != StepNone {
		for _, w := range developerWords {
			if strings.Contains(text, w) && !facesIn(strings.ToLower(r.Name)) {
				c.Step = StepNone
				c.Domain = "haircare"
				c.Area = "hair"
				changed = true
				break
			}
		}
	}

	kept := make([]Active, 0, len(c.Actives))
	for _, a := range c.Actives {
		if mentioned(text, a.RU) || mentioned(text, a.INCI) {
			kept = append(kept, a)
		} else {
			changed = true
		}
	}
	c.Actives = kept

	// The kind: any stem of it in the text is enough («пенка для умывания»
	// is grounded by «пенка» or by «умыван»). English names ground Russian
	// kinds badly, so a short text is given the benefit of the doubt.
	if c.Kind != "" && len([]rune(r.Description)) >= minGroundedText {
		grounded := false
		for _, w := range strings.Fields(strings.ReplaceAll(strings.ToLower(c.Kind), "ё", "е")) {
			if stem := stemOf(w); stem != "" && strings.Contains(text, stem) {
				grounded = true
				break
			}
		}
		if !grounded && !kindInEnglish(text, c.Kind) && c.Confidence > 0.2 {
			c.Confidence = 0.2
			changed = true
		}
	}
	return changed
}

// mentioned reports whether a name is in the text by its stem: the first
// five letters of its first long word, which survives Russian endings and
// the plural of an INCI name.
func mentioned(text, name string) bool {
	name = strings.ReplaceAll(strings.ToLower(name), "ё", "е")
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if stem := stemOf(w); stem != "" && strings.Contains(text, stem) {
			return true
		}
	}
	return false
}

// stemOf is the first five letters of a word of at least four; shorter
// words («для», «oil») are too common to ground anything.
func stemOf(w string) string {
	r := []rune(w)
	if len(r) < 4 {
		return ""
	}
	if len(r) > 5 {
		r = r[:5]
	}
	return string(r)
}

// kindInEnglish grounds a Russian kind by its English name in the text, for
// the catalogue's many Latin names.
func kindInEnglish(text, kind string) bool {
	english := map[string][]string{
		"гель для умывания":    {"cleansing gel", "gel cleanser", "face wash", "wash"},
		"пенка для умывания":   {"cleansing foam", "foam cleanser", "foaming", "foam"},
		"мусс для умывания":    {"mousse", "foam"},
		"гидрофильное масло":   {"cleansing oil", "cleansing balm"},
		"гидрофильный бальзам": {"cleansing balm"},
		"мицеллярная вода":     {"micellar"},
		"тоник":                {"toner", "tonic"},
		"тонер":                {"toner", "tonic"},
		"лосьон":               {"lotion"},
		"мист":                 {"mist"},
		"эссенция":             {"essence"},
		"сыворотка":            {"serum"},
		"ампула":               {"ampoule", "ampule"},
		"эмульсия":             {"emulsion"},
		"концентрат":           {"concentrate", "booster"},
		"крем":                 {"cream", "creme", "moisturi"},
		"гель-крем":            {"gel cream", "gel-cream", "cream"},
		"флюид":                {"fluid"},
		"масло":                {"oil"},
		"бальзам":              {"balm", "conditioner"},
		"маска":                {"mask"},
		"тканевая маска":       {"mask"},
		"пилинг":               {"peel"},
		"скраб":                {"scrub"},
		"пады":                 {"pad"},
		"патчи":                {"patch"},
		"солнцезащитный крем":  {"sun", "spf", "uv"},
		"солнцезащитный стик":  {"sun stick", "spf"},
		"шампунь":              {"shampoo"},
		"сухой шампунь":        {"dry shampoo"},
		"кондиционер":          {"conditioner"},
		"гель для душа":        {"shower gel", "body wash"},
		"лосьон для тела":      {"body lotion"},
		"молочко":              {"milk"},
		"баттер":               {"butter"},
		"мыло":                 {"soap"},
		"лак":                  {"spray", "hairspray"},
		"воск":                 {"wax"},
		"спрей":                {"spray", "mist"},
	}
	for _, w := range english[strings.ToLower(kind)] {
		if strings.Contains(text, w) {
			return true
		}
	}
	return false
}
