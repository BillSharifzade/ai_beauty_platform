package forecast

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Engine produces a forecast and a reorder policy for every product a tenant
// sells.
type Engine struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Engine { return &Engine{pool: pool} }

// Options control one run.
type Options struct {
	TenantID int64

	// The day the forecast is made. Nothing after it is read — this is the
	// backtest's only lever, and in production it is simply today.
	AsOf time.Time

	// Days ahead to forecast. In production this is the supplier's lead time
	// plus the review period: the window the shop must survive on what it
	// orders now.
	HorizonDays int

	// Probability the shelf holds out over that window. 0.95 means one
	// stockout cycle in twenty, accepted deliberately — the alternative is not
	// "never out of stock", it is "capital and shelf life spent chasing the
	// last few percent".
	ServiceLevel float64

	// Skip writing; used by the backtest, which scores forecasts rather than
	// storing them.
	DryRun bool
}

func DefaultOptions(tenantID int64, asOf time.Time) Options {
	return Options{
		TenantID:     tenantID,
		AsOf:         asOf,
		HorizonDays:  21,
		ServiceLevel: 0.95,
	}
}

// Forecast is one product's answer.
type Forecast struct {
	ProductID int64
	Method    string

	HorizonFrom, HorizonTo time.Time

	MeanQty        float64
	P90Qty         float64
	SeasonalFactor float64
	HistoryDays    int

	// Reorder arithmetic derived from the same numbers.
	ReorderPoint float64
	SafetyStock  float64
	OrderUpTo    float64

	Working map[string]any
}

// RunResult summarises a pass.
type RunResult struct {
	Products  int
	Written   int
	Seasonal  int
	Intermitt int
	Elapsed   time.Duration

	Forecasts []Forecast

	// The seasonal curves this pass estimated, by product type.
	//
	// Returned as well as stored so a caller that runs straight after — the
	// worker's markdown pass does — can use them without reading back the
	// eighteen months of history they came out of.
	Indices map[string]SeasonalIndex
}

// Run forecasts every product of a tenant as of a date.
//
// The order of operations is the leakage guard and is not negotiable:
//
//  1. load history, everything strictly before AsOf;
//  2. pool it by category and estimate seasonal shapes from that pool alone;
//  3. deseasonalise each product with the shape estimated in (2);
//  4. estimate a rate from the deseasonalised series;
//  5. reapply the seasonal factor for the *forecast* window.
//
// Step 2 before step 5 is what makes this honest. Estimating the seasonal
// index over the whole history and then predicting a month inside it produces
// an excellent backtest score and a system that fails the first time it meets
// a month it has not already seen.
func (e *Engine) Run(ctx context.Context, opts Options) (*RunResult, error) {
	started := time.Now()

	series, err := e.load(ctx, opts.TenantID, opts.AsOf)
	if err != nil {
		return nil, err
	}

	indices := buildIndices(series, opts.AsOf)

	res := &RunResult{Products: len(series), Indices: indices}
	res.Forecasts = make([]Forecast, 0, len(series))

	from := opts.AsOf
	to := opts.AsOf.AddDate(0, 0, opts.HorizonDays-1)
	z := zScore(opts.ServiceLevel)

	for _, s := range series {
		idx, ok := indices[s.ProductType]
		if !ok {
			idx = flatIndex(s.ProductType)
		}

		w := s.Before(opts.AsOf)
		if w.To-w.From < 14 {
			continue
		}

		days := s.Days[w.From:w.To]
		raw := s.Qty[w.From:w.To]
		stock := s.InStock[w.From:w.To]

		deseason := deseasonalise(days, raw, idx)

		// Censored days are removed after deseasonalising, so the days that
		// remain keep their own seasonal correction.
		obs := make([]float64, 0, len(deseason))
		censored := 0
		for i := range deseason {
			if !stock[i] {
				censored++
				continue
			}
			obs = append(obs, deseason[i])
		}
		if len(obs) < 14 {
			continue
		}

		est := estimateRate(obs, censored)

		factor := idx.FactorOver(from, to)
		h := float64(opts.HorizonDays)

		mean := est.Rate * h * factor

		// Variance over the horizon: daily variance accumulates linearly, so
		// its standard deviation grows with the square root of the window.
		// The seasonal factor scales the whole thing — a March forecast is
		// both larger and less certain in absolute units.
		sigmaLT := est.Sigma * math.Sqrt(h) * factor

		safety := z * sigmaLT
		if safety < 0 {
			safety = 0
		}

		f := Forecast{
			ProductID:      s.ProductID,
			Method:         est.Method,
			HorizonFrom:    from,
			HorizonTo:      to,
			MeanQty:        roundN(mean, 3),
			P90Qty:         roundN(mean+1.2816*sigmaLT, 3),
			SeasonalFactor: roundN(factor, 4),
			HistoryDays:    w.To - w.From,
			ReorderPoint:   roundN(mean+safety, 3),
			SafetyStock:    roundN(safety, 3),
			OrderUpTo:      roundN(mean*1.5+safety, 3),
			Working:        est.Working,
		}

		f.Working["seasonal_factor"] = f.SeasonalFactor
		f.Working["seasonal_source"] = s.ProductType
		f.Working["seasonal_estimated"] = idx.Estimated
		f.Working["horizon_days"] = opts.HorizonDays
		f.Working["service_level"] = opts.ServiceLevel
		f.Working["sigma_lead_time"] = roundN(sigmaLT, 4)

		if idx.Estimated {
			res.Seasonal++
		}
		if est.Method == MethodCroston || est.Method == MethodTSB {
			res.Intermitt++
		}

		res.Forecasts = append(res.Forecasts, f)
	}

	if !opts.DryRun {
		n, err := e.write(ctx, opts.TenantID, res.Forecasts)
		if err != nil {
			return nil, err
		}
		res.Written = n

		if err := e.writeIndices(ctx, opts.TenantID, indices); err != nil {
			return nil, err
		}
	}

	res.Elapsed = time.Since(started)
	return res, nil
}

