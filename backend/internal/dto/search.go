package dto

import (
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

type Source string

type SearchRequest struct {
	Source    Source       `json:"source" validate:"required,min=2,max=64"`
	Limit     int32        `json:"limit"  validate:"omitempty,min=1"`
	Items     []SearchItem `json:"items"  validate:"required,min=1,dive"`
	ExcludeRx bool         `json:"exclude_rx,omitzero"`
}

// ItemRole says whether a position is required for the task. A pilaf without
// rice is not a pilaf; a pilaf without barberries still is.
type ItemRole string

const (
	RoleCore     ItemRole = "core"
	RoleOptional ItemRole = "optional"
)

func (r ItemRole) OrCore() ItemRole {
	if r == RoleOptional {
		return RoleOptional
	}
	return RoleCore
}

type SearchItem struct {
	Query    string   `json:"q"    validate:"required,min=2,max=128"`
	Qty      float64  `json:"qty,omitzero"`
	Unit     string   `json:"unit,omitempty" validate:"omitempty,max=16"`
	Synonyms []string `json:"synonyms,omitempty" validate:"omitempty,max=8,dive,max=128"`
	Role     ItemRole `json:"role,omitempty" validate:"omitempty,oneof=core optional"`

	// Domain is which shelf of the world this position belongs to, as the
	// planner understood it. It is the boundary that keeps a request for a
	// spice out of the cleaning aisle, and it is optional: an empty value
	// searches everywhere, which is what happens for any caller that does not
	// know about domains and for any catalogue the worker has not read yet.
	Domain string `json:"domain,omitempty" validate:"omitempty,max=32"`

	// SkinType is whose skin this position is for, as the buyer described it.
	//
	// It is deliberately not part of Query. Query is matched against product
	// names, and no product is named "гель для умывания для жирной кожи" —
	// folding the answer into the phrase turned a search that matched 249
	// products into one that matched none. This is matched against
	// products.skin_types instead, where the shop actually records it.
	//
	// Empty means the buyer never said. It is never guessed: an assumed skin
	// type silently reorders every pick on evidence nobody gave.
	SkinType string `json:"skin_type,omitempty" validate:"omitempty,oneof=oily dry combination normal sensitive"`

	// Fragrance is which family of smell the buyer asked for, in the shop's own
	// words for it.
	//
	// It is here for the same reason SkinType is, and it was missing for the
	// same reason. «Какие духи подходят парням» → «свежий» reached the shelf as
	// the bare query "парфюмерная вода" with the answer thrown away: the prompt
	// wants a short query and there was no field to put the wish in, so the one
	// thing the buyer had just been asked decided nothing. The catalogue ranked
	// by price and pre-selected «Hanabi парфюмерная вода восточные» — an
	// oriental, offered to someone who had pressed «Свежий».
	//
	// Matched against products.fragrance_family, which is where the shop
	// records it. It sorts, it does not filter: a shelf with no fresh perfume on
	// it is better shown than emptied.
	//
	// Empty means the buyer never said, and it is never guessed — a smell
	// assumed on somebody's behalf is the one attribute they cannot check from
	// a screen.
	Fragrance string `json:"fragrance,omitempty" validate:"omitempty,max=32"`

	// Brand is the maker the buyer named, as they wrote it: «vivene sabo»,
	// «раунд лаб». Kept apart from Query for the same reason SkinType is —
	// Query is matched against the words of a name, and the catalogue's
	// spelling of a brand is rarely the buyer's. The retriever resolves it.
	Brand string `json:"brand,omitempty" validate:"omitempty,max=64"`

	// For is which person this position is being bought for, in the dative the
	// goal is written in — «маме», «девушке».
	//
	// One list can be for several people. «Подарок девушке и маме» is one
	// errand, one budget and one basket, and it was being answered for whichever
	// of the two the assistant asked about first: the other was collected in a
	// clarifying question and then silently dropped. A list cannot serve two
	// people while every position it holds is anonymous, so the person travels
	// on the position.
	//
	// Empty is the ordinary case and means the whole list is for one person —
	// whoever the goal names, or the buyer themselves. It is only ever set to
	// somebody the buyer actually named; see fixItemRecipients for why that is
	// checked here rather than asked for in the prompt.
	For string `json:"for,omitempty" validate:"omitempty,max=32"`

	// ProductRef pins this position to one product instead of leaving the
	// choice to the catalogue.
	//
	// It exists for one sentence: "добавьте тот, что вы посоветовали". The
	// consultation names a specific thing — Sanoro, in the case this was written
	// for — and the position that follows is an ordinary query, so the assembly
	// picked whatever the shelf ranked first and put Zenkai in the basket. The
	// buyer was recommended one product and sold another, and nothing on screen
	// said so.
	//
	// Zero means no pin, which is what almost every position carries: this
	// narrows a choice the shop would otherwise make well, and it is only ever
	// set from an id the assistant itself has already put in front of the buyer.
	// An id that names nothing buyable is not an error either — the position
	// falls back to being searched by its query.
	ProductRef int64 `json:"product_ref,omitzero" validate:"omitempty,min=1"`

	// Concerns are what the buyer said bothers them, in the card vocabulary
	// (internal/profile.Concerns): pores, blackheads, acne, oiliness,
	// dehydration, dryness, redness, sensitivity, aging, pigmentation,
	// dullness, barrier.
	//
	// Kept apart from Query for the reason SkinType is, and it was missing for
	// the same reason: «расширенные поры, чёрные точки в Т-зоне» reached the
	// shelf as the bare query «тоник» with the whole description thrown away,
	// and the shelf answered with whichever tonic cost the middling amount.
	// Matched against product_profiles.concerns, where the card records what a
	// product is for. It ranks, it does not filter. Only ever what the buyer
	// said.
	Concerns []string `json:"concerns,omitempty" validate:"omitempty,max=6,dive,max=24"`

	// Avoid are ingredients the buyer asked to keep out, as they named them:
	// «ретинол», «отдушки», «salicylic acid». The prompt has asked about them
	// since the day it was written, and the answer had nowhere to go. A product
	// whose card lists one of these is not offered for the position.
	Avoid []string `json:"avoid,omitempty" validate:"omitempty,max=6,dive,max=48"`

	// Pick is the product the assistant's own chooser settled this position
	// on, so the approval assembles the bottle the card showed rather than
	// choosing again. Unlike ProductRef it keeps the alternatives: the chooser
	// prefers, the buyer pins. Zero means the shelf's own order stands.
	Pick int64 `json:"pick,omitzero"`

	// Reason is the chooser's line about its pick, kept with it so the card
	// says why on every turn that draws it, not only on the turn the chooser
	// spoke. Empty for every position the chooser did not read.
	Reason string `json:"reason,omitempty" validate:"omitempty,max=200"`

	// Need is what the buyer said that bears on this position, in their own
	// words: «после умывания краснею», «в командировку на неделю», «мужу 40,
	// ничего сложного». The closed fields above are the spine of a match;
	// this is everything they cannot hold. Embedded with the position and
	// ranked against the cards by meaning, and read by the chooser.
	Need string `json:"need,omitempty" validate:"omitempty,max=240"`
}

// Domains are the shelves of the world a product can belong to.
//
// They are a fixed list rather than something learned from the catalogue. The
// whole point of this axis is to be a boundary — the thing that keeps a
// request for a spice out of the cleaning aisle — and a boundary the model can
// extend at will is not one. It also cannot be read off the shop: a grocery
// sells both food and detergent, and telling those apart inside one shop is
// exactly the problem.
var Domains = []string{
	"food", "pharma", "household", "cosmetics", "furniture", "stationery", "other",
}

// NormaliseDomain keeps only a domain the system actually knows. Anything else
// becomes empty, which means "search everywhere" — an unrecognised value must
// widen the search, never silently narrow it to nothing.
func NormaliseDomain(domain string) string {
	if slices.Contains(Domains, domain) {
		return domain
	}
	return ""
}

// Fragrances are the families of smell this shop sorts perfume into.
//
// Read off the catalogue rather than invented: these are exactly the six values
// products.fragrance_family holds, spelled the way it holds them, because the
// whole point of the field is to be compared against that column. A seventh
// family — "морские", "сладкие" — matches no product at all, so it must widen
// the search rather than narrow it to nothing.
//
// Plural and lower case, again to match the column. A model asked for a
// fragrance answers "свежий" as readily as "свежие", which is why
// NormaliseFragrance folds the singular rather than trusting the enum alone.
var Fragrances = []string{
	"цитрусовые", "свежие", "древесные", "восточные", "цветочные", "фужерные",
}

// fragranceAliases are the other ways the six families get written.
//
// The singular is what a person presses — the chip under «какой аромат ближе?»
// says «Свежий», and that word is what comes back as the buyer's next message —
// and a model echoing the buyer writes the singular too. Folding it here rather
// than adding it to the enum keeps one spelling reaching the column.
var fragranceAliases = map[string]string{
	"цитрусовый": "цитрусовые",
	"свежий":     "свежие",
	"древесный":  "древесные",
	"восточный":  "восточные",
	"цветочный":  "цветочные",
	"фужерный":   "фужерные",
}

// NormaliseFragrance keeps only a family the catalogue actually records.
//
// Anything else becomes empty, which means "no preference stated" — an
// unrecognised wish must leave the ranking alone, never push every real product
// down in favour of nothing.
func NormaliseFragrance(fragrance string) string {
	key := strings.ToLower(strings.TrimSpace(fragrance))
	if canonical, ok := fragranceAliases[key]; ok {
		return canonical
	}
	if slices.Contains(Fragrances, key) {
		return key
	}
	return ""
}

type SearchResponse struct {
	Source  Source        `json:"source"`
	Results []SearchGroup `json:"results"`
}

type MatchedBy string

const (
	MatchedByFTS MatchedBy = "fts"
	MatchedByTag MatchedBy = "tag"
)

type Status string

const (
	StatusFound    Status = "found"
	StatusNotFound Status = "not_found"
	StatusError    Status = "error"
)

type SearchGroup struct {
	Query     string    `json:"q"`
	Qty       float64   `json:"qty,omitzero"`
	Unit      string    `json:"unit,omitempty"`
	Status    Status    `json:"status"`
	MatchedBy MatchedBy `json:"matched_by,omitempty"`

	// Matches answered the request itself. Nothing reaches this list on the
	// strength of a synonym alone.
	Matches []Product `json:"matches"`

	// Substitutes answered a synonym of the request but not the request. They
	// are kept apart from Matches deliberately: a buyer who asks for mustard
	// powder and is shown washing powder in the same list has no way to tell
	// which of the two the shop actually stocks. Presented as substitutes the
	// same product is useful; presented as a match it is a lie.
	//
	// Status stays not_found while only substitutes were found — what the
	// buyer asked for genuinely is not on the shelf.
	Substitutes []Product `json:"substitutes,omitempty"`
}

type Product struct {
	Source Source          `json:"source"`
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Price  decimal.Decimal `json:"price"`
	Stock  int32           `json:"stock"`
	IsRx   bool            `json:"is_rx,omitzero"`
}

type MissesResponse struct {
	Source Source `json:"source"`
	Misses []Miss `json:"misses"`
}

type Miss struct {
	Term        string `json:"term"`
	Hits        int64  `json:"hits"`
	FirstSeenAt string `json:"first_seen_at"`
	LastSeenAt  string `json:"last_seen_at"`
}

type AskRequest struct {
	Prompt string `json:"prompt" validate:"required,min=2,max=500"`
	Source Source `json:"source,omitempty" validate:"omitempty,min=2,max=64"`
	Limit  int32  `json:"limit,omitzero" validate:"omitempty,min=1"`
}

// Refinement is a question with the buyer's own ready answers under it.
//
// Two things ask: the planner, which holds a list back until it knows one more
// thing, and the consultation, which asks in the middle of an answer. Both
// travel in this field so the client draws a choice one way rather than two —
// «какие духи подходят парням» was answered with a question in prose and
// nothing to press, next to planner questions that had chips.
//
// Question is empty for the consultation, and that is not an omission: the
// question is already in Reply, in its own words, and printing it a second time
// inside the chip box would say the same sentence twice. What is new there is
// the options.
type Refinement struct {
	Question string   `json:"question"`
	Options  []string `json:"options"`
}

type AskResponse struct {
	Prompt     string        `json:"prompt"`
	Goal       string        `json:"goal,omitempty"`
	Reply      string        `json:"reply,omitempty"`
	Origin     string        `json:"origin"`
	Source     Source        `json:"source"`
	Results    []SearchGroup `json:"results"`
	Refinement *Refinement   `json:"refinement,omitempty"`
	Disclaimer string        `json:"disclaimer,omitempty"`
}

type PromptMissesResponse struct {
	Misses []PromptMiss `json:"misses"`
}

type PromptMiss struct {
	Prompt      string `json:"prompt"`
	Hits        int64  `json:"hits"`
	FirstSeenAt string `json:"first_seen_at"`
	LastSeenAt  string `json:"last_seen_at"`
}

type Role string

const (
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"

	// RoleContext is the service telling the planner something the
	// conversation cannot carry — right now, the list the buyer already has on
	// screen. It is not a turn: nobody said it, and it must never be read as
	// if somebody had.
	//
	// Everything that reasons about what was said filters by role already
	// (userSaid, lastUserMessage, consultSubject), so a third role is handled
	// by construction rather than by everyone remembering. It is also
	// deliberately absent from the validation tag below, which means a client
	// cannot post one: service context is written by the service.
	RoleContext Role = "context"
)

type Message struct {
	Role    Role   `json:"role"    validate:"required,oneof=user assistant"`
	Content string `json:"content" validate:"required,min=1,max=2000"`
}

type ChatRequest struct {
	Messages []Message `json:"messages" validate:"required,min=1,max=20,dive"`
	Source   Source    `json:"source,omitempty" validate:"omitempty,min=2,max=64"`
	Limit    int32     `json:"limit,omitzero" validate:"omitempty,min=1"`
}

type ChatResponseType string

const (
	// ChatTypeQuestion is a turn that only asks. The buyer wanted to be asked
	// before anything is chosen for them, so when the planner has a question
	// the list is not assembled at all until it is answered.
	ChatTypeQuestion ChatResponseType = "question"
	ChatTypeResult   ChatResponseType = "result"

	// ChatTypePlan is a turn that shows the positions and waits. It exists
	// because the buyer has to be able to agree to a list before it is priced:
	// once a basket is on screen, agreement is being asked for something that
	// has already happened.
	//
	// It reaches only the session flow. /ask and /chat have no session to hold
	// the agreement in, so they keep answering with the list itself.
	ChatTypePlan ChatResponseType = "plan"

	// ChatTypeNothing is a turn the assistant could not turn into a list at
	// all. It carries a Reply and no basket: an empty list with the request
	// echoed back as its positions reads as "the shop is out of stock" when
	// the truth is that nothing was ever asked for that a shop could sell.
	ChatTypeNothing ChatResponseType = "nothing"
)

type ChatResponse struct {
	Type ChatResponseType `json:"type"`

	Goal string `json:"goal,omitempty"`

	// Reply is what to say when there is nothing to show. It is set only for
	// ChatTypeNothing; a turn with results speaks through them.
	Reply      string        `json:"reply,omitempty"`
	Origin     string        `json:"origin,omitempty"`
	Source     Source        `json:"source,omitempty"`
	Results    []SearchGroup `json:"results,omitempty"`
	Refinement *Refinement   `json:"refinement,omitempty"`
	Disclaimer string        `json:"disclaimer,omitempty"`
}
