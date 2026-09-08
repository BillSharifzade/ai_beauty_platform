package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"strings"
	"unicode"

	"go.uber.org/zap"
)

const maxKeywords = 6

const minKeywordLen = 3

const maxGoalLen = 60

var stopWords = map[string]struct{}{
	"хочу": {}, "хочется": {}, "надо": {}, "нужно": {}, "нужен": {}, "нужна": {},
	"купить": {}, "куплю": {}, "покупка": {}, "приготовить": {}, "готовить": {},
	"сделать": {}, "сделаю": {}, "приготовлю": {}, "буду": {}, "хотел": {},
	"сегодня": {}, "завтра": {}, "вечером": {}, "утром": {}, "днем": {}, "днём": {},
	"мне": {}, "меня": {}, "для": {}, "что": {}, "чтобы": {}, "как": {},
	"это": {}, "нибудь": {}, "какой": {}, "какие": {}, "который": {},
	"есть": {}, "или": {}, "тоже": {}, "ещё": {}, "еще": {}, "уже": {},
	"пожалуйста": {}, "подскажи": {}, "посоветуй": {}, "нам": {}, "наш": {},
	"дома": {}, "домой": {}, "магазин": {}, "аптека": {}, "список": {},
	"много": {}, "мало": {}, "немного": {}, "пара": {}, "штук": {}, "чего": {},
	"кажется": {}, "вроде": {}, "может": {}, "можно": {}, "было": {}, "бы": {},
}

// Vocabulary answers which of these words name something the shop can offer.
// The offline planner cannot tell a product from a preposition on its own, so
// it asks the catalogue instead of guessing.
type Vocabulary interface {
	KnownTerms(ctx context.Context, sourceID int16, terms []string) ([]string, error)

	// KnownAliases reports which of these words the shop has a concept for.
	// It is what separates a category the shop answers properly ("овощи")
	// from one it does not ("снеки").
	KnownAliases(ctx context.Context, terms []string) ([]string, error)

	// ProductTypes is every kind of thing this shop sells. Shown to the
	// planner so it names a kind that exists rather than composing a
	// plausible one — "бальзам для рук" in a shop that sells hand cream.
	ProductTypes(ctx context.Context) ([]string, error)

	// TypePrices is what each of those kinds costs. Shown to the planner
	// beside the vocabulary so a stated sum can pick a kind that fits it —
	// see prices.go for what was happening while it could not.
	TypePrices(ctx context.Context) ([]dto.TypePrice, error)
}

type Keywords struct {
	catalog Catalog
	vocab   Vocabulary
	log     *zap.Logger
}

func NewKeywords(catalog Catalog, vocab Vocabulary, log *zap.Logger) *Keywords {
	return &Keywords{catalog: catalog, vocab: vocab, log: log}
}

func (k *Keywords) Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error) {
	prompt := lastUserMessage(messages)

	planSource := source
	if planSource == "" {
		planSource = k.guessSource(prompt)
	}

	words := k.buyable(ctx, planSource, keywords(prompt))

	items := make([]dto.SearchItem, 0, len(words))
	for _, w := range words {
		// Without the model there is nothing to tell required from optional,
		// so everything counts as required and nothing is silently dropped
		// from the completeness check.
		items = append(items, dto.SearchItem{Query: w, Role: dto.RoleCore})
	}

	return &Plan{
		Goal:   goalFrom(prompt),
		Source: planSource,
		Items:  items,
		Origin: OriginKeywords,
	}, nil
}

// buyable drops the words that name nothing this shop sells.
//
// Without it every word of a phrase becomes a required position, and a request
// like "собираюсь в сша, что мне купить?" comes back as a list of "собираюсь"
// and "сша", marked as missing from the shop. An empty result here is the
// honest answer: the caller turns it into "не смог собрать список", not into a
// basket of words.
func (k *Keywords) buyable(ctx context.Context, source dto.Source, words []string) []string {
	if k.vocab == nil || len(words) == 0 {
		return words
	}

	shop, ok := k.catalog.ByCode(string(source))
	if !ok {
		return words
	}

	known, err := k.vocab.KnownTerms(ctx, shop.ID, words)
	if err != nil {
		// The catalogue is the check, not the source of the list. If it cannot
		// be read, keep the words: a rough list beats no answer at all.
		k.log.Warn("could not check keywords against the catalogue",
			zap.String("source", shop.Code),
			zap.Error(err),
		)
		return words
	}
	return known
}

// goalFrom reuses the buyer's own words as the task name: the offline planner
// has no way to phrase one, and echoing the request is better than inventing.
func goalFrom(prompt string) string {
	goal := strings.Join(strings.Fields(prompt), " ")
	if runes := []rune(goal); len(runes) > maxGoalLen {
		return strings.TrimSpace(string(runes[:maxGoalLen])) + "…"
	}
	return goal
}

func keywords(prompt string) []string {
	fields := strings.FieldsFunc(strings.ToLower(prompt), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})

	seen := make(map[string]struct{}, len(fields))
	out := make([]string, 0, len(fields))

	for _, f := range fields {
		if len([]rune(f)) < minKeywordLen {
			continue
		}
		if _, skip := stopWords[f]; skip {
			continue
		}
		if _, dup := seen[f]; dup {
			continue
		}
		seen[f] = struct{}{}

		out = append(out, f)
		if len(out) == maxKeywords {
			break
		}
	}

	return out
}

// guessSource picks a shop when the model is unavailable.
//
// The inherited version routed by symptom words: "болит" and "температура"
// sent the request to a pharmacy, everything else to a grocery. A beauty chain
// has one kind of shop, so there is nothing to route between, and keeping the
// rule would have meant carrying a list of symptoms this assistant must never
// reason about anyway.
//
// What is left is the honest remainder: any live shop will do, because they
// all sell the same kind of thing. Which branch a buyer is served from is a
// question about stock and distance, not about what they asked for.
func (k *Keywords) guessSource(prompt string) dto.Source {
	_ = prompt

	if chosen, ok := fallbackSource(k.catalog); ok {
		return dto.Source(chosen.Code)
	}
	return ""
}

var _ Planner = (*Keywords)(nil)
