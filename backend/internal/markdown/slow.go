package markdown

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// Slow movers: the second reason a product is marked down.
//
// The expiry autopilot beside this one asks «will it go off before it
// sells?». This asks the plainer question: has anybody bought it at all? A
// product with stock and no sales for a window gets a small discount, then
// a larger one a month later, then the largest — never below the margin
// floor of the purchasing policy, never on a novelty that has not had its
// chance, never on a brand or kind the shop put on the stop list. It writes
// the same markdowns rows the expiry engine writes, on the product's FEFO
// batch, with the reason saying so; the same view prices the till.

// slowNovelty is how long a product has to be on the shelf before silence
// counts against it.
const slowNovelty = 30

// slowKindSales is how many units of the product's kind must have sold in
// the window for the product's own silence to mean anything: a kind nobody
// buys in winter is a season, not a price problem, and a kind nobody has
// ever bought here is an assortment question for the buyer, not a discount.
const slowKindSales = 3

// slowMaxRows caps how many products the rule marks down at once, dearest
// stock first. A shop where most of the catalogue is silent — a thin feed,
// a long tail — is not one to discount wholesale.
const slowMaxRows = 300

// slowLadder is the discount by how long past the window a product has
// been silent.
var slowLadder = []struct {
	extraDays int
	pct       int
}{
	{0, 10}, {30, 20}, {60, 30},
}

// slowWindow is the days of silence a family tolerates before the window
// opens; the policy's slow_days applies to everything not listed.
var slowWindow = map[string]int{
	"makeup":    60,
	"fragrance": 90,
	"tools":     120,
	"home":      120,
}

// SlowRow is one product the rule looks at.
type SlowRow struct {
	ProductID   int64   `json:"product_id"`
	Name        string  `json:"name"`
	Brand       string  `json:"brand,omitempty"`
	Kind        string  `json:"kind,omitempty"`
	Domain      string  `json:"domain,omitempty"`
	Stock       int     `json:"stock"`
	Price       float64 `json:"price"`
	UnitCost    float64 `json:"unit_cost,omitempty"`
	SilentDays  int     `json:"silent_days"`
	DiscountPct int     `json:"discount_pct"`
	Status      string  `json:"status"`
	Held        string  `json:"held,omitempty"`
}

// SlowResult is what a pass did.
type SlowResult struct {
	Mode       string `json:"mode"`
	Days       int    `json:"days"`
	Candidates int    `json:"candidates"`
	Decided    int    `json:"decided"`
	HeldMargin int    `json:"held_margin"`
	Released   int    `json:"released"`
	// AsOf is the day the silence was measured against when the till is
	// behind the calendar; empty when it is today.
	AsOf string    `json:"as_of,omitempty"`
	Rows []SlowRow `json:"rows"`
}

// RunSlow evaluates every in-stock product of the tenant and writes or
// refreshes its slow-mover markdown.
func (e *Engine) RunSlow(ctx context.Context, tenantID int64, asOf time.Time) (*SlowResult, error) {
	var mode string
	var days int
	var minMargin float64
	var stopTypes, stopBrands []string
	err := e.pool.QueryRow(ctx, `
		SELECT slow_mode, slow_days, min_margin_pct::float8, stoplist_types, stoplist_brands
		  FROM autopilot_policies WHERE tenant_id = $1`, tenantID).Scan(&mode, &days, &minMargin, &stopTypes, &stopBrands)
	if err != nil {
		return nil, fmt.Errorf("slow policy: %w", err)
	}
	res := &SlowResult{Mode: mode, Days: days}

	// Silence is measured against the till, not the calendar. A feed that
	// stopped a month ago would otherwise mark down the whole shop for a
	// month nobody sold anything in; the last receipt is «today» for this
	// rule when it is older than a week.
	var lastSale *time.Time
	_ = e.pool.QueryRow(ctx, `SELECT max(sold_at) FROM receipts WHERE tenant_id = $1`, tenantID).Scan(&lastSale)
	if lastSale != nil && asOf.Sub(*lastSale) > 7*24*time.Hour {
		asOf = lastSale.Truncate(24 * time.Hour).Add(24 * time.Hour)
		res.AsOf = asOf.Format("2006-01-02")
	}
	if mode == ModeOff {
		// Anything this rule wrote is released.
		tag, err := e.pool.Exec(ctx, `
			UPDATE markdowns SET status = 'expired', updated_at = now()
			 WHERE tenant_id = $1 AND status IN ('shadow', 'active') AND reason->>'kind' = 'slow'`, tenantID)
		if err == nil {
			res.Released = int(tag.RowsAffected())
		}
		return res, err
	}

	// Candidates: stocked, listed long enough, silent past the family's
	// window, not stop-listed, not under an expiry markdown already.
	rows, err := e.pool.Query(ctx, `
		WITH stock AS (
		    SELECT b.product_id, sum(b.qty_on_hand) AS on_hand,
		           (array_agg(b.unit_cost ORDER BY b.expiry_date NULLS LAST, b.id))[1]::float8 AS unit_cost,
		           (array_agg(b.id ORDER BY b.expiry_date NULLS LAST, b.id))[1] AS batch_id
		      FROM inventory_batches b
		     WHERE b.tenant_id = $1 AND b.qty_on_hand > 0
		     GROUP BY b.product_id
		),
		last_sale AS (
		    SELECT product_id, max(sold_at)::date AS sold_on
		      FROM receipt_lines WHERE tenant_id = $1 AND sold_at > $2::date - interval '400 days'
		     GROUP BY product_id
		),
		kind_sales AS (
		    SELECT COALESCE(f.kind, p.product_type, '') AS kind, sum(l.qty) AS units
		      FROM receipt_lines l
		      JOIN products p ON p.id = l.product_id
		      LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		     WHERE l.tenant_id = $1 AND l.sold_at > $2::date - ($4::int * interval '1 day')
		     GROUP BY 1
		)
		SELECT p.id, p.name, COALESCE(p.brand, ''), COALESCE(f.kind, COALESCE(p.product_type, '')), COALESCE(f.domain, ''),
		       s.on_hand, p.price::float8, COALESCE(s.unit_cost, 0), s.batch_id,
		       COALESCE($2::date - ls.sold_on, $2::date - COALESCE(p.listed_on, $2::date - 400)) AS silent,
		       EXISTS (SELECT 1 FROM markdowns m WHERE m.product_id = p.id AND m.status IN ('shadow','active')
		                  AND COALESCE(m.reason->>'kind', '') <> 'slow') AS under_expiry,
		       p.product_type
		  FROM products p
		  JOIN stock s ON s.product_id = p.id
		  LEFT JOIN last_sale ls ON ls.product_id = p.id
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		  JOIN sources src ON src.id = p.source AND src.tenant_id = $1
		  JOIN kind_sales ks ON ks.kind = COALESCE(f.kind, p.product_type, '') AND ks.units >= $5
		 WHERE p.deleted_at IS NULL
		   AND s.on_hand >= 2
		   AND COALESCE(p.listed_on, $2::date - 400) <= $2::date - $3::int
		 ORDER BY s.on_hand * p.price DESC
		 LIMIT $6`, tenantID, asOf, slowNovelty, days, slowKindSales, slowMaxRows)
	if err != nil {
		return nil, fmt.Errorf("slow candidates: %w", err)
	}
	type cand struct {
		row         SlowRow
		batchID     int64
		underExpiry bool
		ptype       string
	}
	var cands []cand
	for rows.Next() {
		var c cand
		var ptype *string
		if err := rows.Scan(&c.row.ProductID, &c.row.Name, &c.row.Brand, &c.row.Kind, &c.row.Domain,
			&c.row.Stock, &c.row.Price, &c.row.UnitCost, &c.batchID, &c.row.SilentDays, &c.underExpiry, &ptype); err != nil {
			rows.Close()
			return nil, err
		}
		if ptype != nil {
			c.ptype = *ptype
		}
		cands = append(cands, c)
	}
	rows.Close()

	stopT := map[string]bool{}
	for _, t := range stopTypes {
		stopT[t] = true
	}
	stopB := map[string]bool{}
	for _, b := range stopBrands {
		stopB[b] = true
	}
	status := "shadow"
	if mode == ModeActive {
		status = "active"
	}

	keep := map[int64]bool{}
	for _, c := range cands {
		window := days
		if w, ok := slowWindow[c.row.Domain]; ok {
			window = w
		}
		if c.row.SilentDays < window || c.underExpiry || stopT[c.ptype] || stopB[c.row.Brand] {
			continue
		}
		res.Candidates++
		pct := 0
		for _, step := range slowLadder {
			if c.row.SilentDays >= window+step.extraDays {
				pct = step.pct
			}
		}
		if pct == 0 {
			continue
		}
		// The margin floor: never below cost plus the policy's margin.
		if c.row.UnitCost > 0 {
			floor := c.row.UnitCost * (1 + minMargin/100)
			for pct > 0 && c.row.Price*(1-float64(pct)/100) < floor {
				pct -= 10
			}
			if pct <= 0 {
				res.HeldMargin++
				c.row.Held = "маржа"
				c.row.Status = "held"
				res.Rows = append(res.Rows, c.row)
				continue
			}
		}
		c.row.DiscountPct = pct
		c.row.Status = status
		reason, _ := json.Marshal(map[string]any{
			"kind": "slow", "silent_days": c.row.SilentDays, "window": window, "tier": pct,
		})
		if _, err := e.pool.Exec(ctx, `
			INSERT INTO markdowns (tenant_id, batch_id, product_id, discount_pct, status, starts_on, ends_on, reason)
			VALUES ($1, $2, $3, $4, $5, $6, $6::date + 14, $7)
			ON CONFLICT (batch_id) DO UPDATE
			   SET discount_pct = EXCLUDED.discount_pct, status = EXCLUDED.status,
			       ends_on = EXCLUDED.ends_on, reason = EXCLUDED.reason, updated_at = now()
			 WHERE COALESCE(markdowns.reason->>'kind', '') = 'slow' OR markdowns.status = 'expired'`,
			tenantID, c.batchID, c.row.ProductID, pct, status, asOf, string(reason)); err != nil {
			return res, fmt.Errorf("write slow markdown: %w", err)
		}
		keep[c.row.ProductID] = true
		res.Decided++
		res.Rows = append(res.Rows, c.row)
	}

	// A product that sold, or fell out of the window, is released.
	ids := make([]int64, 0, len(keep))
	for id := range keep {
		ids = append(ids, id)
	}
	tag, err := e.pool.Exec(ctx, `
		UPDATE markdowns SET status = 'expired', updated_at = now()
		 WHERE tenant_id = $1 AND status IN ('shadow', 'active') AND reason->>'kind' = 'slow'
		   AND NOT (product_id = ANY($2::bigint[]))`, tenantID, ids)
	if err == nil {
		res.Released = int(tag.RowsAffected())
	}
	return res, err
}