// buildIndices pools each category's history and estimates its season.
//
// Pooled by summing the member series day by day rather than by averaging
// their ratios, because a category's shape is carried by the products that
// sell — averaging would give a serum with four sales the same vote as a
// shampoo with four thousand, and the shape would be mostly noise.
func buildIndices(series []*Series, cutoff time.Time) map[string]SeasonalIndex {
	type pool struct {
		days []time.Time
		qty  []float64
	}
	pools := map[string]*pool{}

	for _, s := range series {
		w := s.Before(cutoff)
		if w.To-w.From < 60 {
			continue
		}
		p, ok := pools[s.ProductType]
		if !ok {
			p = &pool{
				days: append([]time.Time(nil), s.Days[w.From:w.To]...),
				qty:  make([]float64, w.To-w.From),
			}
			pools[s.ProductType] = p
		}
		n := min(len(p.qty), w.To-w.From)
		for i := range n {
			p.qty[i] += s.Qty[w.From+i]
		}
	}

	out := make(map[string]SeasonalIndex, len(pools))
	for t, p := range pools {
		out[t] = BuildSeasonalIndex(t, p.days, p.qty)
	}
	return out
}

// load reads every product's daily series up to the cutoff.
//
// One query, ordered by product and day, streamed into contiguous slices. The
// alternative — a query per product — is four and a half thousand round trips
// for a run that has to finish inside a nightly window.
func (e *Engine) load(ctx context.Context, tenantID int64, cutoff time.Time) ([]*Series, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT sd.product_id,
		       sd.day,
		       sd.qty,
		       sd.was_in_stock,
		       COALESCE(p.product_type, '')
		  FROM sales_daily sd
		  JOIN products p ON p.id = sd.product_id
		 WHERE sd.tenant_id = $1
		   AND sd.day < $2
		 ORDER BY sd.product_id, sd.day`,
		tenantID, cutoff)
	if err != nil {
		return nil, fmt.Errorf("load series: %w", err)
	}
	defer rows.Close()

	var (
		out     []*Series
		current *Series
	)

	for rows.Next() {
		var (
			pid     int64
			day     time.Time
			qty     int32
			inStock bool
			ptype   string
		)
		if err := rows.Scan(&pid, &day, &qty, &inStock, &ptype); err != nil {
			return nil, err
		}

		if current == nil || current.ProductID != pid {
			current = &Series{ProductID: pid, TenantID: tenantID, ProductType: ptype}
			out = append(out, current)
		}

		current.Days = append(current.Days, day)
		current.Qty = append(current.Qty, float64(qty))
		current.InStock = append(current.InStock, inStock)
	}

	return out, rows.Err()
}

func (e *Engine) write(ctx context.Context, tenantID int64, fs []Forecast) (int, error) {
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	fRows := make([][]any, 0, len(fs))
	rRows := make([][]any, 0, len(fs))

	for _, f := range fs {
		working, err := json.Marshal(f.Working)
		if err != nil {
			return 0, fmt.Errorf("marshal working: %w", err)
		}
		fRows = append(fRows, []any{
			tenantID, f.ProductID, f.HorizonFrom, f.HorizonTo, f.Method,
			f.MeanQty, f.P90Qty, f.SeasonalFactor, f.HistoryDays, string(working),
		})
		rRows = append(rRows, []any{
			f.ProductID, tenantID, f.ReorderPoint, f.SafetyStock, f.OrderUpTo,
		})
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"demand_forecasts"},
		[]string{
			"tenant_id", "product_id", "horizon_from", "horizon_to", "method",
			"mean_qty", "p90_qty", "seasonal_factor", "history_days", "working",
		},
		pgx.CopyFromRows(fRows),
	); err != nil {
		return 0, fmt.Errorf("copy forecasts: %w", err)
	}

	// Replenishment parameters are keyed by product and overwritten in place:
	// there is one live policy per product, and its history lives in the
	// forecast rows it was derived from.
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE tmp_replenishment (
		    product_id bigint, tenant_id bigint,
		    reorder_point numeric, safety_stock numeric, order_up_to numeric
		) ON COMMIT DROP`); err != nil {
		return 0, err
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"tmp_replenishment"},
		[]string{"product_id", "tenant_id", "reorder_point", "safety_stock", "order_up_to"},
		pgx.CopyFromRows(rRows),
	); err != nil {
		return 0, fmt.Errorf("copy replenishment: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO replenishment_params
		    (product_id, tenant_id, reorder_point, safety_stock, order_up_to, computed_at)
		SELECT product_id, tenant_id, reorder_point, safety_stock, order_up_to, now()
		  FROM tmp_replenishment
		ON CONFLICT (product_id) DO UPDATE
		   SET reorder_point = EXCLUDED.reorder_point,
		       safety_stock  = EXCLUDED.safety_stock,
		       order_up_to   = EXCLUDED.order_up_to,
		       computed_at   = EXCLUDED.computed_at`); err != nil {
		return 0, fmt.Errorf("merge replenishment: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}

	return len(fRows), nil
}

// writeIndices stores the seasonal curves this pass estimated.
//
// Kept because rebuilding one costs a full scan of eighteen months of sales,
// and the questions that need it — "сколько успеет продаться до 12 ноября" on
// an admin page, the markdown agent's surplus — are asked far more often than
// the season changes. Overwritten in place: there is one live opinion about a
// category's season, and its history lives in the forecasts it produced.
//
// A failure here does not lose the forecasts: this runs after they are
// committed, so the worst case is a stale curve and a warning, not a night
// without a forecast.
func (e *Engine) writeIndices(ctx context.Context, tenantID int64, indices map[string]SeasonalIndex) error {
	for productType, idx := range indices {
		daily := make([]float64, len(idx.Daily))
		copy(daily, idx.Daily[:])

		if _, err := e.pool.Exec(ctx, `
			INSERT INTO seasonal_indices
			    (tenant_id, product_type, daily, estimated, history_days, computed_at)
			VALUES ($1, $2, $3, $4, $5, now())
			ON CONFLICT (tenant_id, product_type) DO UPDATE
			   SET daily        = EXCLUDED.daily,
			       estimated    = EXCLUDED.estimated,
			       history_days = EXCLUDED.history_days,
			       computed_at  = EXCLUDED.computed_at`,
			tenantID, productType, daily, idx.Estimated, idx.Days); err != nil {
			return fmt.Errorf("write seasonal index %q: %w", productType, err)
		}
	}
	return nil
}

// zScore is the standard normal quantile for a service level.
//
// A small table rather than an inverse-erf implementation: service levels are
// chosen from a handful of round numbers by people, not swept continuously,
// and a table is impossible to get subtly wrong.
func zScore(serviceLevel float64) float64 {
	switch {
	case serviceLevel >= 0.99:
		return 2.326
	case serviceLevel >= 0.98:
		return 2.054
	case serviceLevel >= 0.95:
		return 1.645
	case serviceLevel >= 0.90:
		return 1.282
	case serviceLevel >= 0.85:
		return 1.036
	default:
		return 0.842
	}
}
