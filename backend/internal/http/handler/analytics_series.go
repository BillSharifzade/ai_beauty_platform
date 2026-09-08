package handler

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/repeat"
)

// seriesCache keeps each window's answer for a minute.
//
// The charts read history that changes by the hour, and the three admin
// pages that draw them are opened one after another. The shelf-health count
// alone walks forty-four thousand products; doing that once a minute rather
// than once a page is the difference between charts that appear and charts
// that are waited for.
var seriesCache sync.Map

type seriesEntry struct {
	at   time.Time
	body series
}

const seriesTTL = time.Minute

// Series is everything the admin charts draw, in one call.
//
// One endpoint rather than one per chart, because the dashboard opens all of
// them at once and a page that fires nine requests to paint is a page that
// paints in nine steps. Every array is ascending by date with day gaps filled
// with zeros, so the client draws what it is given and never invents a day.
type series struct {
	Currency string `json:"currency"`
	Days     int    `json:"days"`
	From     string `json:"from"`
	To       string `json:"to"`

	Sales          []salesDay   `json:"sales"`
	SalesPrevTotal salesTotal   `json:"sales_prev_total"`
	Weekly         []weekRow    `json:"weekly"`
	ForecastWeeks  []forecastWk `json:"forecast_weeks"`

	OrdersByDay    []orderDay    `json:"orders_by_day"`
	OrdersByStatus []orderStatus `json:"orders_by_status"`

	StockHealth    stockHealth   `json:"stock_health"`
	ExpiringByWeek []expiringWk  `json:"expiring_by_week"`

	ByShop    []namedTotal `json:"by_shop"`
	TopBrands []namedTotal `json:"top_brands"`
	TopTypes  []namedTotal `json:"top_types"`

	BudgetBurn  []burnDay `json:"budget_burn"`
	BudgetTotal float64   `json:"budget_total"`

	Retention    retentionSeries `json:"retention"`
	DemandByWeek []demandWk      `json:"demand_by_week"`
	Markdowns    markdownCounts  `json:"markdowns"`
}

type salesDay struct {
	Date     string  `json:"date"`
	Revenue  float64 `json:"revenue"`
	Units    int64   `json:"units"`
	Receipts int64   `json:"receipts"`
}

type salesTotal struct {
	Revenue  float64 `json:"revenue"`
	Units    int64   `json:"units"`
	Receipts int64   `json:"receipts"`
}

type weekRow struct {
	Week          string  `json:"week"`
	ActualUnits   int64   `json:"actual_units"`
	ActualRevenue float64 `json:"actual_revenue"`
	ForecastUnits float64 `json:"forecast_units"`
}

type forecastWk struct {
	Week          string  `json:"week"`
	ForecastUnits float64 `json:"forecast_units"`
	P90Units      float64 `json:"p90_units"`
}

type orderDay struct {
	Date  string  `json:"date"`
	Count int64   `json:"count"`
	Total float64 `json:"total"`
}

type orderStatus struct {
	Status     string  `json:"status"`
	StatusText string  `json:"status_text"`
	Count      int64   `json:"count"`
	Total      float64 `json:"total"`
}

type stockHealth struct {
	Products   int64 `json:"products"`
	InStock    int64 `json:"in_stock"`
	Low        int64 `json:"low"`
	Out        int64 `json:"out"`
	NoSupplier int64 `json:"no_supplier"`
}

type expiringWk struct {
	Week    string  `json:"week"`
	Units   int64   `json:"units"`
	Value   float64 `json:"value"`
	Batches int64   `json:"batches"`
}

type namedTotal struct {
	Name    string  `json:"name,omitempty"`
	Shop    string  `json:"shop,omitempty"`
	Revenue float64 `json:"revenue"`
	Units   int64   `json:"units"`
}

type burnDay struct {
	Date      string  `json:"date"`
	Committed float64 `json:"committed"`
}

