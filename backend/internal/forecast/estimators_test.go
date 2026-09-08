package forecast

import (
	"math"
	"testing"
	"time"
)

// The seasonal index has been wrong twice: once on a monthly grid that smeared
// the 8 March spike across thirty-one days, and once with a shrinkage prior
// that halved every multiplier. Neither failure looked like a bug — both
// produced a plausible curve and a quietly worse forecast. These tests pin the
// properties that were violated.

// synth builds a series with a known shape: a flat base, a growth trend, and a
// two-day spike on 6–7 March. The estimator is not told about any of it.
func synth(days int, start time.Time, base float64) ([]time.Time, []float64) {
	ds := make([]time.Time, days)
	qs := make([]float64, days)

	for i := range days {
		d := start.AddDate(0, 0, i)
		ds[i] = d

		v := base * (1 + 0.12*float64(i)/365) // the same 12%/year drift as the world
		if d.Month() == time.March && (d.Day() == 6 || d.Day() == 7) {
			v *= 3.4
		}
		if d.Month() == time.July {
			v *= 1.8
		}
		qs[i] = v
	}
	return ds, qs
}

func TestSeasonalIndexFindsATwoDaySpike(t *testing.T) {
	// Three years, so each calendar day is observed three times.
	ds, qs := synth(1100, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), 40)

	idx := BuildSeasonalIndex("подарки", ds, qs)
	if !idx.Estimated {
		t.Fatal("на трёх годах индекс обязан оцениваться, а не оставаться плоским")
	}

	march6 := idx.Daily[dayOfYear(time.Date(2025, time.March, 6, 0, 0, 0, 0, time.UTC))]
	march20 := idx.Daily[dayOfYear(time.Date(2025, time.March, 20, 0, 0, 0, 0, time.UTC))]

	// What is asserted is that the spike is *distinguishable*, not that it
	// reaches a particular height.
	//
	// The kernel deliberately trades peak height for noise resistance, so a
	// ×3.4 two-day event arrives at roughly ×1.8 — and narrowing the kernel to
	// recover the height makes the real backtest worse, because a fixed
	// calendar date lands on a different weekday each year and the smoothing is
	// what averages that out. A threshold on the height would therefore be a
	// test of my intuition rather than of the code; the backtest in
	// cmd/forecast is what governs that trade-off.
	//
	// A monthly grid would return the same value for both of these days. That
	// is the failure this must never regress to.
	if march6 < 1.5 {
		t.Errorf("всплеск 6 марта потерян: коэффициент %.2f", march6)
	}
	if march6 <= march20*1.3 {
		t.Errorf("6 марта (%.2f) должно отличаться от 20 марта (%.2f) — "+
			"иначе сетка снова размазывает пик", march6, march20)
	}
}

func TestSeasonalIndexFindsAMonthLongSeason(t *testing.T) {
	ds, qs := synth(1100, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), 40)
	idx := BuildSeasonalIndex("уход", ds, qs)

	july := idx.Daily[dayOfYear(time.Date(2025, time.July, 15, 0, 0, 0, 0, time.UTC))]
	november := idx.Daily[dayOfYear(time.Date(2025, time.November, 15, 0, 0, 0, 0, time.UTC))]

	// The seed multiplies July by 1.8. Shrinkage will pull that in somewhat,
	// but not below a clear separation from an ordinary month — the prior of 3
	// against a whole category's evidence should barely bite.
	if july < 1.4 {
		t.Errorf("июльский сезон занижен: %.2f при заложенных 1.8 — "+
			"проверьте приор усадки в BuildSeasonalIndex", july)
	}
	if july <= november {
		t.Errorf("июль (%.2f) должен быть выше ноября (%.2f)", july, november)
	}
}

func TestSeasonalIndexNormalisesToOne(t *testing.T) {
	ds, qs := synth(1100, time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), 40)
	idx := BuildSeasonalIndex("уход", ds, qs)

	var sum float64
	for _, v := range idx.Daily {
		sum += v
	}
	mean := sum / 366

	// An index that does not average to one carries a level as well as a
	// shape, and applying it silently rescales every forecast in the category.
	if math.Abs(mean-1) > 0.02 {
		t.Errorf("индекс должен усредняться к 1, получилось %.4f", mean)
	}
}

func TestShortHistoryStaysFlatAndSaysSo(t *testing.T) {
	ds, qs := synth(200, time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC), 40)
	idx := BuildSeasonalIndex("уход", ds, qs)

	if idx.Estimated {
		t.Fatal("на 200 днях сезон неотделим от тренда — индекс должен остаться плоским")
	}
	for i, v := range idx.Daily {
		if v != 1 {
			t.Fatalf("плоский индекс должен быть ровно единицей, день %d = %v", i, v)
		}
	}
}

// Croston exists because ordinary smoothing understates sparse demand. If this
// ever stops holding, the long tail of the catalogue is being under-ordered
// and nothing else in the system will notice.
func TestCrostonBeatsSmoothingOnSparseDemand(t *testing.T) {
	// Three units every tenth day: a true rate of 0.3/day.
	values := make([]float64, 300)
	for i := 9; i < 300; i += 10 {
		values[i] = 3
	}

	est := estimateRate(values, 0)
	if est.Method != MethodCroston && est.Method != MethodTSB {
		t.Fatalf("прерывистый ряд должен уйти в Croston/TSB, выбран %s", est.Method)
	}

	if math.Abs(est.Rate-0.3) > 0.09 {
		t.Errorf("оценка %.3f далека от истинных 0.3/день", est.Rate)
	}
}

func TestSteadyDemandUsesSmoothing(t *testing.T) {
	values := make([]float64, 200)
	for i := range values {
		values[i] = 5
	}

	est := estimateRate(values, 0)
	if est.Method != MethodMovingAvg {
		t.Fatalf("ровный ряд должен идти через сглаживание, выбран %s", est.Method)
	}
	if math.Abs(est.Rate-5) > 0.2 {
		t.Errorf("оценка %.3f далека от 5", est.Rate)
	}
}

func TestFactorOverAveragesAcrossTheWindow(t *testing.T) {
	idx := flatIndex("test")
	for i := range idx.Daily {
		idx.Daily[i] = 1
	}
	// A single very high day inside a three-week horizon.
	spike := dayOfYear(time.Date(2025, time.March, 7, 0, 0, 0, 0, time.UTC))
	idx.Daily[spike] = 22

	from := time.Date(2025, time.February, 25, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, 20)

	got := idx.FactorOver(from, to)

	// Twenty ordinary days and one at 22 average to exactly 2.0. Taking the
	// starting month's value instead would return 1.0 and miss the largest
	// demand event of the year.
	if math.Abs(got-2.0) > 0.001 {
		t.Errorf("FactorOver = %.4f, ожидали 2.0 — окно должно усредняться по дням", got)
	}
}

func TestDayOfYearIsStableAcrossLeapYears(t *testing.T) {
	// 8 March must land on the same slot whether or not February had 29 days,
	// or every spring event shifts by one day in three years out of four.
	a := dayOfYear(time.Date(2024, time.March, 8, 0, 0, 0, 0, time.UTC)) // leap
	b := dayOfYear(time.Date(2025, time.March, 8, 0, 0, 0, 0, time.UTC)) // not

	if a != b {
		t.Errorf("8 марта попадает в разные слоты: високосный %d, обычный %d", a, b)
	}
}
