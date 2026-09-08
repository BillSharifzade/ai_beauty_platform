package synth

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"
)

// smallWorld is a chain small enough to simulate in a test and long enough for
// the slowest repeat cycle in the catalogue to come round four times.
func smallWorld(t *testing.T, seed uint64) *World {
	t.Helper()

	rng := rand.New(rand.NewPCG(seed, seed^0x9e3779b9))

	from := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 540)

	products := BuildCatalogue(rng, 160)
	params := DefaultSimulateParams(from, to)
	params.Regulars = 300

	return Simulate(rng, products, DefaultShops, params)
}

type pairKey struct {
	ref     string
	product int
}

// purchaseDays reduces a world's receipts to the distinct days each regular
// bought each product, exactly as repeat.History reduces the till roll: two
// bottles on one visit is one purchase occasion, and counting it twice would
// invent a zero-day interval that is nobody's cadence.
func purchaseDays(w *World) map[pairKey][]time.Time {
	out := map[pairKey][]time.Time{}

	for _, r := range w.Receipts {
		if len(r.CustomerID) < 5 || r.CustomerID[:5] != "cust-" {
			continue
		}
		day := time.Date(r.At.Year(), r.At.Month(), r.At.Day(), 0, 0, 0, 0, time.UTC)
		for _, l := range r.Lines {
			// The same regular is never handed the same product twice in a day
			// by the pool, but a shop index is not part of the key here and the
			// receipts are already per shop, so guard anyway.
			k := pairKey{r.CustomerID, l.ProductIdx}
			if days := out[k]; len(days) > 0 && days[len(days)-1].Equal(day) {
				continue
			}
			out[k] = append(out[k], day)
		}
	}

	for k := range out {
		slices.SortFunc(out[k], func(a, b time.Time) int { return a.Compare(b) })
	}
	return out
}

func medianOf(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := slices.Clone(v)
	slices.Sort(s)
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}

// TestRegularsBuyOnTheirDeclaredCycle is the generator's half of the contract
// the repeat estimator is scored against.
//
// internal/repeat's TestRecoversAKnownCadence proves the estimator finds a
// cadence that is there; this proves the seeded world contains one. Both have
// to hold, and for a long time neither implied the other: the pool computed a
// nextDue date and never read it, so a "regular" was handed products by a
// weighted coin flip and the intervals in the database were near-memoryless.
func TestRegularsBuyOnTheirDeclaredCycle(t *testing.T) {
	w := smallWorld(t, 7)
	pairs := purchaseDays(w)

	var (
		ratios   []float64
		measured int
		within   int
	)

	for k, days := range pairs {
		if len(days) < 4 {
			continue
		}
		cycle := float64(w.Products[k.product].RepeatCycleDays)
		if cycle <= 0 {
			t.Fatalf("%s repeatedly bought %s, which has no repeat cycle",
				k.ref, w.Products[k.product].Name)
		}

		intervals := make([]float64, 0, len(days)-1)
		for i := 1; i < len(days); i++ {
			intervals = append(intervals, days[i].Sub(days[i-1]).Hours()/24)
		}

		r := medianOf(intervals) / cycle
		ratios = append(ratios, r)
		measured++
		if math.Abs(r-1) <= 0.25 {
			within++
		}
	}

	if measured < 200 {
		t.Fatalf("only %d regular-product pairs with four purchases: too few to say anything", measured)
	}

	// The pooled median first: a cadence that is present but systematically
	// early or late is a ground truth the estimator cannot be scored against,
	// because its bias would be indistinguishable from the estimator's.
	pooled := medianOf(ratios)
	if math.Abs(pooled-1) > 0.25 {
		t.Errorf("median interval is %.2f× the declared cycle over %d pairs, want within ±25%%",
			pooled, measured)
	}

	// And then the spread: most individual pairs, not merely the average, must
	// sit near their own product's cycle. The gate can produce a good pooled
	// number out of a mixture of far-too-fast and far-too-slow pairs, and that
	// mixture is exactly what a queue in front of a slow-moving shelf looks
	// like.
	share := float64(within) / float64(measured)
	if share < 0.7 {
		t.Errorf("only %.0f%% of %d pairs have a median interval within ±25%% of their cycle, want at least 70%%",
			share*100, measured)
	}

	t.Logf("%d pairs, pooled median %.2f× cycle, %.0f%% within ±25%%",
		measured, pooled, share*100)
}

// TestRegularsTakeAMeaningfulShareOfUnits guards the other direction.
//
// Gating attribution on a due date can only ever take units away from regulars,
// and a gate tight enough to leave the pool with nothing would pass the cadence
// test above on a handful of pairs while making the repeat model untrainable.
// The share is not RepeatShare — that is a ceiling now — it is what the pool's
// standing routines actually consume.
func TestRegularsTakeAMeaningfulShareOfUnits(t *testing.T) {
	w := smallWorld(t, 7)

	var regular, total int
	for _, r := range w.Receipts {
		for _, l := range r.Lines {
			total += l.Qty
			if len(r.CustomerID) >= 5 && r.CustomerID[:5] == "cust-" {
				regular += l.Qty
			}
		}
	}

	if total == 0 {
		t.Fatal("no units sold at all")
	}
	share := float64(regular) / float64(total)
	if share < 0.01 {
		t.Errorf("only %.2f%% of units went to regulars, want at least 1%%", share*100)
	}
	t.Logf("regulars took %d of %d units (%.1f%%)", regular, total, share*100)
}

// TestSimulateIsReproducible is the promise cmd/synth's -seed flag makes.
//
// The cadence gate reads a per-slot due date and picks among the regulars it
// finds due, which is the kind of thing that acquires an iteration order from a
// map without anyone noticing. Two runs of the same seed differing would mean
// every backtest number in this project stopped being comparable to the last
// one, for a reason nobody would look for here.
func TestSimulateIsReproducible(t *testing.T) {
	a, b := smallWorld(t, 3), smallWorld(t, 3)

	if len(a.Receipts) != len(b.Receipts) {
		t.Fatalf("receipt counts differ: %d vs %d", len(a.Receipts), len(b.Receipts))
	}
	for i := range a.Receipts {
		x, y := a.Receipts[i], b.Receipts[i]
		if x.CustomerID != y.CustomerID || !x.At.Equal(y.At) || len(x.Lines) != len(y.Lines) {
			t.Fatalf("receipt %d differs: %+v vs %+v", i, x, y)
		}
	}
}
