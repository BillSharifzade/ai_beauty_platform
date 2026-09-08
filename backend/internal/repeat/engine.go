package repeat

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Engine reads the till roll and writes one prediction per shopper and
// product.
type Engine struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Engine { return &Engine{pool: pool} }

// Options control one pass.
type Options struct {
	TenantID int64

	// The day the estimate is made. Nothing on or after it is read, which is
	// what makes the backtest's cutoff mean anything.
	AsOf time.Time

	// How far back to look. Eighteen months covers three cycles of the
	// slowest repeating category in the catalogue and cuts off the shoppers
	// who stopped coming two years ago — whose "cadence" is a fact about a
	// person the shop has already lost.
	HistoryDays int

	// Score without storing.
	DryRun bool
}

func DefaultOptions(tenantID int64, asOf time.Time) Options {
	return Options{TenantID: tenantID, AsOf: asOf, HistoryDays: 540}
}

// RunResult summarises a pass.
type RunResult struct {
	// Shopper-product pairs with at least two purchase days in the window.
	Pairs int

	// Of those, how many produced an estimate. The gap between the two is
	// pairs whose cadence fell outside the band — noise, correctly discarded.
	Estimated int

	Written int
	Due     int

	Elapsed time.Duration
}

// Series is one shopper's purchase days for one product.
type Series struct {
	CustomerRef string
	ProductID   int64
	Days        []time.Time
}

// Run recomputes every prediction for a tenant.
//
// The whole tenant at once rather than per shopper on demand: the query is one
// grouped pass over the sales window, and running it per shopper would turn a
// seven-second nightly job into a seven-second page load.
func (e *Engine) Run(ctx context.Context, opts Options) (RunResult, error) {
	started := time.Now()
	res := RunResult{}

	series, err := e.History(ctx, opts.TenantID, opts.AsOf, opts.HistoryDays)
	if err != nil {
		return res, err
	}
	res.Pairs = len(series)

	today := dayOf(opts.AsOf)
	rows := make([][]any, 0, len(series))

	for _, s := range series {
		est, ok := Predict(s.Days)
		if !ok {
			continue
		}
		res.Estimated++
		if est.Due(today) {
			res.Due++
		}

		rows = append(rows, []any{
			s.CustomerRef, s.ProductID,
			est.LastBought, int32(est.Purchases),
			int32(math.Round(est.MedianIntervalDays)),
			int32(math.Round(est.SpreadDays)),
			est.ExpectedOn, float32(est.Confidence),
		})
	}

	if opts.DryRun {
		res.Elapsed = time.Since(started)
		return res, nil
	}

	written, err := e.store(ctx, opts.TenantID, rows)
	if err != nil {
		return res, err
	}
	res.Written = written
	res.Elapsed = time.Since(started)

	return res, nil
}

// History loads the purchase days of every shopper-product pair worth an
// estimate.
//
// Grouped to the day inside the query rather than in Go: a shopper who bought
// two bottles on one visit appears on two receipt lines, and the interval
// between them is zero — a number that would drag every median towards a
// cadence nobody has.
//
// Pairs with a single day are dropped here rather than after loading. They are
// the overwhelming majority of the table (a chain's receipts are mostly
// one-off shoppers with a fresh pseudonym each) and carrying them into Go
// would mean holding millions of one-element slices to reject each of them.
func (e *Engine) History(
	ctx context.Context, tenantID int64, asOf time.Time, historyDays int,
) ([]Series, error) {
	if historyDays <= 0 {
		historyDays = 540
	}
	cutoff := dayOf(asOf)
	from := cutoff.AddDate(0, 0, -historyDays)

	rows, err := e.pool.Query(ctx, `
		WITH occasions AS (
		    SELECT r.customer_ref, l.product_id, l.sold_at::date AS day
		      FROM receipt_lines l
		      JOIN receipts r
		        ON r.id = l.receipt_id AND r.sold_at = l.sold_at
		     WHERE l.tenant_id = $1
		       AND r.customer_ref IS NOT NULL
		       AND l.sold_at >= $2 AND l.sold_at < $3
		     GROUP BY 1, 2, 3
		)
		SELECT customer_ref, product_id, array_agg(day ORDER BY day)
		  FROM occasions
		 GROUP BY 1, 2
		HAVING count(*) >= $4`,
		tenantID, from, cutoff, MinPurchases)
	if err != nil {
		return nil, fmt.Errorf("load purchase history: %w", err)
	}
	defer rows.Close()

	var out []Series
	for rows.Next() {
		var s Series
		if err := rows.Scan(&s.CustomerRef, &s.ProductID, &s.Days); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// store replaces the tenant's predictions with this pass's.
//
// Staged through a temporary table because the upsert is one statement over
// thousands of rows and the alternative — a round trip each — is the shape of
// nightly job that finishes at ten in the morning. The trailing DELETE is what
// makes the table a snapshot rather than a log: a pair whose purchases have
// fallen out of the window no longer has a prediction, and a screen reading
// this table must not show one.
func (e *Engine) store(ctx context.Context, tenantID int64, rows [][]any) (int, error) {
	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE repeat_staging (
		    customer_ref text,
		    product_id   bigint,
		    last_bought  date,
		    purchases    int,
		    median_interval_days int,
		    spread_days  int,
		    expected_on  date,
		    confidence   real
		) ON COMMIT DROP`); err != nil {
		return 0, fmt.Errorf("stage predictions: %w", err)
	}

	cols := []string{
		"customer_ref", "product_id", "last_bought", "purchases",
		"median_interval_days", "spread_days", "expected_on", "confidence",
	}
	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"repeat_staging"}, cols, pgx.CopyFromRows(rows)); err != nil {
		return 0, fmt.Errorf("copy predictions: %w", err)
	}

	computedAt := time.Now()

	tag, err := tx.Exec(ctx, `
		INSERT INTO repeat_predictions (
		    tenant_id, customer_ref, product_id, last_bought, purchases,
		    median_interval_days, spread_days, expected_on, confidence, computed_at
		)
		SELECT $1, s.customer_ref, s.product_id, s.last_bought, s.purchases,
		       s.median_interval_days, s.spread_days, s.expected_on, s.confidence, $2
		  FROM repeat_staging s
		  JOIN products p ON p.id = s.product_id
		ON CONFLICT (tenant_id, customer_ref, product_id) DO UPDATE
		   SET last_bought          = EXCLUDED.last_bought,
		       purchases            = EXCLUDED.purchases,
		       median_interval_days = EXCLUDED.median_interval_days,
		       spread_days          = EXCLUDED.spread_days,
		       expected_on          = EXCLUDED.expected_on,
		       confidence           = EXCLUDED.confidence,
		       computed_at          = EXCLUDED.computed_at`,
		tenantID, computedAt)
	if err != nil {
		return 0, fmt.Errorf("upsert predictions: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`DELETE FROM repeat_predictions WHERE tenant_id = $1 AND computed_at < $2`,
		tenantID, computedAt); err != nil {
		return 0, fmt.Errorf("prune predictions: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return int(tag.RowsAffected()), nil
}
