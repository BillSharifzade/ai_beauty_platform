package handler

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/insight"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/markdown"
	"beauty-ai/internal/repeat"
	"beauty-ai/internal/report"
)

// Analytics exposes what the autopilot did, and why.
//
// Everything below already existed in the database and in the morning digest;
// none of it was reachable from a screen. That gap is worse than it sounds: an
// agent that spends money and can only be inspected through psql is an agent
// nobody will turn on, however good its arithmetic. The whole argument for the
// shadow period is that a person can read the decisions and disagree with
// them — which requires somewhere to read them.
type Analytics struct {
	pool    *pgxpool.Pool
	reports *report.Builder
	insight *insight.Service
}

func NewAnalytics(pool *pgxpool.Pool, client *llm.Client) *Analytics {
	return &Analytics{pool: pool, reports: report.New(pool, client), insight: insight.New(pool)}
}

func (a *Analytics) Routes(r chi.Router) {
	r.Get("/analytics/overview", a.Overview)
	r.Get("/analytics/orders", a.Orders)
	r.Get("/analytics/orders/{orderID}", a.Order)
	r.Get("/analytics/expiring", a.Expiring)
	r.Get("/analytics/markdowns", a.Markdowns)
	r.Post("/analytics/markdowns/mode", a.SetMarkdownMode)
	r.Get("/analytics/deadstock", a.DeadStock)
	r.Get("/analytics/gaps", a.Gaps)
	r.Get("/analytics/supply", a.Supply)
	r.Post("/analytics/supply/leadtimes/apply", a.ApplyLeadTimes)
	r.Get("/analytics/dialogues", a.Dialogues)
	r.Get("/analytics/cards/queue", a.CardQueue)
	r.Put("/analytics/cards/{extID}", a.SaveCard)
	r.Get("/analytics/variants", a.Variants)
	r.Get("/analytics/brands", a.Brands)
	r.Get("/analytics/brands/{brand}", a.Brand)
	r.Get("/analytics/promotions", a.Promotions)
	r.Post("/analytics/promotions", a.SavePromotion)
	r.Put("/analytics/promotions/{promoID}", a.SavePromotion)
	r.Post("/analytics/promotions/{promoID}/send", a.SendPromotion)
	r.Get("/analytics/till/receipts/{receiptID}", a.TillReceipt)
	r.Post("/analytics/till/link", a.TillLink)
	r.Get("/analytics/anomalies", a.Anomalies)
	r.Get("/analytics/vitals", a.Vitals)
	r.Get("/analytics/markdowns/slow", a.SlowMovers)
	r.Post("/analytics/markdowns/slow/mode", a.SetSlowMode)
	r.Get("/analytics/retention", a.Retention)
	r.Get("/analytics/forecasts", a.Forecasts)
	r.Get("/analytics/digests", a.Digests)
	r.Get("/analytics/decisions", a.Decisions)
	r.Get("/analytics/demand", a.Demand)
	r.Get("/analytics/series", a.Series)
	r.Get("/analytics/online", a.Online)
}

// tenant resolves which chain the caller is looking at.
//
// One tenant per deployment for now, so this reads the first. It is a function
// rather than a constant because the day a second chain connects, every query
// below must start filtering — and a single place to change is the difference
// between that being an afternoon and a cross-tenant data leak.
func (a *Analytics) tenant(ctx context.Context, r *http.Request) (int64, error) {
	if raw := r.URL.Query().Get("tenant"); raw != "" {
		return strconv.ParseInt(raw, 10, 64)
	}
	var id int64
	if err := a.pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		return 0, apperr.NotFound("ни один магазин ещё не подключён")
	}
	return id, nil
}

/* ---- Overview ----------------------------------------------------------- */

type overview struct {
	Tenant   string `json:"tenant"`
	Currency string `json:"currency"`
	Mode     string `json:"mode"`
	ModeText string `json:"mode_text"`

	Budget struct {
		Month     string  `json:"month"`
		Total     float64 `json:"total"`
		Committed float64 `json:"committed"`
		Remaining float64 `json:"remaining"`
		PctUsed   float64 `json:"pct_used"`
	} `json:"budget"`

	Catalogue struct {
		Products     int `json:"products"`
		BelowReorder int `json:"below_reorder"`
		OutOfStock   int `json:"out_of_stock"`
		NoSupplier   int `json:"no_supplier"`
	} `json:"catalogue"`

	Orders struct {
		Shadow   int     `json:"shadow"`
		Held     int     `json:"held"`
		Approved int     `json:"approved"`
		Sent     int     `json:"sent"`
		Value    float64 `json:"value"`
		Profit   float64 `json:"profit"`
	} `json:"orders"`

	Expiring struct {
		Positions int     `json:"positions"`
		Units     int     `json:"units"`
		Value     float64 `json:"value"`
	} `json:"expiring"`

	Forecast struct {
		Products     int        `json:"products"`
		Intermittent int        `json:"intermittent"`
		ComputedAt   *time.Time `json:"computed_at,omitempty"`
	} `json:"forecast"`
}

// Overview is the one screen a shop owner opens in the morning.
func (a *Analytics) Overview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var o overview
	period := time.Now().UTC().Format("2006-01") + "-01"
	o.Budget.Month = period[:7]

	if err := a.pool.QueryRow(ctx, `
		SELECT t.name, t.currency, COALESCE(p.mode::text, 'paused'),
		       COALESCE(bp.budget, p.monthly_budget, 0),
		       COALESCE(bp.committed, 0)
		  FROM tenants t
		  LEFT JOIN autopilot_policies p ON p.tenant_id = t.id
		  LEFT JOIN autopilot_budget_periods bp
		         ON bp.tenant_id = t.id AND bp.period = $2::date
		 WHERE t.id = $1`, tenantID, period,
	).Scan(&o.Tenant, &o.Currency, &o.Mode, &o.Budget.Total, &o.Budget.Committed); err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать состояние", err))
		return
	}

	o.ModeText = map[string]string{
		"shadow": "теневой — решения принимаются, заявки не уходят",
		"live":   "боевой — заявки уходят поставщикам",
		"paused": "пауза — тормоз нажат",
	}[o.Mode]

	o.Budget.Remaining = o.Budget.Total - o.Budget.Committed
	if o.Budget.Total > 0 {
		o.Budget.PctUsed = round1(o.Budget.Committed / o.Budget.Total * 100)
	}

	// Catalogue health, in one pass rather than four round trips.
	if err := a.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM replenishment_params WHERE tenant_id = $1),
		  (SELECT count(*) FROM replenishment_params r
		     LEFT JOIN product_availability av ON av.product_id = r.product_id
		    WHERE r.tenant_id = $1 AND COALESCE(av.available,0) < r.reorder_point),
		  (SELECT count(*) FROM products p
		     JOIN sources s ON s.id = p.source
		     LEFT JOIN product_availability av ON av.product_id = p.id
		    WHERE s.tenant_id = $1 AND p.deleted_at IS NULL
		      AND COALESCE(av.available,0) = 0),
		  (SELECT count(*) FROM replenishment_params r
		     JOIN products p ON p.id = r.product_id
		    WHERE r.tenant_id = $1
		      AND NOT EXISTS (
		        SELECT 1 FROM supplier_offers o
		          JOIN suppliers su ON su.id = o.supplier_id
		          JOIN products op ON op.id = o.product_id
		         WHERE su.tenant_id = $1 AND op.ext_id = p.ext_id AND o.valid_to IS NULL))
		`, tenantID,
	).Scan(&o.Catalogue.Products, &o.Catalogue.BelowReorder,
		&o.Catalogue.OutOfStock, &o.Catalogue.NoSupplier); err != nil {
		WriteError(w, r, apperr.Internal("не удалось посчитать каталог", err))
		return
	}

	if err := a.pool.QueryRow(ctx, `
		SELECT
		  count(*) FILTER (WHERE status = 'shadow'),
		  count(*) FILTER (WHERE status = 'held'),
		  count(*) FILTER (WHERE status = 'approved'),
		  count(*) FILTER (WHERE status = 'sent'),
		  COALESCE(SUM(total), 0)
		  FROM purchase_orders WHERE tenant_id = $1`, tenantID,
	).Scan(&o.Orders.Shadow, &o.Orders.Held, &o.Orders.Approved,
		&o.Orders.Sent, &o.Orders.Value); err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать заявки", err))
		return
	}

	_ = a.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM((p.price - l.unit_cost) * l.qty), 0)
		  FROM purchase_order_lines l
		  JOIN purchase_orders o ON o.id = l.order_id
		  JOIN products p ON p.id = l.product_id
		 WHERE o.tenant_id = $1`, tenantID).Scan(&o.Orders.Profit)

	// Stock that will not sell before its date — measured against the forecast
	// rather than by a flat "expires soon", which would list every fast mover
	// with a short-dated batch. The predicate lives in internal/markdown; this
	// used to be a second copy of it in SQL, already drifting from the one in
	// the morning digest.
	//
	// Units and value are the SURPLUS, not the whole batch: the part that will
	// sell was never a loss, and the markdown screen counts it the same way.
	if risks, err := a.atRisk(ctx, tenantID); err == nil {
		products := map[int64]struct{}{}
		for i := range risks {
			products[risks[i].ProductID] = struct{}{}
			o.Expiring.Units += risks[i].Surplus
			o.Expiring.Value += risks[i].ValueAtRisk
		}
		o.Expiring.Positions = len(products)
		o.Expiring.Value = round2(o.Expiring.Value)
	}

	_ = a.pool.QueryRow(ctx, `
		WITH latest AS (
		    SELECT DISTINCT ON (product_id) product_id, method, computed_at
		      FROM demand_forecasts WHERE tenant_id = $1
		     ORDER BY product_id, computed_at DESC
		)
		SELECT count(*), count(*) FILTER (WHERE method IN ('croston','tsb')), max(computed_at)
		  FROM latest`, tenantID,
	).Scan(&o.Forecast.Products, &o.Forecast.Intermittent, &o.Forecast.ComputedAt)

	writeJSON(w, http.StatusOK, o)
}

