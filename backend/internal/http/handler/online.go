package handler

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"sort"
	"time"

	"beauty-ai/internal/apperr"
)

// The online channel, as the shop's own exports describe it.
//
// Everything on this page is real: the order log and the monthly ABC loaded
// by cmd/realsales. It is the one place in the admin where the numbers are
// not the simulator's, and the page says so. Cancellations are the point —
// a third of orders never complete, and the simulated world has no such
// thing — so they are counted first and by every dimension the log has.

type onlineMethod struct {
	Method     string  `json:"method"`
	Orders     int     `json:"orders"`
	Sum        float64 `json:"sum"`
	Avg        float64 `json:"avg"`
	Cancelled  int     `json:"cancelled"`
	CancelRate float64 `json:"cancel_rate"`
}

type onlinePickup struct {
	Point      string  `json:"point"`
	SourceCode string  `json:"source_code,omitempty"`
	Orders     int     `json:"orders"`
	Cancelled  int     `json:"cancelled"`
	CancelRate float64 `json:"cancel_rate"`
}

type onlineStatus struct {
	Status  string  `json:"status"`
	Outcome string  `json:"outcome"`
	Orders  int     `json:"orders"`
	Sum     float64 `json:"sum"`
}

type onlineDay struct {
	Date         string  `json:"date"`
	Orders       int     `json:"orders"`
	Sum          float64 `json:"sum"`
	Cancelled    int     `json:"cancelled"`
	DeliveredSum float64 `json:"delivered_sum"`
}

type onlineRepeat struct {
	Bucket    string  `json:"bucket"`
	Customers int     `json:"customers"`
	Sum       float64 `json:"sum"`
}

type onlineSKU struct {
	Name      string  `json:"name"`
	Brand     string  `json:"brand"`
	Units     int     `json:"units"`
	Revenue   float64 `json:"revenue"`
	Orders    int     `json:"orders"`
	ExtID     string  `json:"ext_id,omitempty"`
	ProductID int64   `json:"product_id,omitempty"`
	ImageURL  string  `json:"image_url,omitempty"`
	Class     string  `json:"class"`
}

type onlineBrand struct {
	Brand   string  `json:"brand"`
	Revenue float64 `json:"revenue"`
	Units   int     `json:"units"`
	SKUs    int     `json:"skus"`
}

type onlineABC struct {
	SKUs       int           `json:"skus"`
	Units      int           `json:"units"`
	Revenue    float64       `json:"revenue"`
	Lines      int           `json:"lines"`
	Matched    int           `json:"matched"`
	Singletons int           `json:"singletons"`
	A          int           `json:"a"`
	B          int           `json:"b"`
	C          int           `json:"c"`
	Top        []onlineSKU   `json:"top"`
	Brands     []onlineBrand `json:"brands"`
}

type onlineHeadline struct {
	Orders         int     `json:"orders"`
	Sum            float64 `json:"sum"`
	Delivered      int     `json:"delivered"`
	DeliveredSum   float64 `json:"delivered_sum"`
	Cancelled      int     `json:"cancelled"`
	CancelledSum   float64 `json:"cancelled_sum"`
	Open           int     `json:"open"`
	CancelRate     float64 `json:"cancel_rate"`
	Customers      int     `json:"customers"`
	Repeaters      int     `json:"repeaters"`
	AvgOrder       float64 `json:"avg_order"`
	MedianOrder    float64 `json:"median_order"`
	PointsOrders   int     `json:"points_orders"`
	PointsTotal    float64 `json:"points_total"`
	PointsUsers    int     `json:"points_users"`
	TopTenthShare  float64 `json:"top_tenth_share"`
	DeliveryOrders int     `json:"delivery_orders"`
	PickupOrders   int     `json:"pickup_orders"`
}

type onlineResponse struct {
	Months    []string        `json:"months"`
	Month     string          `json:"month"`
	Currency  string          `json:"currency"`
	Head      onlineHeadline  `json:"head"`
	Prev      *onlineHeadline `json:"prev,omitempty"`
	PrevMonth string          `json:"prev_month,omitempty"`
	ByMethod  []onlineMethod  `json:"by_method"`
	ByPickup  []onlinePickup  `json:"by_pickup"`
	ByStatus  []onlineStatus  `json:"by_status"`
	ByHour    []int           `json:"by_hour"`
	ByWeekday []int           `json:"by_weekday"`
	ByDay     []onlineDay     `json:"by_day"`
	Repeat    []onlineRepeat  `json:"repeat"`
	ABC       *onlineABC      `json:"abc,omitempty"`
	LoadedAt  *time.Time      `json:"loaded_at,omitempty"`
}

