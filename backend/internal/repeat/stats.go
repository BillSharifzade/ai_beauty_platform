// Package repeat estimates when a shopper will need a product again.
//
// The arithmetic here is deliberately small: sort the days somebody bought a
// thing, take the gaps between them, take the middle gap. That is the whole
// model. It is written as a package with its own backtest rather than as a
// query because of what the estimate is used for — the assistant opens a
// conversation with it, unprompted, and tells a person something about their
// own habits. A number that starts a sentence a buyer did not ask for has to
// be one somebody has scored.
//
// The division of labour is the project's: statistics count, the model only
// phrases. Nothing in this package talks to a model, and nothing that talks to
// a model is allowed to change a date or a confidence.
package repeat

import (
	"math"
	"slices"
	"time"
)

const (
	// Two purchases is one interval, which is the least that can be called a
	// cadence at all. It is admitted rather than excluded because the shop
	// genuinely knows something at that point — but see confidence: one
	// interval scores 0.2, and the screens treat it accordingly.
	MinPurchases = 2

	// Gaps outside this band are not cadence.
	//
	// Below the floor is one shopping trip split across two receipts, or a
	// register re-ring; predicting from it produces a reminder days after the
	// purchase. Above the ceiling the "cycle" is two unrelated purchases a
	// year apart, and the median of two such gaps says nothing about the next
	// one. Both would be arithmetically fine and both would produce sentences
	// a person would recognise as nonsense.
	MinIntervalDays = 5
	MaxIntervalDays = 365

	// How early the reminder is allowed to be. A shampoo that runs out on
	// Friday is no use being mentioned on Friday, and a cosmetics purchase is
	// rarely urgent enough to want more than a few days' notice.
	DueGraceDays = 3

	// The interval count at which evidence stops being the binding constraint.
	// Five gaps — six purchases — is where adding another one stops changing
	// the median much, so it is where confidence stops rewarding it.
	fullEvidenceIntervals = 5

	// Below this the assistant says nothing.
	//
	// The threshold is not a taste decision, it is where the backtest stops
	// embarrassing itself: below it the estimate is no better than guessing
	// that the next gap matches the last, and a reminder built on it would be
	// a sentence about somebody's habits that is simply wrong. The retention
	// dashboard shows everything — an operator reading a table can weigh a
	// weak row — but nothing unprompted is said to a buyer under it.
	NudgeConfidenceFloor = 0.5
)

// Estimate is what the statistics concluded about one shopper and one product.
type Estimate struct {
	// Distinct days this product was bought. Days, not receipts: two lines of
	// the same shampoo on one till roll is one purchase occasion, and counting
	// it twice would invent a zero-day interval.
	Purchases int

	LastBought time.Time

	MedianIntervalDays float64

	// Median absolute deviation of the intervals from the median. Zero means
	// a metronome; a spread as large as the median itself means the gaps carry
	// no signal, and confidence falls to zero there.
	SpreadDays float64

	ExpectedOn time.Time

	// 0..1. Not a probability of anything — there is no calibrated event here
	// — but a monotone score in the two things that make an interval estimate
	// trustworthy: how many gaps were seen, and how alike they were.
	Confidence float64
}

// Predict turns one shopper's purchase days for one product into a statement
// about when they will need it again.
//
// The second return is false when there is nothing honest to say: too few
// purchases, or a cadence outside the band above. A caller must not fall back
// to a default in that case — the correct behaviour is to say nothing.
func Predict(days []time.Time) (Estimate, bool) {
	clean := normalise(days)
	if len(clean) < MinPurchases {
		return Estimate{}, false
	}

	intervals := make([]float64, 0, len(clean)-1)
	for i := 1; i < len(clean); i++ {
		intervals = append(intervals, clean[i].Sub(clean[i-1]).Hours()/24)
	}

	mid := median(intervals)
	if mid < MinIntervalDays || mid > MaxIntervalDays {
		return Estimate{}, false
	}

	deviations := make([]float64, len(intervals))
	for i, v := range intervals {
		deviations[i] = math.Abs(v - mid)
	}
	spread := median(deviations)

	last := clean[len(clean)-1]

	return Estimate{
		Purchases:          len(clean),
		LastBought:         last,
		MedianIntervalDays: mid,
		SpreadDays:         spread,
		ExpectedOn:         last.AddDate(0, 0, int(math.Round(mid))),
		Confidence:         confidence(len(intervals), mid, spread),
	}, true
}

// confidence multiplies the two independent reasons to doubt an estimate.
//
// Multiplied rather than averaged because either one alone is fatal. A single
// gap between two purchases is a coin toss however clean it looks, and a
// perfectly sampled series whose gaps run from three weeks to three months
// has no cadence to be confident about. An average would let one excuse the
// other and hand a nudge a respectable-looking 0.5 in both cases.
func confidence(intervals int, mid, spread float64) float64 {
	evidence := math.Min(float64(intervals)/fullEvidenceIntervals, 1)
	steadiness := 1 - math.Min(spread/mid, 1)

	// Two decimals, so the same history always yields the same stored number
	// and a diff between two nightly runs means something changed in the data.
	return math.Round(evidence*steadiness*100) / 100
}

// Due reports whether the reminder may be sent today.
func (e Estimate) Due(today time.Time) bool {
	return !dayOf(today).Before(e.ExpectedOn.AddDate(0, 0, -DueGraceDays))
}

// DaysOverdue is how late the expected purchase is, and zero before it.
func (e Estimate) DaysOverdue(today time.Time) int {
	d := int(dayOf(today).Sub(e.ExpectedOn).Hours() / 24)
	return max(d, 0)
}

// normalise reduces receipts to purchase occasions: midnight-truncated,
// deduplicated, ascending.
func normalise(days []time.Time) []time.Time {
	if len(days) == 0 {
		return nil
	}

	out := make([]time.Time, 0, len(days))
	for _, d := range days {
		out = append(out, dayOf(d))
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })

	return slices.CompactFunc(out, func(a, b time.Time) bool { return a.Equal(b) })
}

func dayOf(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// median of a slice the caller does not mind being reordered's copy.
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}

	sorted := slices.Clone(values)
	slices.Sort(sorted)

	n := len(sorted)
	if n%2 == 1 {
		return sorted[n/2]
	}
	return (sorted[n/2-1] + sorted[n/2]) / 2
}