/* ---- Orders ------------------------------------------------------------- */

type orderRow struct {
	ID         int64      `json:"id"`
	Supplier   string     `json:"supplier"`
	Status     string     `json:"status"`
	StatusText string     `json:"status_text"`
	HeldReason string     `json:"held_reason,omitempty"`
	Lines      int        `json:"lines"`
	Total      float64    `json:"total"`
	Profit     float64    `json:"profit"`
	CreatedAt  time.Time  `json:"created_at"`
	SentAt     *time.Time `json:"sent_at,omitempty"`
}

// methodText names an estimator in words a shop owner can act on. "moving_avg"
// in a decision passport is the system talking to itself.
var methodText = map[string]string{
	"croston":    "прерывистый спрос (Croston)",
	"tsb":        "прерывистый, с затуханием (TSB)",
	"moving_avg": "сглаживание",
	"naive":      "мало истории",
	"seasonal":   "сезонная модель",
}

var statusText = map[string]string{
	"draft":        "черновик",
	"shadow":       "решение в тени, не отправлено",
	"held":         "удержана рамкой",
	"approved":     "готова к отправке",
	"sent":         "отправлена поставщику",
	"acknowledged": "поставщик подтвердил",
	"received":     "получена",
	"cancelled":    "отменена",
}

func (a *Analytics) Orders(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	status := r.URL.Query().Get("status")

	rows, err := a.pool.Query(ctx, `
		SELECT o.id, s.name, o.status::text, COALESCE(o.held_reason, ''),
		       count(l.id)::int, o.total,
		       COALESCE(SUM((p.price - l.unit_cost) * l.qty), 0),
		       o.created_at, o.sent_at
		  FROM purchase_orders o
		  JOIN suppliers s ON s.id = o.supplier_id
		  LEFT JOIN purchase_order_lines l ON l.order_id = o.id
		  LEFT JOIN products p ON p.id = l.product_id
		 WHERE o.tenant_id = $1
		   AND ($2 = '' OR o.status::text = $2)
		 GROUP BY o.id, s.name
		 ORDER BY o.created_at DESC, o.total DESC
		 LIMIT 200`, tenantID, status)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать заявки", err))
		return
	}
	defer rows.Close()

	out := []orderRow{}
	for rows.Next() {
		var o orderRow
		if err := rows.Scan(&o.ID, &o.Supplier, &o.Status, &o.HeldReason,
			&o.Lines, &o.Total, &o.Profit, &o.CreatedAt, &o.SentAt); err != nil {
			WriteError(w, r, err)
			return
		}
		o.StatusText = statusText[o.Status]
		out = append(out, o)
	}

	writeJSON(w, http.StatusOK, map[string]any{"orders": out})
}

// Order returns one order with the passport behind every line.
//
// This is the screen that makes the autopilot arguable. A total tells a shop
// owner how much; only the reasoning tells them whether to agree, and it is
// the difference between supervising an agent and trusting it blindly.
func (a *Analytics) Order(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	id, err := strconv.ParseInt(chi.URLParam(r, "orderID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.Validation("некорректный номер заявки", nil))
		return
	}

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var head orderRow
	var supplierLead int
	var supplierRel float64
	if err := a.pool.QueryRow(ctx, `
		SELECT o.id, s.name, o.status::text, COALESCE(o.held_reason,''),
		       0, o.total, 0, o.created_at, o.sent_at,
		       s.lead_time_days, s.reliability
		  FROM purchase_orders o JOIN suppliers s ON s.id = o.supplier_id
		 WHERE o.id = $1 AND o.tenant_id = $2`, id, tenantID,
	).Scan(&head.ID, &head.Supplier, &head.Status, &head.HeldReason,
		&head.Lines, &head.Total, &head.Profit, &head.CreatedAt, &head.SentAt,
		&supplierLead, &supplierRel); err != nil {
		if err == pgx.ErrNoRows {
			WriteError(w, r, apperr.NotFound("заявка не найдена"))
			return
		}
		WriteError(w, r, err)
		return
	}
	head.StatusText = statusText[head.Status]

	rows, err := a.pool.Query(ctx, `
		SELECT p.name, COALESCE(p.brand,''), l.qty, l.unit_cost, p.price, l.reason
		  FROM purchase_order_lines l
		  JOIN products p ON p.id = l.product_id
		 WHERE l.order_id = $1
		 ORDER BY l.qty * l.unit_cost DESC`, id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	defer rows.Close()

	type line struct {
		Product   string         `json:"product"`
		Method    string         `json:"method_text,omitempty"`
		Brand     string         `json:"brand,omitempty"`
		Qty       int            `json:"qty"`
		UnitCost  float64        `json:"unit_cost"`
		Retail    float64        `json:"retail"`
		LineTotal float64        `json:"line_total"`
		Reason    map[string]any `json:"reason"`
	}

	lines := []line{}
	for rows.Next() {
		var l line
		var raw []byte
		if err := rows.Scan(&l.Product, &l.Brand, &l.Qty, &l.UnitCost, &l.Retail, &raw); err != nil {
			WriteError(w, r, err)
			return
		}
		l.LineTotal = round2(float64(l.Qty) * l.UnitCost)
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &l.Reason)
			if m, ok := l.Reason["forecast_method"].(string); ok {
				l.Method = methodText[m]
			}
		}
		lines = append(lines, l)
	}

	head.Lines = len(lines)

	writeJSON(w, http.StatusOK, map[string]any{
		"order": head,
		"supplier": map[string]any{
			"lead_time_days": supplierLead,
			"reliability":    supplierRel,
		},
		"lines": lines,
	})
}

/* ---- Expiring stock ----------------------------------------------------- */

// expiringListLimit caps what one screen loads. A hundred products is already
// more than anybody walks the shelves for in a morning.
const expiringListLimit = 100

// atRisk is the one predicate, read from the one place.
//
// Both this handler and the morning digest used to carry their own SQL copy of
// "will this sell before its date", and the copies had begun to differ. It is
// in internal/markdown now, because the same arithmetic decides what the
// founder is warned about and what the buyer is charged.
func (a *Analytics) atRisk(ctx context.Context, tenantID int64) ([]markdown.Risk, error) {
	seasonal, err := markdown.LoadSeasonal(ctx, a.pool, tenantID)
	if err != nil {
		return nil, err
	}
	return markdown.AtRisk(ctx, a.pool, tenantID,
		time.Now().UTC().Truncate(24*time.Hour), markdown.DefaultOptions(), seasonal)
}

func (a *Analytics) Expiring(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	risks, err := a.atRisk(ctx, tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось посчитать сроки", err))
		return
	}

	type row struct {
		Product   string  `json:"product"`
		Shop      string  `json:"shop,omitempty"`
		Qty       int     `json:"qty"`
		ExpiresOn string  `json:"expires_on"`
		DaysLeft  int     `json:"days_left"`
		Value     float64 `json:"value"`

		// The forecaster's own number, for a reader who wants to check the
		// arithmetic against the forecasts page.
		Forecast21d float64 `json:"forecast_21d"`

		// How much of it is expected to move before the date, and what is left
		// over. WillSell now carries the season over the remaining window
		// rather than a flat daily rate, which is why it no longer matches
		// forecast_21d divided by 21.
		WillSell int `json:"will_sell"`
		Surplus  int `json:"surplus"`
	}

	// Rolled up by product: two deliveries of the same cream going off in the
	// same fortnight are one thing to walk to the shelf about.
	byProduct := map[int64]*row{}
	nearest := map[int64]time.Time{}
	order := make([]int64, 0, len(risks))

	for i := range risks {
		x := risks[i]
		agg, ok := byProduct[x.ProductID]
		if !ok {
			agg = &row{Product: x.Product, Shop: x.Shop, DaysLeft: x.DaysToExpiry}
			byProduct[x.ProductID] = agg
			nearest[x.ProductID] = x.ExpiryDate
			order = append(order, x.ProductID)
		}
		agg.Qty += x.OnHand
		agg.Value += x.ValueAtRisk
		agg.Surplus += x.Surplus
		agg.WillSell += int(x.ExpectedSales)
		agg.Forecast21d = x.Mean
		if x.ExpiryDate.Before(nearest[x.ProductID]) {
			nearest[x.ProductID] = x.ExpiryDate
			agg.DaysLeft = x.DaysToExpiry
		}
	}

	out := make([]row, 0, len(order))
	for _, id := range order {
		agg := byProduct[id]
		agg.ExpiresOn = nearest[id].Format("2006-01-02")
		agg.Value = round2(agg.Value)
		out = append(out, *agg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Value > out[j].Value })

	if len(out) > expiringListLimit {
		out = out[:expiringListLimit]
	}

	writeJSON(w, http.StatusOK, map[string]any{"expiring": out})
}

