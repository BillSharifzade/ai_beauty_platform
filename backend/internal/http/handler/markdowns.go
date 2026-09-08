package handler

import (
	json "encoding/json/v2"
	"net/http"
	"time"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/markdown"
)

// The markdown agent, made arguable.
//
// Same reasoning as the rest of this file's neighbours: an agent that moves
// prices and can only be inspected through psql is an agent nobody will switch
// out of shadow mode. What is different here is that the shadow period has a
// visible other side — every row on this screen is a price a buyer would see —
// so the mode is not a status line, it is the control.

type markdownTotals struct {
	// What the agent is holding open right now.
	Positions int     `json:"positions"`
	Units     int     `json:"units"`
	Discount  float64 `json:"discount_value"`

	// The write-off those decisions are aimed at.
	Covered float64 `json:"value_covered"`

	// Everything the predicate flagged, decided or not. The gap between this
	// and Covered is what the frame, the ceiling and the cold-start rule left
	// on the shelf — the number that says whether the envelope is too tight.
	AtRiskPositions int     `json:"at_risk_positions"`
	AtRiskUnits     int     `json:"at_risk_units"`
	AtRiskValue     float64 `json:"at_risk_value"`

	Budget    float64 `json:"budget"`
	Committed float64 `json:"budget_used"`
	PctUsed   float64 `json:"budget_pct"`

	// True when the month's frame ran out and the agent stopped. Surfaced here
	// rather than only in the journal because it is the one state that needs a
	// person: stock is still going off and nothing is deciding about it.
	Braked bool `json:"braked"`
}

type markdownRow struct {
	ID      int64  `json:"id"`
	Product string `json:"product"`
	Brand   string `json:"brand,omitempty"`
	Shop    string `json:"shop,omitempty"`

	ExpiresOn string `json:"expires_on"`
	DaysLeft  int    `json:"days_left"`

	OnHand        int     `json:"on_hand"`
	ExpectedSales float64 `json:"expected_sales"`
	Surplus       int     `json:"surplus"`
	ValueAtRisk   float64 `json:"value_at_risk"`

	DiscountPct int     `json:"discount_pct"`
	Price       float64 `json:"price"`
	PriceNew    float64 `json:"price_new"`

	Status     string `json:"status"`
	StatusText string `json:"status_text"`

	// The sentence the buyer would see. Shown to the operator too, because the
	// honesty rule of this feature is only checkable if somebody can read what
	// it says out loud.
	Reason string `json:"reason"`
}

var markdownStatusText = map[string]string{
	"shadow":    "решение в тени, ценник не тронут",
	"active":    "скидка видна покупателю",
	"cancelled": "отменено",
	"expired":   "срок прошёл",
}

// markdownListLimit caps one screen. The decisions are sorted by what they are
// holding back, so the hundredth row is already noise.
const markdownListLimit = 200

