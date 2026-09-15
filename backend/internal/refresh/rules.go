// Package refresh is the take-back programme: the shop takes empty containers back for
// recycling and gives bonuses for them.
//
// The programme has two ends. The buyer's end is in the tracker: declare
// what is in the bag, get a code, show it at the counter, watch the balance.
// The shop's end is in the admin: a queue of codes, a person who looks in
// the bag and presses accept, and the figures over it all. Between them is
// a ledger, and the ledger is the only place a balance exists.
//
// The rules below — what is taken, what it earns, how much of a basket
// points may cover — are data rather than prompt text. The assistant reads
// them into its fact sheet and the two screens read them into their tables,
// so a change here lands in all three places at once.
package refresh

import (
	"crypto/rand"
	"fmt"
	"math"
	"strings"

	"beauty-ai/internal/brand"
)

// Material is one kind of container the programme takes back, and what it
// is worth.
type Material struct {
	Code     string `json:"code"`
	Label    string `json:"label"`
	Points   int    `json:"points"`
	Accepted bool   `json:"accepted"`
	// How to prepare it, in the words the counter uses.
	How string `json:"how"`
}

// Materials is the vocabulary, in the order it is shown. The one that is not
// accepted stays in the list so the screen can say so instead of leaving a
// person to find out at the counter.
var Materials = []Material{
	{Code: "glass", Label: "Стекло", Points: 5, Accepted: true,
		How: "Сполоснуть; крышку снять и сдать отдельно."},
	{Code: "plastic", Label: "Пластик", Points: 3, Accepted: true,
		How: "Пустой и сполоснутый флакон; этикетку снимать не нужно."},
	{Code: "pump", Label: "Помпа / дозатор", Points: 4, Accepted: true,
		How: "Снять с флакона и сдать отдельно: внутри пружина, она идёт в другой поток."},
	{Code: "tube", Label: "Туба", Points: 2, Accepted: true,
		How: "Выдавить остаток, сполоснуть горлышко."},
	{Code: "aerosol", Label: "Аэрозоль", Points: 0, Accepted: false,
		How: "Баллоны под давлением не принимаем — это другой вид отходов."},
}

const (
	// PointValue is what one point is worth at the till, in the tenant's
	// currency (somoni for the first tenant).
	PointValue = 1.0
	// MaxRedeemShare is how much of a basket points may cover.
	MaxRedeemShare = 0.20
	// PurchaseAccrualShare is the share of what was paid in the chat that
	// comes back as points. The shop's own programme credits purchases too
	// (its exports show points spent on one order in seven); the rate here is
	// an assumption to be set to the shop's, and it lives in one place.
	PurchaseAccrualShare = 0.05
	// MaxItemsPerReturn is lines per bag; MaxQtyPerLine containers per line.
	MaxItemsPerReturn = 10
	MaxQtyPerLine     = 20
	// MaxOpenReturns is how many undecided bags one person may have declared.
	MaxOpenReturns = 3

	codePrefix   = "HR-"
	codeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	codeLength   = 6
)

// Rules is the programme as the screens and the assistant read it.
type Rules struct {
	PointValue           float64    `json:"point_value"`
	MaxRedeemShare       float64    `json:"max_redeem_share"`
	PurchaseAccrualShare float64    `json:"purchase_accrual_share"`
	MaxItems             int        `json:"max_items"`
	MaxQty               int        `json:"max_qty"`
	MaxOpen              int        `json:"max_open"`
	Materials            []Material `json:"materials"`
}

// CurrentRules is the rules in force.
func CurrentRules() Rules {
	return Rules{
		PointValue:           PointValue,
		MaxRedeemShare:       MaxRedeemShare,
		PurchaseAccrualShare: PurchaseAccrualShare,
		MaxItems:             MaxItemsPerReturn,
		MaxQty:               MaxQtyPerLine,
		MaxOpen:              MaxOpenReturns,
		Materials:            Materials,
	}
}

// MaterialByCode looks a material up.
func MaterialByCode(code string) (Material, bool) {
	for _, m := range Materials {
		if m.Code == code {
			return m, true
		}
	}
	return Material{}, false
}

// PointsFor is what a line earns. Zero for anything the programme does not
// take, so an aerosol declared by mistake costs nothing and credits nothing.
func PointsFor(code string, qty int) int {
	m, ok := MaterialByCode(code)
	if !ok || !m.Accepted || qty <= 0 {
		return 0
	}
	return m.Points * qty
}

// MaxRedeem is the most points a basket of this total may spend: the share
// cap, then the balance, never below zero.
func MaxRedeem(total float64, balance int) int {
	if total <= 0 || balance <= 0 {
		return 0
	}
	cap := int(math.Floor(total * MaxRedeemShare / PointValue))
	if cap > balance {
		cap = balance
	}
	if cap < 0 {
		return 0
	}
	return cap
}

// AccrualFor is what a paid basket earns: the share, rounded down to whole
// points, nothing for a basket that cost nothing.
func AccrualFor(paid float64) int {
	if paid <= 0 {
		return 0
	}
	return int(math.Floor(paid * PurchaseAccrualShare / PointValue))
}

// NewCode makes a counter code: a prefix and six characters from an alphabet
// with no 0/O or 1/I, because the code is read aloud and typed at a till.
func NewCode() (string, error) {
	buf := make([]byte, codeLength)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("code: %w", err)
	}
	var b strings.Builder
	b.WriteString(codePrefix)
	for _, c := range buf {
		b.WriteByte(codeAlphabet[int(c)%len(codeAlphabet)])
	}
	return b.String(), nil
}

// NormalizeCode makes whatever was typed at the counter comparable to what
// was issued: upper case, no spaces, the prefix present, the two ambiguous
// pairs folded the way the alphabet already folds them.
func NormalizeCode(raw string) string {
	s := strings.ToUpper(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.TrimPrefix(s, codePrefix)
	s = strings.TrimPrefix(s, "HR")
	s = strings.TrimPrefix(s, "-")
	s = strings.NewReplacer("0", "O", "1", "I").Replace(s)
	// The alphabet has no O or I either: what was meant is the nearest
	// letter that is in it.
	s = strings.NewReplacer("O", "Q", "I", "L").Replace(s)
	if s == "" {
		return ""
	}
	return codePrefix + s
}

// Describe is the programme in one paragraph, for the assistant's fact
// sheet. Built from the rules so the sentence cannot say one thing while the
// table says another.
func Describe() string {
	var taken, refused []string
	for _, m := range Materials {
		if m.Accepted {
			taken = append(taken, fmt.Sprintf("%s — %d", strings.ToLower(m.Label), m.Points))
		} else {
			refused = append(refused, strings.ToLower(m.Label))
		}
	}
	s := "Магазин принимает пустую тару от косметики на переработку и начисляет баллы за штуку: " +
		strings.Join(taken, ", ") + "."
	if len(refused) > 0 {
		s += " Не принимает: " + strings.Join(refused, ", ") + "."
	}
	s += fmt.Sprintf(" Баллы — один счёт: их же начисляют за покупки в чате (%.0f%% оплаченной суммы). 1 балл = %.0f сомони; списать можно при подтверждении списка, не больше %.0f%% его суммы.",
		PurchaseAccrualShare*100, PointValue, MaxRedeemShare*100)
	s += " Заявку на сдачу тары оформляют на странице «Бьюти-трекер» в разделе " + brand.Refresh + ": получают код, показывают его на кассе, после приёмки баллы начисляются."
	return s
}