/* ---- Retention ---------------------------------------------------------- */

// retentionWindow bounds the list.
//
// Everything already overdue, plus the fortnight ahead. Further ahead is not
// actionable — a shopper due in six weeks is not a shopper anybody can do
// anything about today — and a screen that lists them buries the ones who can.
const retentionWindow = 14

// retentionListLimit caps what one screen loads.
const retentionListLimit = 200

// Retention answers "кто созрел и кого мы теряем".
//
// The two halves of the answer are the same arithmetic read in two directions.
// A shopper whose expected date is a few days out is an opportunity; the same
// shopper three weeks past it is a shopper who has bought their shampoo
// somewhere else, and the shop has not noticed because nothing was ever
// missing from a report — a purchase that does not happen leaves no row.
//
// Deliberately not called churn. Nothing here knows that anybody has left: a
// person can be late because they went on holiday, because they used less, or
// because the estimate was wrong. The screen says "под вопросом" and the API
// says overdue, and neither is allowed to say lost.
//
// The counts are over every prediction; the list is only the ones confident
// enough to act on. Sorted by lateness alone, an unfiltered list opens with a
// pair seen twice, eighteen months apart, that the arithmetic calls five
// hundred days overdue — the loudest rows are the emptiest ones, and a
// dashboard whose first screen is noise is a dashboard nobody scrolls. The
// `confident` count beside the total is what keeps the filtering visible
// rather than flattering.
func (a *Analytics) Retention(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	out := dto.Retention{Rows: []dto.RetentionRow{}}

	var computed *time.Time
	if err := a.pool.QueryRow(ctx, `
		SELECT
		    count(*) FILTER (
		        WHERE expected_on BETWEEN CURRENT_DATE AND CURRENT_DATE + 7)::int,
		    count(*) FILTER (WHERE expected_on < CURRENT_DATE - 7)::int,
		    count(DISTINCT customer_ref) FILTER (WHERE expected_on < CURRENT_DATE - 7)::int,
		    count(*) FILTER (WHERE confidence >= $2)::int,
		    count(*)::int,
		    max(computed_at)
		  FROM repeat_predictions
		 WHERE tenant_id = $1`, tenantID, repeat.NudgeConfidenceFloor,
	).Scan(&out.DueThisWeek, &out.Overdue, &out.AtRiskCustomers,
		&out.Confident, &out.Total, &computed); err != nil {
		WriteError(w, r, apperr.Internal("не удалось посчитать возвраты", err))
		return
	}
	if computed != nil {
		out.ComputedAt = computed.Format(time.RFC3339)
	}

	rows, err := a.pool.Query(ctx, `
		SELECT rp.customer_ref, p.name, rp.last_bought, rp.median_interval_days,
		       rp.purchases, rp.expected_on,
		       (CURRENT_DATE - rp.expected_on)::int,
		       rp.confidence
		  FROM repeat_predictions rp
		  JOIN products p ON p.id = rp.product_id
		 WHERE rp.tenant_id = $1
		   AND p.deleted_at IS NULL
		   AND rp.expected_on <= CURRENT_DATE + $2::int
		   AND rp.confidence >= $4
		 ORDER BY (CURRENT_DATE - rp.expected_on) DESC, rp.confidence DESC
		 LIMIT $3::int`,
		tenantID, retentionWindow, retentionListLimit, repeat.NudgeConfidenceFloor)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать список", err))
		return
	}
	defer rows.Close()

	for rows.Next() {
		var x dto.RetentionRow
		var last, expected time.Time
		var confidence float32

		if err := rows.Scan(&x.CustomerRef, &x.Product, &last, &x.IntervalDays,
			&x.Purchases, &expected, &x.DaysOverdue, &confidence); err != nil {
			WriteError(w, r, err)
			return
		}

		x.LastBought = last.Format(time.DateOnly)
		x.ExpectedOn = expected.Format(time.DateOnly)
		x.Confidence = float64(confidence)
		// Negative days are days remaining, and the client already has the
		// expected date to say so with. Zero here means "not late yet".
		x.DaysOverdue = max(x.DaysOverdue, 0)

		out.Rows = append(out.Rows, x)
	}
	if err := rows.Err(); err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, out)
}

