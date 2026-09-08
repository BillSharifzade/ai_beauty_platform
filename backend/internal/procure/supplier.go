// Package procure decides what to buy, from whom, how much, and whether to
// send the order at all.
//
// It sits downstream of forecast and upstream of the outbox: the forecaster
// says how much will sell, this package says what that means in money and
// cases, and the envelope in autopilot_policies says whether the agent is
// allowed to act on it alone.
package procure

import (
	"fmt"
	"math"
)

// Supplier is a source of stock, with the three numbers that decide between
// them.
type Supplier struct {
	ID         int64
	Code       string
	Name       string
	Channel    string
	ChannelRef string

	LeadTimeDays   int
	LeadStddevDays float64

	// Share of orders delivered complete and on time, 0..1.
	Reliability float64

	MinOrderAmount float64
	IsActive       bool
}

// Offer is one supplier's terms for one product.
type Offer struct {
	SupplierID    int64
	ProductID     int64
	PurchasePrice float64
	MOQ           int
	PackSize      int
	Available     bool
}

// Choice is a supplier decision with its reasoning attached.
type Choice struct {
	Supplier *Supplier
	Offer    *Offer

	// Units actually ordered after rounding up to the pack and the minimum.
	Qty int

	// What the line costs at the sticker price.
	LineCost float64

	// What it is expected to cost once being let down is priced in. This is
	// the number suppliers are ranked on.
	EffectiveUnitCost float64

	// The comparison, kept for the report.
	Considered []Comparison
	Reason     string
}

// Comparison is one supplier's showing, kept whether it won or lost.
//
// Losers are recorded on purpose. "Почему у этого поставщика" is only half an
// answer; the useful half is "а почему не у того", and it cannot be
// reconstructed later from an order that names only the winner.
type Comparison struct {
	SupplierID        int64   `json:"supplier_id"`
	Name              string  `json:"name"`
	UnitPrice         float64 `json:"unit_price"`
	Qty               int     `json:"qty"`
	LeadDays          int     `json:"lead_days"`
	Reliability       float64 `json:"reliability"`
	EffectiveUnitCost float64 `json:"effective_unit_cost"`
	Rejected          string  `json:"rejected,omitempty"`
}

// SelectionParams are the tenant's preferences between price and dependability.
type SelectionParams struct {
	// Annual cost of capital, used to price the stock a longer lead time
	// forces the shop to carry. 0.35 is a realistic number for a retailer
	// funding inventory locally, and it is what stops "дешевле" automatically
	// meaning "лучше".
	CapitalCostAnnual float64

	// What one lost sale costs, as a multiple of the item's margin. A
	// stockout costs the margin on the sale, plus some of the customer's next
	// visit — they buy the serum somewhere else, and sometimes the cleanser
	// too. 1.5 is deliberately conservative.
	StockoutPenalty float64

	// Days of demand this order is meant to cover, used to convert a lead time
	// into a quantity of carried stock.
	CoverDays int
}

func DefaultSelectionParams() SelectionParams {
	return SelectionParams{
		CapitalCostAnnual: 0.35,
		StockoutPenalty:   1.5,
		CoverDays:         30,
	}
}