type retentionSeries struct {
	DueWeek  int64             `json:"due_week"`
	Overdue  int64             `json:"overdue"`
	Upcoming int64             `json:"upcoming"`
	Buckets  []retentionBucket `json:"buckets"`
}

type retentionBucket struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

type demandWk struct {
	Week     string `json:"week"`
	Requests int64  `json:"requests"`
	Terms    int64  `json:"terms"`
}

type markdownCounts struct {
	Active int64 `json:"active"`
	Shadow int64 `json:"shadow"`
}

const (
	seriesMinDays = 14
	seriesMaxDays = 365
	seriesWeeks   = 12
)

// Series answers GET /analytics/series?days=.
func (a *Analytics) Series(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	days := 90
	if n, err := strconv.Atoi(r.URL.Query().Get("days")); err == nil {
		days = max(seriesMinDays, min(seriesMaxDays, n))
	}

	cacheKey := fmt.Sprintf("%d:%d", tenantID, days)
	if v, ok := seriesCache.Load(cacheKey); ok {
		if e := v.(seriesEntry); time.Since(e.at) < seriesTTL {
			writeJSON(w, http.StatusOK, e.body)
			return
		}
	}

	// Days are whole UTC days; `to` is exclusive tomorrow so today counts.
	today := time.Now().UTC().Truncate(24 * time.Hour)
	to := today.AddDate(0, 0, 1)
	from := to.AddDate(0, 0, -days)
	prevFrom := from.AddDate(0, 0, -days)

	out := series{
		Days: days,
		From: from.Format(time.DateOnly),
		To:   today.Format(time.DateOnly),
	}

	if err := a.pool.QueryRow(ctx,
		`SELECT currency FROM tenants WHERE id = $1`, tenantID).Scan(&out.Currency); err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать магазин", err))
		return
	}

	b := seriesBuilder{pool: a.pool, ctx: ctx, tenant: tenantID, today: today}

	steps := []struct {
		name string
		run  func() error
	}{
		{"продажи", func() error {
			sales, err := b.sales(from, to)
			out.Sales = sales
			return err
		}},
		{"продажи за прошлый период", func() error {
			prev, err := b.sales(prevFrom, from)
			for _, d := range prev {
				out.SalesPrevTotal.Revenue += d.Revenue
				out.SalesPrevTotal.Units += d.Units
				out.SalesPrevTotal.Receipts += d.Receipts
			}
			out.SalesPrevTotal.Revenue = round2(out.SalesPrevTotal.Revenue)
			return err
		}},
		{"недели", func() error {
			weekly, err := b.weekly()
			out.Weekly = weekly
			return err
		}},
		{"прогноз", func() error {
			fc, err := b.forecastWeeks()
			out.ForecastWeeks = fc
			return err
		}},
		{"заявки", func() error {
			byDay, byStatus, err := b.orders(from, to)
			out.OrdersByDay, out.OrdersByStatus = byDay, byStatus
			return err
		}},
		{"остатки", func() error {
			h, err := b.stockHealth()
			out.StockHealth = h
			return err
		}},
		{"сроки", func() error {
			e, err := b.expiring()
			out.ExpiringByWeek = e
			return err
		}},
		{"магазины и марки", func() error {
			shops, brands, types, err := b.tops()
			out.ByShop, out.TopBrands, out.TopTypes = shops, brands, types
			return err
		}},
		{"бюджет", func() error {
			burn, total, err := b.budgetBurn()
			out.BudgetBurn, out.BudgetTotal = burn, total
			return err
		}},
		{"возвраты", func() error {
			ret, err := b.retention()
			out.Retention = ret
			return err
		}},
		{"спрос", func() error {
			d, err := b.demand(from, to)
			out.DemandByWeek = d
			return err
		}},
		{"уценка", func() error {
			m, err := b.markdowns()
			out.Markdowns = m
			return err
		}},
	}

	for _, step := range steps {
		if err := step.run(); err != nil {
			WriteError(w, r, apperr.Internal("не удалось посчитать: "+step.name, err))
			return
		}
	}

	seriesCache.Store(cacheKey, seriesEntry{at: time.Now(), body: out})
	writeJSON(w, http.StatusOK, out)
}