/* ---- Forecasts ---------------------------------------------------------- */

func (a *Analytics) Forecasts(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	rows, err := a.pool.Query(ctx, `
		WITH latest AS (
		    SELECT DISTINCT ON (product_id) *
		      FROM demand_forecasts WHERE tenant_id = $1
		     ORDER BY product_id, computed_at DESC
		)
		SELECT p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       f.method, f.mean_qty, f.p90_qty, f.seasonal_factor, f.history_days,
		       COALESCE(av.available,0)::int,
		       COALESCE(r.reorder_point,0), COALESCE(r.order_up_to,0)
		  FROM latest f
		  JOIN products p ON p.id = f.product_id
		  LEFT JOIN product_availability av ON av.product_id = p.id
		  LEFT JOIN replenishment_params r ON r.product_id = p.id
		 ORDER BY f.mean_qty DESC
		 LIMIT 200`, tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать прогнозы", err))
		return
	}
	defer rows.Close()

	type row struct {
		Product      string  `json:"product"`
		Brand        string  `json:"brand,omitempty"`
		Type         string  `json:"type,omitempty"`
		Method       string  `json:"method"`
		MethodText   string  `json:"method_text"`
		Mean         float64 `json:"mean_21d"`
		P90          float64 `json:"p90_21d"`
		Seasonal     float64 `json:"seasonal_factor"`
		HistoryDays  int     `json:"history_days"`
		Available    int     `json:"available"`
		ReorderPoint float64 `json:"reorder_point"`
		OrderUpTo    float64 `json:"order_up_to"`
	}

	out := []row{}
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.Product, &x.Brand, &x.Type, &x.Method,
			&x.Mean, &x.P90, &x.Seasonal, &x.HistoryDays,
			&x.Available, &x.ReorderPoint, &x.OrderUpTo); err != nil {
			WriteError(w, r, err)
			return
		}
		x.MethodText = methodText[x.Method]
		out = append(out, x)
	}

	writeJSON(w, http.StatusOK, map[string]any{"forecasts": out})
}

/* ---- Digests and the audit trail ---------------------------------------- */

