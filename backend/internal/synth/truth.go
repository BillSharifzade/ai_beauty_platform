// Package synth generates a cosmetics chain that never existed: a catalogue,
// its suppliers, eighteen months of receipts, and the stock movements that go
// with them.
//
// It exists because of an ordering problem. The forecaster, the replenishment
// arithmetic and the autopilot's envelope all consume sales history, and there
// is none until a real shop connects. Building them against nothing means
// building them blind; building them against data invented ad hoc in a fixture
// means measuring them against whatever the fixture happened to contain.
//
// So the generator is not a fixture. It is a simulator with a *declared*
// ground truth: the seasonal curves in this file are the real ones as far as
// this world is concerned, and the forecaster is scored on how close it gets
// to them from the receipts alone. That is a genuine measurement of the
// estimator — of whether it can recover a signal it was not told about — and
// it is worth being precise about what it is not. It says nothing about
// whether cosmetics in Dushanbe actually behave this way. When real data
// arrives, the estimator is rescored against it and these numbers become what
// they always were: a rehearsal.
package synth

import "time"

// SeasonalProfile is how one category of product moves through the year.
//
// Twelve multipliers, January first, applied to a product's base rate. A value
// of 1.0 is an average month for that category. The mean of the twelve is
// deliberately close to 1.0 so that changing a profile's shape does not
// silently change how much of that category sells in a year — otherwise every
// experiment with seasonality would also be an experiment with volume, and no
// backtest could separate the two.
type SeasonalProfile struct {
	Name    string
	Monthly [12]float64
}

// The declared truth. These are the curves the forecaster must rediscover.
//
// Each is a claim about *why* it has the shape it does, because a curve with
// no reason behind it is a curve nobody can argue with, and one that turns out
// to be wrong should be arguable.
var (
	// Sun protection. The strongest signal in the catalogue and the one a
	// working forecaster must find first: ordering July's volume in January
	// is the most expensive ordinary mistake a cosmetics buyer makes.
	profileSunCare = SeasonalProfile{
		Name:    "sun_care",
		Monthly: [12]float64{0.30, 0.35, 0.55, 0.95, 1.60, 2.40, 2.60, 2.20, 1.20, 0.55, 0.30, 0.25},
	}

	// Rich creams, balms, body butters. The mirror image: cold, dry air sells
	// occlusives. Dushanbe's winter is mild, so the peak is real but shallower
	// than the sun-care one.
	profileRichCare = SeasonalProfile{
		Name:    "rich_care",
		Monthly: [12]float64{1.55, 1.50, 1.20, 0.90, 0.70, 0.55, 0.50, 0.55, 0.80, 1.15, 1.45, 1.60},
	}

	// Gifting: perfume, sets, decorative cosmetics. Two spikes, both cultural
	// rather than climatic — 8 March, and Navruz on 21 March. They fall in the
	// same month, which is why March is the largest single number anywhere in
	// this file, and December carries the New Year.
	//
	// A forecaster that models seasonality as a smooth annual sine wave cannot
	// represent this shape at all. That is the point of including it.
	profileGifting = SeasonalProfile{
		Name:    "gifting",
		Monthly: [12]float64{0.70, 1.10, 2.30, 0.75, 0.70, 0.75, 0.70, 0.70, 0.80, 0.85, 1.05, 1.60},
	}

	// Cleansers, shampoo, cotton pads. Staples: bought when they run out, not
	// when the weather changes. Nearly flat on purpose — a forecaster that
	// invents seasonality here is as broken as one that misses it in sun care,
	// and only a flat series can catch that.
	profileStaple = SeasonalProfile{
		Name:    "staple",
		Monthly: [12]float64{1.00, 0.95, 1.05, 1.00, 1.00, 1.05, 1.05, 1.00, 1.05, 1.00, 0.95, 0.90},
	}

	// Anti-acne. A summer bump from heat and sweat, and a smaller September
	// one as students return.
	profileAcne = SeasonalProfile{
		Name:    "acne_care",
		Monthly: [12]float64{0.85, 0.85, 0.95, 1.05, 1.15, 1.30, 1.35, 1.25, 1.15, 0.95, 0.85, 0.80},
	}

	// Actives and anti-ageing treatments. Faintly counter-seasonal: retinol
	// and acids are started in autumn, when there is less sun to avoid.
	profileTreatment = SeasonalProfile{
		Name:    "treatment",
		Monthly: [12]float64{1.05, 1.00, 0.95, 0.85, 0.75, 0.65, 0.65, 0.80, 1.15, 1.35, 1.40, 1.25},
	}
)

// SeasonalProfiles is every profile by name, for the backtest to score against.
var SeasonalProfiles = map[string]SeasonalProfile{
	profileSunCare.Name:   profileSunCare,
	profileRichCare.Name:  profileRichCare,
	profileGifting.Name:   profileGifting,
	profileStaple.Name:    profileStaple,
	profileAcne.Name:      profileAcne,
	profileTreatment.Name: profileTreatment,
}

// Factor is the multiplier for a date.
//
// Interpolated between month midpoints rather than stepped. A step function
// would put a discontinuity on the first of every month that no real demand
// has, and a forecaster tuned to reproduce that discontinuity would be tuned
// to an artefact of the generator.
func (p SeasonalProfile) Factor(t time.Time) float64 {
	const midMonth = 15.0

	m := int(t.Month()) - 1
	day := float64(t.Day())

	var from, to int
	var frac float64

	if day >= midMonth {
		from, to = m, (m+1)%12
		daysInMonth := float64(daysIn(t.Year(), t.Month()))
		frac = (day - midMonth) / daysInMonth
	} else {
		from, to = (m+11)%12, m
		prev := t.AddDate(0, -1, 0)
		daysInPrev := float64(daysIn(prev.Year(), prev.Month()))
		frac = (day + daysInPrev - midMonth) / daysInPrev
	}

	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}

	return p.Monthly[from]*(1-frac) + p.Monthly[to]*frac
}

func daysIn(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}

// weekdayFactor is the within-week shape, Sunday first.
//
// Shared by every category because it is a property of when people shop rather
// than of what they buy: Friday and Saturday carry the week in a chain of
// physical shops. Without it, every series has a period-7 component the
// forecaster has to explain, and any estimator that only models annual
// seasonality will look worse than it is.
var weekdayFactor = [7]float64{0.85, 0.90, 0.90, 0.95, 1.05, 1.35, 1.25}

// eventFactor is the multiplier for dates that move demand on their own.
//
// Held apart from the monthly profiles because they are days, not months:
// 8 March is a spike on the 6th and 7th, not a raised March. A forecaster
// working on monthly aggregates cannot see the difference; one working on
// daily data can, and should not be denied the chance.
func eventFactor(t time.Time, gifting bool) float64 {
	if !gifting {
		return 1
	}

	switch {
	// The two days before 8 March, when the flowers and the perfume are bought.
	case t.Month() == time.March && (t.Day() == 6 || t.Day() == 7):
		return 3.4
	case t.Month() == time.March && t.Day() == 8:
		return 1.8
	// Navruz, 21 March, and the run-up to it.
	case t.Month() == time.March && t.Day() >= 18 && t.Day() <= 21:
		return 1.9
	// The last week of December.
	case t.Month() == time.December && t.Day() >= 25:
		return 2.2
	default:
		return 1
	}
}