type seriesBuilder struct {
	pool   *pgxpool.Pool
	ctx    context.Context
	tenant int64
	today  time.Time
}

// sales fills every day in [from, to) from receipts and receipt lines. Both
// tables are partitioned by month on sold_at, so the predicate is on sold_at
// and nothing else — a filter on a cast would scan every partition.
func (b seriesBuilder) sales(from, to time.Time) ([]salesDay, error) {
	byDay := map[string]*salesDay{}
	days := int(to.Sub(from).Hours() / 24)
	out := make([]salesDay, 0, days)
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i)
		out = append(out, salesDay{Date: d.Format(time.DateOnly)})
	}
	for i := range out {
		byDay[out[i].Date] = &out[i]
	}

	rows, err := b.pool.Query(b.ctx, `
		SELECT (sold_at AT TIME ZONE 'UTC')::date, count(*)::bigint, COALESCE(sum(total), 0)::float8
		  FROM receipts
		 WHERE tenant_id = $1 AND sold_at >= $2 AND sold_at < $3
		 GROUP BY 1`, b.tenant, from, to)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d time.Time
		var n int64
		var total float64
		if err := rows.Scan(&d, &n, &total); err != nil {
			rows.Close()
			return nil, err
		}
		if day := byDay[d.Format(time.DateOnly)]; day != nil {
			day.Receipts = n
			day.Revenue = round2(total)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, rows.Err()
	}

	rows, err = b.pool.Query(b.ctx, `
		SELECT (sold_at AT TIME ZONE 'UTC')::date, COALESCE(sum(qty), 0)::bigint
		  FROM receipt_lines
		 WHERE tenant_id = $1 AND sold_at >= $2 AND sold_at < $3
		 GROUP BY 1`, b.tenant, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var d time.Time
		var units int64
		if err := rows.Scan(&d, &units); err != nil {
			return nil, err
		}
		if day := byDay[d.Format(time.DateOnly)]; day != nil {
			day.Units = units
		}
	}
	return out, rows.Err()
}

// weekly is the last twelve full weeks plus the current one, Monday-keyed.
func (b seriesBuilder) weekly() ([]weekRow, error) {
	thisMonday := mondayOf(b.today)
	start := thisMonday.AddDate(0, 0, -7*seriesWeeks)
	end := b.today.AddDate(0, 0, 1)

	byWeek := map[string]*weekRow{}
	out := make([]weekRow, 0, seriesWeeks+1)
	for i := 0; i <= seriesWeeks; i++ {
		w := start.AddDate(0, 0, 7*i)
		out = append(out, weekRow{Week: w.Format(time.DateOnly)})
	}
	for i := range out {
		byWeek[out[i].Week] = &out[i]
	}

	rows, err := b.pool.Query(b.ctx, `
		SELECT date_trunc('week', sold_at AT TIME ZONE 'UTC')::date,
		       COALESCE(sum(qty), 0)::bigint,
		       COALESCE(sum(qty * unit_price), 0)::float8
		  FROM receipt_lines
		 WHERE tenant_id = $1 AND sold_at >= $2 AND sold_at < $3
		 GROUP BY 1`, b.tenant, start, end)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var w time.Time
		var units int64
		var revenue float64
		if err := rows.Scan(&w, &units, &revenue); err != nil {
			return nil, err
		}
		if row := byWeek[w.Format(time.DateOnly)]; row != nil {
			row.ActualUnits = units
			row.ActualRevenue = round2(revenue)
		}
	}
	return out, rows.Err()
}

