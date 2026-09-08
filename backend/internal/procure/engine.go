package procure

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Engine turns forecasts into purchase orders, inside an envelope.
type Engine struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Engine { return &Engine{pool: pool} }

// Policy is the tenant's envelope, as stored in autopilot_policies.
type Policy struct {
	Mode string

	MonthlyBudget    float64
	MaxOrderAmount   float64
	MaxSupplierShare float64
	MinMarginPct     float64
	MaxCoverDays     int
	MinShelfLifeDays int
	MinHistoryDays   int
	StoplistTypes    []string
	StoplistBrands   []string
}

// Candidate is a product the shelf is running out of.
type Candidate struct {
	ProductID   int64
	Name        string
	Brand       string
	ProductType string

	RetailPrice float64
	Available   int
	OnHand      int

	ReorderPoint float64
	OrderUpTo    float64
	SafetyStock  float64

	ForecastID     *int64
	ForecastMean   float64
	ForecastMethod string
	SeasonalFactor float64
	HistoryDays    int

	ShelfLifeDays int
}

// Line is one decided order line, before it is grouped into an order.
type Line struct {
	Candidate *Candidate
	Choice    *Choice

	Need int

	// Why this line exists and why it is this size. Written to
	// purchase_order_lines.reason and read by the report generator.
	Passport map[string]any
}

// Held is a decision the envelope stopped.
type Held struct {
	ProductID int64
	Name      string
	Rule      string
	Detail    string
}

// RunResult is one pass of the agent.
type RunResult struct {
	TenantID int64
	Mode     string
	AsOf     time.Time

	Scanned    int
	Candidates int
	Ordered    int
	Held       []Held

	Orders []OrderSummary

	BudgetTotal     float64
	BudgetCommitted float64
	BudgetRemaining float64

	Elapsed time.Duration
}

// OrderSummary is what was assembled for one supplier.
type OrderSummary struct {
	OrderID      int64
	SupplierID   int64
	SupplierName string
	Status       string
	HeldReason   string

	// HeldRule names which envelope rule stopped this order, for the decision
	// log to group on. HeldReason is the sentence a person reads; this is the
	// key a report counts by. Empty when the order went through.
	HeldRule       string
	Lines          int
	Total          float64
	ExpectedProfit float64
}

