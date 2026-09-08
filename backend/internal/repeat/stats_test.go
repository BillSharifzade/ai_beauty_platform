package repeat

import (
	"math"
	"math/rand/v2"
	"testing"
	"time"
)

func day(s string) time.Time {
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		panic(err)
	}
	return t
}

func days(list ...string) []time.Time {
	out := make([]time.Time, 0, len(list))
	for _, s := range list {
		out = append(out, day(s))
	}
	return out
}

func TestPredictSteadyCadence(t *testing.T) {
	est, ok := Predict(days("2026-01-01", "2026-02-01", "2026-03-01", "2026-04-01"))
	if !ok {
		t.Fatal("a four-purchase monthly series must produce an estimate")
	}

	// January→February is 31 days, February→March 28, March→April 31. The
	// median of {31, 28, 31} is 31.
	if est.MedianIntervalDays != 31 {
		t.Errorf("median interval = %v, want 31", est.MedianIntervalDays)
	}
	if est.Purchases != 4 {
		t.Errorf("purchases = %d, want 4", est.Purchases)
	}
	if got, want := est.ExpectedOn, day("2026-05-02"); !got.Equal(want) {
		t.Errorf("expected_on = %s, want %s", got.Format(time.DateOnly), want.Format(time.DateOnly))
	}
	// Three intervals of five, and a spread of nought — the February gap is
	// the only deviation, so the median deviation is zero.
	if est.SpreadDays != 0 {
		t.Errorf("spread = %v, want 0", est.SpreadDays)
	}
	if math.Abs(est.Confidence-0.6) > 1e-9 {
		t.Errorf("confidence = %v, want 0.6", est.Confidence)
	}
}

func TestPredictRejectsTooFewPurchases(t *testing.T) {
	if _, ok := Predict(days("2026-01-01")); ok {
		t.Error("one purchase is not a cadence")
	}
	if _, ok := Predict(nil); ok {
		t.Error("no purchases is not a cadence")
	}
}

func TestPredictCollapsesSameDayPurchases(t *testing.T) {
	// Two bottles on one till roll, then two more a month later. Counting the
	// receipt lines rather than the days would put a zero-day interval into
	// the median and predict a purchase tomorrow.
	est, ok := Predict(days(
		"2026-01-10", "2026-01-10",
		"2026-02-10", "2026-02-10",
		"2026-03-12",
	))
	if !ok {
		t.Fatal("three distinct purchase days must produce an estimate")
	}
	if est.Purchases != 3 {
		t.Errorf("purchases = %d, want 3 distinct days", est.Purchases)
	}
	if est.MedianIntervalDays < 29 || est.MedianIntervalDays > 31 {
		t.Errorf("median interval = %v, want roughly a month", est.MedianIntervalDays)
	}
}

func TestPredictRejectsIntervalsOutsideTheBand(t *testing.T) {
	// A shopping trip split across two receipts on consecutive days.
	if _, ok := Predict(days("2026-01-01", "2026-01-03", "2026-01-05")); ok {
		t.Error("two-day gaps are not a repeat cycle")
	}

	// Two purchases eighteen months apart: arithmetically an interval, in no
	// useful sense a cadence.
	if _, ok := Predict(days("2024-01-01", "2025-07-01")); ok {
		t.Error("an interval beyond a year must be rejected")
	}
}