// forecastWeeks spreads the latest per-product forecasts over the coming
// three weeks. A forecast covers a horizon (usually 21 days) with one mean;
// the honest weekly figure is that mean spread evenly over the horizon's days.
func (b seriesBuilder) forecastWeeks() ([]forecastWk, error) {
	var mean, p90, horizon float64
	var from *time.Time
	err := b.pool.QueryRow(b.ctx, `
		WITH latest AS (
		    SELECT DISTINCT ON (product_id) product_id, horizon_from, horizon_to, mean_qty, p90_qty
		      FROM demand_forecasts WHERE tenant_id = $1
		     ORDER BY product_id, computed_at DESC
		)
		SELECT COALESCE(sum(mean_qty), 0)::float8, COALESCE(sum(p90_qty), 0)::float8,
		       COALESCE(avg(horizon_to - horizon_from + 1), 21)::float8,
		       min(horizon_from)
		  FROM latest`, b.tenant).Scan(&mean, &p90, &horizon, &from)
	if err != nil {
		return nil, err
	}
	if from == nil || horizon <= 0 {
		return []forecastWk{}, nil
	}

	start := mondayOf(b.today)
	if from.After(start) {
		start = mondayOf(*from)
	}
	perDay := mean / horizon
	perDay90 := p90 / horizon

	out := make([]forecastWk, 0, 3)
	for i := 0; i < 3; i++ {
		out = append(out, forecastWk{
			Week:          start.AddDate(0, 0, 7*i).Format(time.DateOnly),
			ForecastUnits: round1(perDay * 7),
			P90Units:      round1(perDay90 * 7),
		})
	}
	return out, nil
}

func (b seriesBuilder) orders(from, to time.Time) ([]orderDay, []orderStatus, error) {
	days := int(to.Sub(from).Hours() / 24)
	byDay := make([]orderDay, 0, days)
	index := map[string]int{}
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i).Format(time.DateOnly)
		index[d] = len(byDay)
		byDay = append(byDay, orderDay{Date: d})
	}

	rows, err := b.pool.Query(b.ctx, `
		SELECT (created_at AT TIME ZONE 'UTC')::date, count(*)::bigint, COALESCE(sum(total), 0)::float8
		  FROM purchase_orders
		 WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3
		 GROUP BY 1`, b.tenant, from, to)
	if err != nil {
		return nil, nil, err
	}
	for rows.Next() {
		var d time.Time
		var n int64
		var total float64
		if err := rows.Scan(&d, &n, &total); err != nil {
			rows.Close()
			return nil, nil, err
		}
		if i, ok := index[d.Format(time.DateOnly)]; ok {
			byDay[i].Count = n
			byDay[i].Total = round2(total)
		}
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, nil, rows.Err()
	}

	rows, err = b.pool.Query(b.ctx, `
		SELECT status::text, count(*)::bigint, COALESCE(sum(total), 0)::float8
		  FROM purchase_orders WHERE tenant_id = $1
		 GROUP BY 1 ORDER BY 2 DESC`, b.tenant)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	byStatus := []orderStatus{}
	for rows.Next() {
		var s orderStatus
		if err := rows.Scan(&s.Status, &s.Count, &s.Total); err != nil {
			return nil, nil, err
		}
		s.StatusText = statusText[s.Status]
		s.Total = round2(s.Total)
		byStatus = append(byStatus, s)
	}
	return byDay, byStatus, rows.Err()
}

func (b seriesBuilder) stockHealth() (stockHealth, error) {
	var h stockHealth
	err := b.pool.QueryRow(b.ctx, `
		WITH live AS (
		    SELECT p.id, p.ext_id, COALESCE(av.available, 0) AS available
		      FROM products p
		      JOIN sources s ON s.id = p.source
		      LEFT JOIN product_availability av ON av.product_id = p.id
		     WHERE s.tenant_id = $1 AND p.deleted_at IS NULL AND s.status = 'live'
		)
		SELECT count(*),
		       count(*) FILTER (WHERE available > 0),
		       count(*) FILTER (WHERE available = 0),
		       (SELECT count(*) FROM replenishment_params r
		          JOIN live l ON l.id = r.product_id
		         WHERE r.tenant_id = $1 AND l.available > 0 AND l.available < r.reorder_point),
		       (SELECT count(*) FROM replenishment_params r
		          JOIN live l ON l.id = r.product_id
		         WHERE r.tenant_id = $1
		           AND NOT EXISTS (
		             SELECT 1 FROM supplier_offers o
		               JOIN suppliers su ON su.id = o.supplier_id
		               JOIN products op ON op.id = o.product_id
		              WHERE su.tenant_id = $1 AND op.ext_id = l.ext_id AND o.valid_to IS NULL))
		  FROM live`, b.tenant,
	).Scan(&h.Products, &h.InStock, &h.Out, &h.Low, &h.NoSupplier)
	return h, err
}

// expiring buckets stock on hand by the week its date falls in: the next
// twelve weeks each on their own, then everything later, then everything
// already past — which is stock that should not be on a shelf at all.
func (b seriesBuilder) expiring() ([]expiringWk, error) {
	start := mondayOf(b.today)
	horizon := start.AddDate(0, 0, 7*seriesWeeks)

	out := make([]expiringWk, 0, seriesWeeks+2)
	index := map[string]int{}
	for i := 0; i < seriesWeeks; i++ {
		w := start.AddDate(0, 0, 7*i).Format(time.DateOnly)
		index[w] = len(out)
		out = append(out, expiringWk{Week: w})
	}
	later := len(out)
	out = append(out, expiringWk{Week: "later"})
	expired := len(out)
	out = append(out, expiringWk{Week: "expired"})

	rows, err := b.pool.Query(b.ctx, `
		SELECT date_trunc('week', expiry_date)::date, expiry_date < $2, expiry_date >= $3,
		       sum(qty_on_hand)::bigint, COALESCE(sum(qty_on_hand * unit_cost), 0)::float8, count(*)::bigint
		  FROM inventory_batches
		 WHERE tenant_id = $1 AND qty_on_hand > 0 AND expiry_date IS NOT NULL
		 GROUP BY 1, 2, 3`, b.tenant, b.today, horizon)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var w time.Time
		var isExpired, isLater bool
		var units, batches int64
		var value float64
		if err := rows.Scan(&w, &isExpired, &isLater, &units, &value, &batches); err != nil {
			return nil, err
		}
		target := -1
		switch {
		case isExpired:
			target = expired
		case isLater:
			target = later
		default:
			if i, ok := index[w.Format(time.DateOnly)]; ok {
				target = i
			} else {
				target = expired // a date this week but already past today
			}
		}
		out[target].Units += units
		out[target].Value += value
		out[target].Batches += batches
	}
	for i := range out {
		out[i].Value = round2(out[i].Value)
	}
	return out, rows.Err()
}

// tops are the last thirty days by shop, brand and kind.
func (b seriesBuilder) tops() (shops, brands, types []namedTotal, err error) {
	from := b.today.AddDate(0, 0, -30)
	to := b.today.AddDate(0, 0, 1)

	// Revenue per shop from the receipts, units per shop from the lines joined
	// to their receipts — two grouped scans, each pruned to the window.
	shops = []namedTotal{}
	rows, err := b.pool.Query(b.ctx, `
		WITH rev AS (
		    SELECT r.source, sum(r.total) AS revenue
		      FROM receipts r
		     WHERE r.tenant_id = $1 AND r.sold_at >= $2 AND r.sold_at < $3
		     GROUP BY r.source
		),
		units AS (
		    SELECT r.source, sum(l.qty) AS units
		      FROM receipt_lines l
		      JOIN receipts r ON r.id = l.receipt_id
		     WHERE l.tenant_id = $1 AND l.sold_at >= $2 AND l.sold_at < $3
		       AND r.tenant_id = $1 AND r.sold_at >= $2 AND r.sold_at < $3
		     GROUP BY r.source
		)
		SELECT s.name, COALESCE(rev.revenue, 0)::float8, COALESCE(units.units, 0)::bigint
		  FROM rev
		  JOIN sources s ON s.id = rev.source
		  LEFT JOIN units ON units.source = rev.source
		 ORDER BY 2 DESC`, b.tenant, from, to)
	if err != nil {
		return nil, nil, nil, err
	}
	for rows.Next() {
		var t namedTotal
		if err := rows.Scan(&t.Shop, &t.Revenue, &t.Units); err != nil {
			rows.Close()
			return nil, nil, nil, err
		}
		t.Revenue = round2(t.Revenue)
		shops = append(shops, t)
	}
	rows.Close()
	if rows.Err() != nil {
		return nil, nil, nil, rows.Err()
	}

	top := func(column string) ([]namedTotal, error) {
		rows, err := b.pool.Query(b.ctx, `
			SELECT COALESCE(p.`+column+`, ''), COALESCE(sum(l.qty * l.unit_price), 0)::float8, COALESCE(sum(l.qty), 0)::bigint
			  FROM receipt_lines l
			  JOIN products p ON p.id = l.product_id
			 WHERE l.tenant_id = $1 AND l.sold_at >= $2 AND l.sold_at < $3
			   AND p.`+column+` IS NOT NULL AND p.`+column+` <> ''
			 GROUP BY 1
			 ORDER BY 2 DESC
			 LIMIT 8`, b.tenant, from, to)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		out := []namedTotal{}
		for rows.Next() {
			var t namedTotal
			if err := rows.Scan(&t.Name, &t.Revenue, &t.Units); err != nil {
				return nil, err
			}
			t.Revenue = round2(t.Revenue)
			out = append(out, t)
		}
		return out, rows.Err()
	}

	if brands, err = top("brand"); err != nil {
		return nil, nil, nil, err
	}
	if types, err = top("product_type"); err != nil {
		return nil, nil, nil, err
	}
	return shops, brands, types, nil
}

// budgetBurn is the month's committed spend, cumulative by day.
func (b seriesBuilder) budgetBurn() ([]burnDay, float64, error) {
	period := time.Date(b.today.Year(), b.today.Month(), 1, 0, 0, 0, 0, time.UTC)
	next := period.AddDate(0, 1, 0)

	var total float64
	_ = b.pool.QueryRow(b.ctx, `
		SELECT COALESCE(bp.budget, p.monthly_budget, 0)::float8
		  FROM tenants t
		  LEFT JOIN autopilot_policies p ON p.tenant_id = t.id
		  LEFT JOIN autopilot_budget_periods bp ON bp.tenant_id = t.id AND bp.period = $2::date
		 WHERE t.id = $1`, b.tenant, period).Scan(&total)

	// Only orders that commit money: a shadow decision spends nothing, and the
	// budget panel beside this chart says so.
	rows, err := b.pool.Query(b.ctx, `
		SELECT (created_at AT TIME ZONE 'UTC')::date, COALESCE(sum(total), 0)::float8
		  FROM purchase_orders
		 WHERE tenant_id = $1 AND created_at >= $2 AND created_at < $3
		   AND status IN ('approved', 'sent', 'acknowledged', 'received')
		 GROUP BY 1`, b.tenant, period, next)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	spent := map[string]float64{}
	for rows.Next() {
		var d time.Time
		var v float64
		if err := rows.Scan(&d, &v); err != nil {
			return nil, 0, err
		}
		spent[d.Format(time.DateOnly)] = v
	}
	if rows.Err() != nil {
		return nil, 0, rows.Err()
	}

	out := []burnDay{}
	var acc float64
	for d := period; !d.After(b.today); d = d.AddDate(0, 0, 1) {
		key := d.Format(time.DateOnly)
		acc += spent[key]
		out = append(out, burnDay{Date: key, Committed: round2(acc)})
	}
	return out, round2(total), nil
}

func (b seriesBuilder) retention() (retentionSeries, error) {
	var r retentionSeries
	var b1, b2, b3, b4 int64
	err := b.pool.QueryRow(b.ctx, `
		SELECT
		  count(*) FILTER (WHERE expected_on BETWEEN CURRENT_DATE AND CURRENT_DATE + 7),
		  count(*) FILTER (WHERE expected_on < CURRENT_DATE - 7),
		  count(*) FILTER (WHERE expected_on > CURRENT_DATE + 7 AND expected_on <= CURRENT_DATE + 30),
		  count(*) FILTER (WHERE expected_on BETWEEN CURRENT_DATE - 7 AND CURRENT_DATE + 7),
		  count(*) FILTER (WHERE expected_on < CURRENT_DATE - 7 AND expected_on >= CURRENT_DATE - 14),
		  count(*) FILTER (WHERE expected_on < CURRENT_DATE - 14 AND expected_on >= CURRENT_DATE - 30),
		  count(*) FILTER (WHERE expected_on < CURRENT_DATE - 30)
		  FROM repeat_predictions
		 WHERE tenant_id = $1 AND confidence >= $2`, b.tenant, repeat.NudgeConfidenceFloor,
	).Scan(&r.DueWeek, &r.Overdue, &r.Upcoming, &b1, &b2, &b3, &b4)
	if err != nil {
		return r, err
	}
	r.Buckets = []retentionBucket{
		{Label: "на этой неделе", Count: b1},
		{Label: "1–2 нед. просрочки", Count: b2},
		{Label: "2–4 нед.", Count: b3},
		{Label: "больше месяца", Count: b4},
	}
	return r, nil
}

// demand is approximate by construction: prompt_misses keeps one row per
// request with its first and last sighting, not a row per occurrence, so a
// week is credited with everything last seen in it. Said here so nobody reads
// the chart as a precise count per week.
func (b seriesBuilder) demand(from, to time.Time) ([]demandWk, error) {
	start := mondayOf(from)
	out := []demandWk{}
	index := map[string]int{}
	for w := start; w.Before(to); w = w.AddDate(0, 0, 7) {
		key := w.Format(time.DateOnly)
		index[key] = len(out)
		out = append(out, demandWk{Week: key})
	}

	rows, err := b.pool.Query(b.ctx, `
		SELECT date_trunc('week', last_seen_at AT TIME ZONE 'UTC')::date,
		       COALESCE(sum(hits), 0)::bigint, count(*)::bigint
		  FROM prompt_misses
		 WHERE last_seen_at >= $1 AND last_seen_at < $2
		 GROUP BY 1`, start, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var w time.Time
		var hits, terms int64
		if err := rows.Scan(&w, &hits, &terms); err != nil {
			return nil, err
		}
		if i, ok := index[w.Format(time.DateOnly)]; ok {
			out[i].Requests = hits
			out[i].Terms = terms
		}
	}
	return out, rows.Err()
}

func (b seriesBuilder) markdowns() (markdownCounts, error) {
	var m markdownCounts
	err := b.pool.QueryRow(b.ctx, `
		SELECT count(*) FILTER (WHERE status = 'active'),
		       count(*) FILTER (WHERE status = 'shadow')
		  FROM markdowns WHERE tenant_id = $1`, b.tenant).Scan(&m.Active, &m.Shadow)
	return m, err
}

// mondayOf is the Monday on or before t, at midnight UTC.
func mondayOf(t time.Time) time.Time {
	t = t.UTC().Truncate(24 * time.Hour)
	offset := (int(t.Weekday()) + 6) % 7
	return t.AddDate(0, 0, -offset)
}

var _ = sort.Slice
