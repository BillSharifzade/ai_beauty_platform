// Command worker is the autopilot itself: the process that decides while
// nobody is watching.
//
// Four loops, at four different rhythms, because they answer to four different
// clocks:
//
//	forecast   nightly    — the series only changes once a day
//	markdown   with it    — "не успеет продаться" is a claim about the forecast,
//	                        so it is decided on the one that was just written
//	repeat     03:00      — ready before anyone opens the app in the morning
//	procure    hourly     — a shortage found at 14:00 need not wait until 03:00
//	digest     08:00      — the founder reads it with breakfast
//	outbox     30 seconds — delivery should feel immediate when it works
//
// Running them in one process rather than four cron entries is deliberate. The
// budget lock, the idempotency keys and the outbox claim already make
// concurrent runs safe; what they do not do is make four separate deployments,
// four sets of credentials and four ways to forget one of them safe.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/forecast"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/logger"
	"beauty-ai/internal/markdown"
	"beauty-ai/internal/outbox"
	"beauty-ai/internal/procure"
	"beauty-ai/internal/push"
	"beauty-ai/internal/repeat"
	"beauty-ai/internal/report"
	"beauty-ai/internal/telegram"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		return 1
	}

	log := logger.Init(logger.Config{
		Level: cfg.App.LogLevel, Service: "worker", Env: cfg.App.Env,
	})
	defer func() { _ = log.Sync() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.NewPool(ctx, cfg.Database.URL())
	if err != nil {
		log.Error("connect", zap.Error(err))
		return 1
	}
	defer pool.Close()

	// The digest runs on the cheap model. It summarises a day of the shop's own
	// numbers for the shop's own operator, on a timer, with nobody waiting — the
	// definition of work that does not need the dialogue model. The buyer never
	// sees a line of it.
	client := llm.New(llm.Config{
		APIKey:      cfg.OpenAI.APIKey,
		Model:       cfg.OpenAI.LightModel(),
		Endpoint:    cfg.OpenAI.LightEndpoint(),
		Temperature: cfg.OpenAI.Temperature,
		Timeout:     60 * time.Second,
	})

	reports := report.New(pool, client)

	bot := telegram.New(os.Getenv("TELEGRAM_BOT_TOKEN"), pool, log, nil)

	channels := []outbox.Channel{
		&outbox.LogChannel{Log: log, Label: "email"},
	}
	if bot.Enabled() {
		channels = append(channels, &outbox.TelegramChannel{Sender: bot.Send})
	} else {
		channels = append(channels, &outbox.LogChannel{Log: log, Label: "telegram"})
	}

	dispatcher := outbox.New(pool, log, channels...)

	go bot.Run(ctx)
	go dispatcher.Run(ctx, 30*time.Second)

	// Care reminders, by the minute: the one loop here that speaks to buyers
	// rather than to the shop. Disabled quietly without VAPID keys.
	sender := push.NewSenderFromEnv()
	go push.NewReminders(pool, log, sender).Run(ctx, time.Minute)

	// And the receipts' own reminder, at most once a day in daytime: what
	// the repeat model expects to run out, for anyone with a subscribed
	// browser and a till-roll identity.
	go push.NewRepeatDue(pool, log, sender).Run(ctx, 10*time.Minute)
	go push.NewLifecycleDue(pool, log, sender).Run(ctx, 10*time.Minute)
	go push.NewPriceAlerts(pool, log, sender).Run(ctx, 30*time.Minute)

	log.Info("worker started",
		zap.Bool("telegram", bot.Enabled()),
		zap.Bool("llm", client.Enabled()))

	// One tick immediately so a fresh deployment does not sit idle until the
	// first hour boundary — the most common way a new autopilot looks broken.
	tick(ctx, pool, log, reports)

	hourly := time.NewTicker(time.Hour)
	defer hourly.Stop()

	daily := time.NewTicker(6 * time.Hour)
	defer daily.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("worker stopping")
			return 0

		case <-hourly.C:
			tick(ctx, pool, log, reports)

		case <-daily.C:
			// The forecast is rebuilt on its own slower clock. Doing it hourly
			// would burn the database for no gain: sales_daily gains one row
			// per product per day, and a seventeen-second full pass every six
			// hours is already more often than the data changes.
			if err := refreshForecasts(ctx, pool, log); err != nil {
				log.Warn("forecast refresh failed", zap.Error(err))
			}
		}
	}
}

