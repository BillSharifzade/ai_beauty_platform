package procure

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

func loadPolicy(ctx context.Context, tx pgx.Tx, tenantID int64) (Policy, error) {
	var p Policy
	err := tx.QueryRow(ctx, `
		SELECT mode::text, monthly_budget, max_order_amount, max_supplier_share,
		       min_margin_pct, max_cover_days, min_shelf_life_days, min_history_days,
		       stoplist_types, stoplist_brands
		  FROM autopilot_policies WHERE tenant_id = $1`, tenantID,
	).Scan(&p.Mode, &p.MonthlyBudget, &p.MaxOrderAmount, &p.MaxSupplierShare,
		&p.MinMarginPct, &p.MaxCoverDays, &p.MinShelfLifeDays, &p.MinHistoryDays,
		&p.StoplistTypes, &p.StoplistBrands)

	if err == pgx.ErrNoRows {
		// No envelope means no autonomy. Not a default of "unlimited" — the
		// absence of a policy is exactly the situation in which spending must
		// not happen, and defaulting the other way would make forgetting to
		// configure it indistinguishable from configuring it wide open.
		return Policy{Mode: "paused"}, nil
	}
	if err != nil {
		return p, fmt.Errorf("load policy: %w", err)
	}
	return p, nil
}

// lockBudget takes the month's row for the duration of the decision.
//
// FOR UPDATE, not a read. Two passes that both read the same remaining budget
// both find room for an order that only one of them can afford, and the month
// ends over. The lock is held for a pass that takes under a second, against a
// worker that ticks once a minute — the contention cost is nil and the
// correctness is absolute.
func lockBudget(ctx context.Context, tx pgx.Tx, tenantID int64, period time.Time, fallback float64) (budget, committed float64, err error) {
	err = tx.QueryRow(ctx, `
		SELECT budget, committed
		  FROM autopilot_budget_periods
		 WHERE tenant_id = $1 AND period = $2
		   FOR UPDATE`, tenantID, period).Scan(&budget, &committed)

	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `
			INSERT INTO autopilot_budget_periods (tenant_id, period, budget)
			VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, period) DO UPDATE SET budget = EXCLUDED.budget
			RETURNING budget, committed`,
			tenantID, period, fallback).Scan(&budget, &committed)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("lock budget: %w", err)
	}
	return budget, committed, nil
}

// loadCandidates finds every product below its reorder point.
//
// One query rather than a scan in Go. The filter — available below reorder
// point — is selective, so the database returns tens of rows out of thousands,
// and doing it here means the forecast join happens once per candidate instead
// of once per product.
//
// `product_availability` rather than `products.stock`: what matters is what
// can be sold, and stock held by a live agent reservation cannot.
func loadCandidates(ctx context.Context, tx pgx.Tx, tenantID int64) ([]Candidate, int, error) {
	var scanned int
	if err := tx.QueryRow(ctx, `
		SELECT count(*) FROM replenishment_params WHERE tenant_id = $1`, tenantID,
	).Scan(&scanned); err != nil {
		return nil, 0, fmt.Errorf("count products: %w", err)
	}

	rows, err := tx.Query(ctx, `
		WITH latest AS (
		    SELECT DISTINCT ON (product_id)
		           id, product_id, mean_qty, method, seasonal_factor, history_days
		      FROM demand_forecasts
		     WHERE tenant_id = $1
		     ORDER BY product_id, computed_at DESC
		)
		SELECT p.id, p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       p.price,
		       COALESCE(av.available, 0)::int,
		       COALESCE(av.on_hand, 0)::int,
		       r.reorder_point, r.order_up_to, r.safety_stock,
		       f.id, COALESCE(f.mean_qty, 0), COALESCE(f.method, 'naive'),
		       COALESCE(f.seasonal_factor, 1), COALESCE(f.history_days, 0),
		       COALESCE((av.nearest_expiry - CURRENT_DATE)::int, 0)
		  FROM replenishment_params r
		  JOIN products p            ON p.id = r.product_id
		  LEFT JOIN product_availability av ON av.product_id = p.id
		  LEFT JOIN latest f         ON f.product_id = p.id
		 WHERE r.tenant_id = $1
		   AND p.deleted_at IS NULL
		   AND COALESCE(av.available, 0) < r.reorder_point
		 ORDER BY p.id`, tenantID)
	if err != nil {
		return nil, 0, fmt.Errorf("load candidates: %w", err)
	}
	defer rows.Close()

	var out []Candidate
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(
			&c.ProductID, &c.Name, &c.Brand, &c.ProductType,
			&c.RetailPrice, &c.Available, &c.OnHand,
			&c.ReorderPoint, &c.OrderUpTo, &c.SafetyStock,
			&c.ForecastID, &c.ForecastMean, &c.ForecastMethod,
			&c.SeasonalFactor, &c.HistoryDays, &c.ShelfLifeDays,
		); err != nil {
			return nil, 0, err
		}
		out = append(out, c)
	}
	return out, scanned, rows.Err()
}

func loadSuppliers(ctx context.Context, tx pgx.Tx, tenantID int64) (map[int64]*Supplier, error) {
	rows, err := tx.Query(ctx, `
		SELECT id, code, name, channel, channel_ref,
		       lead_time_days, lead_time_stddev_days, reliability,
		       min_order_amount, is_active
		  FROM suppliers WHERE tenant_id = $1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("load suppliers: %w", err)
	}
	defer rows.Close()

	out := map[int64]*Supplier{}
	for rows.Next() {
		s := &Supplier{}
		if err := rows.Scan(&s.ID, &s.Code, &s.Name, &s.Channel, &s.ChannelRef,
			&s.LeadTimeDays, &s.LeadStddevDays, &s.Reliability,
			&s.MinOrderAmount, &s.IsActive); err != nil {
			return nil, err
		}
		out[s.ID] = s
	}
	return out, rows.Err()
}

// loadOffers indexes live offers by product.
//
// Offers are held against the chain's catalogue rather than per shop, so a
// candidate found in one branch is matched to an offer by name and brand
// across the tenant. Purchasing is a chain-level act: the buyer orders for the
// network and splits the delivery.
func loadOffers(ctx context.Context, tx pgx.Tx, tenantID int64) (map[int64][]Offer, error) {
	rows, err := tx.Query(ctx, `
		SELECT o.supplier_id, tp.id, o.purchase_price, o.moq, o.pack_size, o.is_available
		  FROM supplier_offers o
		  JOIN suppliers s   ON s.id = o.supplier_id
		  JOIN products  op  ON op.id = o.product_id
		  JOIN products  tp  ON tp.ext_id = op.ext_id
		  JOIN sources   src ON src.id = tp.source
		 WHERE s.tenant_id = $1
		   AND src.tenant_id = $1
		   AND o.valid_to IS NULL`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("load offers: %w", err)
	}
	defer rows.Close()

	out := map[int64][]Offer{}
	for rows.Next() {
		var o Offer
		if err := rows.Scan(&o.SupplierID, &o.ProductID, &o.PurchasePrice,
			&o.MOQ, &o.PackSize, &o.Available); err != nil {
			return nil, err
		}
		out[o.ProductID] = append(out[o.ProductID], o)
	}
	return out, rows.Err()
}

// logDecision appends to the audit trail.
//
// Called for every autonomous act including the ones that decided to do
// nothing. A day the agent held everything and a day it was never asked look
// identical in the orders table and must not look identical here — the founder
// asking "почему вчера ничего не заказали" deserves an answer other than
// silence.
func logDecision(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, kind, rule, subjectType string, subjectID int64,
	summary string, detail map[string]any,
) error {
	var payload string = "{}"
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		payload = string(b)
	}

	// The partition for this month may not exist yet on the first run after a
	// month rolls over. Creating it here is cheap and idempotent, and the
	// alternative is an audit write failing at midnight on the first of the
	// month — the one time nobody is watching.
	if _, err := tx.Exec(ctx, `SELECT ensure_decision_log_partitions(CURRENT_DATE, CURRENT_DATE)`); err != nil {
		return fmt.Errorf("ensure log partition: %w", err)
	}

	var st, sid any
	if subjectType != "" {
		st, sid = subjectType, subjectID
	}

	// NULL rather than "" for an unnamed rule: the report groups on
	// COALESCE(rule, kind), and an empty string is a value that would defeat
	// the fallback and group everything under a blank label.
	var r any
	if rule != "" {
		r = rule
	}

	_, err := tx.Exec(ctx, `
		INSERT INTO decision_log
		    (tenant_id, kind, actor, rule, subject_type, subject_id, summary, detail)
		VALUES ($1, $2, 'autopilot', $3, $4, $5, $6, $7)`,
		tenantID, kind, r, st, sid, summary, payload)
	if err != nil {
		return fmt.Errorf("log decision: %w", err)
	}
	return nil
}
