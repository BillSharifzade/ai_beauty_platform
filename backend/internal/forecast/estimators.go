package forecast

import (
	"math"
	"time"
)

// Method names, stored on every forecast so a bad order can be traced to the
// estimator that produced it.
const (
	MethodNaive     = "naive"
	MethodMovingAvg = "moving_avg"
	MethodCroston   = "croston"
	MethodTSB       = "tsb"
	MethodSeasonal  = "seasonal"
)

// rateEstimate is a demand rate per day, with the spread around it.
//
// Two numbers rather than one because ordering to the mean leaves the shelf
// empty half the time by construction. The spread is what turns a forecast
// into a quantity: how much buffer is needed follows from how wrong the mean
// is likely to be, not from a flat percentage of it.
type rateEstimate struct {
	Method string

	// Expected units per day, deseasonalised.
	Rate float64

	// Standard deviation of daily demand around that rate.
	Sigma float64

	// Everything used, for the passport.
	Working map[string]any
}

// estimateRate picks and runs an estimator for one window.
//
// The choice is made from the shape of the series rather than configured,
// because a catalogue of nine hundred SKUs has every shape in it and a single
// method chosen up front would be wrong for most of them.
func estimateRate(values []float64, censored int) rateEstimate {
	st := describe(values, censored)

	working := map[string]any{
		"days_observed":   st.n,
		"days_censored":   st.censored,
		"days_with_sales": st.nonZero,
		"total_units":     st.total,
		"adi":             roundN(st.adi, 3),
		"cv2":             roundN(st.cv2, 3),
	}

	switch {
	case st.n < 14 || st.nonZero == 0:
		// Not enough to claim anything. Say so rather than extrapolating from
		// three data points, and let the policy's min_history_days hold the
		// order for a human.
		return rateEstimate{
			Method:  MethodNaive,
			Rate:    st.mean,
			Sigma:   math.Sqrt(math.Max(st.mean, 0.25)),
			Working: working,
		}

	case st.adi >= 1.32:
		// Intermittent. Croston when the sizes are steady, TSB when they are
		// not — TSB also decays the probability of a sale, which is what stops
		// a discontinued line being reordered forever on the strength of the
		// last time it sold.
		if st.cv2 >= 0.49 {
			return tsb(values, working)
		}
		return croston(values, working)

	default:
		return movingAverage(values, working)
	}
}

// movingAverage is exponential smoothing over the recent window.
//
// Alpha of 0.08 on daily data gives a half-life of about eight days: fast
// enough to follow a real shift in demand within a fortnight, slow enough that
// one busy Saturday does not move next month's order.
func movingAverage(values []float64, working map[string]any) rateEstimate {
	const alpha = 0.08

	level := values[0]
	for _, v := range values[1:] {
		level = alpha*v + (1-alpha)*level
	}

	var ss float64
	for _, v := range values {
		ss += (v - level) * (v - level)
	}
	sigma := math.Sqrt(ss / math.Max(1, float64(len(values)-1)))

	working["alpha"] = alpha
	working["level"] = roundN(level, 4)

	return rateEstimate{
		Method:  MethodMovingAvg,
		Rate:    math.Max(level, 0),
		Sigma:   sigma,
		Working: working,
	}
}

// croston separates how much sells from how often.
//
// The insight is that a series of mostly zeros carries two signals that
// ordinary smoothing mixes together and ruins: the size of a sale when one
// happens, and the gap between sales. Smoothing the raw series pulls the
// estimate toward zero in proportion to how sparse it is, so the sparser a
// product's demand the more the forecast understates it — which is backwards.
//
// Croston smooths the two separately and divides. The rate is units per day;
// the size and interval are kept in the passport because they are the honest
// answer to "почему так мало": not "спрос упал", but "продаётся по три штуки
// раз в одиннадцать дней".
func croston(values []float64, working map[string]any) rateEstimate {
	const alpha = 0.12

	var size, interval float64
	var gap = 1.0
	started := false
	var sizes, intervals []float64

	for _, v := range values {
		if v <= 0 {
			gap++
			continue
		}
		if !started {
			size, interval = v, gap
			started = true
		} else {
			size = alpha*v + (1-alpha)*size
			interval = alpha*gap + (1-alpha)*interval
		}
		sizes = append(sizes, v)
		intervals = append(intervals, gap)
		gap = 1
	}

	if !started || interval <= 0 {
		return rateEstimate{Method: MethodCroston, Rate: 0, Sigma: 0.5, Working: working}
	}

	rate := size / interval

	// Syntetos–Boylan's bias correction. Plain Croston is known to overstate
	// by roughly alpha/2 relative to the interval, and on a catalogue this
	// long-tailed that bias is systematic overstock across hundreds of SKUs.
	rate *= 1 - alpha/2

	sigma := math.Sqrt(math.Max(rate, 0.05)) * (1 + variation(sizes))

	working["croston_size"] = roundN(size, 3)
	working["croston_interval_days"] = roundN(interval, 2)
	working["bias_correction"] = 1 - alpha/2

	return rateEstimate{Method: MethodCroston, Rate: rate, Sigma: sigma, Working: working}
}

// tsb is Croston with the probability of a sale decaying on quiet days too.
//
// Croston only updates when something sells, so a product that stopped selling
// six months ago keeps the rate it had on its last good day, forever. For a
// live catalogue that is not a corner case: discontinued lines, seasonal
// one-offs and failed launches all look like that, and all of them would be
// reordered on the strength of a sale from last spring. Teunter–Syntetos–Babai
// decays the probability every period, so silence is evidence.
func tsb(values []float64, working map[string]any) rateEstimate {
	const (
		alphaProb = 0.05
		alphaSize = 0.12
	)

	var prob, size float64
	var sizes []float64
	started := false

	for _, v := range values {
		if v > 0 {
			if !started {
				prob, size = 1, v
				started = true
			} else {
				prob = alphaProb + (1-alphaProb)*prob
				size = alphaSize*v + (1-alphaSize)*size
			}
			sizes = append(sizes, v)
			continue
		}
		prob = (1 - alphaProb) * prob
	}

	if !started {
		return rateEstimate{Method: MethodTSB, Rate: 0, Sigma: 0.5, Working: working}
	}

	rate := prob * size
	sigma := math.Sqrt(math.Max(rate, 0.05)) * (1 + variation(sizes))

	working["tsb_probability"] = roundN(prob, 4)
	working["tsb_size"] = roundN(size, 3)

	return rateEstimate{Method: MethodTSB, Rate: rate, Sigma: sigma, Working: working}
}

func variation(sizes []float64) float64 {
	if len(sizes) < 2 {
		return 0
	}
	var m float64
	for _, v := range sizes {
		m += v
	}
	m /= float64(len(sizes))
	if m <= 0 {
		return 0
	}
	var s float64
	for _, v := range sizes {
		s += (v - m) * (v - m)
	}
	return math.Sqrt(s/float64(len(sizes)-1)) / m
}

// SeasonalIndex is a category's twelve monthly multipliers.
//
// Estimated per product_type rather than per SKU, and this is the single most
// important choice in the package. A twelve-month shape has twelve parameters;
// a niche serum with eleven sales in eighteen months cannot support twelve
// parameters, and fitting them anyway produces a seasonal curve that is pure
// noise dressed as knowledge. Every sunscreen in the catalogue shares one
// season, though, and pooled across a category there is plenty of data.
//
// This is also why the index is worth estimating at all rather than being
// configured: when a real chain connects, its seasons are its own, and nothing
// here has to be told what they are.
type SeasonalIndex struct {
	ProductType string

	// One multiplier per day of the year, 1..366 at index 0..365.
	//
	// Daily rather than monthly, and that is the correction that made this
	// package work at all. A monthly index says "март в среднем ×2,3" and
	// spreads it evenly across thirty-one days. The demand it is describing is
	// nothing like that: 8 March and Navruz are two short spikes, and a
	// three-week horizon either contains one or does not. Measured on a
	// monthly grid the estimator under-ordered by 21% going into March and
	// over-ordered by 22% coming out of it — in both directions worse than the
	// naive "same fortnight last year", which gets the spike right for free
	// because it looks at the same calendar days.
	//
	// The cost of 366 parameters instead of 12 is noise, and it is paid for
	// twice over: the estimate is pooled across a whole category, then
	// smoothed across neighbouring days, then shrunk toward 1.0 where the
	// evidence is thin.
	Daily [366]float64

	Days int

	// Whether a shape was actually estimated, or the index is flat because
	// there was not enough history to claim one. Recorded on every forecast:
	// "no seasonality was applied" is a materially different statement from
	// "seasonality was applied and came out near 1".
	Estimated bool
}