// ChooseSupplier ranks the offers for one product and returns the best.
//
// The ranking is not by price, and the reason is worth stating plainly because
// "берём где дешевле" is the intuitive rule and it is wrong often enough to
// matter.
//
// A supplier's price is what they charge. What they *cost* is that price plus
// everything else the shop has to do because of them:
//
//   - Unreliability costs money. A supplier who short-ships one order in five
//     is not 20% cheaper than one who never does; the shop either carries more
//     buffer against them or loses the sale, and both are priced here.
//
//   - Lead time costs money. Twenty-six days against five means three more
//     weeks of stock sitting on a shelf, funded by someone. At a 35% cost of
//     capital that is not a rounding error.
//
//   - Pack size costs money. A supplier selling in cases of twelve, when the
//     shop needs seven, has sold five units of shelf life the shop did not
//     want — and for cosmetics, unwanted stock expires rather than waiting.
//
// Convert all of it into somoni per unit actually needed, then take the
// smallest. Cheapness usually still wins, and when it does not, the reason is
// legible.
func ChooseSupplier(
	need int,
	retailPrice float64,
	offers []Offer,
	suppliers map[int64]*Supplier,
	p SelectionParams,
) (*Choice, error) {
	if need <= 0 {
		return nil, fmt.Errorf("nothing needed")
	}

	var best *Choice
	comparisons := make([]Comparison, 0, len(offers))

	for i := range offers {
		o := &offers[i]

		s, ok := suppliers[o.SupplierID]
		if !ok {
			continue
		}

		cmp := Comparison{
			SupplierID:  s.ID,
			Name:        s.Name,
			UnitPrice:   o.PurchasePrice,
			LeadDays:    s.LeadTimeDays,
			Reliability: s.Reliability,
		}

		switch {
		case !s.IsActive:
			cmp.Rejected = "поставщик на паузе"
			comparisons = append(comparisons, cmp)
			continue
		case !o.Available:
			cmp.Rejected = "нет у поставщика"
			comparisons = append(comparisons, cmp)
			continue
		}

		qty := roundToPack(need, o.MOQ, o.PackSize)
		cmp.Qty = qty

		// The units bought beyond what is needed are not free: they occupy
		// capital and shelf life, and for a product with a real expiry they
		// may never sell at all.
		excess := float64(qty - need)

		// Capital tied up: the order's own value, held for the lead time plus
		// half the cover period on average.
		holdDays := float64(s.LeadTimeDays) + float64(p.CoverDays)/2
		capitalCost := o.PurchasePrice * (p.CapitalCostAnnual / 365) * holdDays

		// The cost of being let down. An unreliable supplier means an expected
		// shortfall, and a shortfall costs the margin the shop would have made
		// plus the follow-on.
		margin := math.Max(retailPrice-o.PurchasePrice, 0)
		shortfallRisk := (1 - s.Reliability) * margin * p.StockoutPenalty

		// Lead-time variance costs buffer. A supplier who is reliably slow can
		// be planned around; one who is unpredictable cannot, and the shop
		// pays for that in stock it holds against the possibility.
		varianceCost := o.PurchasePrice * (p.CapitalCostAnnual / 365) * s.LeadStddevDays * 2

		// Everything, spread over the units actually wanted rather than the
		// units bought — buying twelve to get seven does not make each of the
		// seven cheaper.
		total := o.PurchasePrice*float64(qty) +
			(capitalCost+shortfallRisk+varianceCost)*float64(qty) +
			excess*o.PurchasePrice*0.35 // expected write-off on the surplus

		effective := total / float64(need)
		cmp.EffectiveUnitCost = round2(effective)
		comparisons = append(comparisons, cmp)

		if best == nil || effective < best.EffectiveUnitCost {
			best = &Choice{
				Supplier:          s,
				Offer:             o,
				Qty:               qty,
				LineCost:          round2(o.PurchasePrice * float64(qty)),
				EffectiveUnitCost: round2(effective),
			}
		}
	}

	if best == nil {
		return nil, fmt.Errorf("нет доступного поставщика")
	}

	best.Considered = comparisons
	best.Reason = explainChoice(best, comparisons)
	return best, nil
}

// explainChoice writes the one sentence a person reads.
//
// Written here, in code, from the numbers that produced the decision — not
// generated later by a model looking at the outcome. A model asked to explain
// a choice it did not make will produce a fluent reason that may have nothing
// to do with why the choice was actually made, and it will be believed.
func explainChoice(best *Choice, all []Comparison) string {
	var cheapest *Comparison
	for i := range all {
		if all[i].Rejected != "" || all[i].Qty == 0 {
			continue
		}
		if cheapest == nil || all[i].UnitPrice < cheapest.UnitPrice {
			cheapest = &all[i]
		}
	}

	if cheapest == nil || cheapest.SupplierID == best.Supplier.ID {
		return fmt.Sprintf("%s — дешевле всех и по цене, и по итоговой стоимости (%.2f за штуку)",
			best.Supplier.Name, best.EffectiveUnitCost)
	}

	// The interesting case: the sticker price lost.
	return fmt.Sprintf(
		"%s дороже по прайсу (%.2f против %.2f у «%s»), но дешевле по итогу: %.2f против %.2f за штуку — "+
			"срок поставки %d дн. против %d и надёжность %.0f%% против %.0f%%",
		best.Supplier.Name, best.Offer.PurchasePrice, cheapest.UnitPrice, cheapest.Name,
		best.EffectiveUnitCost, cheapest.EffectiveUnitCost,
		best.Supplier.LeadTimeDays, cheapest.LeadDays,
		best.Supplier.Reliability*100, cheapest.Reliability*100,
	)
}

// roundToPack raises a quantity to the supplier's minimum and case size.
func roundToPack(need, moq, pack int) int {
	if pack < 1 {
		pack = 1
	}
	q := need
	if q < moq {
		q = moq
	}
	if r := q % pack; r != 0 {
		q += pack - r
	}
	return q
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }
