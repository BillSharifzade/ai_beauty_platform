package push

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"beauty-ai/internal/repeat"
)

// RepeatDue is the one push that comes from the receipts rather than from
// the reminder settings: «судя по чекам, подходит срок».
//
// Rationed harder than the care reminders, because it is the assistant
// speaking first about buying something: one notification a day at most,
// only in daytime, only for a product the shop can actually sell today, and
// only the single most confident line when several are due. The chat still
// does its own, richer nudge when it is opened; this is the tap on the
// shoulder that brings the person there.
type RepeatDue struct {
	pool   *pgxpool.Pool
	log    *zap.Logger
	sender *Sender
	loc    *time.Location
}

func NewRepeatDue(pool *pgxpool.Pool, log *zap.Logger, sender *Sender) *RepeatDue {
	loc, err := time.LoadLocation("Asia/Dushanbe")
	if err != nil {
		loc = time.FixedZone("Dushanbe", 5*3600)
	}
	return &RepeatDue{pool: pool, log: log, sender: sender, loc: loc}
}

// Run ticks until the context ends. Every ten minutes is plenty: the window
// is hours wide and the deliveries table makes a second tick harmless.
func (r *RepeatDue) Run(ctx context.Context, every time.Duration) {
	if !r.sender.Enabled() {
		return
	}
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	r.tick(ctx)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			r.tick(ctx)
		}
	}
}

// The hours of the day the push may arrive, local to the shop. Not at night,
// and not first thing: a reminder to buy a face cream is not an alarm clock.
const (
	repeatFromHour = 10
	repeatToHour   = 20
	repeatGrace    = 3
)

func (r *RepeatDue) tick(ctx context.Context) {
	now := time.Now().In(r.loc)
	if now.Hour() < repeatFromHour || now.Hour() >= repeatToHour {
		return
	}

	// One row per person: the most confident due line for anyone who has a
	// browser subscribed and a till-roll identity. Same bar as the chat's own
	// reminder, so the two never disagree about whether something is due.
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT ON (u.id)
		       u.id, p.name, COALESCE(p.brand, ''), rp.median_interval_days
		  FROM users u
		  JOIN repeat_predictions rp ON rp.customer_ref = u.customer_ref
		  JOIN products p ON p.id = rp.product_id
		 WHERE u.customer_ref IS NOT NULL
		   AND EXISTS (SELECT 1 FROM push_subscriptions ps WHERE ps.user_id = u.id)
		   AND rp.confidence >= $1
		   AND rp.expected_on <= CURRENT_DATE + $2::int
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		 ORDER BY u.id, rp.confidence DESC, rp.expected_on`, repeat.NudgeConfidenceFloor, repeatGrace)
	if err != nil {
		r.log.Warn("repeat push: read", zap.Error(err))
		return
	}
	type due struct {
		userID int64
		name   string
		brand  string
		every  int
	}
	var all []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.userID, &d.name, &d.brand, &d.every); err != nil {
			rows.Close()
			r.log.Warn("repeat push: scan", zap.Error(err))
			return
		}
		all = append(all, d)
	}
	rows.Close()

	// Today's slot, one per person, claimed in the deliveries table before
	// anything is sent: a second worker or a restart cannot send it twice.
	y, m, d := now.Date()
	slot := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)

	for _, x := range all {
		var claimed bool
		if err := r.pool.QueryRow(ctx, `
			INSERT INTO push_deliveries (user_id, kind, slot_at)
			VALUES ($1, 'repeat', $2)
			ON CONFLICT (user_id, kind, slot_at) DO NOTHING
			RETURNING true`, x.userID, slot).Scan(&claimed); err != nil {
			continue
		}

		title := x.name
		if x.brand != "" && !containsFold(x.name, x.brand) {
			title = x.brand + " " + x.name
		}
		body, _ := json.Marshal(Payload{
			Title: "Судя по чекам, подходит срок",
			Body:  fmt.Sprintf("%s: вы берёте примерно раз в %s. Отложить такой же?", title, phraseWeeks(x.every)),
			URL:   "/app",
			Tag:   "repeat",
		})
		n, err := (&Reminders{pool: r.pool, log: r.log, sender: r.sender}).SendToUser(ctx, x.userID, body)
		if err != nil {
			r.log.Warn("repeat push: send", zap.Int64("user", x.userID), zap.Error(err))
		}
		r.log.Info("repeat push sent", zap.Int64("user", x.userID), zap.String("product", x.name), zap.Int("subscriptions", n))
	}
}

// phraseWeeks says a cadence the way a person would: days under a fortnight,
// weeks above it, because "раз в 47 дней" is arithmetic read aloud.
func phraseWeeks(days int) string {
	switch {
	case days <= 0:
		return "несколько недель"
	case days < 14:
		return fmt.Sprintf("%d %s", days, plural(days, "день", "дня", "дней"))
	default:
		w := (days + 3) / 7
		return fmt.Sprintf("%d %s", w, plural(w, "неделю", "недели", "недель"))
	}
}

func plural(n int, one, few, many string) string {
	n %= 100
	if n >= 11 && n <= 19 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

func containsFold(s, sub string) bool {
	if len(sub) == 0 {
		return true
	}
	ls, lsub := []rune(s), []rune(sub)
	for i := 0; i+len(lsub) <= len(ls); i++ {
		match := true
		for j := range lsub {
			a, b := ls[i+j], lsub[j]
			if a >= 'A' && a <= 'Z' {
				a += 'a' - 'A'
			}
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if a != b {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