func (a *Analytics) Online(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var code, currency string
	if err := a.pool.QueryRow(ctx, `SELECT code, currency FROM tenants WHERE id = $1`, tenantID).Scan(&code, &currency); err != nil {
		WriteError(w, r, apperr.NotFound("сеть не найдена"))
		return
	}

	months, err := a.onlineMonths(ctx, code)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	res := &onlineResponse{Months: months, Currency: currency, ByHour: make([]int, 24), ByWeekday: make([]int, 7),
		ByMethod: []onlineMethod{}, ByPickup: []onlinePickup{}, ByStatus: []onlineStatus{}, ByDay: []onlineDay{}, Repeat: []onlineRepeat{}}
	if len(months) == 0 {
		writeJSON(w, http.StatusOK, res)
		return
	}
	month := r.URL.Query().Get("month")
	if month == "" || !containsStr(months, month) {
		month = months[len(months)-1]
	}
	res.Month = month
	start, _ := time.Parse("2006-01", month)

	head, err := a.onlineHeadline(ctx, code, start)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	res.Head = *head
	for i, m := range months {
		if m == month && i > 0 {
			ps, _ := time.Parse("2006-01", months[i-1])
			if prev, err := a.onlineHeadline(ctx, code, ps); err == nil {
				res.Prev = prev
				res.PrevMonth = months[i-1]
			}
		}
	}

	if err := a.onlineBreakdowns(ctx, code, start, res); err != nil {
		WriteError(w, r, err)
		return
	}
	abc, err := a.onlineABC(ctx, code, start)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	res.ABC = abc
	_ = a.pool.QueryRow(ctx, `SELECT max(imported_at) FROM online_orders WHERE tenant_code = $1`, code).Scan(&res.LoadedAt)

	writeJSON(w, http.StatusOK, res)
}

