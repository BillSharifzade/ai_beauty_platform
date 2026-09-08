// Package markdown is the autopilot that discounts rather than buys.
//
// The whole feature rests on one predicate — "will this batch sell out before
// its date?" — and that predicate was, until this package existed, written
// twice: once in the morning digest and once in the analytics handler, both in
// SQL, both slightly wrong in the same two ways. They divided the forecast's
// mean by a hardcoded 21, which is the forecaster's horizon expressed as a
// magic number in a different file; and they multiplied a flat rate by the days
// remaining, which ignores that the window before a November expiry contains a
// season and the window the rate was measured over contained a different one.
//
// It lives here in Go, once, and the two call sites read its output. That is
// not tidiness: the predicate decides both what the founder is warned about and
// what the buyer is charged, and two implementations of that drifting apart is
// a bug nobody would find by reading either one.
package markdown

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"beauty-ai/internal/forecast"
)

// Querier is the part of pgx a read needs. Satisfied by both *pgxpool.Pool and
// pgx.Tx, so the same loader serves a handler and a decision transaction.
type Querier interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// Verdict is the answer, with the working shown.
//
// Every field is kept rather than just the surplus, because all of them end up
// in the decision passport and in the sentence a shop owner reads. "Излишек 14
// шт" is an assertion; "продаётся по 0,4 шт в день, до 12 ноября успеет уйти 17
// из 31" is an argument.
type Verdict struct {
	DaysToExpiry int

	// Units per day with the season taken out — the rate the forecaster
	// actually estimated, before it was scaled back up for its own horizon.
	DailyRate float64

	// The average seasonal multiplier over the days that remain. This is the
	// correction the SQL versions were missing: a batch dying in March and a
	// batch dying in July have the same days left and nothing like the same
	// demand ahead of them.
	SeasonalFactor float64

	ExpectedSales float64

	// What will still be on the shelf on the last day, rounded down. Rounded
	// down because a fractional unit of surplus is inside the forecast's own
	// error, and discounting on it would be discounting on noise.
	Surplus int
}

// DailyRate turns a stored forecast back into a rate per day.
//
// demand_forecasts.mean_qty is units over the forecaster's whole horizon with
// the season for that horizon already applied. Dividing by the horizon gives a
// daily rate that still carries February in it; dividing by the seasonal factor
// as well gives the underlying rate, which is the only thing that can honestly
// be re-seasoned for a different window.
func DailyRate(meanQty float64, horizonDays int, seasonalFactor float64) float64 {
	if horizonDays <= 0 {
		horizonDays = 21
	}
	if seasonalFactor <= 0.05 {
		seasonalFactor = 1
	}
	return meanQty / float64(horizonDays) / seasonalFactor
}

// Assess is the predicate.
//
// A rate of zero is not treated as a special case: a product the forecaster
// expects to sell nothing of has its entire batch as surplus, which is exactly
// right. Whether that is worth acting on is the engine's decision — a product
// with no history has no forecast either, and discounting on the strength of a
// model that has never seen the product is not a decision this package makes.
func Assess(onHand int, dailyRate float64, idx forecast.SeasonalIndex, asOf, expiry time.Time) Verdict {
	days := int(expiry.Sub(asOf).Hours() / 24)
	if days < 0 {
		days = 0
	}

	factor := idx.FactorOver(asOf, expiry)
	if factor <= 0 {
		factor = 1
	}

	expected := dailyRate * float64(days) * factor
	surplus := onHand - int(expected)
	if surplus < 0 {
		surplus = 0
	}

	return Verdict{
		DaysToExpiry:   days,
		DailyRate:      dailyRate,
		SeasonalFactor: factor,
		ExpectedSales:  expected,
		Surplus:        surplus,
	}
}

// Risk is one batch that will not sell out in time, with everything the
// decision, the report and the screen need about it.
type Risk struct {
	BatchID   int64
	ProductID int64

	Product     string
	Brand       string
	ProductType string
	Shop        string

	OnHand   int
	UnitCost float64
	Price    float64

	ExpiryDate time.Time

	// What the forecaster knew, carried so a caller can refuse to act on a
	// product it has barely seen without asking the database twice.
	Method      string
	HistoryDays int
	Mean        float64

	Verdict

	// Surplus units at what they cost to buy. The loss if nothing is done —
	// measured at cost rather than at retail, because retail was never money
	// the shop had.
	ValueAtRisk float64
}

