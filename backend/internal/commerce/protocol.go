// Package commerce is the machine-facing storefront: the interface another
// AI agent talks to when it buys on a person's behalf.
//
// The shape follows the agentic-commerce protocols that appeared in 2025–26 —
// a product feed, a checkout session with a small fixed set of transitions, and
// a bounded authorisation from the human behind the agent. Following that shape
// is deliberate. An agent already fluent in it needs a base URL and a key, not
// an integration project.
//
// What is ours, and what the rest of this system exists to make possible, is
// what the feed contains and what the protocol is willing to say. Two things
// in particular:
//
//   - Attributes, not prose. An agent asked for "сыворотка с ниацинамидом 10%"
//     should not have to parse a marketing description to find out whether this
//     bottle qualifies. The concentration is a number in a field.
//
//   - Refusal as a first-class response. The protocol can say "нет в наличии,
//     вот три аналога по составу" and it can say "оттенок подобрать не могу".
//     A protocol that can only answer yes teaches every agent connected to it
//     to invent the no, and the agent's user never finds out which of the five
//     items in their basket was a guess.
package commerce

import (
	"time"
)

// Manifest is what an agent reads first.
//
// Served from a stable path so discovery needs no human configuration: point
// an agent at the shop's domain and it learns the version, the capabilities,
// the currency, and the limits it will be held to. Publishing the limits is
// the point — an agent that knows the reservation lasts fifteen minutes can
// plan around it, and one that has to discover it by having a basket expire
// mid-conversation cannot.
type Manifest struct {
	Protocol string `json:"protocol"`
	Version  string `json:"version"`

	Shop struct {
		Code     string `json:"code"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
		Timezone string `json:"timezone"`
	} `json:"shop"`

	// What this shop supports. An agent should branch on these rather than on
	// a version number: capabilities are added one at a time, versions are not.
	Capabilities []string `json:"capabilities"`

	Limits struct {
		ReservationSeconds int     `json:"reservation_seconds"`
		QuoteSeconds       int     `json:"quote_seconds"`
		MaxLineItems       int     `json:"max_line_items"`
		MaxOrderAmount     float64 `json:"max_order_amount,omitempty"`
	} `json:"limits"`

	// The vocabularies an agent may filter on. Sent rather than assumed: a
	// shop selling only skincare has no shade families, and an agent that
	// hard-codes the list will ask for things that cannot exist.
	Vocabularies struct {
		ProductTypes []string `json:"product_types"`
		SkinTypes    []string `json:"skin_types"`
		Concerns     []string `json:"concerns"`
		Actives      []string `json:"actives"`
	} `json:"vocabularies"`

	Endpoints map[string]string `json:"endpoints"`
}

// Product is one catalogue entry as an agent sees it.
//
// Note what is *not* here: no description, no marketing copy, no images. Those
// belong to a storefront a person reads. An agent needs the facts that decide
// whether this item answers the request, and every extra field it has to
// interpret is another place for it to be confidently wrong.
type Product struct {
	ID    int64  `json:"id"`
	SKU   string `json:"sku"`
	Name  string `json:"name"`
	Brand string `json:"brand,omitempty"`

	Type       string   `json:"type"`
	Qualifiers []string `json:"qualifiers,omitempty"`
	Texture    string   `json:"texture,omitempty"`

	Price    float64 `json:"price"`
	Currency string  `json:"currency"`

	// Sellable now, net of other agents' live reservations. Not the number on
	// the shelf: an agent told "5 available" and sold 4 of them to someone
	// else mid-conversation has been lied to in the only way that matters.
	Available int `json:"available"`

	VolumeML  float64 `json:"volume_ml,omitempty"`
	UnitCount int     `json:"unit_count,omitempty"`

	Actives   []Active `json:"actives,omitempty"`
	SkinTypes []string `json:"skin_types,omitempty"`
	Concerns  []string `json:"concerns,omitempty"`
	SPF       int      `json:"spf,omitempty"`

	IsDecorative bool   `json:"is_decorative"`
	Shade        string `json:"shade,omitempty"`
	ShadeFamily  string `json:"shade_family,omitempty"`
	Finish       string `json:"finish,omitempty"`

	PAOMonths int `json:"pao_months,omitempty"`

	// Days until the nearest batch expires. An agent buying a retinol its user
	// will finish over four months needs to know the bottle has six weeks left.
	ExpiresInDays *int `json:"expires_in_days,omitempty"`
}

// Active is one ingredient and, where the label says so, how much of it.
type Active struct {
	INCI string `json:"inci"`
	Name string `json:"name"`

	// Nil when the label does not state a concentration, which is most of the
	// time. A pointer rather than a zero because "не указано" and "0%" are
	// different claims and only one of them is honest here.
	Percent *float64 `json:"percent,omitempty"`
}

// Query is a structured search.
//
// Structured because the alternative is an agent sending a sentence and this
// service guessing at it — which is the same guess the agent already made, run
// twice, with two chances to be wrong. The agent has the user's words; it is
// better placed to turn them into fields than we are.
type Query struct {
	Text string `json:"text,omitempty"`

	Type      string   `json:"type,omitempty"`
	Brand     string   `json:"brand,omitempty"`
	Actives   []string `json:"actives,omitempty"`
	SkinTypes []string `json:"skin_types,omitempty"`
	Concerns  []string `json:"concerns,omitempty"`

	MinPercent map[string]float64 `json:"min_percent,omitempty"`

	MaxPrice float64 `json:"max_price,omitempty"`
	MinSPF   int     `json:"min_spf,omitempty"`

	InStockOnly bool `json:"in_stock_only,omitempty"`
	Limit       int  `json:"limit,omitempty"`
}

// SearchResult carries matches and, as importantly, what could not be matched.
type SearchResult struct {
	Products []Product `json:"products"`
	Notices  []Notice  `json:"notices,omitempty"`
}

// Notice is a structured refusal or caveat.
//
// The codes are a closed set so an agent can branch on them instead of reading
// Russian prose. The message is there for the agent to relay to a person, and
// it is written here rather than left to the agent, because "мы не подбираем
// оттенки по описанию" is a statement about this shop's policy that only this
// shop can make.
type Notice struct {
	Code      string `json:"code"`
	ProductID int64  `json:"product_id,omitempty"`
	Message   string `json:"message"`
}

// The closed set of notice codes.
const (
	// NoticeOutOfStock — asked for, not sellable now.
	NoticeOutOfStock = "out_of_stock"

	// NoticeSubstituted — a different product is offered in its place, with
	// the reason. The agent must show this to the person: a substitution
	// presented as the original is the failure this whole system is built to
	// avoid.
	NoticeSubstituted = "substituted"

	// NoticeShadeUnknown — the request named a shade, and this shop will not
	// guess one. Two lipsticks with identical descriptions can be a whole
	// undertone apart on a face, and nothing in a text catalogue can say
	// which. Refusing is the honest answer; offering "something similar" is
	// not.
	NoticeShadeUnknown = "shade_unknown"

	// NoticeActiveConflict — two items in the basket carry actives that should
	// not be used together. A property of the chemistry, not of the person, so
	// it is safe to state; anything about whether it suits *them* would be a
	// diagnosis and is not ours to make.
	NoticeActiveConflict = "active_conflict"

	// NoticeExpirySoon — sellable, but the nearest batch is close to its date.
	NoticeExpirySoon = "expiry_soon"

	// NoticePartial — the requested quantity is not all available.
	NoticePartial = "partial_quantity"

	// NoticePriceChanged — the quote expired and the price moved. The agent
	// must re-confirm with the person rather than silently paying the new one.
	NoticePriceChanged = "price_changed"
)

// Session is a checkout in progress.
type Session struct {
	Token  string `json:"token"`
	Status string `json:"status"`

	Currency string  `json:"currency"`
	Subtotal float64 `json:"subtotal"`
	Total    float64 `json:"total"`

	Items   []SessionItem `json:"items"`
	Notices []Notice      `json:"notices,omitempty"`

	// When the reservation and the price stop being promises.
	QuoteExpiresAt *time.Time `json:"quote_expires_at,omitempty"`

	CreatedAt time.Time `json:"created_at"`
}

type SessionItem struct {
	ProductID int64   `json:"product_id"`
	Name      string  `json:"name"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
	LineTotal float64 `json:"line_total"`

	// Set when this line replaced something the agent asked for.
	RequestedProductID int64  `json:"requested_product_id,omitempty"`
	SubstitutionReason string `json:"substitution_reason,omitempty"`
}

// Mandate is the human's bounded grant, as presented by an agent.
//
// The shop does not issue these and does not verify the consent evidence
// beyond recording it: whoever issued the mandate is responsible for what it
// claims. What the shop does enforce is the boundary — the ceiling, the
// expiry, and the categories — because that is the part it can check and the
// part that limits its own exposure.
type Mandate struct {
	ID         int64     `json:"id"`
	MaxAmount  float64   `json:"max_amount"`
	UsedAmount float64   `json:"used_amount"`
	AllowTypes []string  `json:"allow_types,omitempty"`
	DenyTypes  []string  `json:"deny_types,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
}

// Remaining is what this mandate can still authorise.
func (m *Mandate) Remaining() float64 {
	r := m.MaxAmount - m.UsedAmount
	if r < 0 {
		return 0
	}
	return r
}

// Permits reports whether the mandate covers a purchase of this type and size.
func (m *Mandate) Permits(productType string, amount float64) (bool, string) {
	if time.Now().After(m.ExpiresAt) {
		return false, "срок действия разрешения истёк"
	}
	if amount > m.Remaining() {
		return false, "сумма превышает разрешённый лимит"
	}
	for _, d := range m.DenyTypes {
		if d == productType {
			return false, "категория исключена из разрешения: " + productType
		}
	}
	if len(m.AllowTypes) > 0 {
		for _, a := range m.AllowTypes {
			if a == productType {
				return true, ""
			}
		}
		return false, "категория не входит в разрешение: " + productType
	}
	return true, ""
}
