package service

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"

	"beauty-ai/internal/db/sqlc"
)

// recordSale turns a confirmed basket into the same rows a cash register
// produces.
//
// Until this existed, confirming a basket in the chat changed one enum and
// nothing else. The shop's own sales history — the series every forecast
// reads, the receipts every retention estimate reads — knew only what the five
// tills had rung up, so the assistant's own orders were invisible to the
// arithmetic that decides what to reorder and when a shopper is due back. A
// basket that never becomes a receipt is a sale the shop cannot see.
//
// One receipt per shop, not one per basket. `receipts.source` is a single
// column because a till roll belongs to a till; a basket assembled across two
// shops is two sales that happen to have been agreed in one conversation, and
// flattening them would put one shop's revenue on another's series.
func (s *Service) recordSale(ctx context.Context, tx pgx.Tx, userID, cartID int64) error {
	lines, err := saleLines(ctx, tx, cartID)
	if err != nil {
		return err
	}
	if len(lines) == 0 {
		return nil
	}

	ref, err := customerRef(ctx, tx, userID)
	if err != nil {
		return err
	}

	soldAt := time.Now().UTC()

	// Cheap and idempotent, and the alternative is a failed sale at midnight
	// on the first of the month. `CREATE TABLE IF NOT EXISTS` inside the
	// function makes a second call a no-op rather than an error.
	month := time.Date(soldAt.Year(), soldAt.Month(), 1, 0, 0, 0, 0, time.UTC)
	if _, err := tx.Exec(ctx,
		`SELECT ensure_sales_partitions($1::date, $1::date)`, month); err != nil {
		return fmt.Errorf("ensure sales partitions: %w", err)
	}

	type key struct {
		tenantID int64
		sourceID int16
	}
	grouped := map[key][]saleLine{}
	var order []key
	for _, l := range lines {
		k := key{l.tenantID, l.sourceID}
		if _, seen := grouped[k]; !seen {
			order = append(order, k)
		}
		grouped[k] = append(grouped[k], l)
	}

	for _, k := range order {
		if err := writeReceipt(ctx, tx, k.tenantID, k.sourceID, ref, soldAt, grouped[k]); err != nil {
			return err
		}
	}
	return nil
}

type saleLine struct {
	productID int64
	qty       int32
	price     decimal.Decimal
	sourceID  int16
	tenantID  int64
}

// saleLines reads what the buyer actually agreed to.
//
// Excluded positions are left out: they are switched off in the basket, count
// for nothing in its total, and were never bought. Deleted products are kept —
// the catalogue may have retired a product between the basket being assembled
// and being confirmed, but the shop still handed it over.
func saleLines(ctx context.Context, tx pgx.Tx, cartID int64) ([]saleLine, error) {
	rows, err := tx.Query(ctx, `
		SELECT sel.product_id, sel.qty, sel.price, p.source, src.tenant_id
		  FROM cart_item_products sel
		  JOIN cart_items i   ON i.id = sel.item_id
		  JOIN products   p   ON p.id = sel.product_id
		  JOIN sources    src ON src.id = p.source
		 WHERE i.cart_id = $1 AND NOT i.excluded
		 ORDER BY sel.item_id, sel.id`, cartID)
	if err != nil {
		return nil, fmt.Errorf("read basket lines: %w", err)
	}
	defer rows.Close()

	var out []saleLine
	for rows.Next() {
		var l saleLine
		if err := rows.Scan(&l.productID, &l.qty, &l.price, &l.sourceID, &l.tenantID); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// customerRef is how this account appears in the sales history.
//
// A bound account uses the pseudonym its till receipts already carry, so a
// purchase made in the chat joins the history the shop has had all along. An
// unbound one gets a stable pseudonym of its own: it starts a history rather
// than joining one, which is exactly right, and it must not be NULL — a null
// customer_ref means "we do not know who this was", and here we do.
func customerRef(ctx context.Context, tx pgx.Tx, userID int64) (string, error) {
	var ref *string
	if err := tx.QueryRow(ctx,
		`SELECT customer_ref FROM users WHERE id = $1`, userID).Scan(&ref); err != nil {
		return "", fmt.Errorf("read customer ref: %w", err)
	}
	if ref != nil && *ref != "" {
		return *ref, nil
	}
	return fmt.Sprintf("user-%d", userID), nil
}

func writeReceipt(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, sourceID int16, ref string, soldAt time.Time, lines []saleLine,
) error {
	total := decimal.Zero
	for _, l := range lines {
		total = total.Add(l.price.Mul(decimal.NewFromInt32(l.qty)))
	}

	var receiptID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO receipts (tenant_id, source, customer_ref, sold_at, total)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`,
		tenantID, sourceID, ref, soldAt, total).Scan(&receiptID); err != nil {
		return fmt.Errorf("write receipt: %w", err)
	}

	day := time.Date(soldAt.Year(), soldAt.Month(), soldAt.Day(), 0, 0, 0, 0, time.UTC)

	for _, l := range lines {
		taken, cost, err := consumeFEFO(ctx, tx, tenantID, l.productID, l.qty)
		if err != nil {
			return err
		}

		// Cost is the cost of the batches this sale actually came out of, so
		// margin history cannot change when a supplier reprices. Null when the
		// shelf had nothing recorded to take it from — an unknown cost, which
		// is a different thing from a cost of zero and must not be rounded
		// into one.
		var unitCost *decimal.Decimal
		if taken > 0 {
			c := cost.Div(decimal.NewFromInt32(taken)).Round(2)
			unitCost = &c
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO receipt_lines (
			    receipt_id, sold_at, tenant_id, product_id, qty, unit_price, unit_cost
			) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			receiptID, soldAt, tenantID, l.productID, l.qty, l.price, unitCost,
		); err != nil {
			return fmt.Errorf("write receipt line: %w", err)
		}

		// Added to the day rather than assigned to it. The row may already
		// hold this morning's till sales, and a forecaster reading a series
		// where the assistant's orders silently replaced the shop's would be
		// reading a smaller shop than the one that exists.
		if _, err := tx.Exec(ctx, `
			INSERT INTO sales_daily (tenant_id, product_id, day, qty, revenue, cost)
			VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (product_id, day) DO UPDATE
			   SET qty     = sales_daily.qty + EXCLUDED.qty,
			       revenue = sales_daily.revenue + EXCLUDED.revenue,
			       cost    = sales_daily.cost + EXCLUDED.cost`,
			tenantID, l.productID, day, l.qty,
			l.price.Mul(decimal.NewFromInt32(l.qty)), cost,
		); err != nil {
			return fmt.Errorf("update sales_daily: %w", err)
		}
	}

	return nil
}

// consumeFEFO takes units off the shelf, oldest expiry first, and reports what
// they cost.
//
// Clamped to what is actually there, and that is the whole design decision.
// The machine-facing protocol decrements against reservations it checked when
// the basket was assembled (commerce.Complete), so its subtraction cannot go
// negative. The chat has no reservations: the buyer picked a product, spent
// five minutes editing their list, and the shelf may have emptied underneath
// them. An unclamped subtraction would hit the `qty_on_hand >= 0` check and
// abort the whole confirmation — turning a stock discrepancy into a buyer who
// cannot finish their order at all. So the sale is recorded in full and the
// shelf goes to zero rather than below it.
func consumeFEFO(
	ctx context.Context, tx pgx.Tx, tenantID, productID int64, want int32,
) (taken int32, cost decimal.Decimal, err error) {
	err = tx.QueryRow(ctx, `
		WITH fefo AS (
		    SELECT b.id, b.unit_cost, b.qty_on_hand,
		           COALESCE(SUM(b.qty_on_hand) OVER (
		               ORDER BY b.expiry_date NULLS LAST, b.id
		               ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING
		           ), 0) AS already
		      FROM inventory_batches b
		     WHERE b.tenant_id = $1 AND b.product_id = $2 AND b.qty_on_hand > 0
		),
		plan AS (
		    SELECT id, unit_cost,
		           LEAST(qty_on_hand, GREATEST($3::int - already, 0))::int AS take
		      FROM fefo
		),
		applied AS (
		    UPDATE inventory_batches b
		       SET qty_on_hand = b.qty_on_hand - p.take, updated_at = now()
		      FROM plan p
		     WHERE b.id = p.id AND p.take > 0
		    RETURNING p.take, p.unit_cost
		)
		SELECT COALESCE(SUM(take), 0)::int,
		       COALESCE(SUM(take * COALESCE(unit_cost, 0)), 0)::numeric
		  FROM applied`,
		tenantID, productID, want).Scan(&taken, &cost)
	if err != nil {
		return 0, decimal.Zero, fmt.Errorf("decrement stock: %w", err)
	}
	return taken, cost, nil
}

// confirmedCartLocked flips the basket and closes the chat inside one
// transaction, so a sale can never be recorded against a basket that failed to
// confirm — nor a basket confirmed with no sale behind it.
func confirmedCartLocked(
	ctx context.Context, q *sqlc.Queries, cartID, userID, sessionID int64,
) (sqlc.Cart, error) {
	cart, err := q.ConfirmCart(ctx, sqlc.ConfirmCartParams{ID: cartID, UserID: userID})
	if err != nil {
		return sqlc.Cart{}, err
	}
	if err := q.SetSessionStage(ctx, sqlc.SetSessionStageParams{
		ID: sessionID, Stage: sqlc.SessionStageLocked,
	}); err != nil {
		return sqlc.Cart{}, err
	}
	return cart, nil
}
