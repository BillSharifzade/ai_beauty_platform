// Package telegram is the founder's console.
//
// It is a second control surface onto the same money the web admin controls,
// and it is weaker: a phone is unlocked on a table, accounts get stolen, and
// there is no session to expire. Everything here is shaped by that.
//
//   - Who may talk to the bot is a row in telegram_links, created from the web
//     admin by someone already authenticated. Never inferred from whoever
//     messages the bot first.
//
//   - The brake is lighter than the accelerator. "Стоп" takes effect on the
//     first message, from anyone on the list, with no confirmation. Widening
//     the envelope — raising a budget, lifting a stop-list — takes two
//     messages and is written to the audit log with the channel it came from.
//
//   - Reading is unrestricted. Questions about what happened cost nothing and
//     asking them should be frictionless, or the founder stops asking and the
//     autopilot becomes something that happens to them rather than something
//     they run.
package telegram

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"beauty-ai/internal/brand"
)

const apiBase = "https://api.telegram.org/bot"

// pendingTTL is how long a confirmation waits.
//
// Five minutes: long enough to walk away from the phone and come back, short
// enough that a "поднять бюджет до 200 тысяч" typed in the morning cannot be
// confirmed by an accidental tap at midnight.
const pendingTTL = 5 * time.Minute

type Bot struct {
	token  string
	pool   *pgxpool.Pool
	log    *zap.Logger
	http   *http.Client
	offset int64

	// answer is what handles free-text questions. Injected rather than
	// imported so this package does not depend on the report builder, the
	// forecaster and the procurement engine all at once.
	answer QuestionAnswerer
}

// QuestionAnswerer turns a founder's question into an answer, from stored
// facts rather than from the model's imagination.
type QuestionAnswerer interface {
	Answer(ctx context.Context, tenantID int64, question string) (string, error)
}

func New(token string, pool *pgxpool.Pool, log *zap.Logger, answer QuestionAnswerer) *Bot {
	return &Bot{
		token:  token,
		pool:   pool,
		log:    log,
		http:   &http.Client{Timeout: 70 * time.Second},
		answer: answer,
	}
}

func (b *Bot) Enabled() bool { return b != nil && b.token != "" }

// Run polls for updates until the context is cancelled.
//
// Long polling rather than a webhook, deliberately. A webhook needs a public
// HTTPS endpoint with a valid certificate, which is a deployment prerequisite
// this system should not acquire just to send a morning report. Long polling
// works from a laptop, from behind NAT, and from the shop's own server.
func (b *Bot) Run(ctx context.Context) {
	if !b.Enabled() {
		b.log.Info("telegram bot disabled: no token")
		return
	}

	b.log.Info("telegram bot started")

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		updates, err := b.getUpdates(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.log.Warn("telegram poll failed", zap.Error(err))
			select {
			case <-ctx.Done():
				return
			case <-time.After(5 * time.Second):
			}
			continue
		}

		for _, u := range updates {
			if u.UpdateID >= b.offset {
				b.offset = u.UpdateID + 1
			}
			if u.Message == nil {
				continue
			}
			if err := b.handle(ctx, u.Message); err != nil {
				b.log.Warn("telegram handler failed", zap.Error(err))
			}
		}
	}
}

type update struct {
	UpdateID int64    `json:"update_id"`
	Message  *message `json:"message"`
}

type message struct {
	MessageID int64 `json:"message_id"`
	From      *struct {
		ID        int64  `json:"id"`
		FirstName string `json:"first_name"`
		Username  string `json:"username"`
	} `json:"from"`
	Chat *struct {
		ID int64 `json:"id"`
	} `json:"chat"`
	Text  string `json:"text"`
	Voice *struct {
		FileID   string `json:"file_id"`
		Duration int    `json:"duration"`
	} `json:"voice"`
}

// link is a recognised operator.
type link struct {
	ID        int64
	TenantID  int64
	UserID    *int64
	Role      string
	ChatID    int64
	Pending   []byte
	PendingAt *time.Time
}

