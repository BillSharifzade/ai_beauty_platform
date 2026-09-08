package planner

import (
	"beauty-ai/internal/dto"
	"strings"
)

// Choosing a shade for somebody nobody has seen.
//
// The prompt has forbidden tinted products in a gift since the day gifts were
// added, and it was forbidden in one clause at the end of a paragraph: "не
// клади сыворотки с активами и тональные средства". Asked for "подарок маме за
// 2000 сомони" the assistant assembled помада, тушь and тональный крем — three
// positions chosen by a face nobody in this conversation has looked at.
//
// Two things were wrong, and only one of them was the wording. Помада was never
// actually banned: the paragraph named тональные средства and stopped, so the
// model was following the rule as written when it put a lipstick in a gift. The
// prompt now names the whole family, which fixes that half.
//
// The other half is why this file exists. This package already knows what a
// list in a prompt is worth — refinementFor and dropCategories are both here
// because the model kept ignoring a rule stated politely, and both carry the
// same note: a rule that is ours to enforce gets enforced rather than
// requested. A shade guessed from a chat window is ours. So the ban is checked
// after the model has answered, where it holds whatever the model decided.

// giftWords say this basket is for somebody who is not in the conversation.
//
// Matched as prefixes: "подар" carries подарок, подарить, подарочный and
// подарком, which is every form that turns up in a goal.
var giftWords = []string{
	"подар", "в подарок", "имениннику", "на день рождения", "на 8 марта",

	// Tajik. A buyer writing in Tajik gets the same protection as one writing
	// in Russian, and the goal comes back in their language now that the
	// prompt mirrors it.
	"тӯҳфа", "туҳфа", "тухфа", "совға", "тақдим",
}

// shadeStems are the products chosen by matching them to a face.
//
// Prefix-matched against a single word of the query, the way reactionStems are,
// because Russian inflects and "помады" has to count as "помада". Whole-word
// matching also keeps a stem from firing inside an unrelated word, which is the
// failure the exact list below exists to avoid.
var shadeStems = []string{
	"тональн", "пудр", "консилер", "корректор", "помад", "тушь", "туши",
	"румян", "хайлайтер", "бронзер", "тинт", "подводк", "карандаш",
	"бб-крем", "сс-крем",
}

// shadeExact are words too short to prefix-match safely.
var shadeExact = map[string]bool{
	"тени": true, "теней": true, "тень": true,
}

// shadePhrases are the ones where the head noun alone is innocent. Лак для
// волос and блеск для волос are not chosen by shade; лак для ногтей and блеск
// для губ are, and they share their first word.
var shadePhrases = []string{
	"блеск для губ", "лак для ногтей", "тени для век", "карандаш для губ",
	"карандаш для глаз", "карандаш для бровей",
}

// neutralGifts are what a gift falls back to when everything in it was tinted.
//
// The same three the prompt names, in the same order, and for the same reason:
// they are good on their own and none of them needs a shade, a skin type or a
// measurement. Written here rather than asked for a second time because the
// alternative is an empty list, and an empty list in answer to "подарок маме" is
// the assistant refusing to serve — which the prompt says in as many words.
//
// This is not the assistant choosing a product: the catalogue still decides
// what a "крем для рук" is. It is choosing a kind, from a fixed list, when the
// model has just proved it would rather guess a shade.
var neutralGifts = []string{"крем для рук", "парфюмерная вода", "бальзам для губ"}

// IsGift reports whether a finished plan is buying for somebody else.
//
// Exported for the picking pass, which has to answer the same question about
// money that this file answers about shades. A gift is the one list where the
// sum named is a target rather than a ceiling — nobody sets aside a thousand
// сомони for a present and wants three hundred spent — and service/budget.go
// cannot tell a present from a shopping list on its own.
//
// It is given the goal and the note rather than the conversation, because by the
// time a list is being priced the messages are gone: what travels into the
// approval is the stored plan. Both are the model's own words in the buyer's
// language, and dropGiftShades has already run against the full conversation by
// then — so a plan that is a gift almost always says so in its goal. When the
// goal has drifted («Уход для мамы») this reads false and the budget goes back
// to being a ceiling, which is the safe direction to be wrong in.
func IsGift(goal, note string) bool { return isGift(goal, note) }

// isGift reports whether this turn is buying for somebody else.
//
// Both the goal and everything the buyer has said are read. The goal alone is
// the model's summary and can drift ("Уход для мамы"); the buyer's own words
// are what actually said подарок, and by the turn the basket is assembled they
// may be several messages back.
func isGift(goal, said string) bool {
	haystack := strings.ToLower(goal + "\n" + said)
	for _, word := range giftWords {
		if strings.Contains(haystack, word) {
			return true
		}
	}
	return false
}

// chosenByShade reports whether this position is picked by matching it to a
// face.
func chosenByShade(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}

	for _, phrase := range shadePhrases {
		if strings.Contains(q, phrase) {
			return true
		}
	}

	for _, word := range splitQueryWords(q) {
		if shadeExact[word] {
			return true
		}
		for _, stem := range shadeStems {
			if strings.HasPrefix(word, stem) {
				return true
			}
		}
	}
	return false
}

// splitQueryWords cuts a query on anything that is not a letter or a hyphen, so
// "бб-крем" survives as one word and "помада, красная" becomes two.
func splitQueryWords(q string) []string {
	return strings.FieldsFunc(q, func(r rune) bool {
		return !isQueryLetter(r)
	})
}

func isQueryLetter(r rune) bool {
	switch {
	case r >= 'а' && r <= 'я', r >= 'a' && r <= 'z', r == 'ё', r == '-':
		return true
	}
	return false
}

// giftNote is what the buyer is told when a tinted position was removed.
//
// Said rather than swallowed. dropCategories is silent because it removes a
// shelf name the buyer never asked for by name; this removes something they may
// be sitting there expecting to see, and a gift basket that quietly lost its
// lipstick reads as the shop not having one. The sentence also carries the
// alternative, because "нельзя" on its own is not a consultation.
const giftNoteRU = "Оттеночное в подарок класть не стал: тональный, помаду и " +
	"тушь выбирают по лицу, а оттенка получателя из переписки не видно — " +
	"вслепую это лотерея. Взял то, что подойдёт при любом тоне кожи. Если " +
	"хочется именно декоративную косметику, оттенок лучше выбрать самому " +
	"получателю — или взять подарочный сертификат."

// giftNoteTG is the same sentence for a buyer writing in Tajik.
//
// The prompt mirrors the buyer's language now, so the model's own note comes
// back in Tajik — and appending a Russian paragraph to it would undo exactly
// the thing that was just added.
const giftNoteTG = "Маводи ранга ба сифати тӯҳфа нагирифтам: тонал, лаб ва " +
	"мижгон аз рӯи ранги рӯй интихоб мешаванд, ранги гирандаро аз мукотиба " +
	"дидан мумкин нест. Он чизеро гирифтам, ки ба ҳар ранги пӯст мувофиқ " +
	"аст. Агар маҳз косметикаи ороишӣ лозим бошад, рангро худи гиранда " +
	"интихоб кунад — ё сертификати тӯҳфавӣ гиред."

// tajikLetters appear in Tajik and not in Russian. Their presence in what the
// buyer wrote is the cheapest reliable signal of which language the reply is
// in, and it is only ever used to pick between two fixed sentences.
const tajikLetters = "ғӣқӯҳҷҒӢҚӮҲҶ"

func writtenInTajik(text string) bool {
	return strings.ContainsAny(text, tajikLetters)
}

// dropGiftShades removes tinted positions from a gift and says so.
//
// Returns the kept items and the sentence to add to the note, empty when
// nothing was removed. The caller appends rather than this function editing the
// plan, so a plan that never contained a tinted position is byte-for-byte what
// it was.
func dropGiftShades(items []dto.SearchItem, goal, said string) ([]dto.SearchItem, string) {
	if len(items) == 0 || !isGift(goal, said) {
		return items, ""
	}

	kept := make([]dto.SearchItem, 0, len(items))
	dropped := 0
	for _, item := range items {
		if chosenByShade(item.Query) {
			dropped++
			continue
		}
		kept = append(kept, item)
	}

	if dropped == 0 {
		return items, ""
	}

	// Everything in the basket was tinted. Handing back nothing would turn a
	// rule about shades into a refusal to serve, so the neutral positions the
	// prompt already names take their place.
	if len(kept) == 0 {
		for _, query := range neutralGifts {
			kept = append(kept, dto.SearchItem{
				Query:  query,
				Qty:    1,
				Unit:   "шт",
				Role:   dto.RoleCore,
				Domain: "cosmetics",
			})
			if len(kept) == 2 {
				break
			}
		}
	}

	if writtenInTajik(said) {
		return kept, giftNoteTG
	}
	return kept, giftNoteRU
}