func (a *Analytics) onlineMonths(ctx context.Context, code string) ([]string, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT DISTINCT to_char(month, 'YYYY-MM') FROM online_orders WHERE tenant_code = $1
		UNION
		SELECT DISTINCT to_char(month, 'YYYY-MM') FROM real_sku_sales WHERE tenant_code = $1
		ORDER BY 1`, code)
	if err != nil {
		return nil, fmt.Errorf("online months: %w", err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (a *Analytics) onlineHeadline(ctx context.Context, code string, month time.Time) (*onlineHeadline, error) {
	h := &onlineHeadline{}
	err := a.pool.QueryRow(ctx, `
		SELECT count(*)::int, COALESCE(sum(total), 0)::float8,
		       count(*) FILTER (WHERE outcome = 'completed')::int,
		       COALESCE(sum(total) FILTER (WHERE outcome = 'completed'), 0)::float8,
		       count(*) FILTER (WHERE outcome = 'cancelled')::int,
		       COALESCE(sum(total) FILTER (WHERE outcome = 'cancelled'), 0)::float8,
		       count(*) FILTER (WHERE outcome = 'open')::int,
		       count(DISTINCT customer_ref)::int,
		       count(*) FILTER (WHERE points_used > 0)::int,
		       COALESCE(sum(points_used), 0)::float8,
		       count(DISTINCT customer_ref) FILTER (WHERE points_used > 0)::int,
		       COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY total), 0)::float8,
		       count(*) FILTER (WHERE delivery = 'delivery')::int,
		       count(*) FILTER (WHERE delivery = 'pickup')::int
		  FROM online_orders WHERE tenant_code = $1 AND month = $2`, code, month,
	).Scan(&h.Orders, &h.Sum, &h.Delivered, &h.DeliveredSum, &h.Cancelled, &h.CancelledSum, &h.Open,
		&h.Customers, &h.PointsOrders, &h.PointsTotal, &h.PointsUsers, &h.MedianOrder, &h.DeliveryOrders, &h.PickupOrders)
	if err != nil {
		return nil, fmt.Errorf("online headline: %w", err)
	}
	if h.Orders > 0 {
		h.AvgOrder = math.Round(h.Sum/float64(h.Orders)*100) / 100
		h.CancelRate = math.Round(float64(h.Cancelled)/float64(h.Orders)*1000) / 10
	}
	if err := a.pool.QueryRow(ctx, `
		SELECT count(*) FROM (SELECT customer_ref FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1 HAVING count(*) >= 2) x`,
		code, month).Scan(&h.Repeaters); err != nil {
		return nil, err
	}

	// The top tenth of customers, by what they ordered.
	rows, err := a.pool.Query(ctx, `
		SELECT sum(total)::float8 FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY customer_ref ORDER BY 1 DESC`, code, month)
	if err != nil {
		return nil, err
	}
	var sums []float64
	for rows.Next() {
		var s float64
		if err := rows.Scan(&s); err != nil {
			rows.Close()
			return nil, err
		}
		sums = append(sums, s)
	}
	rows.Close()
	if n := len(sums); n > 0 && h.Sum > 0 {
		top := 0.0
		for _, s := range sums[:max(1, n/10)] {
			top += s
		}
		h.TopTenthShare = math.Round(top/h.Sum*1000) / 10
	}
	return h, nil
}

func (a *Analytics) onlineBreakdowns(ctx context.Context, code string, month time.Time, res *onlineResponse) error {
	rows, err := a.pool.Query(ctx, `
		SELECT delivery, count(*)::int, COALESCE(sum(total), 0)::float8, count(*) FILTER (WHERE outcome = 'cancelled')::int
		  FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1 ORDER BY 2 DESC`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var m onlineMethod
		if err := rows.Scan(&m.Method, &m.Orders, &m.Sum, &m.Cancelled); err != nil {
			rows.Close()
			return err
		}
		if m.Orders > 0 {
			m.Avg = math.Round(m.Sum / float64(m.Orders))
			m.CancelRate = math.Round(float64(m.Cancelled)/float64(m.Orders)*1000) / 10
		}
		res.ByMethod = append(res.ByMethod, m)
	}
	rows.Close()

	rows, err = a.pool.Query(ctx, `
		SELECT pickup_point, COALESCE(source_code, ''), count(*)::int, count(*) FILTER (WHERE outcome = 'cancelled')::int
		  FROM online_orders WHERE tenant_code = $1 AND month = $2 AND pickup_point <> '' GROUP BY 1, 2 ORDER BY 3 DESC`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var p onlinePickup
		if err := rows.Scan(&p.Point, &p.SourceCode, &p.Orders, &p.Cancelled); err != nil {
			rows.Close()
			return err
		}
		if p.Orders > 0 {
			p.CancelRate = math.Round(float64(p.Cancelled)/float64(p.Orders)*1000) / 10
		}
		res.ByPickup = append(res.ByPickup, p)
	}
	rows.Close()

	rows, err = a.pool.Query(ctx, `
		SELECT status, outcome, count(*)::int, COALESCE(sum(total), 0)::float8
		  FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1, 2 ORDER BY 3 DESC`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var s onlineStatus
		if err := rows.Scan(&s.Status, &s.Outcome, &s.Orders, &s.Sum); err != nil {
			rows.Close()
			return err
		}
		res.ByStatus = append(res.ByStatus, s)
	}
	rows.Close()

	rows, err = a.pool.Query(ctx, `
		SELECT extract(hour FROM placed_at AT TIME ZONE 'Asia/Dushanbe')::int,
		       (extract(isodow FROM placed_at AT TIME ZONE 'Asia/Dushanbe')::int - 1),
		       count(*)::int
		  FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1, 2`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var h, d, n int
		if err := rows.Scan(&h, &d, &n); err != nil {
			rows.Close()
			return err
		}
		if h >= 0 && h < 24 {
			res.ByHour[h] += n
		}
		if d >= 0 && d < 7 {
			res.ByWeekday[d] += n
		}
	}
	rows.Close()

	rows, err = a.pool.Query(ctx, `
		SELECT to_char((placed_at AT TIME ZONE 'Asia/Dushanbe')::date, 'YYYY-MM-DD'),
		       count(*)::int, COALESCE(sum(total), 0)::float8,
		       count(*) FILTER (WHERE outcome = 'cancelled')::int,
		       COALESCE(sum(total) FILTER (WHERE outcome = 'completed'), 0)::float8
		  FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1 ORDER BY 1`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var d onlineDay
		if err := rows.Scan(&d.Date, &d.Orders, &d.Sum, &d.Cancelled, &d.DeliveredSum); err != nil {
			rows.Close()
			return err
		}
		res.ByDay = append(res.ByDay, d)
	}
	rows.Close()

	rows, err = a.pool.Query(ctx, `
		WITH per AS (
		    SELECT customer_ref, count(*) AS n, sum(total) AS s
		      FROM online_orders WHERE tenant_code = $1 AND month = $2 GROUP BY 1
		)
		SELECT CASE WHEN n = 1 THEN '1 заказ' WHEN n = 2 THEN '2 заказа' WHEN n <= 4 THEN '3–4 заказа'
		            WHEN n <= 9 THEN '5–9 заказов' ELSE '10 и больше' END AS bucket,
		       min(n), count(*)::int, COALESCE(sum(s), 0)::float8
		  FROM per GROUP BY 1 ORDER BY 2`, code, month)
	if err != nil {
		return err
	}
	for rows.Next() {
		var b onlineRepeat
		var minN int
		if err := rows.Scan(&b.Bucket, &minN, &b.Customers, &b.Sum); err != nil {
			rows.Close()
			return err
		}
		res.Repeat = append(res.Repeat, b)
	}
	rows.Close()
	return nil
}

func (a *Analytics) onlineABC(ctx context.Context, code string, month time.Time) (*onlineABC, error) {
	rows, err := a.pool.Query(ctx, `
		SELECT r.name, r.brand, r.units, r.revenue::float8, r.orders, COALESCE(r.ext_id, ''), r.packaging,
		       COALESCE(p.id, 0), COALESCE(p.image_url, '')
		  FROM real_sku_sales r
		  LEFT JOIN sources s ON s.code = r.source_code
		  LEFT JOIN products p ON p.source = s.id AND p.ext_id = r.ext_id AND p.deleted_at IS NULL
		 WHERE r.tenant_code = $1 AND r.month = $2
		 ORDER BY r.revenue DESC`, code, month)
	if err != nil {
		return nil, fmt.Errorf("abc: %w", err)
	}
	defer rows.Close()
	var all []onlineSKU
	brands := map[string]*onlineBrand{}
	abc := &onlineABC{Top: []onlineSKU{}, Brands: []onlineBrand{}}
	for rows.Next() {
		var s onlineSKU
		var packaging bool
		if err := rows.Scan(&s.Name, &s.Brand, &s.Units, &s.Revenue, &s.Orders, &s.ExtID, &packaging, &s.ProductID, &s.ImageURL); err != nil {
			return nil, err
		}
		if packaging {
			continue
		}
		all = append(all, s)
		abc.Units += s.Units
		abc.Revenue += s.Revenue
		abc.Lines += s.Orders
		if s.ExtID != "" {
			abc.Matched++
		}
		if s.Units <= 1 {
			abc.Singletons++
		}
		b := brands[s.Brand]
		if b == nil {
			b = &onlineBrand{Brand: s.Brand}
			brands[s.Brand] = b
		}
		b.Revenue += s.Revenue
		b.Units += s.Units
		b.SKUs++
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}
	abc.SKUs = len(all)

	// Classes by cumulative revenue: A to 80%, B to 95%, C the rest.
	cum := 0.0
	for i := range all {
		cum += all[i].Revenue
		switch {
		case cum <= 0.8*abc.Revenue:
			all[i].Class = "A"
			abc.A++
		case cum <= 0.95*abc.Revenue:
			all[i].Class = "B"
			abc.B++
		default:
			all[i].Class = "C"
			abc.C++
		}
	}
	abc.Top = all
	if len(abc.Top) > 60 {
		abc.Top = abc.Top[:60]
	}
	for _, b := range brands {
		abc.Brands = append(abc.Brands, *b)
	}
	sort.Slice(abc.Brands, func(i, j int) bool { return abc.Brands[i].Revenue > abc.Brands[j].Revenue })
	if len(abc.Brands) > 12 {
		abc.Brands = abc.Brands[:12]
	}
	abc.Revenue = math.Round(abc.Revenue*100) / 100
	return abc, nil
}

func containsStr(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