func (b *Bot) handle(ctx context.Context, m *message) error {
	if m.From == nil || m.Chat == nil {
		return nil
	}

	l, err := b.lookup(ctx, m.From.ID)
	if err != nil {
		return err
	}
	if l == nil {
		// Deliberately uninformative. A stranger who messages the bot learns
		// that it exists and nothing else — not which shop it belongs to, not
		// whether the id they tried is close to a real one.
		return b.send(ctx, m.Chat.ID, "Этот бот работает только для подключённых операторов.")
	}

	if _, err := b.pool.Exec(ctx,
		`UPDATE telegram_links SET last_seen_at = now(), telegram_chat_id = $2 WHERE id = $1`,
		l.ID, m.Chat.ID); err != nil {
		return err
	}

	text := strings.TrimSpace(m.Text)

	// A pending confirmation swallows the next message, whatever it is. This
	// is why the answer must be an exact word: "да" typed in the middle of a
	// different thought should not raise a budget.
	if len(l.Pending) > 0 {
		return b.resolvePending(ctx, l, m.Chat.ID, text)
	}

	switch {
	case text == "" && m.Voice != nil:
		return b.send(ctx, m.Chat.ID,
			"Голосовые в консоли пока не разбираю — они для покупателей в чате. Напишите текстом.")

	case strings.HasPrefix(text, "/start"), text == "помощь", text == "/help":
		return b.send(ctx, m.Chat.ID, helpText)

	case strings.HasPrefix(text, "/stop"), lower(text) == "стоп", lower(text) == "стой":
		return b.brake(ctx, l, m.Chat.ID)

	case strings.HasPrefix(text, "/status"), lower(text) == "статус":
		return b.status(ctx, l, m.Chat.ID)

	case strings.HasPrefix(text, "/report"), lower(text) == "отчёт", lower(text) == "отчет":
		return b.report(ctx, l, m.Chat.ID)

	case strings.HasPrefix(text, "/resume"), lower(text) == "продолжить":
		return b.requestConfirmation(ctx, l, m.Chat.ID,
			map[string]any{"action": "resume"},
			"Снять паузу и вернуть автопилот в работу?")

	case strings.HasPrefix(text, "/budget"):
		return b.budgetCommand(ctx, l, m.Chat.ID, text)

	case strings.HasPrefix(text, "/live"):
		return b.requestConfirmation(ctx, l, m.Chat.ID,
			map[string]any{"action": "live"},
			"Перевести автопилот из теневого режима в БОЕВОЙ? Заявки начнут уходить поставщикам по-настоящему.")

	case strings.HasPrefix(text, "/shadow"):
		// Narrowing, so no confirmation. Moving to shadow can only reduce what
		// the agent does, and making it hard would be making safety expensive.
		return b.setMode(ctx, l, m.Chat.ID, "shadow", "Автопилот переведён в теневой режим: решения принимаются, заявки не уходят.")

	default:
		return b.question(ctx, l, m.Chat.ID, text)
	}
}

var helpText = `Консоль автопилота ` + brand.Name + `.

Что можно спросить прямо словами:
  «сколько потратили в этом месяце»
  «что горит по сроку годности»
  «почему не заказали Cerapure шампунь»

Команды:
  /report — отчёт за вчера
  /status — режим, бюджет, очередь
  /stop — немедленно остановить закупки
  /shadow — вернуть в теневой режим
  /resume — снять паузу (с подтверждением)
  /live — включить боевой режим (с подтверждением)
  /budget 150000 — изменить месячный бюджет (с подтверждением)

Остановка срабатывает сразу. Всё, что расширяет полномочия агента, требует подтверждения — это сделано намеренно.`

// brake stops the autopilot immediately.
//
// No confirmation, and available to every linked operator including viewers.
// The asymmetry is the whole point: the cost of an unnecessary stop is a delay,
// the cost of a missing stop is money. Anyone worried enough to type "стоп"
// should not have to argue with a dialogue.
func (b *Bot) brake(ctx context.Context, l *link, chatID int64) error {
	if _, err := b.pool.Exec(ctx, `
		UPDATE autopilot_policies
		   SET mode = 'paused', updated_at = now(), updated_via = 'telegram', updated_by = $2
		 WHERE tenant_id = $1`, l.TenantID, l.UserID); err != nil {
		return err
	}

	if err := b.logAction(ctx, l, "brake", "автопилот остановлен из Telegram", nil); err != nil {
		return err
	}

	return b.send(ctx, chatID,
		"Остановлено. Автопилот больше ничего не заказывает и не отправляет.\n\nЧтобы вернуть — /resume.")
}