// FlatIndex is the index for a category no shape was ever estimated for: every
// day multiplies by one.
//
// Exported because the consumers of a stored index — the markdown agent, the
// digest — meet categories this package never had enough history for, and the
// right answer there is "no seasonality was applied", not a guess at one.
func FlatIndex(productType string) SeasonalIndex { return flatIndex(productType) }

// flatIndex is the index used when there is not enough history to claim a shape.
func flatIndex(productType string) SeasonalIndex {
	idx := SeasonalIndex{ProductType: productType}
	for i := range idx.Daily {
		idx.Daily[i] = 1
	}
	return idx
}

// dayOfYear maps a date to an index into Daily, holding 29 February and 1
// March apart so a leap year does not shift every spring event by a day.
func dayOfYear(t time.Time) int {
	d := t.YearDay() - 1
	if !isLeap(t.Year()) && d >= 59 {
		// Non-leap years skip 29 February, so everything after it is one slot
		// early relative to a leap year. Shift it back into place.
		d++
	}
	if d > 365 {
		d = 365
	}
	return d
}

func isLeap(y int) bool { return (y%4 == 0 && y%100 != 0) || y%400 == 0 }

// BuildSeasonalIndex estimates monthly multipliers from pooled category data.
//
// Ratio-to-moving-average: divide each day by a centred 365-day average of the
// series around it, then take the median ratio per calendar month. The moving
// average removes the level and the growth trend, leaving the seasonal shape;
// the median rather than the mean keeps one March promotion from becoming the
// category's March.
//
// The caller is responsible for passing only pre-cutoff data. It cannot be
// enforced here, so it is enforced by the only caller, in forecast.go.
func BuildSeasonalIndex(productType string, days []time.Time, qty []float64) SeasonalIndex {
	idx := flatIndex(productType)
	n := len(qty)
	idx.Days = n

	if n < 400 {
		// Under about fourteen months, season and trend are the same
		// statement: with one observation of each March, "March was high" and
		// "the chain grew" cannot be told apart. Stay flat and say so.
		return idx
	}

	trend := centredTrend(qty, 182)

	// Ratios by day of year.
	ratios := make([][]float64, 366)
	for i := range n {
		if trend[i] <= 0.02 {
			continue
		}
		d := dayOfYear(days[i])
		ratios[d] = append(ratios[d], qty[i]/trend[i])
	}

	// Raw index: the median ratio observed on that calendar day. Median rather
	// than mean because one promotion should not become the category's 14th of
	// the month.
	raw := make([]float64, 366)
	count := make([]int, 366)
	for d := range 366 {
		count[d] = len(ratios[d])
		if count[d] == 0 {
			raw[d] = math.NaN()
			continue
		}
		raw[d] = median(ratios[d])
	}

	// Smooth across neighbouring days with a triangular kernel.
	//
	// Three days either side, and the width was measured rather than reasoned.
	//
	// A two-day spike of ×3.4 comes out of this kernel at about ×1.8, which
	// looks like the same smearing the monthly grid was abandoned for, and
	// narrowing to ±2 does recover the peak. It also makes the backtest worse:
	// 0.946 → 0.959 against the seasonal baseline, and the March shortfall rose
	// from 5 633 units to 6 333.
	//
	// The reason is weekday alignment. 6 March falls on a different weekday
	// each year, so the pooled ratio for one calendar date mixes a Saturday
	// (×1.35 of an ordinary day) with a Tuesday (×0.90). The wider kernel was
	// averaging that noise out, and the peak height it costs is worth less than
	// the noise it removes. Do not narrow this without re-running
	// `cmd/forecast -backtest`.
	const half = 3

	var observed int
	for d := range 366 {
		var num, den float64
		for k := -half; k <= half; k++ {
			j := ((d+k)%366 + 366) % 366
			if math.IsNaN(raw[j]) {
				continue
			}
			w := float64(half + 1 - abs(k))
			num += w * raw[j]
			den += w
		}
		if den == 0 {
			idx.Daily[d] = 1
			continue
		}

		v := num / den

		// Shrink toward 1 where the evidence is thin. A day seen twice in two
		// years supports a weak claim; one seen thirty times supports a strong
		// one, and the index should say which it is rather than treating them
		// alike.
		//
		// The prior weight is small, and that is a correction rather than a
		// preference. At 12 it halved every multiplier on two years of history
		// — the March spike arrived at ×1.6 instead of ×2.3, autumn's ramp was
		// flattened, and the estimator under-forecast by 11–13% in exactly the
		// months seasonality exists for. The mistake was counting days: each
		// observation here is a whole category's sales for that date, pooled
		// across every product in it, so a single day already carries hundreds
		// of units of evidence. Three is the weight of roughly half a year's
		// worth of neighbouring days, which is enough to tame a genuinely
		// unobserved date without taxing the ones that are well measured.
		const priorWeight = 3.0

		var evidence int
		for k := -half; k <= half; k++ {
			evidence += count[((d+k)%366+366)%366]
		}
		w := float64(evidence) / (float64(evidence) + priorWeight)
		idx.Daily[d] = w*v + (1-w)*1.0

		if count[d] > 0 {
			observed++
		}
	}

	if observed < 300 {
		return flatIndex(productType)
	}

	// Normalise to an average of one, so the index carries a shape and not a
	// level. Without this every forecast in the category is silently scaled by
	// whatever the medians happened to average to.
	var sum float64
	for _, v := range idx.Daily {
		sum += v
	}
	if sum > 0 {
		scale := 366 / sum
		for i := range idx.Daily {
			idx.Daily[i] *= scale
		}
	}

	idx.Estimated = true
	return idx
}

