package repeat

import (
	"context"
	"math"
	"time"
)

// Backtest scores the estimator against purchases it was not shown.
//
// The claim being tested is exactly one sentence: given every purchase of a
// product by a shopper except the last, how close does the median-interval
// rule land to the day the last one actually happened. Nothing else is
// claimed. In particular this does not measure whether a reminder sold
// anything — that needs the feature to be live and a control group, and
// quoting a hit rate as though it were a conversion rate would be the kind of
// number a demo should be ashamed of.
//
// Holding out the last purchase rather than a date cutoff is deliberate. A
// date cutoff scores whoever happened to buy in the window after it, which
// over-samples the frequent shoppers the estimator finds easiest; one held-out
// purchase per pair weights every shopper-product the same.
type Backtest struct {
	engine *Engine
}

func NewBacktest(e *Engine) *Backtest { return &Backtest{engine: e} }

// BacktestOptions describes one scored run.
//
// No tolerance here: the tolerance belongs to the scoring, not to the reading,
// and building the trials once means every threshold can be scored without
// going back to the database.
type BacktestOptions struct {
	TenantID    int64
	AsOf        time.Time
	HistoryDays int
}

// Trial is one held-out purchase, and the two dates that get compared.
type Trial struct {
	ExpectedOn         time.Time
	ActualOn           time.Time
	MedianIntervalDays float64

	// The estimate's own confidence, carried so the score can be read at the
	// threshold the product actually acts on. An average over every pair the
	// arithmetic admits is not the number a reminder is sent on — the reminder
	// is sent on the confident ones, and those are the ones a demo may quote.
	Confidence float64
}

// Score is what a backtest found.
type Score struct {
	Pairs int

	// Fraction of held-out purchases predicted within the tolerance.
	HitRate float64
	Hits    int

	// Mean absolute error, in days. The number to quote beside the hit rate:
	// a hit rate alone hides whether the misses are near misses or nonsense.
	MAEDays float64

	// Mean signed error. Positive means the estimator is late — it expected
	// the purchase after it happened — which for a reminder is the expensive
	// direction, since the shopper has already run out and bought elsewhere.
	BiasDays float64

	// The middle miss. Reported because a handful of shoppers who bought once
	// a year and then twice in a week drag a mean far enough to make a decent
	// estimator look broken.
	MedianAbsErrorDays float64
}

// ScoreTrials is the whole metric, separated from the database so it can be
// tested against hand-written cases rather than against whatever the synthetic
// generator happened to produce.
//
// tolerance is the half-width of the hit window as a fraction of the pair's
// own median interval. 0.25 means a monthly product counts as predicted if the
// reminder is within a week of right — which is the tolerance a reminder
// actually needs, since a shampoo bought a week early is still bought.
// Relative rather than absolute, because "within five days" is a tight claim
// on a fortnightly cycle and a trivial one on an annual.
func ScoreTrials(trials []Trial, tolerance float64) Score {
	if len(trials) == 0 {
		return Score{}
	}

	errs := make([]float64, 0, len(trials))
	var sumAbs, sumSigned float64
	hits := 0

	for _, t := range trials {
		signed := dayOf(t.ActualOn).Sub(dayOf(t.ExpectedOn)).Hours() / 24
		abs := math.Abs(signed)

		errs = append(errs, abs)
		sumAbs += abs
		sumSigned += signed

		if abs <= tolerance*t.MedianIntervalDays {
			hits++
		}
	}

	n := float64(len(trials))
	return Score{
		Pairs:              len(trials),
		Hits:               hits,
		HitRate:            float64(hits) / n,
		MAEDays:            sumAbs / n,
		BiasDays:           sumSigned / n,
		MedianAbsErrorDays: median(errs),
	}
}

// Trials builds the held-out comparisons for the estimator and for the
// baseline it has to beat.
//
// The baseline is "the next gap will be the same as the last one" — what a
// shop assistant does from memory, and what the median rule has to be worth
// more than to justify a table and a nightly job. It needs the same held-out
// purchase, so both are built in one pass over the same series.
//
// Trials rather than scores, because the useful question is not "how good is
// this on average" but "how good is it on the predictions that get acted on".
// The caller filters; scoring is a pure function over what is left.
func (b *Backtest) Trials(ctx context.Context, opts BacktestOptions) (model, naive []Trial, err error) {
	series, err := b.engine.History(ctx, opts.TenantID, opts.AsOf, opts.HistoryDays)
	if err != nil {
		return nil, nil, err
	}

	for _, s := range series {
		days := normalise(s.Days)

		// Three purchases, not two: holding out the last must leave enough
		// behind to estimate from, and two purchases minus one is a date with
		// no interval attached.
		if len(days) < MinPurchases+1 {
			continue
		}

		seen := days[:len(days)-1]
		actual := days[len(days)-1]

		est, ok := Predict(seen)
		if !ok {
			continue
		}

		model = append(model, Trial{
			ExpectedOn:         est.ExpectedOn,
			ActualOn:           actual,
			MedianIntervalDays: est.MedianIntervalDays,
			Confidence:         est.Confidence,
		})

		lastGap := seen[len(seen)-1].Sub(seen[len(seen)-2]).Hours() / 24
		naive = append(naive, Trial{
			ExpectedOn:         seen[len(seen)-1].AddDate(0, 0, int(math.Round(lastGap))),
			ActualOn:           actual,
			MedianIntervalDays: est.MedianIntervalDays,
			Confidence:         est.Confidence,
		})
	}

	return model, naive, nil
}

// AtLeast keeps the trials whose estimate was at least this confident.
func AtLeast(trials []Trial, confidence float64) []Trial {
	out := make([]Trial, 0, len(trials))
	for _, t := range trials {
		if t.Confidence >= confidence {
			out = append(out, t)
		}
	}
	return out
}