// SlowRows lists what the rule currently holds, for the admin.
func (e *Engine) SlowRows(ctx context.Context, tenantID int64, limit int) ([]SlowRow, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := e.pool.Query(ctx, `
		SELECT m.product_id, p.name, COALESCE(p.brand, ''), COALESCE(f.kind, COALESCE(p.product_type, '')), COALESCE(f.domain, ''),
		       COALESCE((SELECT sum(qty_on_hand) FROM inventory_batches b WHERE b.product_id = p.id), 0),
		       p.price::float8, COALESCE((m.reason->>'silent_days')::int, 0), m.discount_pct, m.status::text
		  FROM markdowns m
		  JOIN products p ON p.id = m.product_id
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE m.tenant_id = $1 AND m.status IN ('shadow', 'active') AND m.reason->>'kind' = 'slow'
		 ORDER BY m.discount_pct DESC, (m.reason->>'silent_days')::int DESC
		 LIMIT $2`, tenantID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SlowRow{}
	for rows.Next() {
		var r SlowRow
		if err := rows.Scan(&r.ProductID, &r.Name, &r.Brand, &r.Kind, &r.Domain, &r.Stock, &r.Price, &r.SilentDays, &r.DiscountPct, &r.Status); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetSlowMode writes the rule's mode and window.
func (e *Engine) SetSlowMode(ctx context.Context, tenantID int64, mode string, days int) error {
	if !ValidMode(mode) {
		return fmt.Errorf("unknown mode %q", mode)
	}
	if days < 7 || days > 365 {
		return fmt.Errorf("window must be 7..365 days")
	}
	_, err := e.pool.Exec(ctx, `UPDATE autopilot_policies SET slow_mode = $2, slow_days = $3, updated_at = now() WHERE tenant_id = $1`, tenantID, mode, days)
	return err
}

// SlowPolicy reads the rule's mode and window.
func (e *Engine) SlowPolicy(ctx context.Context, tenantID int64) (string, int, error) {
	var mode string
	var days int
	err := e.pool.QueryRow(ctx, `SELECT slow_mode, slow_days FROM autopilot_policies WHERE tenant_id = $1`, tenantID).Scan(&mode, &days)
	return mode, days, err
}
