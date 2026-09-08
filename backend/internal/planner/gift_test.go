package planner

import (
	"beauty-ai/internal/dto"
	"strconv"
	"strings"
	"testing"
)

// The case this file exists for.
//
// "Подарок маме за 2000 сомони" came back with помада, тушь and тональный крем:
// three products chosen by a face nobody in the conversation had seen. The
// prompt forbade one of the three at the time and now forbids all of them, but
// a prompt is a request. These are the checks that hold when the request is
// ignored.

func queriesOf(items []dto.SearchItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Query)
	}
	return out
}

func contains(items []dto.SearchItem, query string) bool {
	for _, item := range items {
		if strings.EqualFold(item.Query, query) {
			return true
		}
	}
	return false
}

func TestGiftDropsEveryTintedPosition(t *testing.T) {
	items := []dto.SearchItem{
		{Query: "помада", Qty: 1, Unit: "шт"},
		{Query: "тушь для ресниц", Qty: 1, Unit: "шт"},
		{Query: "тональный крем", Qty: 1, Unit: "шт"},
	}

	kept, note := dropGiftShades(items, "Подарок маме", "подарок маме за 2000 сомони")

	for _, banned := range []string{"помада", "тушь для ресниц", "тональный крем"} {
		if contains(kept, banned) {
			t.Errorf("a gift still contains %q: %v", banned, queriesOf(kept))
		}
	}

	// The whole basket was tinted, and handing back nothing would turn a rule
	// about shades into a refusal to serve somebody buying their mother a
	// present.
	if len(kept) == 0 {
		t.Fatal("a gift was emptied instead of being replaced with neutral positions")
	}
	for _, item := range kept {
		if chosenByShade(item.Query) {
			t.Errorf("replacement %q is itself chosen by shade", item.Query)
		}
		if item.Qty <= 0 || item.Unit == "" {
			t.Errorf("replacement %q has no amount: %v %v", item.Query, item.Qty, item.Unit)
		}
	}

	// Silence here would read as the shop simply not stocking a lipstick.
	if note == "" {
		t.Error("nothing was said about why the tinted products are missing")
	}
	if !strings.Contains(note, "оттен") {
		t.Errorf("the note does not explain the shade problem: %q", note)
	}
}

func TestGiftKeepsWhatIsNotTinted(t *testing.T) {
	items := []dto.SearchItem{
		{Query: "крем для рук", Qty: 1, Unit: "шт"},
		{Query: "тональный крем", Qty: 1, Unit: "шт"},
		{Query: "парфюмерная вода", Qty: 1, Unit: "шт"},
	}

	kept, note := dropGiftShades(items, "Подарок маме", "подарок маме")

	if contains(kept, "тональный крем") {
		t.Errorf("тональный крем survived a gift: %v", queriesOf(kept))
	}
	if !contains(kept, "крем для рук") || !contains(kept, "парфюмерная вода") {
		t.Errorf("a safe position was dropped along with the tinted one: %v", queriesOf(kept))
	}
	// Something survived, so nothing is substituted: a shorter honest list.
	if len(kept) != 2 {
		t.Errorf("expected the two safe positions, got %v", queriesOf(kept))
	}
	if note == "" {
		t.Error("a tinted position was removed and the buyer was not told")
	}
}

// Buying decorative cosmetics for yourself is not the same problem: the shade
// is yours to pick and the assistant is allowed to ask which one. Only a gift
// is a shade guessed for somebody who is not in the conversation.
func TestBuyingForYourselfIsUntouched(t *testing.T) {
	items := []dto.SearchItem{
		{Query: "помада", Qty: 1, Unit: "шт"},
		{Query: "тональный крем", Qty: 1, Unit: "шт"},
	}

	kept, note := dropGiftShades(items, "Декоративная косметика", "хочу помаду и тональный крем")

	if len(kept) != 2 {
		t.Errorf("a purchase for oneself was rewritten: %v", queriesOf(kept))
	}
	if note != "" {
		t.Errorf("a purchase for oneself was explained away: %q", note)
	}
}

