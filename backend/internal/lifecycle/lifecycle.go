// Package lifecycle predicts when a product a person bought runs out or goes
// off, and turns the prediction into a question the app asks at the right
// moment: «похоже, закончился — отложить такой же?».
//
// Three numbers decide a date, in order of how much they know about this
// person: their own interval between purchases of the product when there
// are enough of them (the repeat engine's median), the number the shop put
// on the product, the default for the card's step. The shop's own two
// numbers — usage and shelf life — are editable per product, and a person's
// answers («ещё есть», «уже закончился») move their own rate.
package lifecycle

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/brand"
)

// Window is how many days before a product runs out the question is asked.
const Window = 7

// personalMinPurchases is how many purchases of one product a person needs
// before their own interval outranks the shop's number.
const personalMinPurchases = 2

// personalMinConfidence is the repeat engine's floor for that interval.
const personalMinConfidence = 0.5

type Engine struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Engine { return &Engine{pool: pool} }

// Rebuild reads every purchase of the last year for every bound account and
// writes or refreshes its lifecycle row. Rows the person has answered keep
// their answer; a later purchase of the same product marks the earlier row
// replaced. Returns how many rows were written.
func (e *Engine) Rebuild(ctx context.Context) (int, error) {
	// One statement, four sources of truth joined: the purchases (till
	// receipts by customer_ref, online orders by ext_id), the person's own
	// interval (repeat_predictions), the product's numbers, the step's
	// defaults. Basis is decided in the same expression that picks the
	// number, so the two can never disagree.
	tag, err := e.pool.Exec(ctx, `
		WITH purchases AS (
		    SELECT u.id AS user_id, p.id AS product_id, p.ext_id, r.sold_at AS bought_at, l.qty
		      FROM users u
		      JOIN receipts r ON r.customer_ref = u.customer_ref
		      JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		      JOIN products p ON p.id = l.product_id AND p.deleted_at IS NULL
		     WHERE u.customer_ref IS NOT NULL
		       AND r.sold_at > now() - interval '365 days'
		    UNION ALL
		    SELECT u.id, p.id, p.ext_id, o.placed_at, 1
		      FROM users u
		      JOIN online_orders o ON o.customer_ref = u.customer_ref
		      JOIN products p ON p.ext_id = o.ext_id AND p.deleted_at IS NULL
		      JOIN sources s ON s.id = p.source AND s.code = COALESCE(o.source_code, $3)
		     WHERE u.customer_ref IS NOT NULL
		       AND o.status NOT IN ('cancelled', 'отменён', 'отменен')
		       AND o.placed_at > now() - interval '365 days'
		),
		latest AS (
		    SELECT DISTINCT ON (user_id, product_id) *
		      FROM purchases
		     ORDER BY user_id, product_id, bought_at DESC
		),
		rated AS (
		    SELECT l.*,
		           ur.usage_days AS own_usage,
		           rp.median_interval_days AS repeat_usage,
		           rp.purchases AS repeat_purchases,
		           rp.confidence AS repeat_confidence,
		           p.usage_days AS product_usage,
		           p.shelf_life_days AS product_shelf,
		           f.step,
		           COALESCE(d.usage_days, dd.usage_days) AS step_usage,
		           COALESCE(d.shelf_life_days, dd.shelf_life_days) AS step_shelf
		      FROM latest l
		      JOIN products p ON p.id = l.product_id
		      JOIN users u ON u.id = l.user_id
		      LEFT JOIN usage_rates ur ON ur.user_id = l.user_id AND ur.ext_id = l.ext_id
		      LEFT JOIN repeat_predictions rp ON rp.customer_ref = u.customer_ref AND rp.product_id = l.product_id
		      LEFT JOIN product_profiles f ON f.ext_id = l.ext_id
		      LEFT JOIN lifecycle_defaults d ON d.step = f.step
		      LEFT JOIN lifecycle_defaults dd ON dd.step = 'default'
		),
		decided AS (
		    SELECT user_id, product_id, ext_id, bought_at, qty,
		           CASE WHEN own_usage IS NOT NULL THEN own_usage
		                WHEN repeat_usage IS NOT NULL AND repeat_purchases >= $1 AND repeat_confidence >= $2 THEN repeat_usage
		                WHEN product_usage IS NOT NULL THEN product_usage
		                ELSE step_usage END AS usage_days,
		           CASE WHEN own_usage IS NOT NULL THEN 'personal'
		                WHEN repeat_usage IS NOT NULL AND repeat_purchases >= $1 AND repeat_confidence >= $2 THEN 'personal'
		                WHEN product_usage IS NOT NULL THEN 'product'
		                WHEN step IS NOT NULL THEN 'step'
		                ELSE 'default' END AS basis,
		           COALESCE(product_shelf, step_shelf) AS shelf_life_days
		      FROM rated
		)
		INSERT INTO product_lifecycles
		    (user_id, product_id, ext_id, bought_at, qty, usage_days, shelf_life_days, basis, ends_on, expires_on, status)
		SELECT user_id, product_id, ext_id, bought_at, qty, usage_days, shelf_life_days, basis,
		       (bought_at + (usage_days * qty) * interval '1 day')::date,
		       (bought_at + shelf_life_days * interval '1 day')::date,
		       'active'
		  FROM decided
		ON CONFLICT (user_id, product_id, bought_at) DO UPDATE SET
		    usage_days = EXCLUDED.usage_days,
		    shelf_life_days = EXCLUDED.shelf_life_days,
		    basis = EXCLUDED.basis,
		    ends_on = CASE WHEN product_lifecycles.answer IS NULL THEN EXCLUDED.ends_on ELSE product_lifecycles.ends_on END,
		    expires_on = EXCLUDED.expires_on,
		    updated_at = now()`, personalMinPurchases, personalMinConfidence, brand.OnlineSource)
	if err != nil {
		return 0, fmt.Errorf("rebuild lifecycles: %w", err)
	}
	written := int(tag.RowsAffected())

	// An earlier purchase of a product the person has since bought again
	// is answered by the purchase itself.
	if _, err := e.pool.Exec(ctx, `
		UPDATE product_lifecycles a
		   SET status = 'replaced', updated_at = now()
		 WHERE a.status IN ('active', 'ending', 'expired')
		   AND EXISTS (SELECT 1 FROM product_lifecycles b
		                WHERE b.user_id = a.user_id AND b.product_id = a.product_id AND b.bought_at > a.bought_at)`); err != nil {
		return written, fmt.Errorf("supersede lifecycles: %w", err)
	}

	// The window: what runs out within it or has gone off.
	if _, err := e.pool.Exec(ctx, `
		UPDATE product_lifecycles
		   SET status = CASE WHEN expires_on <= CURRENT_DATE THEN 'expired' ELSE 'ending' END,
		       updated_at = now()
		 WHERE status IN ('active', 'ending')
		   AND (ends_on <= CURRENT_DATE + $1::int OR expires_on <= CURRENT_DATE)`, Window); err != nil {
		return written, fmt.Errorf("window lifecycles: %w", err)
	}
	return written, nil
}

