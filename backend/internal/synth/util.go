package synth

import (
	"math"
	"math/rand/v2"
)

func roundTo(v float64, places int) float64 {
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}

func clamp(v, lo, hi float64) float64 {
	return math.Min(math.Max(v, lo), hi)
}

func expApprox(v float64) float64 { return math.Exp(v) }

// poisson draws a count from a Poisson distribution with mean lambda.
//
// Knuth's method: fine for the small lambdas a single SKU on a single day
// produces, and it degrades to a normal approximation above 30 rather than
// looping thousands of times on a bestseller during the March spike.
func poisson(rng *rand.Rand, lambda float64) int {
	if lambda <= 0 {
		return 0
	}
	if lambda > 30 {
		v := rng.NormFloat64()*math.Sqrt(lambda) + lambda
		if v < 0 {
			return 0
		}
		return int(math.Round(v))
	}

	l := math.Exp(-lambda)
	k := 0
	p := 1.0
	for {
		p *= rng.Float64()
		if p <= l {
			return k
		}
		k++
		if k > 200 {
			return k
		}
	}
}