// centredTrend is a centred moving average that shrinks its window at the ends
// rather than refusing to produce a value there.
//
// The previous version required a full 365-day window and so produced nothing
// for the first and last six months of any series. On a two-year history that
// discarded half the data — and, worse, discarded it from the ends, which is
// where the most recent and most relevant evidence lives. A one-sided window
// at the edge is slightly biased by the growth trend; having no estimate at
// all is worse.
func centredTrend(qty []float64, half int) []float64 {
	n := len(qty)
	prefix := make([]float64, n+1)
	for i, v := range qty {
		prefix[i+1] = prefix[i] + v
	}

	out := make([]float64, n)
	for i := range n {
		lo := max(0, i-half)
		hi := min(n, i+half+1)
		out[i] = (prefix[hi] - prefix[lo]) / float64(hi-lo)
	}
	return out
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// FactorOver is the average multiplier across a date range.
//
// Averaged day by day rather than taken from the starting month: a lead time
// of three weeks starting on 25 February is mostly March, and using February's
// multiplier for it would miss the largest demand event of the year.
func (s SeasonalIndex) FactorOver(from, to time.Time) float64 {
	if !to.After(from) {
		return s.Daily[dayOfYear(from)]
	}
	var sum float64
	var n int
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		sum += s.Daily[dayOfYear(d)]
		n++
	}
	if n == 0 {
		return 1
	}
	return sum / float64(n)
}

// deseasonalise divides a window of demand by its seasonal multipliers.
//
// Done before the rate is estimated, not after. Estimating a rate from raw
// summer sunscreen data and then multiplying by a summer factor applies the
// season twice; the smoothing has to see a series with the season already
// taken out of it.
func deseasonalise(days []time.Time, qty []float64, idx SeasonalIndex) []float64 {
	out := make([]float64, len(qty))
	for i, v := range qty {
		f := idx.Daily[dayOfYear(days[i])]
		if f <= 0.05 {
			f = 0.05
		}
		out[i] = v / f
	}
	return out
}

func median(v []float64) float64 {
	if len(v) == 0 {
		return 1
	}
	c := append([]float64(nil), v...)
	quickSort(c)
	m := len(c) / 2
	if len(c)%2 == 1 {
		return c[m]
	}
	return (c[m-1] + c[m]) / 2
}

func quickSort(a []float64) {
	if len(a) < 2 {
		return
	}
	p := a[len(a)/2]
	l, r := 0, len(a)-1
	for l <= r {
		for a[l] < p {
			l++
		}
		for a[r] > p {
			r--
		}
		if l <= r {
			a[l], a[r] = a[r], a[l]
			l++
			r--
		}
	}
	quickSort(a[:r+1])
	quickSort(a[l:])
}

func roundN(v float64, places int) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	p := math.Pow(10, float64(places))
	return math.Round(v*p) / p
}