// Markdowns is the discount agent's screen.
func (a *Analytics) Markdowns(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	out := struct {
		Mode     string         `json:"mode"`
		ModeText string         `json:"mode_text"`
		MaxPct   int            `json:"max_pct"`
		Currency string         `json:"currency"`
		Totals   markdownTotals `json:"totals"`
		Rows     []markdownRow  `json:"rows"`
	}{Rows: []markdownRow{}}

	if err := a.pool.QueryRow(ctx, `
		SELECT t.currency,
		       COALESCE(p.markdown_mode, 'off'),
		       COALESCE(p.max_markdown_pct, 0),
		       COALESCE(p.markdown_monthly_budget, 0)
		  FROM tenants t
		  LEFT JOIN autopilot_policies p ON p.tenant_id = t.id
		 WHERE t.id = $1`, tenantID,
	).Scan(&out.Currency, &out.Mode, &out.MaxPct, &out.Totals.Budget); err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать рамку", err))
		return
	}
	out.ModeText = markdown.ModeText[out.Mode]

	period := time.Now().UTC().Format("2006-01") + "-01"

	// The period row is the authority on the month's frame; the policy is only
	// the default a new month opens with.
	_ = a.pool.QueryRow(ctx, `
		SELECT markdown_budget, markdown_committed
		  FROM autopilot_budget_periods
		 WHERE tenant_id = $1 AND period = $2::date`, tenantID, period,
	).Scan(&out.Totals.Budget, &out.Totals.Committed)

	if out.Totals.Budget > 0 {
		out.Totals.PctUsed = round1(out.Totals.Committed / out.Totals.Budget * 100)
	}

	_ = a.pool.QueryRow(ctx, `
		SELECT EXISTS(
		    SELECT 1 FROM decision_log
		     WHERE tenant_id = $1 AND kind = 'brake' AND rule = 'markdown_budget'
		       AND occurred_at >= CURRENT_DATE - 1)`, tenantID).Scan(&out.Totals.Braked)

	// Everything the predicate flags today, whether or not anything was
	// decided about it. Read from the same place the agent reads it.
	if risks, err := a.atRisk(ctx, tenantID); err == nil {
		products := map[int64]struct{}{}
		for i := range risks {
			products[risks[i].ProductID] = struct{}{}
			out.Totals.AtRiskUnits += risks[i].Surplus
			out.Totals.AtRiskValue += risks[i].ValueAtRisk
		}
		out.Totals.AtRiskPositions = len(products)
		out.Totals.AtRiskValue = round2(out.Totals.AtRiskValue)
	}

	rows, err := a.pool.Query(ctx, `
		SELECT m.id, p.name, COALESCE(p.brand, ''), COALESCE(src.name, ''),
		       m.ends_on, (m.ends_on - CURRENT_DATE)::int,
		       b.qty_on_hand, p.price, m.discount_pct, m.status::text, m.reason
		  FROM markdowns m
		  JOIN products p          ON p.id = m.product_id
		  JOIN sources  src        ON src.id = p.source
		  JOIN inventory_batches b ON b.id = m.batch_id
		 WHERE m.tenant_id = $1
		   AND m.status IN ('shadow', 'active')
		   AND m.ends_on >= CURRENT_DATE
		 ORDER BY (m.reason->>'value_at_risk')::numeric DESC NULLS LAST,
		          m.ends_on
		 LIMIT $2`, tenantID, markdownListLimit)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось прочитать уценки", err))
		return
	}
	defer rows.Close()

	for rows.Next() {
		var (
			x   markdownRow
			exp time.Time
			raw []byte
		)
		if err := rows.Scan(&x.ID, &x.Product, &x.Brand, &x.Shop, &exp, &x.DaysLeft,
			&x.OnHand, &x.Price, &x.DiscountPct, &x.Status, &raw); err != nil {
			WriteError(w, r, err)
			return
		}

		x.ExpiresOn = exp.Format("2006-01-02")
		x.StatusText = markdownStatusText[x.Status]
		x.PriceNew = round2(x.Price * float64(100-x.DiscountPct) / 100)
		x.Reason = markdown.ReasonLine(x.DiscountPct, exp)

		// The passport carries the arithmetic the decision was made on. Read
		// back rather than recomputed: the screen has to show what was decided,
		// not what would be decided if it were decided again now.
		var passport struct {
			ExpectedSales float64 `json:"expected_sales"`
			Surplus       int     `json:"surplus_units"`
			ValueAtRisk   float64 `json:"value_at_risk"`
		}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &passport)
		}
		x.ExpectedSales = passport.ExpectedSales
		x.Surplus = passport.Surplus
		x.ValueAtRisk = passport.ValueAtRisk

		out.Totals.Positions++
		out.Totals.Units += x.OnHand
		out.Totals.Discount += x.Price * float64(x.OnHand) * float64(x.DiscountPct) / 100
		out.Totals.Covered += passport.ValueAtRisk

		out.Rows = append(out.Rows, x)
	}
	if err := rows.Err(); err != nil {
		WriteError(w, r, err)
		return
	}

	out.Totals.Discount = round2(out.Totals.Discount)
	out.Totals.Covered = round2(out.Totals.Covered)

	writeJSON(w, http.StatusOK, out)
}

// SetMarkdownMode is the switch, and the only thing on the admin side that can
// make a buyer see a different price.
//
// A POST rather than a PUT on the policy, because it is not an edit of a
// settings object: it moves every live decision with it, and the response says
// how many. Somebody turning this on deserves to be told they just repriced two
// hundred shelf labels.
func (a *Analytics) SetMarkdownMode(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	tenantID, err := a.tenant(ctx, r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var body struct {
		Mode string `json:"mode"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		WriteError(w, r, err)
		return
	}
	if !markdown.ValidMode(body.Mode) {
		WriteError(w, r, apperr.Validation("режим может быть off, shadow или active", nil))
		return
	}

	change, err := markdown.SetMode(ctx, a.pool, tenantID, body.Mode)
	if err != nil {
		WriteError(w, r, apperr.Internal("не удалось переключить режим", err))
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"mode":      change.To,
		"mode_text": markdown.ModeText[change.To],
		"from":      change.From,
		"affected":  change.Affected,
	})
}