// tick runs the procurement pass and, once a day, the digest.
func tick(ctx context.Context, pool *pgxpool.Pool, log *zap.Logger, reports *report.Builder) {
	tenants, err := activeTenants(ctx, pool)
	if err != nil {
		log.Warn("list tenants failed", zap.Error(err))
		return
	}

	for _, t := range tenants {
		res, err := procure.New(pool).Run(ctx, t.id, time.Now().UTC())
		if err != nil {
			log.Warn("procure failed", zap.Int64("tenant", t.id), zap.Error(err))
			continue
		}

		log.Info("procurement pass",
			zap.String("tenant", t.code),
			zap.String("mode", res.Mode),
			zap.Int("candidates", res.Candidates),
			zap.Int("ordered", res.Ordered),
			zap.Int("held", len(res.Held)))

		if err := maybeRepeat(ctx, pool, log, t); err != nil {
			log.Warn("repeat predictions failed", zap.Int64("tenant", t.id), zap.Error(err))
		}

		if err := maybeDigest(ctx, pool, log, reports, t); err != nil {
			log.Warn("digest failed", zap.Int64("tenant", t.id), zap.Error(err))
		}
	}
}

// maybeRepeat recomputes who is due back for what, once per local day.
//
// Its own clock rather than the forecast's six-hourly one for two different
// reasons. It reads the same sales window and would gain nothing from running
// four times a day — a shopper's median interval does not move between
// breakfast and lunch. And it has to be finished before the morning: the first
// thing it feeds is the assistant opening a conversation with somebody, and a
// reminder computed at noon is a reminder half the day's visitors missed.
//
// "Once" is enforced by the table's own timestamps rather than by the worker
// remembering — a worker that remembers forgets on restart, and this pass is
// thirteen seconds of the database's attention.
func maybeRepeat(ctx context.Context, pool *pgxpool.Pool, log *zap.Logger, t tenant) error {
	loc, err := time.LoadLocation(t.timezone)
	if err != nil {
		loc = time.UTC
	}

	now := time.Now().In(loc)
	if now.Hour() < 3 {
		return nil
	}
	startOfDay := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	var last *time.Time
	if err := pool.QueryRow(ctx,
		`SELECT max(computed_at) FROM repeat_predictions WHERE tenant_id = $1`,
		t.id).Scan(&last); err != nil {
		return err
	}
	if last != nil && !last.Before(startOfDay) {
		return nil
	}

	res, err := repeat.New(pool).Run(ctx, repeat.DefaultOptions(t.id, time.Now().UTC()))
	if err != nil {
		return err
	}

	log.Info("repeat predictions refreshed",
		zap.String("tenant", t.code),
		zap.Int("pairs", res.Pairs),
		zap.Int("written", res.Written),
		zap.Int("due", res.Due),
		zap.Duration("took", res.Elapsed))

	return nil
}

type tenant struct {
	id       int64
	code     string
	timezone string
}

func activeTenants(ctx context.Context, pool *pgxpool.Pool) ([]tenant, error) {
	rows, err := pool.Query(ctx, `SELECT id, code, timezone FROM tenants ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []tenant
	for rows.Next() {
		var t tenant
		if err := rows.Scan(&t.id, &t.code, &t.timezone); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// maybeDigest builds and queues the morning report, once per local day.
//
// "Once" is enforced by the digests table's unique key on (tenant, date) plus
// the outbox's idempotency key, not by the worker remembering. A worker that
// remembers forgets on restart, and a founder who gets the same report four
// times stops reading the first one.
func maybeDigest(ctx context.Context, pool *pgxpool.Pool, log *zap.Logger, reports *report.Builder, t tenant) error {
	loc, err := time.LoadLocation(t.timezone)
	if err != nil {
		loc = time.UTC
	}

	now := time.Now().In(loc)
	if now.Hour() < 8 {
		return nil
	}

	day := now.AddDate(0, 0, -1).Truncate(24 * time.Hour)

	var exists bool
	if err := pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM digests WHERE tenant_id = $1 AND period_date = $2)`,
		t.id, day).Scan(&exists); err != nil {
		return err
	}
	if exists {
		return nil
	}

	facts, err := reports.Build(ctx, t.id, day)
	if err != nil {
		return err
	}

	narrative, err := reports.Narrate(ctx, facts)
	if err != nil {
		// The prose is a convenience. A morning where the model is down is
		// still a morning the founder needs the numbers, so the digest goes
		// out without it rather than not at all.
		log.Warn("narration failed, sending numbers only", zap.Error(err))
	}

	if err := reports.Save(ctx, t.id, facts, narrative); err != nil {
		return err
	}

	return queueDigest(ctx, pool, t, facts, narrative, day)
}

func queueDigest(ctx context.Context, pool *pgxpool.Pool, t tenant, f *report.Facts, narrative string, day time.Time) error {
	rows, err := pool.Query(ctx,
		`SELECT telegram_chat_id FROM telegram_links WHERE tenant_id = $1 AND is_active`, t.id)
	if err != nil {
		return err
	}
	defer rows.Close()

	var chats []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return err
		}
		chats = append(chats, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	body := renderDigest(f, narrative)

	for _, chat := range chats {
		key := fmt.Sprintf("digest:%s:%d", day.Format("2006-01-02"), chat)

		if _, err := pool.Exec(ctx, `
			INSERT INTO outbox (tenant_id, channel, recipient, kind, subject, body, idempotency_key)
			VALUES ($1, 'telegram', $2, 'daily_digest', $3, $4, $5)
			ON CONFLICT (tenant_id, idempotency_key) DO NOTHING`,
			t.id, fmt.Sprint(chat),
			"Отчёт за "+day.Format("02.01.2006"), body, key); err != nil {
			return err
		}
	}

	return nil
}

// renderDigest lays the counted facts out as text.
//
// The numbers come first and the prose second, in that order on the screen.
// A reader who trusts the summary can stop after the first paragraph; one who
// does not can check every figure it refers to without leaving the message.
func renderDigest(f *report.Facts, narrative string) string {
	var b []byte
	add := func(format string, args ...any) {
		b = append(b, fmt.Sprintf(format, args...)...)
	}

	if narrative != "" {
		add("%s\n\n———\n\n", narrative)
	}

	if f.Mode == "shadow" {
		add("Режим теневой — всё ниже это решения на бумаге, поставщикам ничего не ушло.\n\n")
	}

	add("Заявки: %d на %.0f, ожидаемая прибыль %.0f\n", f.Orders.Count, f.Orders.Total, f.Orders.ExpectedProfit)
	for _, s := range f.Orders.BySupplier {
		add("  · %s — %d позиций, %.0f\n", s.Name, s.Lines, s.Total)
	}

	add("\nБюджет %s: использовано %.0f%%, свободно %.0f\n",
		f.Budget.Month, f.Budget.PctUsed, f.Budget.Remaining)

	if len(f.Held) > 0 {
		add("\nНе заказано:\n")
		for _, h := range f.Held {
			add("  · %s — %d\n", h.Human, h.Count)
		}
	}

	if len(f.Expiring) > 0 {
		add("\nГорит по сроку:\n")
		for i, e := range f.Expiring {
			if i >= 5 {
				add("  … и ещё %d позиций\n", len(f.Expiring)-5)
				break
			}
			add("  · %s — %d шт, из них не разойдётся %d, %d дн., %.0f\n",
				e.Product, e.Qty, e.Surplus, e.Days, e.Value)
		}
	}

	// What was done about it, in the same breath as the losses themselves. A
	// report that lists what is going off and says nothing about the agent
	// whose whole job is that list reads as though nobody is on it.
	if f.Markdown.Positions > 0 {
		verb := "Предложено уценить"
		if f.Markdown.Mode == "active" {
			verb = "Уценено"
		}
		add("\n%s: %d позиций, %d шт. Скидка стоит %.0f, удерживает от списания %.0f.\n",
			verb, f.Markdown.Positions, f.Markdown.Units,
			f.Markdown.DiscountValue, f.Markdown.ValueSaved)
		if f.Markdown.Braked {
			add("Рамка уценки исчерпана — остальное осталось без решения.\n")
		}
	}

	if len(f.Anomalies) > 0 {
		add("\nНеобычно вчера:\n")
		for _, x := range f.Anomalies {
			word := "скачок"
			if x.Direction == "drop" {
				word = "провал"
			}
			add("  · %s — %s: %d шт против обычных %.0f\n", x.Kind, word, x.Units, x.Expected)
		}
	}
	if len(f.Ideas) > 0 {
		add("\nПредложения:\n")
		for _, idea := range f.Ideas {
			add("  · %s — %s\n", idea.Title, idea.Detail)
		}
	}

	return string(b)
}

