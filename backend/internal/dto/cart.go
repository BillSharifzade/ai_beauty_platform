package dto

import "github.com/shopspring/decimal"

// SessionStage is where a chat stands in the agreement protocol.
//
// A list is agreed to twice: once as positions the buyer wants, once as a
// basket of real products. The second agreement closes the chat for good.
type SessionStage string

const (
	// StageClarifying is the assistant asking. Nothing is assembled while
	// there is still a question outstanding — the buyer asked to be consulted
	// before anything is chosen for them.
	StageClarifying SessionStage = "clarifying"

	// StageProposed is the list of positions on screen, waiting to be
	// approved. Approval is a button and only a button: text typed here is a
	// correction, never a yes.
	StageProposed SessionStage = "proposed"

	// StageCart is a basket the buyer can still edit.
	StageCart SessionStage = "cart"

	// StageLocked is a confirmed basket. The chat takes no more messages and
	// nothing in it can be changed. There is no way back.
	StageLocked SessionStage = "locked"
)

// PlanView is the list the buyer is asked to approve, in the terms they can
// judge it by: what, how much, and whether it matters.
//
// Synonyms and domains are deliberately absent. They steer the search and mean
// nothing to a person deciding whether to press the button — "зира, домен
// food, синонимы: кумин" does not help anyone answer "это то, что мне нужно?".
type PlanView struct {
	Goal  string     `json:"goal,omitempty"`
	Items []PlanItem `json:"items"`
}

type PlanItem struct {
	Query string  `json:"query"`
	Qty   float64 `json:"qty,omitzero"`
	Unit  string  `json:"unit,omitempty"`

	// Optional marks a position the task survives without. It changes what the
	// line means to a buyer: a pilaf without barberries is still a pilaf.
	Optional bool `json:"optional,omitzero"`

	// Picked names the product this position has already resolved to — the one
	// approval would put in the basket.
	//
	// The card used to speak in categories alone while the choice under it was
	// already made: "парфюмерная вода, 1 шт" over a bottle of Dermavia the
	// sentence above the card had just named. The buyer was asked to approve a
	// line that could not be checked against anything. Empty when no shop could
	// answer the position, and then the query is all there is to show.
	Picked string `json:"picked,omitempty"`

	// The picked product's id and photograph, so the card can show the thing
	// rather than only name it. Absent together with Picked.
	ProductID int64  `json:"product_id,omitzero"`
	ImageURL  string `json:"image_url,omitempty"`

	// Its price at the moment it was picked, so the card says the number the
	// sentence above it quotes instead of leaving it to be found in prose.
	Price float64 `json:"price,omitzero"`

	// Reason is the chooser's line about why this product: «матирует,
	// салициловая кислота под поры». Empty for positions the chooser did
	// not read, which is every position that is not a care step.
	Reason string `json:"reason,omitempty"`

	// For is the person this line is for, on a list that serves several —
	// «девушке», «маме». Empty on every ordinary list, which is almost all of
	// them.
	//
	// Present so the card can group the way the sentence above it already does.
	// A buyer reading «Подарок девушке и маме» over four undifferentiated lines
	// has to work out which two are whose, and the answer is on the server.
	For string `json:"for,omitempty"`
}

type SessionSummary struct {
	ID               int64        `json:"id"`
	Title            string       `json:"title"`
	Stage            SessionStage `json:"stage"`
	MessageCount     int64        `json:"message_count"`
	HasConfirmedCart bool         `json:"has_confirmed_cart"`
	CreatedAt        string       `json:"created_at"`
	UpdatedAt        string       `json:"updated_at"`
}

type SessionDetail struct {
	Session  SessionSummary `json:"session"`
	Messages []ChatMessage  `json:"messages"`
	Cart     *Cart          `json:"cart,omitempty"`
}

type ChatMessage struct {
	ID      int64  `json:"id"`
	Role    Role   `json:"role"`
	Content string `json:"content"`
	CartID  *int64 `json:"cart_id,omitempty"`

	// Plan is the list of positions this message displayed, frozen as it was
	// shown. Only the newest one can still be approved; the rest are history.
	Plan *PlanView `json:"plan,omitempty"`

	CreatedAt string `json:"created_at"`
}

type SendMessageRequest struct {
	Content string `json:"content" validate:"required,min=1,max=2000"`
}

type SendMessageResponse struct {
	Type ChatResponseType `json:"type"`

	// Stage is where the chat stands after this turn. The client reads it
	// rather than inferring one from which fields came back: "a basket and no
	// question means we must be at the basket" stops being true the moment a
	// buyer edits a list that already has one.
	Stage SessionStage `json:"stage"`

	// MessageID is the assistant message this turn produced. A turn that shows
	// a list needs it: the approval button addresses the message, so that the
	// basket can only ever be assembled from the list that was on screen.
	MessageID int64 `json:"message_id,omitzero"`

	// Plan is the list of positions awaiting approval.
	Plan *PlanView `json:"plan,omitempty"`

	// QuestionsLeft is how many more times the assistant may ask about this
	// task. The client does not show the number — a chat that counts down at
	// you is a form, not a conversation — but it does need to know whether the
	// "enough questions" way out is still worth offering.
	QuestionsLeft int `json:"questions_left,omitzero"`

	// Reply is the assistant's own words for a turn that has no basket to
	// show. The client renders it verbatim instead of guessing from an empty
	// cart what went wrong.
	Reply string `json:"reply,omitempty"`
	Cart  *Cart  `json:"cart,omitempty"`
	Added int    `json:"added,omitzero"`

	// Updated is how many positions already in the list had their quantity
	// changed by this approval. Separate from Added because an approval can do
	// both, and because "added nothing" alone is what let a turn that raised a
	// count from one to four report itself as having done nothing at all.
	Updated int `json:"updated,omitzero"`

	Origin     string      `json:"origin,omitempty"`
	Source     Source      `json:"source,omitempty"`
	Refinement *Refinement `json:"refinement,omitempty"`
	Disclaimer string      `json:"disclaimer,omitempty"`
}

// ApproveRequest is the buyer pressing "Да, собирай" under one particular
// list. The message id is the whole point: approval that did not name a list
// could only mean "assemble whatever you think I meant now", which is the
// guess this protocol exists to remove.
type ApproveRequest struct {
	MessageID int64 `json:"message_id" validate:"required,min=1"`
}

// SpinoffResponse is a fresh chat for positions a locked basket never got.
//
// The locked chat stays locked — that was the deal — but a position that was
// out of stock on Monday and back on Tuesday should not be a dead end. The new
// session opens with the list already proposed, so the buyer picks up at the
// approval step rather than describing the whole thing again.
//
// Which positions those are is read off the basket rather than sent by the
// client. The server already knows what it failed to buy, and a list of
// queries arriving from outside would be a second, unverified opinion about
// what the buyer was promised.
type SpinoffResponse struct {
	Session SessionSummary `json:"session"`
}

type CartStatus string

const (
	CartDraft     CartStatus = "draft"
	CartConfirmed CartStatus = "confirmed"
)

type UnavailableReason string

const (
	ReasonNotFound   UnavailableReason = "not_found"
	ReasonOutOfStock UnavailableReason = "out_of_stock"
	ReasonGone       UnavailableReason = "gone"
)

type Cart struct {
	ID     int64      `json:"id"`
	Status CartStatus `json:"status"`

	// Goals are the tasks the buyer asked for, in the order they asked. Each
	// carries its own completeness: "не хватает моркови" only means anything
	// once you know which dish is missing it.
	Goals []CartGoal `json:"goals"`

	// Shops is the per-shop breakdown used by the receipt: one confirmed cart
	// can span several shops, and the buyer walks into them one at a time.
	Shops []CartShopTotal `json:"shops"`

	Unavailable []CartUnavailable `json:"unavailable"`
	Total       decimal.Decimal   `json:"total"`
	ItemCount   int               `json:"item_count"`
	ConfirmedAt string            `json:"confirmed_at,omitempty"`

	// Hayat Refresh: points spent on this basket, what they took off, and
	// what is left to pay. Zero on a draft; read back from the ledger on
	// every load after confirmation — the ledger is the record, and a copy
	// on the cart would be a second number to keep equal to it.
	PointsRedeemed int             `json:"points_redeemed"`
	Discount       decimal.Decimal `json:"discount"`
	ToPay          decimal.Decimal `json:"to_pay"`
	// What the basket earned back, once confirmed.
	PointsEarned int `json:"points_earned"`
}