// Run scans the catalogue and decides.
//
// The whole pass happens inside one transaction that holds a lock on the
// month's budget row, and that is not caution for its own sake. The worker
// ticks every minute; two passes overlapping both read the same remaining
// budget, both find room, and the month is overspent by the size of the
// second. `SELECT ... FOR UPDATE` on the budget period is the cheapest
// correct answer, and the pass is short enough that holding it costs nothing.
func (e *Engine) Run(ctx context.Context, tenantID int64, asOf time.Time) (*RunResult, error) {
	started := time.Now()

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	policy, err := loadPolicy(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}

	res := &RunResult{TenantID: tenantID, Mode: policy.Mode, AsOf: asOf}

	if policy.Mode == "paused" {
		// The brake is on. Nothing is decided, and that is recorded: a day
		// with no orders because the agent was stopped must not look like a
		// day with no orders because nothing was needed.
		if err := logDecision(ctx, tx, tenantID, "brake", "", "", 0,
			"автопилот на паузе — решения не принимались", nil); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		res.Elapsed = time.Since(started)
		return res, nil
	}

	period := time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC)
	budget, committed, err := lockBudget(ctx, tx, tenantID, period, policy.MonthlyBudget)
	if err != nil {
		return nil, err
	}
	res.BudgetTotal = budget
	res.BudgetCommitted = committed

	candidates, scanned, err := loadCandidates(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}
	res.Scanned = scanned
	res.Candidates = len(candidates)

	suppliers, err := loadSuppliers(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}

	offers, err := loadOffers(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}

	sel := DefaultSelectionParams()
	sel.CoverDays = policy.MaxCoverDays / 3

	// Decide line by line, richest first.
	//
	// Ordered by expected profit rather than by shortage, because the budget
	// is finite and will run out partway down the list. Which lines it runs
	// out on is a decision, and making it by profitability is defensible in a
	// way that making it by product id is not.
	var lines []Line
	for i := range candidates {
		c := &candidates[i]

		line, held := e.decide(c, policy, offers[c.ProductID], suppliers, sel)
		if held != nil {
			res.Held = append(res.Held, *held)
			continue
		}
		lines = append(lines, *line)
	}

	sort.Slice(lines, func(a, b int) bool {
		return expectedProfit(&lines[a]) > expectedProfit(&lines[b])
	})

	// Group into orders by supplier, applying the money limits as we go.
	bySupplier := map[int64][]Line{}
	remaining := budget - committed

	for _, l := range lines {
		cost := l.Choice.LineCost

		if remaining < cost {
			res.Held = append(res.Held, Held{
				ProductID: l.Candidate.ProductID,
				Name:      l.Candidate.Name,
				Rule:      "monthly_budget",
				Detail: fmt.Sprintf("месячный бюджет исчерпан: осталось %.0f, нужно %.0f",
					remaining, cost),
			})
			continue
		}

		sid := l.Choice.Supplier.ID
		bySupplier[sid] = append(bySupplier[sid], l)
		remaining -= cost
	}

	res.BudgetRemaining = remaining

	for sid, group := range bySupplier {
		sum, err := e.writeOrder(ctx, tx, tenantID, asOf, period, policy,
			suppliers[sid], group)
		if err != nil {
			return nil, err
		}
		res.Orders = append(res.Orders, *sum)
		res.Ordered += sum.Lines
	}

	// Commit the money before the order leaves. A promise to a supplier is
	// money gone as far as the envelope is concerned, and reconciling it later
	// against what actually arrives is a different problem from not
	// overspending now.
	var totalCommitted float64
	for _, o := range res.Orders {
		if o.Status == "shadow" {
			continue
		}
		totalCommitted += o.Total
	}

	if totalCommitted > 0 {
		if _, err := tx.Exec(ctx, `
			UPDATE autopilot_budget_periods
			   SET committed = committed + $3, updated_at = now()
			 WHERE tenant_id = $1 AND period = $2`,
			tenantID, period, totalCommitted); err != nil {
			return nil, fmt.Errorf("commit budget: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	res.Elapsed = time.Since(started)
	return res, nil
}

// decide applies the envelope to one product.
//
// Every rule returns a named reason rather than a boolean, so a held order can
// tell the founder which limit it hit. "Требуется подтверждение" is not
// actionable; "упёрся в потолок на поставщика" is.
func (e *Engine) decide(
	c *Candidate, p Policy, offers []Offer,
	suppliers map[int64]*Supplier, sel SelectionParams,
) (*Line, *Held) {
	held := func(rule, detail string) *Held {
		return &Held{ProductID: c.ProductID, Name: c.Name, Rule: rule, Detail: detail}
	}

	if contains(p.StoplistTypes, c.ProductType) {
		return nil, held("stoplist_type", "категория в стоп-листе: "+c.ProductType)
	}
	if contains(p.StoplistBrands, c.Brand) {
		return nil, held("stoplist_brand", "бренд в стоп-листе: "+c.Brand)
	}

	// Cold start. A product the forecaster has barely seen is not one the
	// agent gets to spend on alone, however clear the shortage looks.
	if c.HistoryDays < p.MinHistoryDays {
		return nil, held("min_history", fmt.Sprintf(
			"истории %d дн., нужно %d — прогнозу пока нельзя доверять",
			c.HistoryDays, p.MinHistoryDays))
	}

	need := int(c.OrderUpTo) - c.Available
	if need <= 0 {
		return nil, held("not_needed", "запаса достаточно")
	}

	// Overstock brake. For cosmetics this is also the spoilage brake: stock
	// covering a year of demand on a product with eighteen months of shelf
	// life is money that expires before it sells.
	dailyRate := c.ForecastMean / 21
	if dailyRate > 0 {
		coverAfter := (float64(c.Available) + float64(need)) / dailyRate
		if coverAfter > float64(p.MaxCoverDays) {
			capped := int(dailyRate*float64(p.MaxCoverDays)) - c.Available
			if capped <= 0 {
				return nil, held("max_cover", fmt.Sprintf(
					"запас уже покрывает %.0f дн. при потолке %d", coverAfter, p.MaxCoverDays))
			}
			need = capped
		}
	}

	if len(offers) == 0 {
		return nil, held("no_supplier", "нет поставщика с закупочной ценой — заказать не могу")
	}

	choice, err := ChooseSupplier(need, c.RetailPrice, offers, suppliers, sel)
	if err != nil {
		return nil, held("no_supplier", err.Error())
	}

	// Profitability floor, measured against the price actually being paid.
	margin := 0.0
	if c.RetailPrice > 0 {
		margin = (c.RetailPrice - choice.Offer.PurchasePrice) / c.RetailPrice * 100
	}
	if margin < p.MinMarginPct {
		return nil, held("min_margin", fmt.Sprintf(
			"маржа %.1f%% при пороге %.1f%% — заказывать невыгодно", margin, p.MinMarginPct))
	}

	// Shelf life. Ordering stock that expires before it can sell is the one
	// mistake in this domain that cannot be unwound by discounting.
	if c.ShelfLifeDays > 0 && c.ShelfLifeDays < p.MinShelfLifeDays {
		return nil, held("min_shelf_life", fmt.Sprintf(
			"остаточный срок %d дн. при пороге %d", c.ShelfLifeDays, p.MinShelfLifeDays))
	}

	if p.MaxOrderAmount > 0 && choice.LineCost > p.MaxOrderAmount {
		return nil, held("max_order_amount", fmt.Sprintf(
			"строка на %.0f превышает потолок заявки %.0f", choice.LineCost, p.MaxOrderAmount))
	}

	coverAfter := 0.0
	if dailyRate > 0 {
		coverAfter = (float64(c.Available) + float64(choice.Qty)) / dailyRate
	}

	line := &Line{
		Candidate: c,
		Choice:    choice,
		Need:      need,
		Passport: map[string]any{
			"available_now":      c.Available,
			"on_hand":            c.OnHand,
			"reorder_point":      c.ReorderPoint,
			"order_up_to":        c.OrderUpTo,
			"safety_stock":       c.SafetyStock,
			"raw_need":           need,
			"ordered_qty":        choice.Qty,
			"pack_size":          choice.Offer.PackSize,
			"moq":                choice.Offer.MOQ,
			"forecast_mean_21d":  c.ForecastMean,
			"forecast_method":    c.ForecastMethod,
			"seasonal_factor":    c.SeasonalFactor,
			"history_days":       c.HistoryDays,
			"retail_price":       c.RetailPrice,
			"purchase_price":     choice.Offer.PurchasePrice,
			"margin_pct":         round2(margin),
			"cover_days_after":   round2(coverAfter),
			"supplier_choice":    choice.Reason,
			"suppliers_compared": choice.Considered,
		},
	}

	return line, nil
}

func expectedProfit(l *Line) float64 {
	margin := l.Candidate.RetailPrice - l.Choice.Offer.PurchasePrice
	return margin * float64(l.Choice.Qty)
}

// writeOrder persists one supplier's order and its lines.
func (e *Engine) writeOrder(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, asOf, period time.Time,
	p Policy, s *Supplier, lines []Line,
) (*OrderSummary, error) {
	var total, profit float64
	for i := range lines {
		total += lines[i].Choice.LineCost
		profit += expectedProfit(&lines[i])
	}

	sum := &OrderSummary{
		SupplierID:     s.ID,
		SupplierName:   s.Name,
		Lines:          len(lines),
		Total:          round2(total),
		ExpectedProfit: round2(profit),
	}

	// The envelope, applied to the assembled order rather than to its parts.
	switch {
	case p.Mode == "shadow":
		sum.Status = "shadow"
		sum.HeldRule = "shadow_mode"
		sum.HeldReason = "теневой режим: решение принято, заявка не отправлена"

	case p.MaxOrderAmount > 0 && total > p.MaxOrderAmount:
		sum.Status = "held"
		sum.HeldRule = "max_order_amount"
		sum.HeldReason = fmt.Sprintf("заявка на %.0f превышает потолок %.0f", total, p.MaxOrderAmount)

	case total < s.MinOrderAmount:
		// Not a failure — the supplier simply will not ship this. Holding it
		// rather than sending an order that would be refused, and saying so,
		// because the fix is usually "подождать до следующего тика", not
		// "поменять поставщика".
		sum.Status = "held"
		sum.HeldRule = "supplier_min_order"
		sum.HeldReason = fmt.Sprintf(
			"минимальный заказ у «%s» — %.0f, набралось только %.0f",
			s.Name, s.MinOrderAmount, total)

	default:
		sum.Status = "approved"
	}

	key := idempotencyKey(tenantID, s.ID, asOf, lines)

	err := tx.QueryRow(ctx, `
		INSERT INTO purchase_orders
		    (tenant_id, supplier_id, status, held_reason, total, idempotency_key, budget_period)
		VALUES ($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT (tenant_id, idempotency_key) DO UPDATE
		   SET total = EXCLUDED.total
		RETURNING id`,
		tenantID, s.ID, sum.Status, nullStr(sum.HeldReason), sum.Total, key, period,
	).Scan(&sum.OrderID)
	if err != nil {
		return nil, fmt.Errorf("insert order: %w", err)
	}

	// A replayed tick must not double the lines.
	if _, err := tx.Exec(ctx,
		`DELETE FROM purchase_order_lines WHERE order_id = $1`, sum.OrderID); err != nil {
		return nil, err
	}

	for i := range lines {
		l := &lines[i]
		reason, err := json.Marshal(l.Passport)
		if err != nil {
			return nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO purchase_order_lines
			    (order_id, product_id, qty, unit_cost, forecast_id, reason)
			VALUES ($1,$2,$3,$4,$5,$6)`,
			sum.OrderID, l.Candidate.ProductID, l.Choice.Qty,
			l.Choice.Offer.PurchasePrice, l.Candidate.ForecastID, string(reason)); err != nil {
			return nil, fmt.Errorf("insert line: %w", err)
		}
	}

	detail := map[string]any{
		"supplier":        s.Name,
		"lines":           len(lines),
		"total":           sum.Total,
		"expected_profit": sum.ExpectedProfit,
		"status":          sum.Status,
	}

	summary := fmt.Sprintf("заявка «%s»: %d позиций на %.0f, ожидаемая прибыль %.0f",
		s.Name, len(lines), sum.Total, sum.ExpectedProfit)
	if sum.HeldReason != "" {
		summary += " — " + sum.HeldReason
	}

	kind := "send"
	if sum.Status != "approved" {
		kind = "hold"
	}

	if err := logDecision(ctx, tx, tenantID, kind, sum.HeldRule,
		"purchase_order", sum.OrderID, summary, detail); err != nil {
		return nil, err
	}

	return sum, nil
}

// idempotencyKey identifies this order for this day.
//
// Built from the tenant, the supplier, the calendar day and the exact set of
// lines. A second tick with the same shortage produces the same key and
// updates the same row; a genuinely different order tomorrow, or a different
// basket today, produces a different one. Without this the minute-by-minute
// worker sends the same order to a real supplier repeatedly.
func idempotencyKey(tenantID, supplierID int64, day time.Time, lines []Line) string {
	parts := make([]string, 0, len(lines))
	for i := range lines {
		parts = append(parts, fmt.Sprintf("%d:%d", lines[i].Candidate.ProductID, lines[i].Choice.Qty))
	}
	sort.Strings(parts)

	h := sha256.Sum256([]byte(fmt.Sprintf("%d|%d|%s|%s",
		tenantID, supplierID, day.Format("2006-01-02"), strings.Join(parts, ","))))
	return hex.EncodeToString(h[:16])
}

func contains(list []string, v string) bool {
	for _, s := range list {
		if strings.EqualFold(s, v) {
			return true
		}
	}
	return false
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}