func TestConfidenceRewardsEvidenceAndSteadiness(t *testing.T) {
	// Six purchases, exactly 30 days apart: five intervals, no spread.
	metronome := days(
		"2026-01-01", "2026-01-31", "2026-03-02", "2026-04-01",
		"2026-05-01", "2026-05-31",
	)
	steady, ok := Predict(metronome)
	if !ok {
		t.Fatal("metronome series must produce an estimate")
	}
	if steady.Confidence != 1 {
		t.Errorf("confidence = %v, want 1 for five clean intervals", steady.Confidence)
	}

	// The same number of purchases, gaps all over the place.
	erratic, ok := Predict(days(
		"2026-01-01", "2026-01-08", "2026-03-15", "2026-03-25",
		"2026-07-01", "2026-07-10",
	))
	if !ok {
		t.Fatal("erratic series still produces an estimate")
	}
	if erratic.Confidence >= steady.Confidence {
		t.Errorf("erratic confidence %v must be below steady %v",
			erratic.Confidence, steady.Confidence)
	}

	// One interval is the weakest admissible evidence and must say so.
	single, ok := Predict(days("2026-01-01", "2026-01-31"))
	if !ok {
		t.Fatal("two purchases must produce an estimate")
	}
	if single.Confidence > 0.2 {
		t.Errorf("confidence = %v, want no more than 0.2 off a single interval",
			single.Confidence)
	}
}

func TestDueUsesTheGraceWindow(t *testing.T) {
	est, ok := Predict(days("2026-01-01", "2026-01-31", "2026-03-02"))
	if !ok {
		t.Fatal("expected an estimate")
	}
	// Expected on 2026-04-01, so the reminder opens three days early.
	if est.Due(day("2026-03-28")) {
		t.Error("four days early is too early")
	}
	if !est.Due(day("2026-03-29")) {
		t.Error("three days early is inside the grace window")
	}
	if !est.Due(day("2026-04-20")) {
		t.Error("overdue is still due")
	}

	if got := est.DaysOverdue(day("2026-03-29")); got != 0 {
		t.Errorf("days overdue before the date = %d, want 0", got)
	}
	if got := est.DaysOverdue(day("2026-04-11")); got != 10 {
		t.Errorf("days overdue = %d, want 10", got)
	}
}

func TestScoreTrials(t *testing.T) {
	trials := []Trial{
		// Dead on.
		{ExpectedOn: day("2026-03-01"), ActualOn: day("2026-03-01"), MedianIntervalDays: 30},
		// Six days early: inside 25% of thirty days.
		{ExpectedOn: day("2026-03-01"), ActualOn: day("2026-03-07"), MedianIntervalDays: 30},
		// Nine days late: outside it.
		{ExpectedOn: day("2026-03-01"), ActualOn: day("2026-03-10"), MedianIntervalDays: 30},
		// Nine days late on an annual cycle: comfortably inside.
		{ExpectedOn: day("2026-03-01"), ActualOn: day("2026-03-10"), MedianIntervalDays: 300},
	}

	s := ScoreTrials(trials, 0.25)

	if s.Pairs != 4 {
		t.Errorf("pairs = %d, want 4", s.Pairs)
	}
	if s.Hits != 3 {
		t.Errorf("hits = %d, want 3", s.Hits)
	}
	if math.Abs(s.HitRate-0.75) > 1e-9 {
		t.Errorf("hit rate = %v, want 0.75", s.HitRate)
	}
	// |0| + |6| + |9| + |9| = 24 over four trials.
	if math.Abs(s.MAEDays-6) > 1e-9 {
		t.Errorf("MAE = %v, want 6", s.MAEDays)
	}
	// All the errors are late, so the bias must be positive and equal to the
	// MAE here — the direction that matters, since a late reminder reaches a
	// shopper who has already bought elsewhere.
	if math.Abs(s.BiasDays-6) > 1e-9 {
		t.Errorf("bias = %v, want +6", s.BiasDays)
	}
	// Middle of {0, 6, 9, 9} is (6+9)/2.
	if math.Abs(s.MedianAbsErrorDays-7.5) > 1e-9 {
		t.Errorf("median abs error = %v, want 7.5", s.MedianAbsErrorDays)
	}
}

func TestScoreTrialsCountsEarlyAndLateAlike(t *testing.T) {
	s := ScoreTrials([]Trial{
		{ExpectedOn: day("2026-03-10"), ActualOn: day("2026-03-01"), MedianIntervalDays: 30},
		{ExpectedOn: day("2026-03-01"), ActualOn: day("2026-03-10"), MedianIntervalDays: 30},
	}, 0.25)

	if math.Abs(s.MAEDays-9) > 1e-9 {
		t.Errorf("MAE = %v, want 9", s.MAEDays)
	}
	if math.Abs(s.BiasDays) > 1e-9 {
		t.Errorf("bias = %v, want 0 when the misses cancel", s.BiasDays)
	}
}

