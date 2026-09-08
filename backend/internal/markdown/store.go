package markdown

import (
	"context"
	"encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// loadPolicy reads the markdown half of the tenant's envelope.
//
// A missing row means 'off', for the same reason procurement's missing row
// means 'paused': the absence of an envelope must not be indistinguishable
// from an envelope that permits everything. Forgetting to configure the agent
// has to look like the agent doing nothing.
func loadPolicy(ctx context.Context, tx pgx.Tx, tenantID int64) (Policy, error) {
	var p Policy
	err := tx.QueryRow(ctx, `
		SELECT markdown_mode, max_markdown_pct, markdown_monthly_budget,
		       min_history_days
		  FROM autopilot_policies WHERE tenant_id = $1`, tenantID,
	).Scan(&p.Mode, &p.MaxPct, &p.MonthlyBudget, &p.MinHistoryDays)

	if err == pgx.ErrNoRows {
		return Policy{Mode: ModeOff}, nil
	}
	if err != nil {
		return p, fmt.Errorf("load markdown policy: %w", err)
	}
	return p, nil
}

// lockBudget takes the month's row for the length of the pass.
//
// The same row the procurement agent locks, and deliberately so. Both agents
// want exactly this row locked for exactly this long; a second table would mean
// two locks, taken in an order that somebody eventually gets wrong in one of
// the two places.
func lockBudget(
	ctx context.Context, tx pgx.Tx, tenantID int64, period time.Time, fallback float64,
) (budget, committed float64, err error) {
	err = tx.QueryRow(ctx, `
		SELECT markdown_budget, markdown_committed
		  FROM autopilot_budget_periods
		 WHERE tenant_id = $1 AND period = $2
		   FOR UPDATE`, tenantID, period).Scan(&budget, &committed)

	if err == pgx.ErrNoRows {
		err = tx.QueryRow(ctx, `
			INSERT INTO autopilot_budget_periods (tenant_id, period, markdown_budget)
			VALUES ($1, $2, $3)
			ON CONFLICT (tenant_id, period) DO UPDATE
			   SET markdown_budget = EXCLUDED.markdown_budget
			RETURNING markdown_budget, markdown_committed`,
			tenantID, period, fallback).Scan(&budget, &committed)
	}
	if err != nil {
		return 0, 0, fmt.Errorf("lock markdown budget: %w", err)
	}

	// A month opened before the policy had a frame, or a frame raised
	// mid-month. The period row is the authority on what this month may spend,
	// so it is topped up to the policy — never lowered, because a discount
	// already advertised cannot be taken back by editing a number.
	if fallback > budget {
		if _, err := tx.Exec(ctx, `
			UPDATE autopilot_budget_periods
			   SET markdown_budget = $3, updated_at = now()
			 WHERE tenant_id = $1 AND period = $2`,
			tenantID, period, fallback); err != nil {
			return 0, 0, fmt.Errorf("raise markdown budget: %w", err)
		}
		budget = fallback
	}

	return budget, committed, nil
}

// expireStale closes decisions the calendar has overtaken.
//
// A markdown outliving its own reason is a permanent price cut nobody decided
// to make, and it would go on quietly costing margin long after the batch it
// was about had gone. Left as 'expired' rather than deleted: the month's
// spending is counted off these rows, and a deleted row is a discount the
// budget forgets it gave.
func expireStale(ctx context.Context, tx pgx.Tx, tenantID int64, asOf time.Time) (int, error) {
	tag, err := tx.Exec(ctx, `
		UPDATE markdowns
		   SET status = 'expired', updated_at = now()
		 WHERE tenant_id = $1
		   AND status IN ('shadow', 'active')
		   AND ends_on < $2::date`, tenantID, asOf)
	if err != nil {
		return 0, fmt.Errorf("expire markdowns: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

// carriedValue is what the month has already given away on batches this pass is
// not deciding about again.
//
// The frame is on the month, not on the pass, so a decision made on the 3rd
// still occupies room on the 27th. Batches in today's candidate set are
// excluded because they are about to be re-priced — counting the old percentage
// and then adding the new one would charge the budget twice for one bottle.
func carriedValue(
	ctx context.Context, tx pgx.Tx, tenantID int64, period time.Time, deciding []int64,
) (float64, error) {
	var total float64
	err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(p.price * b.qty_on_hand * m.discount_pct / 100.0), 0)
		  FROM markdowns m
		  JOIN products p          ON p.id = m.product_id
		  JOIN inventory_batches b ON b.id = m.batch_id
		 WHERE m.tenant_id = $1
		   AND m.status <> 'cancelled'
		   AND m.starts_on >= $2::date
		   AND m.starts_on <  ($2::date + INTERVAL '1 month')
		   AND NOT (m.batch_id = ANY($3::bigint[]))`,
		tenantID, period, deciding).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("carried markdown value: %w", err)
	}
	return total, nil
}

// writeDecision creates or moves the markdown on one batch.
//
// Keyed on the batch, which is what makes a daily pass idempotent: the same
// surplus is still a surplus tomorrow, and the second run has to move the
// existing decision rather than stack a second discount on top of it. Only the
// percentage, the window and the passport move — created_at stays, because the
// answer to "с какого дня оно дешевле" is the day the agent first said so.
func writeDecision(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, d Decision, status string, asOf time.Time,
) (int64, error) {
	reason, err := json.Marshal(d.Passport)
	if err != nil {
		return 0, err
	}

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO markdowns
		    (tenant_id, batch_id, product_id, discount_pct, status,
		     starts_on, ends_on, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (batch_id) DO UPDATE
		   SET discount_pct = EXCLUDED.discount_pct,
		       status       = EXCLUDED.status,
		       ends_on      = EXCLUDED.ends_on,
		       reason       = EXCLUDED.reason,
		       updated_at   = now()
		RETURNING id`,
		tenantID, d.Risk.BatchID, d.Risk.ProductID, d.DiscountPct, status,
		asOf, d.Risk.ExpiryDate, string(reason)).Scan(&id)
	if err != nil {
		return 0, fmt.Errorf("write markdown: %w", err)
	}
	return id, nil
}

// commitBudget recomputes the month's markdown spending from the decisions
// themselves.
//
// Set rather than incremented, and that is the one place this ledger differs
// from the purchasing one beside it. A purchase commitment is a flow: money
// promised to a supplier accumulates and never comes back. A markdown is a
// level: the same batch is re-evaluated every day, and adding today's decision
// to yesterday's would report a month of discount on a single bottle.
func commitBudget(ctx context.Context, tx pgx.Tx, tenantID int64, period time.Time) (float64, error) {
	var total float64
	err := tx.QueryRow(ctx, `
		UPDATE autopilot_budget_periods
		   SET markdown_committed = (
		           SELECT COALESCE(SUM(p.price * b.qty_on_hand * m.discount_pct / 100.0), 0)
		             FROM markdowns m
		             JOIN products p          ON p.id = m.product_id
		             JOIN inventory_batches b ON b.id = m.batch_id
		            WHERE m.tenant_id = $1
		              AND m.status <> 'cancelled'
		              AND m.starts_on >= $2::date
		              AND m.starts_on <  ($2::date + INTERVAL '1 month')
		       ),
		       updated_at = now()
		 WHERE tenant_id = $1 AND period = $2
		RETURNING markdown_committed`, tenantID, period).Scan(&total)
	if err != nil {
		return 0, fmt.Errorf("commit markdown budget: %w", err)
	}
	return total, nil
}

// queueAlert tells the people who watch this shop that the agent stopped.
//
// The brake firing is the one markdown event that cannot wait for the morning
// digest: the frame is exhausted, stock is still going off, and every day
// nobody raises it or clears it is a day of write-offs the agent already
// predicted. Same recipients as the digest, same idempotency discipline — once
// per day, however many times the worker ticks.
func queueAlert(
	ctx context.Context, tx pgx.Tx, tenantID int64, asOf time.Time, subject, body string,
) error {
	rows, err := tx.Query(ctx,
		`SELECT telegram_chat_id FROM telegram_links WHERE tenant_id = $1 AND is_active`,
		tenantID)
	if err != nil {
		return err
	}

	var chats []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		chats = append(chats, id)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, chat := range chats {
		key := fmt.Sprintf("markdown-brake:%s:%d", asOf.Format("2006-01-02"), chat)
		if _, err := tx.Exec(ctx, `
			INSERT INTO outbox (tenant_id, channel, recipient, kind, subject, body, idempotency_key)
			VALUES ($1, 'telegram', $2, 'alert', $3, $4, $5)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			tenantID, fmt.Sprint(chat), subject, body, key); err != nil {
			return fmt.Errorf("queue markdown alert: %w", err)
		}
	}
	return nil
}

// logDecision appends to the shared audit trail.
//
// Deliberately the same table and the same shape as the procurement agent's:
// the founder asking "что автопилот делал вчера" means both agents, and a
// second log would make that question a union. Partition creation is repeated
// here rather than assumed, because on the first day of a month this pass may
// well be the first writer.
func logDecision(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, kind, rule, subjectType string, subjectID int64,
	summary string, detail map[string]any,
) error {
	payload := "{}"
	if detail != nil {
		b, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		payload = string(b)
	}

	if _, err := tx.Exec(ctx,
		`SELECT ensure_decision_log_partitions(CURRENT_DATE, CURRENT_DATE)`); err != nil {
		return fmt.Errorf("ensure log partition: %w", err)
	}

	var st, sid any
	if subjectType != "" {
		st, sid = subjectType, subjectID
	}

	// NULL rather than "" for an unnamed rule: the report groups on
	// COALESCE(rule, kind), and an empty string defeats the fallback.
	var r any
	if rule != "" {
		r = rule
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO decision_log
		    (tenant_id, kind, actor, rule, subject_type, subject_id, summary, detail)
		VALUES ($1, $2, 'autopilot', $3, $4, $5, $6, $7)`,
		tenantID, kind, r, st, sid, summary, payload); err != nil {
		return fmt.Errorf("log decision: %w", err)
	}
	return nil
}
