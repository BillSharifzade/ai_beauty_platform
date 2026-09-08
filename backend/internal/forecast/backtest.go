package forecast

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"math"
	"time"
)

// Backtest scores a forecast against what actually happened.
//
// The claim being tested is narrow and worth stating exactly: given only the
// history before a cutoff, how close does the estimator get to the demand that
// followed it. Nothing here says whether the estimator is good in an absolute
// sense — that question has no answer — only whether it beats the baselines a
// shop could use without any of this.
//
// Three baselines, because beating none of them would mean the whole package
// is elaborate arithmetic for nothing:
//
//   - naive: the previous window repeated. What a shop does when it orders
//     "the same as last time".
//   - seasonal naive: the same window a year ago. What a shop does when it
//     orders "the same as last March", which for cosmetics is a genuinely
//     strong baseline and the honest one to beat.
//   - moving average: the trailing mean scaled to the window.
type Backtest struct {
	engine *Engine
}

func NewBacktest(e *Engine) *Backtest { return &Backtest{engine: e} }

// BacktestOptions describes one scored cutoff.
type BacktestOptions struct {
	TenantID     int64
	Cutoff       time.Time
	HorizonDays  int
	ServiceLevel float64

	// Products with fewer than this many days of history before the cutoff are
	// excluded. Without it the score is dominated by products the estimator
	// was never claiming to know anything about, and improving it would mean
	// improving guesses rather than forecasts.
	MinHistoryDays int
}

// Score is what one backtest found.
type Score struct {
	Cutoff      time.Time
	HorizonDays int

	Products int

	// Relative MAE against each baseline. Below 1.0 means better than that
	// baseline; 1.0 means indistinguishable from it.
	//
	// Relative rather than percentage error because percentage error is
	// undefined on the zero-sale windows that make up much of an intermittent
	// catalogue, and every workaround for that silently reweights the metric
	// toward the busy SKUs whose forecasts were never the problem.
	RelMAENaive    float64
	RelMAESeasonal float64
	RelMAEMovAvg   float64

	// Absolute errors, for a sense of scale.
	MAE  float64
	Bias float64

	// What the errors would have cost, ordering to p90.
	//
	// This is the number a shop owner recognises. An estimator with a slightly
	// worse MAE that is short far less often is the better estimator for this
	// job, and only a decision-shaped metric can say so.
	UnitsShort float64
	UnitsOver  float64

	ByMethod map[string]int

	// Totals over the scored products, so a run against a real month can
	// say how far the forecast was in units, not only relative to baselines.
	ActualUnits   float64
	ForecastUnits float64
	WithSales     int
}

// Run scores one cutoff against the till roll that followed it.
func (b *Backtest) Run(ctx context.Context, opts BacktestOptions) (*Score, error) {
	run, opts, err := b.forecast(ctx, opts)
	if err != nil {
		return nil, err
	}
	horizonEnd := opts.Cutoff.AddDate(0, 0, opts.HorizonDays)
	actual, err := b.windowTotals(ctx, opts.TenantID, opts.Cutoff, horizonEnd)
	if err != nil {
		return nil, err
	}
	return b.score(ctx, opts, run, actual, nil)
}

// RunAgainst scores the same forecast against actuals the caller supplies —
// the shop's own export for a month — over exactly the products in that map.
// The baselines still come from the history the estimator saw, so the
// comparison stays fair: every method is judged on the same real month.
func (b *Backtest) RunAgainst(ctx context.Context, opts BacktestOptions, actual map[int64]float64) (*Score, error) {
	run, opts, err := b.forecast(ctx, opts)
	if err != nil {
		return nil, err
	}
	return b.score(ctx, opts, run, actual, actual)
}

// RealActuals reads what the shop's export says each product of a source
// sold in a month. A product the export does not list sold nothing: the
// ABC covers every online sale, so its absence is a zero, not a gap.
func (b *Backtest) RealActuals(ctx context.Context, tenantID int64, sourceCode string, month time.Time) (map[int64]float64, error) {
	rows, err := b.engine.pool.Query(ctx, `
		SELECT p.id, COALESCE(r.units, 0)::float8
		  FROM products p
		  JOIN sources s ON s.id = p.source
		  JOIN tenants t ON t.id = s.tenant_id
		  LEFT JOIN real_sku_sales r
		    ON r.tenant_code = t.code AND r.source_code = s.code
		   AND r.month = $3 AND r.ext_id = p.ext_id
		 WHERE s.tenant_id = $1 AND s.code = $2 AND p.deleted_at IS NULL`, tenantID, sourceCode, month)
	if err != nil {
		return nil, fmt.Errorf("real actuals: %w", err)
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var units float64
		if err := rows.Scan(&id, &units); err != nil {
			return nil, err
		}
		out[id] += units
	}
	return out, rows.Err()
}

func (b *Backtest) forecast(ctx context.Context, opts BacktestOptions) (*RunResult, BacktestOptions, error) {
	if opts.MinHistoryDays == 0 {
		opts.MinHistoryDays = 120
	}
	if opts.ServiceLevel == 0 {
		opts.ServiceLevel = 0.95
	}
	fopts := DefaultOptions(opts.TenantID, opts.Cutoff)
	fopts.HorizonDays = opts.HorizonDays
	fopts.ServiceLevel = opts.ServiceLevel
	fopts.DryRun = true
	run, err := b.engine.Run(ctx, fopts)
	if err != nil {
		return nil, opts, err
	}
	return run, opts, nil
}

func (b *Backtest) score(ctx context.Context, opts BacktestOptions, run *RunResult, actual, only map[int64]float64) (*Score, error) {
	// The baselines are computed from the same pre-cutoff data the estimator
	// saw. Anything else would be comparing a forecast to a hindsight.
	prevStart := opts.Cutoff.AddDate(0, 0, -opts.HorizonDays)
	naive, err := b.windowTotals(ctx, opts.TenantID, prevStart, opts.Cutoff)
	if err != nil {
		return nil, err
	}

	yearStart := opts.Cutoff.AddDate(-1, 0, 0)
	seasonal, err := b.windowTotals(ctx, opts.TenantID, yearStart, yearStart.AddDate(0, 0, opts.HorizonDays))
	if err != nil {
		return nil, err
	}

	trailStart := opts.Cutoff.AddDate(0, 0, -90)
	trail, err := b.windowTotals(ctx, opts.TenantID, trailStart, opts.Cutoff)
	if err != nil {
		return nil, err
	}
	movScale := float64(opts.HorizonDays) / 90

	score := &Score{
		Cutoff:      opts.Cutoff,
		HorizonDays: opts.HorizonDays,
		ByMethod:    map[string]int{},
	}

	var sumAbs, sumNaive, sumSeasonal, sumMov, sumSigned, sumActual, sumForecast float64

	for _, f := range run.Forecasts {
		if f.HistoryDays < opts.MinHistoryDays {
			continue
		}
		if only != nil {
			if _, ok := only[f.ProductID]; !ok {
				continue
			}
		}

		a := actual[f.ProductID]

		score.Products++
		score.ByMethod[f.Method]++
		if a > 0 {
			score.WithSales++
		}

		sumAbs += math.Abs(f.MeanQty - a)
		sumSigned += f.MeanQty - a
		sumActual += a
		sumForecast += f.MeanQty

		sumNaive += math.Abs(naive[f.ProductID] - a)
		sumSeasonal += math.Abs(seasonal[f.ProductID] - a)
		sumMov += math.Abs(trail[f.ProductID]*movScale - a)

		if short := a - f.P90Qty; short > 0 {
			score.UnitsShort += short
		} else {
			score.UnitsOver += -short
		}
	}

	if score.Products == 0 {
		return score, nil
	}

	n := float64(score.Products)
	score.MAE = roundN(sumAbs/n, 4)
	if sumActual > 0 {
		score.Bias = roundN(sumSigned/sumActual, 4)
	}
	score.ActualUnits = roundN(sumActual, 1)
	score.ForecastUnits = roundN(sumForecast, 1)
	score.RelMAENaive = safeRatio(sumAbs, sumNaive)
	score.RelMAESeasonal = safeRatio(sumAbs, sumSeasonal)
	score.RelMAEMovAvg = safeRatio(sumAbs, sumMov)

	return score, nil
}

// windowTotals sums demand per product over a half-open date range.
//
// Reads sales_daily rather than receipts so that a stockout day contributes
// its recorded zero. Actual demand during a stockout is unknowable from the
// till roll; scoring against sales rather than against demand is the only
// honest option, and it makes every estimator look slightly better than it is
// — equally, which is what matters for a comparison.
func (b *Backtest) windowTotals(ctx context.Context, tenantID int64, from, to time.Time) (map[int64]float64, error) {
	rows, err := b.engine.pool.Query(ctx, `
		SELECT product_id, SUM(qty)::float8
		  FROM sales_daily
		 WHERE tenant_id = $1 AND day >= $2 AND day < $3
		 GROUP BY product_id`, tenantID, from, to)
	if err != nil {
		return nil, fmt.Errorf("window totals: %w", err)
	}
	defer rows.Close()

	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var total float64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}

// Persist writes a score so a later run can be compared to it.
//
// Kept because the interesting question is never "is the estimator good" but
// "did the change I just made help", and that needs yesterday's number to
// still exist.
func (b *Backtest) Persist(ctx context.Context, tenantID int64, method string, s *Score) error {
	detail, err := json.Marshal(map[string]any{
		"rel_mae_naive":    s.RelMAENaive,
		"rel_mae_seasonal": s.RelMAESeasonal,
		"rel_mae_movavg":   s.RelMAEMovAvg,
		"mae":              s.MAE,
		"by_method":        s.ByMethod,
	})
	if err != nil {
		return err
	}

	_, err = b.engine.pool.Exec(ctx, `
		INSERT INTO forecast_backtests
		    (tenant_id, method, cutoff, horizon_days, products_scored,
		     mase, bias, units_short, units_spoiled, detail)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
		tenantID, method, s.Cutoff, s.HorizonDays, s.Products,
		s.RelMAESeasonal, s.Bias, s.UnitsShort, s.UnitsOver, string(detail))
	return err
}

func safeRatio(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return roundN(a/b, 4)
}