func (a *Analytics) Digests(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// A specific day, or the most recent. Asking for one that has not been
	// built yet builds it: a shop owner opening the reports page at nine in
	// the morning should not be told to come back after the worker ticks.
	if day := r.URL.Query().Get("date"); day != "" {
		when, err := time.Parse("2006-01-02", day)
		if err != nil {
			WriteError(w, r, apperr.Validation("дата в формате ГГГГ-ММ-ДД", nil))
			return
		}
		a.oneDigest(w, r, tenantID, when)
		return
	}

	// A period. The page used to offer yesterday and the last fourteen days as
	// chips, which answers "what happened yesterday" and nothing else — a
	// question about a week, a month, or the run-up to a holiday had no way to
	// be asked at all.
	if from, to := r.URL.Query().Get("from"), r.URL.Query().Get("to"); from != "" || to != "" {
		a.digestRange(w, r, tenantID, from, to)
		return
	}

	rows, err := a.pool.Query(ctx, `
		SELECT period_date, narrative, facts, ideas
		  FROM digests WHERE tenant_id = $1
		 ORDER BY period_date DESC LIMIT 30`, tenantID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	defer rows.Close()

	type item struct {
		Date      string         `json:"date"`
		Narrative string         `json:"narrative"`
		Facts     map[string]any `json:"facts"`
		Ideas     []any          `json:"ideas"`
	}

	out := []item{}
	for rows.Next() {
		var it item
		var d time.Time
		var facts, ideas []byte
		if err := rows.Scan(&d, &it.Narrative, &facts, &ideas); err != nil {
			WriteError(w, r, err)
			return
		}
		it.Date = d.Format("2006-01-02")
		_ = json.Unmarshal(facts, &it.Facts)
		_ = json.Unmarshal(ideas, &it.Ideas)
		out = append(out, it)
	}

	writeJSON(w, http.StatusOK, map[string]any{"digests": out})
}

// maxDigestRange caps a period at roughly a quarter.
//
// Not a performance limit — the rows are small — but an honesty one: these
// reports are built daily and kept, so a request for five years would silently
// return the handful of days that happen to exist and present the sum as if it
// covered the span asked for.
const maxDigestRange = 92

// digestRange answers a question about a span of days rather than one day.
//
// The summary distinguishes two kinds of number, because adding them the same
// way is wrong. Orders, lines and expected profit are FLOWS: they happen on a
// day and a fortnight's worth is their sum. Budget remaining and stock nearing
// expiry are LEVELS: each day's report states where things stood at that
// moment, and summing thirty snapshots of the same shelf would report thirty
// times the stock that was ever there. Levels are taken from the last day in
// the range instead.
func (a *Analytics) digestRange(
	w http.ResponseWriter, r *http.Request, tenantID int64, from, to string,
) {
	ctx := r.Context()

	parse := func(v, name string) (time.Time, bool) {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			WriteError(w, r, apperr.Validation(name+" в формате ГГГГ-ММ-ДД", nil))
			return time.Time{}, false
		}
		return t, true
	}

	end := time.Now().UTC().Truncate(24 * time.Hour)
	if to != "" {
		var ok bool
		if end, ok = parse(to, "дата конца"); !ok {
			return
		}
	}

	start := end.AddDate(0, 0, -29)
	if from != "" {
		var ok bool
		if start, ok = parse(from, "дата начала"); !ok {
			return
		}
	}

	if start.After(end) {
		start, end = end, start
	}
	if end.Sub(start) > maxDigestRange*24*time.Hour {
		WriteError(w, r, apperr.Validation(
			fmt.Sprintf("период не длиннее %d дней", maxDigestRange), nil))
		return
	}

	rows, err := a.pool.Query(ctx, `
		SELECT period_date, narrative, facts, ideas
		  FROM digests
		 WHERE tenant_id = $1 AND period_date BETWEEN $2 AND $3
		 ORDER BY period_date DESC`, tenantID, start, end)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	defer rows.Close()

	type day struct {
		Date      string         `json:"date"`
		Narrative string         `json:"narrative"`
		Facts     map[string]any `json:"facts"`
		Ideas     []any          `json:"ideas"`
	}

	days := []day{}
	for rows.Next() {
		var d day
		var when time.Time
		var facts, ideas []byte
		if err := rows.Scan(&when, &d.Narrative, &facts, &ideas); err != nil {
			WriteError(w, r, err)
			return
		}
		d.Date = when.Format("2006-01-02")
		_ = json.Unmarshal(facts, &d.Facts)
		_ = json.Unmarshal(ideas, &d.Ideas)
		days = append(days, d)
	}
	if rows.Err() != nil {
		WriteError(w, r, rows.Err())
		return
	}

	var (
		total, profit float64
		count, lines  float64
		bySupplier    = map[string]map[string]float64{}
		held          = map[string]float64{}
		heldHuman     = map[string]string{}
	)

	for _, d := range days {
		orders, _ := d.Facts["orders"].(map[string]any)
		total += num(orders["total"])
		profit += num(orders["expected_profit"])
		count += num(orders["count"])
		lines += num(orders["lines"])

		list, _ := orders["by_supplier"].([]any)
		for _, raw := range list {
			s, _ := raw.(map[string]any)
			name, _ := s["name"].(string)
			if name == "" {
				continue
			}
			if bySupplier[name] == nil {
				bySupplier[name] = map[string]float64{}
			}
			bySupplier[name]["total"] += num(s["total"])
			bySupplier[name]["lines"] += num(s["lines"])
		}

		for _, raw := range asSlice(d.Facts["held"]) {
			h, _ := raw.(map[string]any)
			rule, _ := h["rule"].(string)
			if rule == "" {
				continue
			}
			held[rule] += num(h["count"])
			if text, ok := h["human"].(string); ok && text != "" {
				heldHuman[rule] = text
			}
		}
	}

	suppliers := make([]map[string]any, 0, len(bySupplier))
	for name, v := range bySupplier {
		suppliers = append(suppliers, map[string]any{
			"name": name, "total": v["total"], "lines": v["lines"],
		})
	}
	sort.Slice(suppliers, func(i, j int) bool {
		return num(suppliers[i]["total"]) > num(suppliers[j]["total"])
	})

	heldOut := make([]map[string]any, 0, len(held))
	for rule, n := range held {
		heldOut = append(heldOut, map[string]any{
			"rule": rule, "human": heldHuman[rule], "count": n,
		})
	}
	sort.Slice(heldOut, func(i, j int) bool {
		return num(heldOut[i]["count"]) > num(heldOut[j]["count"])
	})

	// Levels, read off the most recent day in the range rather than added up.
	var budget, expiring, currency any
	if len(days) > 0 {
		budget = days[0].Facts["budget"]
		expiring = days[0].Facts["expiring"]
		currency = days[0].Facts["currency"]
	}

	span := int(end.Sub(start).Hours()/24) + 1

	asOf := ""
	if len(days) > 0 {
		asOf = days[0].Date
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"from": start.Format("2006-01-02"),
		"to":   end.Format("2006-01-02"),
		"days": days,
		"summary": map[string]any{
			"currency":     currency,
			"days_in_span": span,
			// How many days in the span have no report at all. Shown rather
			// than hidden: a total over eleven of thirty days is a different
			// number from a total over thirty, and the reader has to know which.
			"days_missing": span - len(days),
			"orders": map[string]any{
				"total":           total,
				"count":           count,
				"lines":           lines,
				"expected_profit": profit,
				"by_supplier":     suppliers,
			},
			"held": heldOut,
			// Levels, as of the latest day covered.
			"budget":      budget,
			"expiring":    expiring,
			"level_as_of": asOf,
		},
	})
}

// num reads a JSON number that arrived as any. Anything else is zero, which is
// the right answer for a field an older report simply did not carry.
func num(v any) float64 {
	switch t := v.(type) {
	case float64:
		return t
	case int:
		return float64(t)
	case int64:
		return float64(t)
	default:
		return 0
	}
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func (a *Analytics) oneDigest(w http.ResponseWriter, r *http.Request, tenantID int64, day time.Time) {
	ctx := r.Context()

	var narrative string
	var facts, ideas []byte
	err := a.pool.QueryRow(ctx, `
		SELECT narrative, facts, ideas FROM digests
		 WHERE tenant_id = $1 AND period_date = $2`, tenantID, day,
	).Scan(&narrative, &facts, &ideas)

	if err == pgx.ErrNoRows {
		built, err := a.reports.Build(ctx, tenantID, day)
		if err != nil {
			WriteError(w, r, apperr.Internal("не удалось собрать отчёт", err))
			return
		}
		text, _ := a.reports.Narrate(ctx, built)
		_ = a.reports.Save(ctx, tenantID, built, text)

		writeJSON(w, http.StatusOK, map[string]any{
			"date": day.Format("2006-01-02"), "narrative": text, "facts": built,
			"ideas": built.Ideas, "built_now": true,
		})
		return
	}
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var f map[string]any
	var i []any
	_ = json.Unmarshal(facts, &f)
	_ = json.Unmarshal(ideas, &i)

	writeJSON(w, http.StatusOK, map[string]any{
		"date": day.Format("2006-01-02"), "narrative": narrative, "facts": f, "ideas": i,
	})
}

// Decisions is the append-only record of everything the agent did.
func (a *Analytics) Decisions(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	limit := 100
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 500 {
		limit = n
	}

	rows, err := a.pool.Query(ctx, `
		SELECT occurred_at, kind, actor, COALESCE(rule,''), summary
		  FROM decision_log
		 WHERE tenant_id = $1
		 ORDER BY occurred_at DESC
		 LIMIT $2`, tenantID, limit)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать журнал", err))
		return
	}
	defer rows.Close()

	type item struct {
		At      time.Time `json:"at"`
		Kind    string    `json:"kind"`
		Actor   string    `json:"actor"`
		Rule    string    `json:"rule,omitempty"`
		Summary string    `json:"summary"`
	}

	out := []item{}
	for rows.Next() {
		var x item
		if err := rows.Scan(&x.At, &x.Kind, &x.Actor, &x.Rule, &x.Summary); err != nil {
			WriteError(w, r, err)
			return
		}
		out = append(out, x)
	}

	writeJSON(w, http.StatusOK, map[string]any{"decisions": out})
}

func round1(v float64) float64 { return float64(int(v*10+0.5)) / 10 }
func round2(v float64) float64 { return float64(int(v*100+0.5)) / 100 }

var _ = fmt.Sprintf

// SlowMovers is what the second markdown rule holds, and its switch.
func (a *Analytics) SlowMovers(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	a.writeSlow(w, r, tenantID)
}

// SetSlowMode flips the rule and its window, then runs it so the table
// reflects the new setting at once.
func (a *Analytics) SetSlowMode(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		Mode string `json:"mode"`
		Days int    `json:"days"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	engine := markdown.New(a.pool)
	if err := engine.SetSlowMode(r.Context(), tenantID, req.Mode, req.Days); err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	if _, err := engine.RunSlow(r.Context(), tenantID, time.Now().UTC().Truncate(24*time.Hour)); err != nil {
		WriteError(w, r, apperr.Internal("slow-mover pass failed", err))
		return
	}
	a.writeSlow(w, r, tenantID)
}

func (a *Analytics) writeSlow(w http.ResponseWriter, r *http.Request, tenantID int64) {
	engine := markdown.New(a.pool)
	mode, days, err := engine.SlowPolicy(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("failed to read the slow-mover policy", err))
		return
	}
	rows, err := engine.SlowRows(r.Context(), tenantID, 200)
	if err != nil {
		WriteError(w, r, apperr.Internal("failed to read slow movers", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"mode": mode, "days": days, "rows": rows})
}
