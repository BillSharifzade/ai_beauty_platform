package markdown

import (
	"math"
	"strings"
	"testing"
	"time"

	"beauty-ai/internal/forecast"
)

func day(y int, m time.Month, d int) time.Time {
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

// summer is a category whose demand doubles in July and halves in January.
// Built by hand rather than estimated, so a test failure means the arithmetic
// changed and not that the estimator did.
func summer() forecast.SeasonalIndex {
	idx := forecast.FlatIndex("солнцезащитное")
	for i := range idx.Daily {
		// Day 0 is 1 January, day 181 is roughly 1 July.
		switch {
		case i >= 151 && i < 243: // June–August
			idx.Daily[i] = 2
		case i < 59 || i >= 334: // December–February
			idx.Daily[i] = 0.5
		}
	}
	idx.Estimated = true
	return idx
}

func TestDailyRateUndoesTheHorizonAndTheSeason(t *testing.T) {
	// 42 units over a 21-day horizon that carried a ×2 season is one unit a
	// day underneath, not two.
	got := DailyRate(42, 21, 2)
	if math.Abs(got-1) > 1e-9 {
		t.Fatalf("daily rate = %v, want 1", got)
	}

	// A zero or nonsense seasonal factor must not divide the rate away. The
	// column is COALESCEd to 1 in SQL, but a forecast written before that
	// column existed reads as 0 and would otherwise produce +Inf.
	if got := DailyRate(21, 21, 0); math.Abs(got-1) > 1e-9 {
		t.Fatalf("daily rate with no factor = %v, want 1", got)
	}
	if got := DailyRate(21, 0, 1); math.Abs(got-1) > 1e-9 {
		t.Fatalf("daily rate with no horizon = %v, want 1", got)
	}
}

func TestAssessSurplusIsOnHandMinusExpectedSales(t *testing.T) {
	flat := forecast.FlatIndex("крем")

	// One a day, thirty days left, forty on the shelf: ten will not sell.
	v := Assess(40, 1, flat, day(2026, time.March, 1), day(2026, time.March, 31))
	if v.DaysToExpiry != 30 {
		t.Fatalf("days = %d, want 30", v.DaysToExpiry)
	}
	if v.Surplus != 10 {
		t.Fatalf("surplus = %d, want 10 (expected %v)", v.Surplus, v.ExpectedSales)
	}

	// A shelf that clears in time has no surplus, and no negative one either:
	// "будет продано на двенадцать штук больше, чем есть" is not a number this
	// package is allowed to report.
	v = Assess(10, 1, flat, day(2026, time.March, 1), day(2026, time.March, 31))
	if v.Surplus != 0 {
		t.Fatalf("surplus = %d, want 0", v.Surplus)
	}

	// No forecast at all means nothing is expected to sell, so the whole batch
	// is at risk. Whether that is worth acting on is the engine's call.
	v = Assess(7, 0, flat, day(2026, time.March, 1), day(2026, time.March, 31))
	if v.Surplus != 7 {
		t.Fatalf("surplus without a forecast = %d, want 7", v.Surplus)
	}
}

// TestAssessSeasonOverTheExpiryWindow is the whole reason this predicate moved
// out of SQL. Two identical batches, identical rate, identical days remaining —
// and one of them sells and the other does not, because one window is July and
// the other is January.
func TestAssessSeasonOverTheExpiryWindow(t *testing.T) {
	idx := summer()
	const onHand = 60

	july := Assess(onHand, 1, idx, day(2026, time.July, 1), day(2026, time.July, 31))
	january := Assess(onHand, 1, idx, day(2026, time.January, 1), day(2026, time.January, 31))

	if july.DaysToExpiry != january.DaysToExpiry {
		t.Fatalf("windows differ: %d vs %d", july.DaysToExpiry, january.DaysToExpiry)
	}
	if july.Surplus != 0 {
		t.Fatalf("july surplus = %d (expected sales %.1f), want 0",
			july.Surplus, july.ExpectedSales)
	}
	if january.Surplus != 45 {
		t.Fatalf("january surplus = %d (expected sales %.1f), want 45",
			january.Surplus, january.ExpectedSales)
	}

	// A flat index would have called both of them the same, which is exactly
	// what the two SQL copies of this predicate did.
	flat := Assess(onHand, 1, forecast.FlatIndex("солнцезащитное"),
		day(2026, time.July, 1), day(2026, time.July, 31))
	if flat.Surplus != 30 {
		t.Fatalf("seasonless surplus = %d, want 30", flat.Surplus)
	}
}

func TestTierLadder(t *testing.T) {
	cases := []struct {
		days int
		want int
	}{
		{days: 0, want: 30},
		{days: 1, want: 30},
		{days: 30, want: 30},
		{days: 31, want: 20},
		{days: 60, want: 20},
		{days: 61, want: 10},
		{days: 90, want: 10},
		// Past the last rung there is still time to sell at full price, and
		// discounting there gives away margin on stock that was never a loss.
		{days: 91, want: 0},
		{days: 400, want: 0},
	}
	for _, c := range cases {
		if got := tierFor(c.days); got != c.want {
			t.Errorf("tierFor(%d) = %d, want %d", c.days, got, c.want)
		}
	}
}

func TestDecideAppliesTheEnvelope(t *testing.T) {
	base := Risk{
		BatchID: 1, ProductID: 2, Product: "Крем",
		OnHand: 40, UnitCost: 10, Price: 25,
		ExpiryDate:  day(2026, time.March, 20),
		HistoryDays: 400,
		Verdict:     Verdict{DaysToExpiry: 20, Surplus: 10},
		ValueAtRisk: 100,
	}
	policy := Policy{Mode: ModeShadow, MaxPct: 30, MonthlyBudget: 1e9, MinHistoryDays: 60}

	d, held := decide(&base, policy)
	if held != nil {
		t.Fatalf("held unexpectedly: %s — %s", held.Rule, held.Detail)
	}
	if d.DiscountPct != 30 {
		t.Fatalf("discount = %d%%, want 30", d.DiscountPct)
	}
	// 40 units × 25 × 30% — on hand, not surplus: the lower price is on the
	// shelf for every buyer, so the frame reserves against the whole batch.
	if d.DiscountValue != 300 {
		t.Fatalf("discount value = %v, want 300", d.DiscountValue)
	}

	// The ceiling bites, and the passport keeps the tier that was proposed so
	// the screen can say the cap was what shrank it.
	capped := policy
	capped.MaxPct = 15
	d, held = decide(&base, capped)
	if held != nil {
		t.Fatalf("held unexpectedly: %s", held.Rule)
	}
	if d.DiscountPct != 15 || d.TierPct != 30 {
		t.Fatalf("capped discount = %d%% (tier %d), want 15%% of tier 30",
			d.DiscountPct, d.TierPct)
	}

	// Cold start.
	young := base
	young.HistoryDays = 41
	if _, held = decide(&young, policy); held == nil || held.Rule != "min_history" {
		t.Fatalf("a product with 41 days of history should be held, got %+v", held)
	}

	// Not urgent yet.
	far := base
	far.Verdict.DaysToExpiry = 120
	if _, held = decide(&far, policy); held == nil || held.Rule != "not_urgent" {
		t.Fatalf("a batch 120 days out should be held, got %+v", held)
	}

	// No retail price means no discount can be expressed and none charged to
	// the frame either.
	free := base
	free.Price = 0
	if _, held = decide(&free, policy); held == nil || held.Rule != "no_price" {
		t.Fatalf("a product without a price should be held, got %+v", held)
	}
}

func TestReasonLineNamesTheCause(t *testing.T) {
	got := ReasonLine(20, day(2026, time.November, 12))
	want := "срок годности до 12.11 — скидка 20%"
	if got != want {
		t.Fatalf("reason = %q, want %q", got, want)
	}
}

func TestSentenceDistinguishesShadowFromActive(t *testing.T) {
	shadow := &RunResult{Mode: ModeShadow, Decided: 3, Positions: 3,
		ValueAtRisk: 1200, DiscountValue: 400}
	if got := Sentence(shadow); got == "" ||
		!contains(got, "предлагает уценить") || !contains(got, "теневой") {
		t.Fatalf("shadow sentence reads %q", got)
	}

	active := &RunResult{Mode: ModeActive, Decided: 3, Positions: 3,
		ValueAtRisk: 1200, DiscountValue: 400}
	if got := Sentence(active); !contains(got, "уценил") || contains(got, "теневой") {
		t.Fatalf("active sentence reads %q", got)
	}

	quiet := &RunResult{Mode: ModeShadow, Positions: 2, ValueAtRisk: 50}
	if got := Sentence(quiet); !contains(got, "уценивать пока нечего") {
		t.Fatalf("idle sentence reads %q", got)
	}
}

func contains(haystack, needle string) bool { return strings.Contains(haystack, needle) }
