// Package outbox delivers everything the system says to the outside world.
//
// Nothing sends directly. A purchase order that is marked sent by the same
// transaction that calls an SMTP server has two failure modes and both cost
// money: the mail goes out and the transaction rolls back, so the shop is
// billed for stock it has no record of ordering; or the transaction commits
// and the mail fails, so the shelf stays empty while the record says otherwise.
//
// Writing the intent alongside the decision, in one transaction, and
// delivering it from a separate loop removes the choice. The cost is that
// delivery is eventually-consistent, which for a purchase order with a
// two-week lead time is not a cost at all.
package outbox

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Channel delivers one message. Implemented per transport.
type Channel interface {
	Name() string
	Deliver(ctx context.Context, m *Message) error
}

// Message is one queued delivery.
type Message struct {
	ID        int64
	TenantID  int64
	Channel   string
	Recipient string
	Kind      string
	Subject   string
	Body      string
	Payload   []byte
	Attempts  int
}

// Dispatcher drains the queue.
type Dispatcher struct {
	pool     *pgxpool.Pool
	log      *zap.Logger
	channels map[string]Channel

	// maxAttempts before a message is parked as dead.
	//
	// Six, with the backoff below, spans about two hours. Past that the
	// failure is not transient — a wrong address, a supplier who has changed
	// their mail server — and retrying forever turns one broken row into a
	// permanent background of errors that hides the next real one.
	maxAttempts int
}

func New(pool *pgxpool.Pool, log *zap.Logger, channels ...Channel) *Dispatcher {
	m := make(map[string]Channel, len(channels))
	for _, c := range channels {
		m[c.Name()] = c
	}
	return &Dispatcher{pool: pool, log: log, channels: m, maxAttempts: 6}
}

// Run drains the queue on a tick until the context is cancelled.
func (d *Dispatcher) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if n, err := d.Drain(ctx, 50); err != nil {
				d.log.Warn("outbox drain failed", zap.Error(err))
			} else if n > 0 {
				d.log.Info("outbox delivered", zap.Int("count", n))
			}
		}
	}
}

// Drain sends up to limit due messages.
//
// Each message is claimed with a status flip before delivery, so a second
// dispatcher — or a restart mid-send — cannot pick up the same row. The claim
// is what makes running more than one instance safe; without it, two workers
// send the same supplier the same order and the shop pays twice.
func (d *Dispatcher) Drain(ctx context.Context, limit int) (int, error) {
	rows, err := d.pool.Query(ctx, `
		UPDATE outbox
		   SET status = 'sending', attempts = attempts + 1
		 WHERE id IN (
		     SELECT id FROM outbox
		      WHERE status IN ('pending', 'failed')
		        AND next_attempt_at <= now()
		      ORDER BY next_attempt_at
		      LIMIT $1
		      FOR UPDATE SKIP LOCKED
		 )
		 RETURNING id, tenant_id, channel, recipient, kind, subject, body, payload, attempts`,
		limit)
	if err != nil {
		return 0, fmt.Errorf("claim: %w", err)
	}

	var batch []Message
	for rows.Next() {
		var m Message
		if err := rows.Scan(&m.ID, &m.TenantID, &m.Channel, &m.Recipient,
			&m.Kind, &m.Subject, &m.Body, &m.Payload, &m.Attempts); err != nil {
			rows.Close()
			return 0, err
		}
		batch = append(batch, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	sent := 0
	for i := range batch {
		m := &batch[i]

		ch, ok := d.channels[m.Channel]
		if !ok {
			// An unconfigured channel is a configuration problem, not a
			// transient one, so it is parked immediately rather than retried
			// five more times to reach the same conclusion.
			if err := d.park(ctx, m, fmt.Sprintf("канал %q не настроен", m.Channel)); err != nil {
				return sent, err
			}
			continue
		}

		if err := ch.Deliver(ctx, m); err != nil {
			if err := d.fail(ctx, m, err); err != nil {
				return sent, err
			}
			continue
		}

		if _, err := d.pool.Exec(ctx,
			`UPDATE outbox SET status = 'sent', sent_at = now(), last_error = NULL WHERE id = $1`,
			m.ID); err != nil {
			return sent, err
		}

		// The order follows the message. Marking a purchase order sent before
		// the message actually leaves would be the same lie the outbox exists
		// to prevent, one layer up.
		if m.Kind == "purchase_order" {
			if err := d.markOrderSent(ctx, m); err != nil {
				d.log.Warn("could not mark order sent", zap.Error(err))
			}
		}

		sent++
	}

	return sent, nil
}

func (d *Dispatcher) fail(ctx context.Context, m *Message, cause error) error {
	if m.Attempts >= d.maxAttempts {
		return d.park(ctx, m, cause.Error())
	}

	// Exponential backoff, stored rather than held in memory: a restart must
	// not reset every failing message to "retry immediately" and hammer a
	// supplier's mail server at the exact moment it is already struggling.
	delay := time.Duration(1<<uint(m.Attempts)) * 30 * time.Second

	_, err := d.pool.Exec(ctx, `
		UPDATE outbox
		   SET status = 'failed', last_error = $2, next_attempt_at = now() + $3::interval
		 WHERE id = $1`, m.ID, cause.Error(), delay.String())
	return err
}

func (d *Dispatcher) park(ctx context.Context, m *Message, reason string) error {
	d.log.Warn("outbox message parked",
		zap.Int64("id", m.ID), zap.String("kind", m.Kind), zap.String("reason", reason))

	_, err := d.pool.Exec(ctx,
		`UPDATE outbox SET status = 'dead', last_error = $2 WHERE id = $1`, m.ID, reason)
	return err
}

func (d *Dispatcher) markOrderSent(ctx context.Context, m *Message) error {
	var payload struct {
		OrderID int64 `json:"order_id"`
	}
	if err := json.Unmarshal(m.Payload, &payload); err != nil || payload.OrderID == 0 {
		return nil
	}

	_, err := d.pool.Exec(ctx,
		`UPDATE purchase_orders SET status = 'sent', sent_at = now()
		  WHERE id = $1 AND status = 'approved'`, payload.OrderID)
	return err
}

// Enqueue adds a message. Safe to call twice with the same key.
//
// The idempotency key is what makes a worker that ticks every minute safe: the
// same shortage is still a shortage on the next tick, and without this the
// same order reaches the supplier repeatedly.
func Enqueue(ctx context.Context, q Execer, m Message, key string) error {
	payload := m.Payload
	if payload == nil {
		payload = []byte("{}")
	}

	_, err := q.Exec(ctx, `
		INSERT INTO outbox (tenant_id, channel, recipient, kind, subject, body, payload, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
		m.TenantID, m.Channel, m.Recipient, m.Kind, m.Subject, m.Body, string(payload), key)
	return err
}

// Execer is satisfied by both a pool and a transaction, so a caller can
// enqueue inside the same transaction that made the decision — which is the
// entire point of the pattern.
type Execer interface {
	Exec(ctx context.Context, sql string, args ...any) (commandTag, error)
}

type commandTag = interface{ RowsAffected() int64 }

// TelegramChannel delivers through the bot.
type TelegramChannel struct {
	Sender func(ctx context.Context, chatID int64, text string) error
}

func (t *TelegramChannel) Name() string { return "telegram" }

func (t *TelegramChannel) Deliver(ctx context.Context, m *Message) error {
	chatID, err := strconv.ParseInt(m.Recipient, 10, 64)
	if err != nil {
		return fmt.Errorf("получатель %q не похож на chat id", m.Recipient)
	}

	text := m.Body
	if m.Subject != "" {
		text = m.Subject + "\n\n" + m.Body
	}
	return t.Sender(ctx, chatID, text)
}

// LogChannel writes instead of sending.
//
// The default for email until real credentials exist. It is not a stub to be
// replaced and forgotten: during the shadow period there is deliberately
// nothing to send, and a channel that loudly records what it would have sent
// is more useful than one that fails because SMTP is unconfigured.
type LogChannel struct {
	Log   *zap.Logger
	Label string
}

func (l *LogChannel) Name() string { return l.Label }

func (l *LogChannel) Deliver(_ context.Context, m *Message) error {
	l.Log.Info("outbox message (not actually sent)",
		zap.String("channel", l.Label),
		zap.String("to", m.Recipient),
		zap.String("kind", m.Kind),
		zap.String("subject", m.Subject),
		zap.Int("body_bytes", len(m.Body)))
	return nil
}