func (b *Bot) status(ctx context.Context, l *link, chatID int64) error {
	var (
		mode      string
		budget    float64
		committed float64
		held      int
		shadow    int
	)

	period := time.Now().UTC().Format("2006-01-02")
	period = period[:8] + "01"

	err := b.pool.QueryRow(ctx, `
		SELECT ap.mode::text,
		       COALESCE(bp.budget, ap.monthly_budget),
		       COALESCE(bp.committed, 0),
		       (SELECT count(*) FROM purchase_orders WHERE tenant_id = $1 AND status = 'held'),
		       (SELECT count(*) FROM purchase_orders WHERE tenant_id = $1 AND status = 'shadow')
		  FROM autopilot_policies ap
		  LEFT JOIN autopilot_budget_periods bp
		         ON bp.tenant_id = ap.tenant_id AND bp.period = $2::date
		 WHERE ap.tenant_id = $1`, l.TenantID, period,
	).Scan(&mode, &budget, &committed, &held, &shadow)
	if err != nil {
		return b.send(ctx, chatID, "Не удалось прочитать состояние: "+err.Error())
	}

	human := map[string]string{
		"shadow": "теневой — решения принимаются, заявки не уходят",
		"live":   "боевой — заявки уходят поставщикам",
		"paused": "ПАУЗА — тормоз нажат",
	}[mode]

	pct := 0.0
	if budget > 0 {
		pct = committed / budget * 100
	}

	msg := fmt.Sprintf(
		"Режим: %s\n\nБюджет месяца: %.0f\nЗаконтрактовано: %.0f (%.0f%%)\nСвободно: %.0f",
		human, budget, committed, pct, budget-committed)

	if held > 0 {
		msg += fmt.Sprintf("\n\nЖдут решения: %d заявок", held)
	}
	if shadow > 0 {
		msg += fmt.Sprintf("\nПринято в тени: %d заявок", shadow)
	}

	return b.send(ctx, chatID, msg)
}

func (b *Bot) report(ctx context.Context, l *link, chatID int64) error {
	var narrative string
	var day time.Time

	err := b.pool.QueryRow(ctx, `
		SELECT period_date, narrative FROM digests
		 WHERE tenant_id = $1 ORDER BY period_date DESC LIMIT 1`, l.TenantID,
	).Scan(&day, &narrative)

	if err == pgx.ErrNoRows {
		return b.send(ctx, chatID, "Отчётов пока нет — первый придёт утром.")
	}
	if err != nil {
		return err
	}

	if narrative == "" {
		narrative = "(текст отчёта не сформирован — модель была недоступна; цифры есть в веб-панели)"
	}

	return b.send(ctx, chatID, fmt.Sprintf("Отчёт за %s\n\n%s", day.Format("02.01.2006"), narrative))
}

func (b *Bot) budgetCommand(ctx context.Context, l *link, chatID int64, text string) error {
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return b.send(ctx, chatID, "Укажите сумму: /budget 150000")
	}

	amount, err := strconv.ParseFloat(strings.ReplaceAll(fields[1], " ", ""), 64)
	if err != nil || amount < 0 {
		return b.send(ctx, chatID, "Не понял сумму. Пример: /budget 150000")
	}

	var current float64
	_ = b.pool.QueryRow(ctx,
		`SELECT monthly_budget FROM autopilot_policies WHERE tenant_id = $1`, l.TenantID).Scan(&current)

	// Lowering a budget is narrowing, and narrowing never needs a
	// confirmation. Only the direction that lets the agent spend more does.
	if amount <= current {
		if _, err := b.pool.Exec(ctx, `
			UPDATE autopilot_policies
			   SET monthly_budget = $2, updated_at = now(), updated_via = 'telegram', updated_by = $3
			 WHERE tenant_id = $1`, l.TenantID, amount, l.UserID); err != nil {
			return err
		}
		if err := b.logAction(ctx, l, "policy_change",
			fmt.Sprintf("бюджет снижен с %.0f до %.0f из Telegram", current, amount), nil); err != nil {
			return err
		}
		return b.send(ctx, chatID, fmt.Sprintf("Бюджет снижен до %.0f. Снижение применяется сразу.", amount))
	}

	if l.Role != "owner" {
		return b.send(ctx, chatID, "Повышать бюджет может только владелец.")
	}

	return b.requestConfirmation(ctx, l, chatID,
		map[string]any{"action": "budget", "amount": amount},
		fmt.Sprintf("Поднять месячный бюджет с %.0f до %.0f?", current, amount))
}

