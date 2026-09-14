package planner

import (
	"beauty-ai/internal/db"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"context"
	"crypto/sha256"
	"encoding/hex"
	json "encoding/json/v2"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"
)

type Cached struct {
	store   *db.Store
	inner   Planner
	catalog Catalog
	model   string
	log     *zap.Logger
}

func NewCached(store *db.Store, inner Planner, catalog Catalog, model string, log *zap.Logger) *Cached {
	return &Cached{store: store, inner: inner, catalog: catalog, model: model, log: log}
}

// validationVersion is bumped whenever the code that cleans a plan changes in
// a way the vocabulary below does not capture — a new rule in isCategory, a
// change to sanitiseQuantity, a different way of reading a refinement.
//
// It exists because a fingerprint can only hash values, and most of the
// cleaning lives in Go rather than in data.
const validationVersion = 19

// planFingerprint ties a cached plan to everything that shaped it.
//
// The prompt alone is not enough. A plan is what the model returned *after*
// the validation pass, and that pass is ours: dropCategories removes the
// shelves the model names anyway, sanitiseQuantity fixes the amounts. Hashing
// only the prompt meant a fix to either was invisible to anything already
// cached — the plan for "собираюсь в рф" kept "снеки" as a required position
// long after dropCategories learned to remove it, and the fix looked like it
// had simply not worked.
//
// The vocabulary is hashed rather than merely counted so that adding a word to
// categoryWords is enough on its own: the commonest change to the validator is
// a new word, and it should not depend on anyone remembering to bump a
// constant.
var planFingerprint = fingerprintOf(
	systemPrompt,
	strconv.Itoa(validationVersion),
	sortedKeys(categoryWords),
	sortedKeys(notGoods),
	strings.Join(categoryPrefixes, "\x00"),
	sortedKeys(unitAliases),

	// The fragrance vocabulary, for the reason the category words are hashed
	// rather than counted: the commonest change to this axis is the catalogue
	// gaining a seventh family, and a cached «какие духи подходят парням» must
	// not keep answering out of a plan that had no word for it.
	strings.Join(dto.Fragrances, "\x00"),

	// The question rules belong here too, and leaving them out cost an
	// afternoon of a fix appearing not to work.
	//
	// A cached entry carries its refinement — deliberately, so the same request
	// earns the same question. That makes the rules deciding which questions
	// survive part of what shaped the entry, exactly as dropCategories is. They
	// were not hashed, so adding a ban on "гель, пенка или мицеллярная вода?"
	// changed nothing for any prompt already seen: the question came back from
	// the cache and the new rule was never consulted. Identical symptom to the
	// one the comment above describes for the validator, identical cause.
	patterns(allowedTopics),
	patterns(bannedTopics),

	// The gift rules, for the same reason and with the same history.
	//
	// dropGiftShades rewrites the items of a cached-shaped plan — it removes
	// positions and can substitute neutral ones — so it shapes an entry every
	// bit as much as dropCategories does. "Подарок маме за 2000 сомони" is a
	// single message, which is exactly the shape this cache stores, so leaving
	// these out would have kept serving the basket with the помада in it while
	// the new rule sat in the code looking correct.
	//
	// The note appended to such a plan is hashed as well: it is cached with the
	// entry, and editing its wording has to reach the buyer.
	strings.Join(giftWords, "\x00"),
	strings.Join(shadeStems, "\x00"),
	sortedKeys(shadeExact),
	strings.Join(shadePhrases, "\x00"),
	strings.Join(neutralGifts, "\x00"),
	giftNoteRU,
	giftNoteTG,

	// The other two filters say what they removed now, and their sentences are
	// cached with the plan exactly as the gift note is. Same reason: a reworded
	// explanation that never reaches anybody is a fix that looks applied.
	duplicateNoteRU,
	duplicateNoteTG,
	categoryNoteRU,
	categoryNoteTG,

	// How a stated sum is read out of a message. A cached entry carries the
	// budget, so the patterns that found it shaped the entry.
	budgetRules(),

	// What the model was told to do with that sum once it could see what the
	// shelf costs. Same reason as every rule above it: «подарок девушке за 1000
	// сомони» is one message, the cache stores exactly that shape, and a plan
	// written while the model was still price-blind must not go on being served
	// after it stopped being.
	//
	// The bands themselves are deliberately not hashed. They move whenever the
	// shop re-prices anything, and hashing them would empty the cache on every
	// sync to buy a precision nobody needs: what shapes a plan is the advice
	// about the money, not the third decimal of a median.
	priceRules(),

	// Who a purchase can be for. fixGoalRecipient rewrites the goal of a
	// cached-shaped plan — «подарок девушке за 100 сомони» is one message,
	// which is exactly what this cache stores — so a word added to that list
	// has to reach the entries already written under the old one.
	strings.Join(recipientForms(), "\x00"),
)

// patterns renders a rule set for hashing.
//
// The source of each expression rather than a count, because the commonest
// change here is editing one pattern in place — which a count cannot see.
func patterns(rs []*regexp.Regexp) string {
	out := make([]string, 0, len(rs))
	for _, r := range rs {
		out = append(out, r.String())
	}
	sort.Strings(out)
	return strings.Join(out, "\x00")
}

func fingerprintOf(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		// The separator keeps two different splits of the same bytes from
		// hashing alike.
		h.Write([]byte(part))
		h.Write([]byte{0x1f})
	}
	return hex.EncodeToString(h.Sum(nil)[:4])
}

func sortedKeys[V any](m map[string]V) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return strings.Join(keys, "\x00")
}

func cacheKey(prompt string) string {
	return planFingerprint + ":" + strings.ToLower(strings.TrimSpace(prompt))
}

type cachedItems struct {
	Goal  string           `json:"goal,omitempty"`
	Note  string           `json:"note,omitempty"`
	Items []dto.SearchItem `json:"items"`

	// Budget is cached with the plan for the reason the refinement is: it is
	// part of what the buyer said, and an entry that dropped it would answer
	// «подарок девушке за 100 сомони» with the same list at any price the
	// second time it was asked — the fix working once and then quietly not.
	Budget float64 `json:"budget,omitempty"`

	// Refinement is cached with the plan rather than thrown away with it.
	//
	// A cached entry that dropped the follow-up made the same request behave
	// two different ways depending on whether anybody had asked it before:
	// the first buyer to write "собери плов" was asked how many people, and
	// everyone after them was not, because the answer came back from the
	// cache with the question stripped off. Under a protocol where questions
	// gate the list, that is the difference between being consulted and being
	// guessed at.
	//
	// It is as cacheable as the items are: refinementFor is a pure function of
	// this prompt and this plan, so the same prompt earns the same question.
	Refinement *cachedRefinement `json:"refinement,omitempty"`
}

type cachedRefinement struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
	Rescales bool     `json:"rescales,omitempty"`
}

func (c *Cached) Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error) {
	if len(messages) != 1 {
		return c.inner.Plan(ctx, messages, source)
	}

	key := cacheKey(messages[0].Content)

	row, err := c.store.GetPromptCache(ctx, key)
	switch {
	case err == nil:
		if plan, ok := c.fromRow(row, source); ok {
			return plan, nil
		}
		c.log.Warn("discarding unreadable cache entry", zap.String("prompt", key))
	case errors.Is(err, pgx.ErrNoRows):
	default:
		c.log.Warn("failed to read prompt cache", zap.Error(err))
	}

	plan, err := c.inner.Plan(ctx, messages, source)
	if err != nil {
		return nil, err
	}

	// A plan with missing amounts is a half-answer. Caching it would freeze
	// that half-answer against this exact wording forever.
	if len(plan.Items) > 0 && plan.Origin == OriginModel && hasQuantities(plan.Items) {
		c.persist(ctx, key, plan)
	}

	return plan, nil
}

func hasQuantities(items []dto.SearchItem) bool {
	for _, item := range items {
		if item.Qty <= 0 {
			return false
		}
	}
	return true
}

func (c *Cached) fromRow(row sqlc.GetPromptCacheRow, requested dto.Source) (*Plan, bool) {
	var payload cachedItems
	if err := json.Unmarshal(row.Items, &payload); err != nil {
		return nil, false
	}
	if len(payload.Items) == 0 {
		return nil, false
	}

	// The cache stores the source id the entry was built for. If that shop is
	// gone or no longer live, fall through to whatever is available now.
	planSource := requested
	if planSource == "" {
		if cached, ok := c.catalog.ByID(row.Source); ok && cached.IsLive() {
			planSource = dto.Source(cached.Code)
		}
	}

	chosen, ok := resolve(c.catalog, planSource)
	if !ok {
		return nil, false
	}
	planSource = dto.Source(chosen.Code)

	plan := &Plan{
		Goal:   payload.Goal,
		Note:   payload.Note,
		Budget: payload.Budget,
		Source: planSource,
		Items:  payload.Items,
		Origin: OriginCache,
	}
	if r := payload.Refinement; r != nil {
		plan.Refinement = &Refinement{
			Question: r.Question,
			Options:  r.Options,
			Rescales: r.Rescales,
		}
	}
	return plan, true
}

func (c *Cached) persist(ctx context.Context, key string, plan *Plan) {
	entry := cachedItems{
		Goal:   plan.Goal,
		Note:   plan.Note,
		Budget: plan.Budget,
		Items:  plan.Items,
	}
	if r := plan.Refinement; r != nil {
		entry.Refinement = &cachedRefinement{
			Question: r.Question,
			Options:  r.Options,
			Rescales: r.Rescales,
		}
	}

	payload, err := json.Marshal(entry)
	if err != nil {
		c.log.Warn("failed to encode cache entry", zap.Error(err))
		return
	}

	cached, ok := c.catalog.ByCode(string(plan.Source))
	if !ok {
		c.log.Warn("not caching a plan for an unknown source",
			zap.String("source", string(plan.Source)))
		return
	}

	err = c.store.PutPromptCache(ctx, sqlc.PutPromptCacheParams{
		Prompt: key,
		Source: cached.ID,
		Items:  payload,
		Model:  c.model,
	})
	if err != nil {
		c.log.Warn("failed to write prompt cache", zap.Error(err))
	}
}

var _ Planner = (*Cached)(nil)