// Options bound one scan.
type Options struct {
	// How far ahead to look. Beyond about four months every slow mover in the
	// catalogue qualifies, and a warning that fires on everything is read by
	// nobody.
	HorizonDays int

	// Slack below this is ignored. One or two units left over is inside the
	// forecast's own error, and the shop throwing away two lipsticks is not
	// the problem this feature exists for.
	MinSurplus int
}

func DefaultOptions() Options {
	return Options{HorizonDays: 120, MinSurplus: 2}
}

// AtRisk finds every batch the forecast says will outlive its own demand.
//
// One query for the raw rows and the arithmetic in Go, rather than the
// arithmetic in SQL. The seasonal curve is 366 numbers per category and cannot
// sensibly be joined to; more importantly, the numbers behind the verdict have
// to survive into the passport, and a SQL predicate that returns a boolean
// throws away everything a person would want to argue with.
func AtRisk(
	ctx context.Context, q Querier,
	tenantID int64, asOf time.Time, opts Options,
	seasonal map[string]forecast.SeasonalIndex,
) ([]Risk, error) {
	if opts.HorizonDays <= 0 {
		opts = DefaultOptions()
	}

	rows, err := q.Query(ctx, `
		WITH latest AS (
		    SELECT DISTINCT ON (product_id)
		           product_id, mean_qty, seasonal_factor, method, history_days,
		           GREATEST((horizon_to - horizon_from) + 1, 1) AS horizon_days
		      FROM demand_forecasts
		     WHERE tenant_id = $1
		     ORDER BY product_id, computed_at DESC
		)
		SELECT b.id, b.product_id,
		       p.name, COALESCE(p.brand, ''), COALESCE(p.product_type, ''),
		       COALESCE(src.name, ''),
		       b.qty_on_hand, COALESCE(b.unit_cost, 0), p.price, b.expiry_date,
		       COALESCE(f.mean_qty, 0), COALESCE(f.seasonal_factor, 1),
		       COALESCE(f.horizon_days, 21),
		       COALESCE(f.method, ''), COALESCE(f.history_days, 0)
		  FROM inventory_batches b
		  JOIN products p   ON p.id = b.product_id
		  JOIN sources  src ON src.id = p.source
		  LEFT JOIN latest f ON f.product_id = b.product_id
		 WHERE b.tenant_id = $1
		   AND b.qty_on_hand > 0
		   AND b.expiry_date IS NOT NULL
		   AND b.expiry_date >  $2::date
		   AND b.expiry_date <= $2::date + $3::int
		   AND p.deleted_at IS NULL
		 ORDER BY b.expiry_date`,
		tenantID, asOf, opts.HorizonDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Risk
	for rows.Next() {
		var (
			r           Risk
			horizonDays int
			factor      float64
		)
		if err := rows.Scan(
			&r.BatchID, &r.ProductID,
			&r.Product, &r.Brand, &r.ProductType, &r.Shop,
			&r.OnHand, &r.UnitCost, &r.Price, &r.ExpiryDate,
			&r.Mean, &factor, &horizonDays, &r.Method, &r.HistoryDays,
		); err != nil {
			return nil, err
		}

		idx, ok := seasonal[r.ProductType]
		if !ok {
			idx = forecast.FlatIndex(r.ProductType)
		}

		r.Verdict = Assess(r.OnHand, DailyRate(r.Mean, horizonDays, factor), idx,
			asOf, r.ExpiryDate)

		if r.Surplus < opts.MinSurplus {
			continue
		}
		r.ValueAtRisk = float64(r.Surplus) * r.UnitCost

		out = append(out, r)
	}

	return out, rows.Err()
}

// LoadSeasonal reads the curves the forecaster stored.
//
// A missing row is not an error and not a reason to refuse: it means the
// forecaster has not run yet, or that category never had enough history for a
// shape. Callers fall back to a flat index, which is the honest statement "no
// seasonality was applied" rather than a guess at one.
func LoadSeasonal(ctx context.Context, q Querier, tenantID int64) (map[string]forecast.SeasonalIndex, error) {
	rows, err := q.Query(ctx, `
		SELECT product_type, daily, estimated, history_days
		  FROM seasonal_indices WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := map[string]forecast.SeasonalIndex{}
	for rows.Next() {
		var (
			productType string
			daily       []float64
			estimated   bool
			days        int
		)
		if err := rows.Scan(&productType, &daily, &estimated, &days); err != nil {
			return nil, err
		}
		idx := forecast.FlatIndex(productType)
		if len(daily) != len(idx.Daily) {
			continue
		}

		copy(idx.Daily[:], daily)
		idx.Estimated = estimated
		idx.Days = days
		out[productType] = idx
	}

	return out, rows.Err()
}
