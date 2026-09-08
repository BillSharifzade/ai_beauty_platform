// Package forecast turns sales history into the numbers the autopilot spends
// money on.
//
// Everything here is deterministic arithmetic. No model is called, and that is
// a design decision rather than an omission: a language model asked how many
// serums to order returns a plausible number that differs between runs, cannot
// be backtested, and cannot be explained except by asking it again. The
// numbers in this package can be recomputed exactly, scored against a holdout,
// and reconstructed from the `working` field months later when someone asks
// why an order was that size.
//
// The model's job comes after: it reads the passport this package produces and
// writes the sentence a human reads. It never authors the number.
//
// # Leakage
//
// Every function here takes an explicit cutoff and may look at nothing after
// it. That is enforced by the shape of the API rather than by discipline —
// `Slice` returns a window, and the estimators take that window, so there is no
// path by which a seasonal index for March is computed from the March it is
// about to predict. Getting this wrong does not produce an obviously broken
// forecast; it produces an excellent one that collapses in production, which is
// much worse.
package forecast

import (
	"math"
	"time"
)

// Series is one product's daily demand history in one shop.
type Series struct {
	ProductID int64
	TenantID  int64

	// Contiguous days, ascending, with no gaps. Zero-sale days are present as
	// zeros: an intermittent series with its zeros removed is a different and
	// much more optimistic series.
	Days []time.Time
	Qty  []float64

	// Whether the product was buyable that day.
	//
	// A zero on a day the shelf was empty is censored demand, not absence of
	// demand. Treating the two alike teaches the estimator to order less of
	// exactly the products that keep selling out — the failure compounds,
	// because each under-order causes more stockouts, which censor more days.
	InStock []bool

	// Category, used to borrow a seasonal shape from products that share one.
	ProductType string
}

// Len is the number of days held.
func (s *Series) Len() int { return len(s.Qty) }

// IndexAt returns the position of the first day not before t, or Len() if
// every day precedes it.
func (s *Series) IndexAt(t time.Time) int {
	lo, hi := 0, len(s.Days)
	for lo < hi {
		mid := (lo + hi) / 2
		if s.Days[mid].Before(t) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return lo
}

// Window is a half-open range of positions into a Series.
type Window struct {
	From, To int
}

// Before returns the window of everything strictly earlier than cutoff.
//
// This is the only way an estimator obtains data. Passing a Series and a date
// and trusting the estimator to respect it is how leakage gets written by
// accident; handing it a window that cannot reach past the cutoff is how it
// gets prevented by construction.
func (s *Series) Before(cutoff time.Time) Window {
	return Window{From: 0, To: s.IndexAt(cutoff)}
}

// Observed returns the demand values in w, with censored days removed.
//
// Censored days are dropped rather than zeroed, and the count of dropped days
// is returned so the caller can scale a rate rather than a total. Dropping
// without scaling would understate demand by exactly the stockout rate, which
// is the same bias, more quietly.
func (s *Series) Observed(w Window) (values []float64, censored int) {
	values = make([]float64, 0, w.To-w.From)
	for i := w.From; i < w.To && i < len(s.Qty); i++ {
		if !s.InStock[i] {
			censored++
			continue
		}
		values = append(values, s.Qty[i])
	}
	return values, censored
}

// stats describes a demand series well enough to choose an estimator for it.
//
// The classification is Syntetos–Boylan–Johnston's: the average interval
// between sales, and the variability of the sizes when they happen. It matters
// because the methods that work on a bestseller selling forty a day are the
// ones that fail worst on a niche serum selling three a month, and a catalogue
// of nine hundred SKUs contains a great deal more of the second kind.
type stats struct {
	n         int
	nonZero   int
	total     float64
	mean      float64
	adi       float64 // average demand interval, in days
	cv2       float64 // squared coefficient of variation of non-zero sizes
	censored  int
	firstSale int
}

func describe(values []float64, censored int) stats {
	st := stats{n: len(values), censored: censored, firstSale: -1}
	if st.n == 0 {
		return st
	}

	var sizes []float64
	for i, v := range values {
		st.total += v
		if v > 0 {
			st.nonZero++
			sizes = append(sizes, v)
			if st.firstSale < 0 {
				st.firstSale = i
			}
		}
	}

	st.mean = st.total / float64(st.n)

	if st.nonZero == 0 {
		st.adi = math.Inf(1)
		return st
	}

	st.adi = float64(st.n) / float64(st.nonZero)

	var sm, sv float64
	for _, v := range sizes {
		sm += v
	}
	sm /= float64(len(sizes))
	for _, v := range sizes {
		sv += (v - sm) * (v - sm)
	}
	if len(sizes) > 1 && sm > 0 {
		sv /= float64(len(sizes) - 1)
		st.cv2 = sv / (sm * sm)
	}

	return st
}
