package push

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"
)

// Reminders is the loop that turns reminder settings into notifications.
//
// Every minute it reads who wants what and when, in their own time zone, and
// sends anything that is due. «Due» is a slot — the morning slot for today,
// the 14:00 SPF slot — and a slot is sent once, enforced by the deliveries
// table rather than by the loop remembering: a loop that remembers forgets
// on restart and sends the morning reminder twice.
type Reminders struct {
	pool   *pgxpool.Pool
	log    *zap.Logger
	sender *Sender
}

func NewReminders(pool *pgxpool.Pool, log *zap.Logger, sender *Sender) *Reminders {
	return &Reminders{pool: pool, log: log, sender: sender}
}

// Run ticks until the context ends.
func (r *Reminders) Run(ctx context.Context, every time.Duration) {
	if !r.sender.Enabled() {
		r.log.Info("push reminders disabled: no VAPID keys")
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

// Settings is one person's reminder preferences.
type Settings struct {
	UserID      int64
	Enabled     bool
	TZ          string
	MorningAt   string // "08:00"
	EveningAt   string // "21:00"
	SPFEnabled  bool
	SPFEveryMin int
	SPFFrom     string // "10:00"
	SPFTo       string // "18:00"
}

// Payload is what the service worker draws.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
	Tag   string `json:"tag"`
}

// dueWindow is how late a slot may still be sent. The loop runs every minute
// and a busy database may make it late; five minutes covers that without
// sending a morning reminder at lunch.
const dueWindow = 5 * time.Minute

func (r *Reminders) tick(ctx context.Context) {
	rows, err := r.pool.Query(ctx, `
		SELECT user_id, enabled, tz, to_char(morning_at, 'HH24:MI'), to_char(evening_at, 'HH24:MI'),
		       spf_enabled, spf_every_min, to_char(spf_from, 'HH24:MI'), to_char(spf_to, 'HH24:MI')
		  FROM reminder_settings
		 WHERE enabled
		   AND EXISTS (SELECT 1 FROM push_subscriptions ps WHERE ps.user_id = reminder_settings.user_id)`)
	if err != nil {
		r.log.Warn("reminders: read settings", zap.Error(err))
		return
	}
	var all []Settings
	for rows.Next() {
		var s Settings
		if err := rows.Scan(&s.UserID, &s.Enabled, &s.TZ, &s.MorningAt, &s.EveningAt,
			&s.SPFEnabled, &s.SPFEveryMin, &s.SPFFrom, &s.SPFTo); err != nil {
			rows.Close()
			r.log.Warn("reminders: scan", zap.Error(err))
			return
		}
		all = append(all, s)
	}
	rows.Close()

	now := time.Now()
	for _, s := range all {
		for _, due := range Due(s, now) {
			r.deliver(ctx, s.UserID, due)
		}
	}
}

// Slot is one reminder that is due: what kind, and the moment it was for.
type Slot struct {
	Kind string
	At   time.Time
}

// Due lists the slots that fall inside the window ending now.
func Due(s Settings, now time.Time) []Slot {
	loc, err := time.LoadLocation(s.TZ)
	if err != nil || s.TZ == "" {
		loc, _ = time.LoadLocation("Asia/Dushanbe")
	}
	local := now.In(loc)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)

	at := func(hhmm string) (time.Time, bool) {
		t, err := time.ParseInLocation("15:04", hhmm, loc)
		if err != nil {
			return time.Time{}, false
		}
		return day.Add(time.Duration(t.Hour())*time.Hour + time.Duration(t.Minute())*time.Minute), true
	}
	inWindow := func(t time.Time) bool {
		return !t.After(local) && local.Sub(t) < dueWindow
	}

	var out []Slot
	if t, ok := at(s.MorningAt); ok && inWindow(t) {
		out = append(out, Slot{Kind: "morning", At: t})
	}
	if t, ok := at(s.EveningAt); ok && inWindow(t) {
		out = append(out, Slot{Kind: "evening", At: t})
	}
	if s.SPFEnabled && s.SPFEveryMin >= 30 {
		from, okF := at(s.SPFFrom)
		to, okT := at(s.SPFTo)
		if okF && okT && to.After(from) {
			// The first renewal is one interval after the window opens: the
			// morning application is the morning reminder's job.
			for t := from.Add(time.Duration(s.SPFEveryMin) * time.Minute); !t.After(to); t = t.Add(time.Duration(s.SPFEveryMin) * time.Minute) {
				if inWindow(t) {
					out = append(out, Slot{Kind: "spf", At: t})
				}
			}
		}
	}
	return out
}

var texts = map[string]Payload{
	"morning": {Title: "Утренний уход", Body: "Пора: очищение, тонер, актив, крем и SPF. Отметьте шаги в трекере.", URL: "/app/diary", Tag: "morning"},
	"evening": {Title: "Вечерний уход", Body: "Снимите день: очищение, актив, крем. Не забудьте отметить, как кожа сегодня.", URL: "/app/diary", Tag: "evening"},
	"spf":     {Title: "Обновите SPF", Body: "Прошло два часа на солнце — время обновить защиту.", URL: "/app/diary", Tag: "spf"},
}

// deliver sends one slot to every subscription the person has, once.
func (r *Reminders) deliver(ctx context.Context, userID int64, slot Slot) {
	var inserted bool
	err := r.pool.QueryRow(ctx, `
		INSERT INTO push_deliveries (user_id, kind, slot_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, kind, slot_at) DO NOTHING
		RETURNING true`, userID, slot.Kind, slot.At.UTC()).Scan(&inserted)
	if err != nil {
		// No row means the slot was already claimed — by this loop a minute
		// ago, or by another worker. Either way it is not ours to send.
		return
	}

	payload, ok := texts[slot.Kind]
	if !ok {
		return
	}
	body, _ := json.Marshal(payload)

	n, err := r.SendToUser(ctx, userID, body)
	if err != nil {
		r.log.Warn("reminders: send", zap.Int64("user", userID), zap.String("kind", slot.Kind), zap.Error(err))
	}
	r.log.Info("reminder sent", zap.Int64("user", userID), zap.String("kind", slot.Kind), zap.Int("subscriptions", n))
}

// SendToUser delivers a payload to every subscription the person has, and
// forgets the ones the browser has dropped. Returns how many were sent.
func (r *Reminders) SendToUser(ctx context.Context, userID int64, payload []byte) (int, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, endpoint, p256dh, auth FROM push_subscriptions WHERE user_id = $1`, userID)
	if err != nil {
		return 0, err
	}
	type row struct {
		id  int64
		sub Subscription
	}
	var subs []row
	for rows.Next() {
		var x row
		if err := rows.Scan(&x.id, &x.sub.Endpoint, &x.sub.P256dh, &x.sub.Auth); err != nil {
			rows.Close()
			return 0, err
		}
		subs = append(subs, x)
	}
	rows.Close()

	sent := 0
	var last error
	for _, x := range subs {
		err := r.sender.Send(ctx, x.sub, payload)
		switch {
		case err == nil:
			sent++
		case errors.Is(err, ErrGone):
			_, _ = r.pool.Exec(ctx, `DELETE FROM push_subscriptions WHERE id = $1`, x.id)
		default:
			last = err
			_, _ = r.pool.Exec(ctx, `UPDATE push_subscriptions SET last_error = $2 WHERE id = $1`, x.id, err.Error())
		}
	}
	return sent, last
}
