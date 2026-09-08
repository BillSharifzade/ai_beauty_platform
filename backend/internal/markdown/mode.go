package markdown

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ModeChange is what flipping the switch actually did.
type ModeChange struct {
	From string
	To   string

	// Decisions whose status moved with the mode. A mode change that touched
	// nothing and one that repriced two hundred shelf labels are the same
	// click and must not be the same line on screen.
	Affected int
}

// ValidMode reports whether a string is one of the three the envelope knows.
func ValidMode(mode string) bool {
	return mode == ModeOff || mode == ModeShadow || mode == ModeActive
}

// ModeText is the mode in the words a shop owner uses.
var ModeText = map[string]string{
	ModeOff:    "выключено — автопилот не смотрит на сроки",
	ModeShadow: "теневой режим — автопилот только предлагает, ценники не меняются",
	ModeActive: "боевой режим — скидка видна покупателю",
}

// SetMode changes the mode and brings the existing decisions in line with it.
//
// The second half is the point. Without it the switch would be a promise about
// the future only: turning the agent on would leave a fortnight of shadow
// decisions sitting unpriced until the next pass, and turning it off would
// leave live discounts on the shelf with nothing deciding them any more. A
// person clicking "включить" means the discounts they are looking at, and the
// switch has to mean that too.
//
// Rows whose date has already passed are left alone in both directions: they
// are history, and history does not change when a setting does.
func SetMode(ctx context.Context, pool *pgxpool.Pool, tenantID int64, mode string) (*ModeChange, error) {
	if !ValidMode(mode) {
		return nil, fmt.Errorf("unknown markdown mode %q", mode)
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	change := &ModeChange{To: mode}

	// The previous mode is read before it is overwritten rather than out of the
	// UPDATE's RETURNING: a subquery there runs against the statement's own
	// snapshot and would report the value the row is about to lose, which is
	// right by accident and unreadable on purpose.
	if err := tx.QueryRow(ctx,
		`SELECT markdown_mode FROM autopilot_policies WHERE tenant_id = $1 FOR UPDATE`,
		tenantID).Scan(&change.From); err != nil {
		// A tenant whose envelope was never written still has to be switchable
		// — the first thing an owner does is turn something on.
		change.From = ModeShadow
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO autopilot_policies (tenant_id, markdown_mode)
		VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE
		   SET markdown_mode = EXCLUDED.markdown_mode, updated_at = now()`,
		tenantID, mode); err != nil {
		return nil, fmt.Errorf("set markdown mode: %w", err)
	}

	// Live decisions follow the switch. Rows whose date has already passed are
	// left alone in both directions: they are history, and history does not
	// change when a setting does.
	var tag pgconn.CommandTag
	switch mode {
	case ModeOff:
		// Cancelled rather than shadowed: switching the feature off is not
		// "keep deciding quietly", it is "stop". The rows stay, so the month's
		// frame still remembers what was given away.
		tag, err = tx.Exec(ctx, `
			UPDATE markdowns SET status = 'cancelled', updated_at = now()
			 WHERE tenant_id = $1 AND status IN ('shadow', 'active')
			   AND ends_on >= CURRENT_DATE`, tenantID)
	case ModeActive:
		tag, err = tx.Exec(ctx, `
			UPDATE markdowns SET status = 'active', updated_at = now()
			 WHERE tenant_id = $1 AND status = 'shadow'
			   AND ends_on >= CURRENT_DATE`, tenantID)
	case ModeShadow:
		tag, err = tx.Exec(ctx, `
			UPDATE markdowns SET status = 'shadow', updated_at = now()
			 WHERE tenant_id = $1 AND status = 'active'
			   AND ends_on >= CURRENT_DATE`, tenantID)
	}
	if err != nil {
		return nil, fmt.Errorf("move markdowns: %w", err)
	}
	change.Affected = int(tag.RowsAffected())

	if err := logDecision(ctx, tx, tenantID, "policy_change", "markdown_mode", "", 0,
		fmt.Sprintf("режим уценки: %s → %s, затронуто решений: %d",
			change.From, mode, change.Affected),
		map[string]any{
			"from": change.From, "to": mode, "affected": change.Affected,
		}); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return change, nil
}