// Due is one product a person should be asked about.
type Due struct {
	ID         int64     `json:"id"`
	ProductID  int64     `json:"product_id"`
	ExtID      string    `json:"ext_id"`
	Name       string    `json:"name"`
	Brand      string    `json:"brand,omitempty"`
	ImageURL   string    `json:"image_url,omitempty"`
	Price      float64   `json:"price"`
	InStock    bool      `json:"in_stock"`
	BoughtAt   time.Time `json:"bought_at"`
	EndsOn     string    `json:"ends_on"`
	ExpiresOn  string    `json:"expires_on"`
	Status     string    `json:"status"`
	Basis      string    `json:"basis"`
	UsageDays  int       `json:"usage_days"`
	DaysLeft   int       `json:"days_left"`
	Step       string    `json:"step,omitempty"`
	StepRU     string    `json:"step_ru,omitempty"`
	ShelfSaid  string    `json:"shelf_said,omitempty"`
}

// DueFor lists what to ask this person about now: ending or expired, not
// yet answered, newest first, in-stock products first so «отложить такой
// же» has something to put in the basket.
func (e *Engine) DueFor(ctx context.Context, userID int64) ([]Due, error) {
	rows, err := e.pool.Query(ctx, `
		SELECT lc.id, lc.product_id, lc.ext_id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''),
		       p.price::float8, p.stock > 0, lc.bought_at, lc.ends_on, lc.expires_on, lc.status, lc.basis,
		       lc.usage_days, (lc.ends_on - CURRENT_DATE), COALESCE(f.step, '')
		  FROM product_lifecycles lc
		  JOIN products p ON p.id = lc.product_id
		  LEFT JOIN product_profiles f ON f.ext_id = lc.ext_id
		 WHERE lc.user_id = $1
		   AND lc.status IN ('ending', 'expired')
		   AND lc.answer IS NULL
		 ORDER BY (lc.status = 'expired') DESC, p.stock > 0 DESC, lc.ends_on
		 LIMIT 12`, userID)
	if err != nil {
		return nil, fmt.Errorf("due lifecycles: %w", err)
	}
	defer rows.Close()
	var out []Due
	for rows.Next() {
		var d Due
		var ends, expires time.Time
		if err := rows.Scan(&d.ID, &d.ProductID, &d.ExtID, &d.Name, &d.Brand, &d.ImageURL, &d.Price, &d.InStock,
			&d.BoughtAt, &ends, &expires, &d.Status, &d.Basis, &d.UsageDays, &d.DaysLeft, &d.Step); err != nil {
			return nil, err
		}
		d.EndsOn = ends.Format("2006-01-02")
		d.ExpiresOn = expires.Format("2006-01-02")
		out = append(out, d)
	}
	return out, rows.Err()
}