func TestScoreTrialsEmpty(t *testing.T) {
	if s := ScoreTrials(nil, 0.25); s.Pairs != 0 || s.HitRate != 0 {
		t.Errorf("empty score = %+v, want zeroes", s)
	}
}

func TestMedian(t *testing.T) {
	cases := []struct {
		in   []float64
		want float64
	}{
		{nil, 0},
		{[]float64{4}, 4},
		{[]float64{3, 1, 2}, 2},
		{[]float64{4, 1, 3, 2}, 2.5},
	}
	for _, c := range cases {
		if got := median(c.in); got != c.want {
			t.Errorf("median(%v) = %v, want %v", c.in, got, c.want)
		}
	}
}

func TestMedianDoesNotReorderItsInput(t *testing.T) {
	in := []float64{3, 1, 2}
	_ = median(in)
	if in[0] != 3 {
		t.Errorf("median reordered its argument: %v", in)
	}
}

// TestRecoversAKnownCadence is the estimator's own sanity check, and the
// control for the number the backtest prints against real data.
//
// It builds four hundred shoppers whose cadence exists by construction — a
// cycle between six and seventeen weeks, jittered by a tenth either way, which
// is roughly how a person actually reorders a shampoo — and then scores the
// same held-out-last-purchase test the command-line backtest runs. If this
// passes and the live backtest is poor, the estimator is not the thing at
// fault; the data has no cadence in it to find.
//
// That is not a hypothetical. The synthetic generator's regularPool computes a
// `nextDue` date per customer and product and never reads it back
// (internal/synth/demand.go), so its "regulars" are handed products by a
// weighted coin flip rather than on a schedule. The intervals in the seeded
// database are therefore close to memoryless, and no estimator can predict
// them — including this one, which is why its live hit rate sits near the
// naive baseline's.
func TestRecoversAKnownCadence(t *testing.T) {
	rng := rand.New(rand.NewPCG(11, 27))

	var trials []Trial
	start := day("2024-01-01")

	for range 400 {
		cycle := 42 + rng.IntN(78)
		purchases := 6 + rng.IntN(5)

		when := start.AddDate(0, 0, rng.IntN(60))
		history := make([]time.Time, 0, purchases)
		for range purchases {
			history = append(history, when)
			jitter := int(math.Round(float64(cycle) * (rng.Float64()*0.2 - 0.1)))
			when = when.AddDate(0, 0, cycle+jitter)
		}

		seen := history[:len(history)-1]
		est, ok := Predict(seen)
		if !ok {
			t.Fatalf("a %d-day cadence over %d purchases must be estimable", cycle, purchases)
		}

		trials = append(trials, Trial{
			ExpectedOn:         est.ExpectedOn,
			ActualOn:           history[len(history)-1],
			MedianIntervalDays: est.MedianIntervalDays,
			Confidence:         est.Confidence,
		})
	}

	s := ScoreTrials(trials, 0.25)

	if s.HitRate < 0.9 {
		t.Errorf("hit rate = %.3f on a constructed cadence, want at least 0.9", s.HitRate)
	}
	if s.MAEDays > 8 {
		t.Errorf("MAE = %.1f days on a constructed cadence, want at most 8", s.MAEDays)
	}
	// The estimator must not lean early or late by construction: a reminder
	// with a built-in bias is worse than a noisy one, because the noise
	// averages out over a shop and the bias does not.
	if math.Abs(s.BiasDays) > 3 {
		t.Errorf("bias = %+.1f days, want within 3 of zero", s.BiasDays)
	}

	t.Logf("constructed cadence: hit %.1f%%, MAE %.1f дн., смещение %+.1f",
		s.HitRate*100, s.MAEDays, s.BiasDays)
}