// requestConfirmation stores what was asked and waits for one exact word.
func (b *Bot) requestConfirmation(ctx context.Context, l *link, chatID int64, action map[string]any, question string) error {
	payload, err := json.Marshal(action)
	if err != nil {
		return err
	}

	if _, err := b.pool.Exec(ctx, `
		UPDATE telegram_links
		   SET pending_action = $2, pending_expires_at = now() + $3::interval
		 WHERE id = $1`, l.ID, string(payload), pendingTTL.String()); err != nil {
		return err
	}

	return b.send(ctx, chatID, question+"\n\nОтветьте «подтверждаю», чтобы применить. Любой другой ответ отменит.\nПодтверждение действует 5 минут.")
}

func (b *Bot) resolvePending(ctx context.Context, l *link, chatID int64, text string) error {
	clear := func() error {
		_, err := b.pool.Exec(ctx,
			`UPDATE telegram_links SET pending_action = NULL, pending_expires_at = NULL WHERE id = $1`, l.ID)
		return err
	}

	if l.PendingAt == nil || time.Now().After(*l.PendingAt) {
		if err := clear(); err != nil {
			return err
		}
		return b.send(ctx, chatID, "Подтверждение просрочено — ничего не изменилось. Повторите команду, если всё ещё нужно.")
	}

	// One exact word, not a prefix and not a synonym. "Да" appears in ordinary
	// sentences; "подтверждаю" does not appear by accident.
	if lower(text) != "подтверждаю" {
		if err := clear(); err != nil {
			return err
		}
		return b.send(ctx, chatID, "Отменено, ничего не изменилось.")
	}

	var action struct {
		Action string  `json:"action"`
		Amount float64 `json:"amount"`
	}
	if err := json.Unmarshal(l.Pending, &action); err != nil {
		return err
	}
	if err := clear(); err != nil {
		return err
	}

	switch action.Action {
	case "resume":
		return b.setMode(ctx, l, chatID, "shadow",
			"Пауза снята. Автопилот вернулся в ТЕНЕВОЙ режим — заявки пока не уходят.\nДля боевого режима: /live")

	case "live":
		return b.setMode(ctx, l, chatID, "live",
			"Боевой режим включён. Заявки будут уходить поставщикам в пределах рамки.")

	case "budget":
		if _, err := b.pool.Exec(ctx, `
			UPDATE autopilot_policies
			   SET monthly_budget = $2, updated_at = now(), updated_via = 'telegram', updated_by = $3
			 WHERE tenant_id = $1`, l.TenantID, action.Amount, l.UserID); err != nil {
			return err
		}
		if _, err := b.pool.Exec(ctx, `
			UPDATE autopilot_budget_periods SET budget = $2, updated_at = now()
			 WHERE tenant_id = $1 AND period = date_trunc('month', CURRENT_DATE)::date`,
			l.TenantID, action.Amount); err != nil {
			return err
		}
		if err := b.logAction(ctx, l, "policy_change",
			fmt.Sprintf("бюджет повышен до %.0f из Telegram с подтверждением", action.Amount), nil); err != nil {
			return err
		}
		return b.send(ctx, chatID, fmt.Sprintf("Бюджет установлен: %.0f.", action.Amount))
	}

	return b.send(ctx, chatID, "Неизвестное действие — ничего не изменилось.")
}