// ConfirmCartRequest is the one choice a buyer makes at confirmation: how
// many Hayat Refresh points to spend. Zero, or an absent body, spends none.
type ConfirmCartRequest struct {
	RedeemPoints int `json:"redeem_points"`

	// A gift: wrapped, with a card in the buyer's words; and where and when
	// to collect it. All optional; a basket without them is a basket.
	GiftWrap     bool   `json:"gift_wrap"`
	GiftCard     string `json:"gift_card"`
	PickupSource string `json:"pickup_source"`
	PickupSlot   string `json:"pickup_slot"`
}

type CartGoal struct {
	ID    int64      `json:"id"`
	Goal  string     `json:"goal"`
	Items []CartItem `json:"items"`

	// Missing lists the required positions that will not be bought, either
	// because no shop has them or because the buyer switched them off.
	Missing []MissingItem `json:"missing"`

	// Complete is true when every core position resolves to something buyable.
	Complete bool `json:"complete"`

	// OptionalMissing counts wanted-but-not-required positions that will not be
	// bought. They do not make the task impossible, but saying "всё есть" over
	// one that is visibly marked "не нашлось" is a contradiction on screen.
	OptionalMissing int `json:"optional_missing"`

	// NeedsCheck counts positions that are in the basket but whose amount
	// could not be reconciled with the pack size. They are not missing, and
	// they are not settled either — saying "всё есть" over them would be a
	// claim we cannot support.
	NeedsCheck int `json:"needs_check"`

	CoreTotal int             `json:"core_total"`
	CoreReady int             `json:"core_ready"`
	Total     decimal.Decimal `json:"total"`
	ItemCount int             `json:"item_count"`
}

type MissingReason string

const (
	MissingExcluded   MissingReason = "excluded"
	MissingNotFound   MissingReason = "not_found"
	MissingOutOfStock MissingReason = "out_of_stock"
	MissingNothing    MissingReason = "nothing_selected"
)

type MissingItem struct {
	ItemID int64         `json:"item_id"`
	Query  string        `json:"query"`
	Reason MissingReason `json:"reason"`

	// Alternatives are the same position found in another live shop, so the
	// buyer can fill the gap instead of only being told about it.
	Alternatives []Alternative `json:"alternatives"`
}

type Alternative struct {
	Source     Source          `json:"source"`
	SourceName string          `json:"source_name"`
	ProductID  int64           `json:"product_id"`
	Name       string          `json:"name"`
	Price      decimal.Decimal `json:"price"`
	Stock      int32           `json:"stock"`

	Markdown
}

// Markdown is an expiry discount as a buyer is shown it.
//
// Price on the surrounding card is always what will be charged; these fields
// exist so the card can also say what it used to be and why it is not that any
// more. Both are needed together — a lower number with nothing to compare it to
// is not a discount, and a discount with no reason beside it is a shop hoping
// nobody asks what is wrong with the stock.
type Markdown struct {
	// The label price, present only when it differs from what is charged.
	OldPrice *decimal.Decimal `json:"old_price,omitempty"`

	DiscountPct int32 `json:"discount_pct,omitzero"`

	// Always names the expiry as the cause: «срок годности до 12.11 — скидка
	// 20%». Never a generic promotion, in any wording. Written by code from the
	// batch's own date, so it is a fact somebody can look up rather than a
	// marketing line.
	DiscountReason string `json:"discount_reason,omitempty"`
}

type CartShopTotal struct {
	Source     Source          `json:"source"`
	SourceName string          `json:"source_name"`
	ItemCount  int             `json:"item_count"`
	Total      decimal.Decimal `json:"total"`
}