// refreshForecasts rebuilds the demand model, then decides what to discount.
//
// The markdown pass is inside this loop rather than on the hourly tick, and the
// ordering is the reason. "Не успеет продаться до срока" is a statement about
// the forecast; running it against yesterday's numbers would mean the day the
// demand model changed its mind is the day the discounts were decided on the
// old one. Immediately after, per tenant, with the seasonal curves handed over
// rather than read back — the forecaster has this second finished estimating
// them out of eighteen months of sales.
func refreshForecasts(ctx context.Context, pool *pgxpool.Pool, log *zap.Logger) error {
	tenants, err := activeTenants(ctx, pool)
	if err != nil {
		return err
	}

	engine := forecast.New(pool)
	discounts := markdown.New(pool)

	for _, t := range tenants {
		opts := forecast.DefaultOptions(t.id, time.Now().UTC())
		res, err := engine.Run(ctx, opts)
		if err != nil {
			log.Warn("forecast failed", zap.String("tenant", t.code), zap.Error(err))
			continue
		}
		log.Info("forecast refreshed",
			zap.String("tenant", t.code),
			zap.Int("written", res.Written),
			zap.Duration("took", res.Elapsed))

		md, err := discounts.Run(ctx, t.id, time.Now().UTC().Truncate(24*time.Hour), res.Indices)
		if err != nil {
			log.Warn("markdown pass failed", zap.String("tenant", t.code), zap.Error(err))
			continue
		}
		if slow, err := discounts.RunSlow(ctx, t.id, time.Now().UTC().Truncate(24*time.Hour)); err != nil {
			log.Warn("slow-mover pass failed", zap.String("tenant", t.code), zap.Error(err))
		} else {
			log.Info("slow-mover pass", zap.String("tenant", t.code), zap.String("mode", slow.Mode),
				zap.Int("candidates", slow.Candidates), zap.Int("decided", slow.Decided),
				zap.Int("held_margin", slow.HeldMargin), zap.Int("released", slow.Released))
		}
		log.Info("markdown pass",
			zap.String("tenant", t.code),
			zap.String("mode", md.Mode),
			zap.Int("at_risk", md.AtRisk),
			zap.Int("decided", md.Decided),
			zap.Int("held", len(md.Held)),
			zap.Bool("braked", md.Braked),
			zap.Float64("value_at_risk", md.ValueAtRisk),
			zap.Float64("discount_value", md.DiscountValue),
			zap.Duration("took", md.Elapsed))
	}
	return nil
}
