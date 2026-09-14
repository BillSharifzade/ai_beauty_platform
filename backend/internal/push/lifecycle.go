package push

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// A push for a product that is about to run out.
//
// The same shape as the repeat-purchase push, and it replaces it for the
// products the lifecycle table knows about: the table has read the same
// receipts plus the shop's own numbers and the person's own answers, and
// two loops disagreeing about whether a thing is due is what this one
// exists to end. Once per person per day, claimed in push_deliveries.
type LifecycleDue struct {
	pool   *pgxpool.Pool
	log    *zap.Logger
	sender *Sender
	loc    *time.Location
}

func NewLifecycleDue(pool *pgxpool.Pool, log *zap.Logger, sender *Sender) *LifecycleDue {
	loc, err := time.LoadLocation("Asia/Dushanbe")
	if err != nil {
		loc = time.UTC
	}
	return &LifecycleDue{pool: pool, log: log, sender: sender, loc: loc}
}

func (l *LifecycleDue) Run(ctx context.Context, every time.Duration) {
	if l.sender == nil || !l.sender.Enabled() {
		l.log.Info("lifecycle push: no VAPID keys, loop idle")
		return
	}
	t := time.NewTicker(every)
	defer t.Stop()
	l.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			l.tick(ctx)
		}
	}
}

func (l *LifecycleDue) tick(ctx context.Context) {
	now := time.Now().In(l.loc)
	if now.Hour() < repeatFromHour || now.Hour() >= repeatToHour {
		return
	}
	rows, err := l.pool.Query(ctx, `
		SELECT DISTINCT ON (lc.user_id) lc.user_id, lc.id, p.name, COALESCE(p.brand, ''), lc.status, lc.ends_on
		  FROM product_lifecycles lc
		  JOIN products p ON p.id = lc.product_id
		 WHERE lc.status IN ('ending', 'expired') AND lc.answer IS NULL
		   AND EXISTS (SELECT 1 FROM push_subscriptions ps WHERE ps.user_id = lc.user_id)
		 ORDER BY lc.user_id, (lc.status = 'expired') DESC, lc.ends_on`)
	if err != nil {
		l.log.Warn("lifecycle push: read", zap.Error(err))
		return
	}
	type due struct {
		userID, id int64
		name, brand string
		status      string
		endsOn      time.Time
	}
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.userID, &d.id, &d.name, &d.brand, &d.status, &d.endsOn); err != nil {
			rows.Close()
			return
		}
		all = append(all, d)
	}
	rows.Close()

	y, m, d := now.Date()
	slot := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	for _, x := range all {
		var claimed bool
		if err := l.pool.QueryRow(ctx, `
			INSERT INTO push_deliveries (user_id, kind, slot_at)
			VALUES ($1, 'lifecycle', $2)
			ON CONFLICT (user_id, kind, slot_at) DO NOTHING
			RETURNING true`, x.userID, slot).Scan(&claimed); err != nil {
			continue
		}
		title := x.name
		if x.brand != "" && !containsFold(x.name, x.brand) {
			title = x.brand + " " + x.name
		}
		head, text := "Похоже, заканчивается", fmt.Sprintf("%s: хватит примерно до %s. Отложить такой же?", title, x.endsOn.Format("02.01"))
		if x.status == "expired" {
			head, text = "Срок годности вышел", fmt.Sprintf("%s: пора заменить.", title)
		}
		body, _ := json.Marshal(Payload{Title: head, Body: text, URL: fmt.Sprintf("/app?lifecycle=%d", x.id), Tag: "lifecycle"})
		if _, err := (&Reminders{pool: l.pool, log: l.log, sender: l.sender}).SendToUser(ctx, x.userID, body); err != nil {
			l.log.Warn("lifecycle push: send", zap.Int64("user", x.userID), zap.Error(err))
		}
	}
}