type CartItem struct {
	ID            int64           `json:"id"`
	Query         string          `json:"query"`
	Source        Source          `json:"source"`
	SourceName    string          `json:"source_name"`
	Role          ItemRole        `json:"role"`
	Excluded      bool            `json:"excluded"`
	RequestedQty  decimal.Decimal `json:"requested_qty,omitzero"`
	RequestedUnit string          `json:"requested_unit,omitempty"`

	// Coverage explains how the packs in the basket add up against what was
	// asked for: "2 × 500 г". Empty when there is nothing to reconcile.
	Coverage string `json:"coverage,omitempty"`

	// CoverageVerified is false when the pack size could not be read, so the
	// buyer has to check the amount themselves.
	CoverageVerified bool `json:"coverage_verified"`

	// SkinType is what the position was chosen for, carried so a substitute
	// found in another shop is ranked the same way the original was. Not sent
	// to the browser: it steers the search, it is not something the card says.
	SkinType string `json:"-"`

	// Fragrance is the same, for the axis perfume is chosen along. Carried for
	// the same reason and hidden for the same reason: an alternative fetched
	// from another shop has to be ranked by the smell the buyer asked for, and
	// the card already says which perfume it is.
	Fragrance string `json:"-"`

	Options []CartOption    `json:"options"`
	Total   decimal.Decimal `json:"total"`
	Issue   string          `json:"issue,omitempty"`

	// Note says why the position is in the shop it is in when that is not the
	// shop the list was built for: «в магазине «Садбарг» нет в наличии — взял в
	// «Ватан»». A position moved without a word would read as a mistake.
	Note string `json:"note,omitempty"`
}

type CartOption struct {
	ProductID int64           `json:"product_id"`
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Price     decimal.Decimal `json:"price"`
	Stock     int32           `json:"stock"`
	IsRx      bool            `json:"is_rx,omitzero"`
	Chosen    bool            `json:"chosen"`
	Qty       int32           `json:"qty,omitzero"`
	LineTotal decimal.Decimal `json:"line_total,omitzero"`
	Issue     string          `json:"issue,omitempty"`

	// Price above is already the discounted one, so every total on the screen
	// and every line on the receipt is right without knowing about this.
	Markdown

	// What the card shows around the name.
	//
	// Every field here is optional and most are empty for most products. The
	// card is laid out so that an option with none of them still looks
	// finished — these sharpen a choice, they do not carry it.
	ImageURL string           `json:"image_url,omitempty"`
	ImageAlt string           `json:"image_alt,omitempty"`
	Brand    string           `json:"brand,omitempty"`
	VolumeML *decimal.Decimal `json:"volume_ml,omitempty"`
	SPF      int32            `json:"spf,omitzero"`

	// The actives, already reduced to what a card can show: at most three,
	// name first and percent only when it is known. The full ingredient list
	// belongs on a product page, not on a card in a chat.
	Actives []CardActive `json:"actives,omitempty"`

	// Stores names the shops of the chain that hold this product right now,
	// short («Ватан», «Сиема Молл», «Онлайн»), in the chain's order. Computed
	// when the cart is read, never stored: stock moves.
	Stores []string `json:"stores,omitempty"`
}

// CardActive is one active ingredient as a card prints it.
type CardActive struct {
	Name string `json:"name"`
	// Percent is omitted rather than printed as zero: the catalogue stores 0
	// for "not stated on the label", and "ниацинамид 0%" is worse than
	// "ниацинамид".
	Percent *decimal.Decimal `json:"percent,omitempty"`
}

type CartUnavailable struct {
	ItemID    int64             `json:"item_id"`
	Query     string            `json:"query"`
	Reason    UnavailableReason `json:"reason"`
	ProductID int64             `json:"product_id,omitzero"`
	Name      string            `json:"name,omitempty"`
	Qty       int32             `json:"qty,omitzero"`
	Note      string            `json:"note"`
}

type ExcludeItemRequest struct {
	Excluded bool `json:"excluded"`
}

// AddAlternativeRequest fills a gap from another shop. The original position
// stays in the list, switched off, so the buyer can see what was replaced.
type AddAlternativeRequest struct {
	ProductID int64 `json:"product_id" validate:"required,min=1"`
}

type SelectProductRequest struct {
	ProductID int64  `json:"product_id" validate:"required,min=1"`
	Qty       *int32 `json:"qty,omitempty" validate:"omitempty,min=0,max=99"`
}

type ConfirmCartResponse struct {
	Cart  Cart         `json:"cart"`
	Stage SessionStage `json:"stage"`
}