func TestGiftInTajikIsAnsweredInTajik(t *testing.T) {
	items := []dto.SearchItem{{Query: "помада", Qty: 1, Unit: "шт"}}

	_, note := dropGiftShades(items, "Тӯҳфа", "ба модарам тӯҳфа мехоҳам")

	if note == "" {
		t.Fatal("a Tajik gift got no explanation at all")
	}
	if note == giftNoteRU {
		t.Error("a buyer writing in Tajik was answered in Russian")
	}
	if !strings.ContainsAny(note, tajikLetters) {
		t.Errorf("the note is not in Tajik: %q", note)
	}
}

// The half of the rule that is easy to get wrong. Over-matching here empties
// baskets that were fine: лак для волос and бальзам для губ are not chosen by
// shade, and they share their first word with things that are.
func TestChosenByShade(t *testing.T) {
	tinted := []string{
		"тональный крем", "тональная основа", "помада", "помаду",
		"тушь", "тушь для ресниц", "консилер", "пудра", "румяна",
		"тени для век", "тени", "хайлайтер", "блеск для губ",
		"лак для ногтей", "карандаш для губ", "подводка для глаз",
		"бб-крем",
	}
	for _, query := range tinted {
		if !chosenByShade(query) {
			t.Errorf("%q is chosen by shade and was not caught", query)
		}
	}

	safe := []string{
		"крем для рук", "крем для лица", "бальзам для губ", "шампунь",
		"лак для волос", "парфюмерная вода", "тоник", "сыворотка",
		"гель для умывания", "тканевая маска", "крем для тела",
		"мицеллярная вода", "кондиционер", "скраб",
	}
	for _, query := range safe {
		if chosenByShade(query) {
			t.Errorf("%q is not chosen by shade and was dropped anyway", query)
		}
	}
}

func TestIsGift(t *testing.T) {
	gifts := [][2]string{
		{"Подарок маме", ""},
		{"", "хочу подарить сестре что-нибудь"},
		{"Духи в подарок", ""},
		{"", "ба модарам тӯҳфа"},
		{"Набор коллеге на день рождения", ""},
	}
	for _, c := range gifts {
		if !isGift(c[0], c[1]) {
			t.Errorf("not recognised as a gift: goal=%q said=%q", c[0], c[1])
		}
	}

	own := [][2]string{
		{"Уход за жирной кожей", "кожа жирная, чем умываться"},
		{"Декоративная косметика", "нужна помада"},
	}
	for _, c := range own {
		if isGift(c[0], c[1]) {
			t.Errorf("wrongly read as a gift: goal=%q said=%q", c[0], c[1])
		}
	}
}

// planFingerprint has a documented history of being one rule short, and every
// time it was, a fix looked like it had simply not worked: the cache kept
// serving a plan built under the old rules. The gift rules rewrite items, so
// leaving them out would keep serving the basket with the помада in it.
//
// Checked by recomputing the fingerprint without them and insisting the real
// one differs — which fails the moment somebody deletes those lines from
// cache.go.
func TestPlanFingerprintCoversTheGiftRules(t *testing.T) {
	withoutGift := fingerprintOf(
		systemPrompt,
		strconv.Itoa(validationVersion),
		sortedKeys(categoryWords),
		sortedKeys(notGoods),
		strings.Join(categoryPrefixes, "\x00"),
		sortedKeys(unitAliases),
		patterns(allowedTopics),
		patterns(bannedTopics),
	)

	if planFingerprint == withoutGift {
		t.Error("the gift rules are not part of planFingerprint: " +
			"a change to them will not invalidate anything already cached")
	}
}

// The prompt is hashed too, so editing it invalidates every cached plan on its
// own. This is the check that the const being hashed is the const that was
// edited.
func TestPlanFingerprintCoversThePrompt(t *testing.T) {
	if !strings.Contains(systemPrompt, "ОТТЕНОЧНОЙ ПОЗИЦИИ") {
		t.Fatal("the gift shade ban is not in the prompt")
	}
	if !strings.Contains(systemPrompt, "ЧЕК-ЛИСТ ПЕРЕД СБОРКОЙ") {
		t.Fatal("the slot checklist is not in the prompt")
	}
	if fingerprintOf(systemPrompt) == fingerprintOf(systemPrompt+" ") {
		t.Error("fingerprintOf does not distinguish two different prompts")
	}
}