// Answer records what the person said and moves their own rate.
//
//   - ended: the product is gone — earlier than predicted if the prediction
//     is still ahead, and the personal rate learns that; the caller puts
//     the product in a basket;
//   - still: it is still there — the date moves two weeks and the rate
//     learns the other way;
//   - never: do not ask about this product again.
func (e *Engine) Answer(ctx context.Context, userID, id int64, answer string) (*Due, error) {
	var d Due
	var ends time.Time
	err := e.pool.QueryRow(ctx, `
		SELECT lc.id, lc.product_id, lc.ext_id, p.name, lc.bought_at, lc.ends_on, lc.usage_days, lc.qty
		  FROM product_lifecycles lc JOIN products p ON p.id = lc.product_id
		 WHERE lc.id = $1 AND lc.user_id = $2`, id, userID).Scan(
		&d.ID, &d.ProductID, &d.ExtID, &d.Name, &d.BoughtAt, &ends, &d.UsageDays, new(int))
	if err != nil {
		return nil, fmt.Errorf("lifecycle %d: %w", id, err)
	}

	elapsed := int(time.Since(d.BoughtAt).Hours() / 24)
	if elapsed < 1 {
		elapsed = 1
	}
	switch answer {
	case "ended":
		// Learn: the true usage was the elapsed time (capped to the
		// prediction when the answer comes after it — «yes, it ended» a
		// month after the date says nothing about the rate).
		observed := elapsed
		if observed > d.UsageDays {
			observed = d.UsageDays
		}
		if err := e.learn(ctx, userID, d.ExtID, observed); err != nil {
			return nil, err
		}
		if _, err := e.pool.Exec(ctx, `
			UPDATE product_lifecycles SET status = 'ended', answer = 'ended', answered_at = now(), updated_at = now()
			 WHERE id = $1`, id); err != nil {
			return nil, err
		}
	case "still":
		// Still there past the prediction: the rate is slower than thought.
		observed := elapsed + 14
		if err := e.learn(ctx, userID, d.ExtID, observed); err != nil {
			return nil, err
		}
		if _, err := e.pool.Exec(ctx, `
			UPDATE product_lifecycles
			   SET status = 'active', answer = NULL, answered_at = now(),
			       ends_on = CURRENT_DATE + 14, usage_days = $2, updated_at = now()
			 WHERE id = $1`, id, observed); err != nil {
			return nil, err
		}
	case "never":
		if _, err := e.pool.Exec(ctx, `
			UPDATE product_lifecycles SET status = 'dismissed', answer = 'never', answered_at = now(), updated_at = now()
			 WHERE id = $1`, id); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("unknown answer %q", answer)
	}
	d.EndsOn = ends.Format("2006-01-02")
	return &d, nil
}

// learn moves the person's own rate for a product towards an observation,
// exponentially: the first answer is the rate, every later one moves it a
// third of the way.
func (e *Engine) learn(ctx context.Context, userID int64, extID string, observed int) error {
	if observed < 1 {
		observed = 1
	}
	_, err := e.pool.Exec(ctx, `
		INSERT INTO usage_rates (user_id, ext_id, usage_days, samples)
		VALUES ($1, $2, $3, 1)
		ON CONFLICT (user_id, ext_id) DO UPDATE SET
		    usage_days = GREATEST(1, round(usage_rates.usage_days + ($3 - usage_rates.usage_days) / 3.0)),
		    samples = usage_rates.samples + 1,
		    updated_at = now()`, userID, extID, observed)
	if err != nil {
		return fmt.Errorf("learn usage: %w", err)
	}
	return nil
}

// Default is one row of the step defaults table.
type Default struct {
	Step          string `json:"step"`
	StepRU        string `json:"step_ru,omitempty"`
	UsageDays     int    `json:"usage_days"`
	ShelfLifeDays int    `json:"shelf_life_days"`
}

func (e *Engine) Defaults(ctx context.Context) ([]Default, error) {
	rows, err := e.pool.Query(ctx, `SELECT step, usage_days, shelf_life_days FROM lifecycle_defaults ORDER BY step`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Default
	for rows.Next() {
		var d Default
		if err := rows.Scan(&d.Step, &d.UsageDays, &d.ShelfLifeDays); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (e *Engine) SetDefault(ctx context.Context, d Default) error {
	if d.UsageDays <= 0 || d.ShelfLifeDays <= 0 {
		return fmt.Errorf("сроки должны быть больше нуля")
	}
	_, err := e.pool.Exec(ctx, `
		INSERT INTO lifecycle_defaults (step, usage_days, shelf_life_days) VALUES ($1, $2, $3)
		ON CONFLICT (step) DO UPDATE SET usage_days = $2, shelf_life_days = $3, updated_at = now()`,
		d.Step, d.UsageDays, d.ShelfLifeDays)
	return err
}

// SetProduct writes the shop's own numbers on a product; zero clears one.
func (e *Engine) SetProduct(ctx context.Context, productID int64, usageDays, shelfLifeDays int) error {
	var usage, shelf any
	if usageDays > 0 {
		usage = usageDays
	}
	if shelfLifeDays > 0 {
		shelf = shelfLifeDays
	}
	// Every store's row of the same good, so the number is the good's.
	_, err := e.pool.Exec(ctx, `
		UPDATE products SET usage_days = $2, shelf_life_days = $3
		 WHERE ext_id = (SELECT ext_id FROM products WHERE id = $1)`, productID, usage, shelf)
	return err
}