func (b *Bot) setMode(ctx context.Context, l *link, chatID int64, mode, msg string) error {
	if _, err := b.pool.Exec(ctx, `
		UPDATE autopilot_policies
		   SET mode = $2::autopilot_mode, updated_at = now(), updated_via = 'telegram', updated_by = $3
		 WHERE tenant_id = $1`, l.TenantID, mode, l.UserID); err != nil {
		return err
	}
	if err := b.logAction(ctx, l, "policy_change", "режим изменён на "+mode+" из Telegram", nil); err != nil {
		return err
	}
	return b.send(ctx, chatID, msg)
}

func (b *Bot) question(ctx context.Context, l *link, chatID int64, text string) error {
	if b.answer == nil {
		return b.send(ctx, chatID, "Не понял команду. /help — что я умею.")
	}

	answer, err := b.answer.Answer(ctx, l.TenantID, text)
	if err != nil {
		return b.send(ctx, chatID, "Не смог ответить: "+err.Error())
	}
	return b.send(ctx, chatID, answer)
}

func (b *Bot) lookup(ctx context.Context, telegramUserID int64) (*link, error) {
	l := &link{}
	err := b.pool.QueryRow(ctx, `
		SELECT id, tenant_id, user_id, role, telegram_chat_id,
		       pending_action, pending_expires_at
		  FROM telegram_links
		 WHERE telegram_user_id = $1 AND is_active
		 LIMIT 1`, telegramUserID,
	).Scan(&l.ID, &l.TenantID, &l.UserID, &l.Role, &l.ChatID, &l.Pending, &l.PendingAt)

	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("lookup link: %w", err)
	}
	return l, nil
}

func (b *Bot) logAction(ctx context.Context, l *link, kind, summary string, detail map[string]any) error {
	payload := "{}"
	if detail != nil {
		raw, err := json.Marshal(detail)
		if err != nil {
			return err
		}
		payload = string(raw)
	}

	if _, err := b.pool.Exec(ctx,
		`SELECT ensure_decision_log_partitions(CURRENT_DATE, CURRENT_DATE)`); err != nil {
		return err
	}

	_, err := b.pool.Exec(ctx, `
		INSERT INTO decision_log (tenant_id, kind, actor, summary, detail)
		VALUES ($1, $2, $3, $4, $5)`,
		l.TenantID, kind, fmt.Sprintf("telegram:%d", l.ID), summary, payload)
	return err
}

func (b *Bot) getUpdates(ctx context.Context) ([]update, error) {
	q := url.Values{}
	q.Set("timeout", "50")
	q.Set("offset", strconv.FormatInt(b.offset, 10))
	q.Set("allowed_updates", `["message"]`)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet,
		apiBase+b.token+"/getUpdates?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}

	resp, err := b.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}

	var parsed struct {
		OK          bool     `json:"ok"`
		Result      []update `json:"result"`
		Description string   `json:"description"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, err
	}
	if !parsed.OK {
		return nil, fmt.Errorf("telegram: %s", parsed.Description)
	}
	return parsed.Result, nil
}

// Send delivers a message. Exported so the outbox dispatcher can use the same
// transport rather than growing its own.
func (b *Bot) Send(ctx context.Context, chatID int64, text string) error {
	return b.send(ctx, chatID, text)
}

func (b *Bot) send(ctx context.Context, chatID int64, text string) error {
	// Telegram rejects anything over 4096 characters outright. A digest that
	// grows past it on a busy day must be split rather than lost.
	for _, chunk := range chunkText(text, 4000) {
		body, err := json.Marshal(map[string]any{
			"chat_id": chatID,
			"text":    chunk,
		})
		if err != nil {
			return err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost,
			apiBase+b.token+"/sendMessage", strings.NewReader(string(body)))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := b.http.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<16))
		_ = resp.Body.Close()

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("telegram sendMessage returned %d", resp.StatusCode)
		}
	}
	return nil
}

func chunkText(s string, size int) []string {
	if len(s) <= size {
		return []string{s}
	}

	var out []string
	runes := []rune(s)
	for len(runes) > 0 {
		n := size
		if n > len(runes) {
			n = len(runes)
		} else {
			// Break on a newline where possible, so a table is not split
			// through the middle of a row.
			for i := n - 1; i > n/2; i-- {
				if runes[i] == '\n' {
					n = i + 1
					break
				}
			}
		}
		out = append(out, string(runes[:n]))
		runes = runes[n:]
	}
	return out
}

func lower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }
