package push

import (
	"context"
	"fmt"
	"time"

	json "encoding/json/v2"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// PriceAlerts fires «подешевело» when a watched product's price drops below
// what it was when the person asked. One notification per alert; the push
// goes only to people with a subscription, the notification row to everyone.
type PriceAlerts struct {
	pool   *pgxpool.Pool
	log    *zap.Logger
	sender *Sender
}

func NewPriceAlerts(pool *pgxpool.Pool, log *zap.Logger, sender *Sender) *PriceAlerts {
	return &PriceAlerts{pool: pool, log: log, sender: sender}
}

func (p *PriceAlerts) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	p.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			p.tick(ctx)
		}
	}
}

func (p *PriceAlerts) tick(ctx context.Context) {
	rows, err := p.pool.Query(ctx, `
		SELECT a.id, a.user_id, a.product_id, p.name, a.price_at, p.price
		  FROM product_alerts a JOIN products p ON p.id = a.product_id
		 WHERE a.fired_at IS NULL AND p.deleted_at IS NULL AND p.price < a.price_at`)
	if err != nil {
		p.log.Warn("price alerts: read", zap.Error(err))
		return
	}
	type hit struct {
		id, userID, productID int64
		name                  string
		was, now              float64
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.id, &h.userID, &h.productID, &h.name, &h.was, &h.now); err != nil {
			rows.Close()
			return
		}
		hits = append(hits, h)
	}
	rows.Close()
	for _, h := range hits {
		tag, err := p.pool.Exec(ctx, `UPDATE product_alerts SET fired_at = now() WHERE id = $1 AND fired_at IS NULL`, h.id)
		if err != nil || tag.RowsAffected() == 0 {
			continue
		}
		title := "Подешевело"
		text := fmt.Sprintf("%s: было %.0f с., стало %.0f с.", h.name, h.was, h.now)
		payload, _ := json.Marshal(map[string]any{"product_id": h.productID, "was": h.was, "now": h.now})
		_, _ = p.pool.Exec(ctx, `INSERT INTO notifications (user_id, kind, title, body, payload) VALUES ($1, 'price', $2, $3, $4)`, h.userID, title, text, payload)
		if p.sender != nil && p.sender.Enabled() {
			body, _ := json.Marshal(Payload{Title: title, Body: text, URL: fmt.Sprintf("/app?product=%d", h.productID), Tag: "price"})
			if _, err := (&Reminders{pool: p.pool, log: p.log, sender: p.sender}).SendToUser(ctx, h.userID, body); err != nil {
				p.log.Warn("price alert: send", zap.Int64("user", h.userID), zap.Error(err))
			}
		}
	}
}
