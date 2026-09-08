package service

import (
	"beauty-ai/internal/dto"
	"context"
	"strconv"
	"strings"
	"unicode"

	"go.uber.org/zap"
)

// Unmet demand, in the buyer's own words.
//
// The counting half of this already existed: every position the catalogue
// could not answer has been upserted into search_misses since the first
// migration, per shop, with a hit count and two dates. What that table could
// not tell a purchaser is what the request actually sounded like — and the
// phrasing is most of the decision. «Крем для лица», 20 раз is a shelf; «крем
// для лица для чувствительной кожи, без отдушки», 20 раз is an order.
//
// So this file carries the words to the place the count is already written.
// Nothing here decides anything; it only stops the evidence being thrown away
// between the handler that received the sentence and the goroutine that
// records the miss.

// shopperWordsKey carries the sentence a shopper typed down to the search.
//
// The context rather than the request struct, and that is a deliberate choice
// with a cost. The chat turn assembles its dto.SearchRequest deep inside the
// session flow, several calls below the handler that owns the raw message, and
// threading a field through would have meant editing every one of those
// signatures to carry a value that no search decision may ever read. The
// context is exactly the shape of that: request-scoped, ambient, and ignorable.
//
// It is read in one place (recordMiss) and never influences an answer. A miss
// with no phrasing attached is still a miss, so a caller that does not set it —
// the machine-facing /search, an eval, a test — loses nothing but the example.
type shopperWordsKey struct{}

// WithShopperWords remembers what the buyer typed, for the miss report only.
func WithShopperWords(ctx context.Context, words string) context.Context {
	words = strings.TrimSpace(words)
	if words == "" {
		return ctx
	}
	return context.WithValue(ctx, shopperWordsKey{}, words)
}

func shopperWords(ctx context.Context) string {
	words, _ := ctx.Value(shopperWordsKey{}).(string)
	return words
}

// maxExampleLen bounds one stored phrasing.
//
// Long enough for the sentences people actually write to a shop assistant, and
// short enough that a pasted paragraph cannot make the report unreadable or
// the row unbounded.
const maxExampleLen = 200

// maxTermLen bounds a grouping key. A term longer than this is a sentence that
// failed to reduce to a thing, and it groups with nothing.
const maxTermLen = 120

// maxAttributes caps the wishes accumulated against one term. These are
// enumerated values — five skin types, a handful of domains — so the ceiling
// only ever catches a shop that invents new domain names.
const maxAttributes = 8

// normaliseTerm is the grouping key: one row per thing a shop was asked for.
//
// Case and spacing were the only things separating «Мицеллярная вода» from
// «мицеллярная  вода» in the primary key, which is how one shelf gap turned
// into three rows a purchaser had to add up by eye.
func normaliseTerm(term string) string {
	term = strings.ToLower(strings.TrimSpace(term))
	term = strings.Join(strings.Fields(term), " ")
	term = strings.TrimRight(term, " .!?,;:")
	if len(term) > maxTermLen {
		return ""
	}
	return term
}

// buyingWords are the openings that make a sentence a request for goods.
//
// The gate is an allow-list rather than a block-list, and that asymmetry is
// the point. This report exists to tell a purchaser what to order; a question
// about a composition or about what sells best is not an order, and a
// block-list would let every unanticipated phrasing through as one. Missing a
// real request costs one uncounted row in a table that already counts the same
// request whenever it reaches the catalogue as a position. Admitting a
// question costs the report its meaning.
var buyingWords = []string{
	"есть ли", "есть у вас", "у вас есть", "имеется ли", "нет ли",
	"продаёте", "продаете", "продаётся", "продается", "в наличии",
	"нужен", "нужна", "нужно", "нужны", "ищу", "хочу купить", "хочу взять",
	"подберите", "подбери", "покажите", "покажи", "дайте",
	"купить", "закажу", "заказать",
}

// asksForGoods reports whether a sentence is asking the shop for a product.
func asksForGoods(text string) bool {
	t := strings.ToLower(text)
	for _, word := range buyingWords {
		if strings.Contains(t, word) {
			return true
		}
	}
	return false
}

// compositionWords mark a question about what is inside a product.
//
// Deliberately a stem list: Russian inflects «состав» eight ways and «состава»
// is the commonest of them.
var compositionWords = []string{
	"состав", "ингредиент", "inci", "инци",
	"из чего", "что входит", "что там внутри", "чем сделан",
}

// asksAboutComposition reports whether a sentence is asking what is in a
// product rather than for a product.
//
// It subtracts from the demand report, and only from it. «Нужен полный состав
// этого крема» trips every gate asksForGoods has — «нужен» is right there —
// and lands in search_misses as a shelf gap named «полный состав этого крема»,
// which is not a thing any supplier sells. That row is worse than no row: the
// report exists so a purchaser can read it and order, and a line nobody can
// order against costs them the trust they had in the other lines.
//
// The gap it describes is real and it is a different gap: nobody has typed the
// label into products.ingredients yet. That belongs to the catalogue screen,
// which shows exactly which products are missing one, and mixing the two would
// leave both unreadable — a purchasing list padded with content work, and
// content work buried in a purchasing list.
func asksAboutComposition(text string) bool {
	t := strings.ToLower(text)
	for _, word := range compositionWords {
		if strings.Contains(t, word) {
			return true
		}
	}
	return false
}

// leadIns are the ways a request for goods is wrapped before it names one.
//
// Stripped so the row groups by the thing rather than by the politeness around
// it: «а есть ли у вас мицеллярная вода?» and «нужна мицеллярная вода» are one
// gap on one shelf, and a report that lists them separately has already lost
// the count it exists to give.
var leadIns = []string{
	"скажите пожалуйста", "подскажите пожалуйста", "подскажите", "скажите",
	"здравствуйте", "добрый день", "привет",
	"а есть ли у вас", "есть ли у вас", "а есть у вас", "есть у вас",
	"а у вас есть", "у вас есть", "а нет ли у вас", "нет ли у вас",
	"имеется ли у вас", "имеется ли", "есть ли", "нет ли",
	"вы продаёте", "вы продаете", "продаёте ли", "продаете ли",
	"есть в наличии", "в наличии есть", "в наличии",
	"мне нужен", "мне нужна", "мне нужно", "мне нужны",
	"нужен", "нужна", "нужно", "нужны",
	"я ищу", "ищу", "хочу купить", "хочу взять", "хочу",
	"подберите мне", "подбери мне", "подберите", "подбери",
	"покажите мне", "покажи мне", "покажите", "покажи",
	"посоветуйте", "посоветуй", "дайте", "купить",
	"а", "и",
}

// demandSubject reduces a whole sentence to the thing it asks for.
//
// It only ever strips from the front, and only phrases from the list above.
// Anything it does not recognise survives verbatim: a row keyed on a whole
// sentence is a worse grouping than one keyed on a noun phrase, but it is
// still true, and guessing at the middle of a sentence would produce rows that
// are neither.
func demandSubject(text string) string {
	s := strings.ToLower(strings.TrimSpace(text))
	s = strings.Map(func(r rune) rune {
		if r == '?' || r == '!' || r == ',' || r == ';' {
			return ' '
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")

	// Repeatedly, because the wrappers stack: "здравствуйте, а есть ли у вас…".
	for stripped := true; stripped; {
		stripped = false
		for _, lead := range leadIns {
			if s == lead {
				return ""
			}
			if strings.HasPrefix(s, lead+" ") {
				s = strings.TrimSpace(s[len(lead)+1:])
				stripped = true
				break
			}
		}
	}

	// A residue of one short word — "это", "такое" — names nothing orderable.
	if len([]rune(s)) < 4 {
		return ""
	}
	if !strings.ContainsFunc(s, unicode.IsLetter) {
		return ""
	}
	return normaliseTerm(s)
}

// skinTypeRU names a skin type the way the report shows it.
//
// Translated at the point it is stored rather than at the point it is read,
// because the stored value is what a purchaser deduplicates by eye: two rows
// reading "sensitive" and "чувствительная кожа" for the same shelf are the
// same gap counted twice.
var skinTypeRU = map[string]string{
	"oily":        "жирная кожа",
	"dry":         "сухая кожа",
	"combination": "комбинированная кожа",
	"normal":      "нормальная кожа",
	"sensitive":   "чувствительная кожа",
}

// itemAttributes is what the planner managed to pin down about the request
// beyond its name: whose skin it is for, which smell was asked for, and which
// shelf of the world it belongs to. Everything else the buyer wished for — a
// price ceiling, a brand — is unstructured and stays in the example phrasing,
// which is exactly why the examples are stored at all.
//
// The fragrance joins the list the day it becomes a field rather than a wish
// buried in a phrase. "Парфюмерная вода / свежие, 12 запросов" tells a
// purchaser what to order; twelve rows of raw phrasing do not.
func itemAttributes(item dto.SearchItem) []string {
	attrs := make([]string, 0, 3)
	if ru, ok := skinTypeRU[item.SkinType]; ok {
		attrs = append(attrs, ru)
	}
	if fragrance := dto.NormaliseFragrance(item.Fragrance); fragrance != "" {
		attrs = append(attrs, fragrance)
	}
	if domain := strings.TrimSpace(item.Domain); domain != "" {
		attrs = append(attrs, domain)
	}
	return attrs
}

// clipExample trims a phrasing to what a report row can show.
func clipExample(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > maxExampleLen {
		return strings.TrimSpace(string(runes[:maxExampleLen])) + "…"
	}
	return text
}

// recordDemandContext attaches the evidence to a miss the counter already has.
//
// Written with the pool rather than a generated query for the same reason the
// consultation composes its own SQL: the array merge is the whole point of the
// statement, and expressing "newest three, no duplicates" as a slice of a
// concatenation keeps it atomic — two shoppers asking the same thing in the
// same second cannot interleave a read and a write here.
//
// It runs after the upsert, so the row is guaranteed to exist; a miss that
// arrives with neither a phrasing nor an attribute skips it entirely and the
// report is exactly as good as before.
func (s *Service) recordDemandContext(ctx context.Context, ev missEvent) {
	example := clipExample(ev.phrasing)

	_, err := s.store.Pool().Exec(ctx, `
		UPDATE search_misses
		   SET examples = CASE
		         WHEN $3::text = '' THEN examples
		         ELSE (ARRAY[$3::text] || array_remove(examples, $3::text))[1:3]
		       END,
		       attributes = CASE
		         WHEN cardinality($4::text[]) = 0 THEN attributes
		         ELSE (
		           SELECT COALESCE(array_agg(DISTINCT a), '{}'::text[])
		             FROM unnest(attributes || $4::text[]) AS a
		         )[1:`+strconv.Itoa(maxAttributes)+`]
		       END
		 WHERE source = $1 AND term = $2`,
		ev.source, ev.term, example, orEmpty(ev.attributes),
	)
	if err != nil {
		// The count is already written. Losing the phrasing degrades the
		// report; it must not lose the row it belongs to.
		s.log.Warn("failed to record what the shopper asked for",
			zap.String("term", ev.term),
			zap.Int16("source", ev.source),
			zap.Error(err),
		)
	}
}

func orEmpty(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
