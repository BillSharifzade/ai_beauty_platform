package service

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/repeat"
)

// maxNudgeItems bounds one unprompted message.
//
// Two, not five. A reminder that lists half a shelf reads as a mailshot, which
// is what this feature has to not be: the assistant opens the conversation
// because it noticed one specific thing, and the moment it opens with four it
// has stopped noticing and started selling.
const maxNudgeItems = 2

// nudgeSessionTitle names the chat the assistant starts on its own.
const nudgeSessionTitle = "Пора пополнить"

// DueRepeat lists what the receipts say this buyer is about due for, and
// changes nothing.
//
// Separate from SendRepeatNudge because writing an unprompted message into
// somebody's chat is not something a GET may do. The read is here for the
// screens and for anyone checking what the assistant is about to say.
func (s *Service) DueRepeat(ctx context.Context, userID int64) ([]dto.RepeatNudge, error) {
	ref, err := s.customerRefOf(ctx, userID)
	if err != nil {
		return nil, err
	}

	rows, err := s.store.DueRepeatPredictions(ctx, sqlc.DueRepeatPredictionsParams{
		CustomerRef:   ref,
		GraceDays:     repeat.DueGraceDays,
		MinConfidence: repeat.NudgeConfidenceFloor,
		UserID:        userID,
		RowLimit:      maxNudgeItems,
	})
	if err != nil {
		return nil, apperr.Internal("failed to read repeat predictions", err)
	}

	today := time.Now().UTC()
	out := make([]dto.RepeatNudge, 0, len(rows))
	for _, r := range rows {
		out = append(out, nudgeOf(r, today))
	}
	return out, nil
}

// RepeatForUser lists what the receipts say this buyer buys on a rhythm,
// soonest first, and changes nothing.
//
// For the tracker's «Мои средства»: the whole list at the confidence the
// reminder itself uses, not only the two the nudge would speak about today,
// and regardless of whether a reminder was already sent this cycle. The
// screen is the buyer looking; the nudge is the assistant speaking, and the
// second is rationed while the first is not.
func (s *Service) RepeatForUser(ctx context.Context, userID int64) ([]dto.RepeatNudge, error) {
	out := []dto.RepeatNudge{}

	ref, err := s.customerRefOf(ctx, userID)
	if err != nil || ref == "" {
		return out, nil
	}

	rows, err := s.store.Pool().Query(ctx, `
		SELECT rp.product_id, rp.last_bought, rp.purchases, rp.median_interval_days,
		       rp.expected_on, rp.confidence::float8,
		       p.name, COALESCE(p.brand, ''), p.price::float8, p.stock
		  FROM repeat_predictions rp
		  JOIN products p ON p.id = rp.product_id
		 WHERE rp.customer_ref = $1
		   AND rp.confidence >= $2
		   AND p.deleted_at IS NULL
		 ORDER BY rp.expected_on
		 LIMIT 12`, ref, repeat.NudgeConfidenceFloor)
	if err != nil {
		return nil, apperr.Internal("failed to read repeat predictions", err)
	}
	defer rows.Close()

	today := time.Now().UTC()
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	now := day(today)

	for rows.Next() {
		var (
			it                     dto.RepeatNudge
			lastBought, expectedOn time.Time
			stock                  int32
		)
		if err := rows.Scan(&it.ProductID, &lastBought, &it.Purchases, &it.IntervalDays,
			&expectedOn, &it.Confidence, &it.Product, &it.Brand, &it.Price, &stock); err != nil {
			return nil, apperr.Internal("failed to read repeat predictions", err)
		}
		last, expected := day(lastBought), day(expectedOn)
		it.InStock = int(stock)
		it.LastBought = last.Format(time.DateOnly)
		it.DaysSince = int(now.Sub(last).Hours() / 24)
		it.ExpectedOn = expected.Format(time.DateOnly)
		it.DaysOverdue = max(int(now.Sub(expected).Hours()/24), 0)
		out = append(out, it)
	}
	return out, nil
}

// SendRepeatNudge is the assistant starting the conversation.
//
// Everything about this is deliberately restrained, because an assistant that
// speaks first is one step from an assistant that nags:
//
//   - at most one such message a day, whatever is due;
//   - at most one per product per cycle — the next one waits until the buyer
//     has bought it again, so a reminder that was ignored is not repeated;
//   - nothing at all below the confidence the backtest supports, which means
//     most people, most days, get silence.
//
// It writes into a chat that is still asking questions, or starts a new one.
// Never into a chat mid-agreement: a sentence dropped between a list and its
// approval would make the buyer agree to one thing while reading about
// another.
func (s *Service) SendRepeatNudge(ctx context.Context, userID int64) (*dto.NudgeResponse, error) {
	empty := &dto.NudgeResponse{Items: []dto.RepeatNudge{}}

	today := time.Now().UTC()

	spoken, err := s.store.NudgedOn(ctx, sqlc.NudgedOnParams{
		UserID: userID,
		Day:    pgtype.Date{Time: today, Valid: true},
	})
	if err != nil {
		return nil, apperr.Internal("failed to read nudge history", err)
	}
	if spoken {
		return empty, nil
	}

	ref, err := s.customerRefOf(ctx, userID)
	if err != nil {
		return nil, err
	}

	rows, err := s.store.DueRepeatPredictions(ctx, sqlc.DueRepeatPredictionsParams{
		CustomerRef:   ref,
		GraceDays:     repeat.DueGraceDays,
		MinConfidence: repeat.NudgeConfidenceFloor,
		UserID:        userID,
		RowLimit:      maxNudgeItems,
	})
	if err != nil {
		return nil, apperr.Internal("failed to read repeat predictions", err)
	}
	if len(rows) == 0 {
		return empty, nil
	}

	items := make([]dto.RepeatNudge, 0, len(rows))
	for _, r := range rows {
		items = append(items, nudgeOf(r, today))
	}

	sessionID, err := s.nudgeSession(ctx, userID)
	if err != nil {
		return nil, err
	}

	text := s.phraseNudge(ctx, items)

	if _, err := s.store.AddMessage(ctx, sqlc.AddMessageParams{
		SessionID: sessionID,
		Role:      string(dto.RoleAssistant),
		Content:   text,
	}); err != nil {
		return nil, apperr.Internal("failed to store the reminder", err)
	}

	// Recorded after the message is stored, not before. The order decides
	// which way a failure fails: this way a crash costs a repeated reminder,
	// the other way it costs a reminder that was recorded as sent and never
	// was — and a buyer who is silently skipped has no way to notice.
	for _, it := range items {
		expected, err := time.Parse(time.DateOnly, it.ExpectedOn)
		if err != nil {
			continue
		}
		if err := s.store.RecordRepeatNudge(ctx, sqlc.RecordRepeatNudgeParams{
			UserID:     userID,
			ProductID:  it.ProductID,
			SessionID:  sessionID,
			ExpectedOn: pgtype.Date{Time: expected, Valid: true},
		}); err != nil {
			s.log.Warn("failed to record a nudge",
				zap.Int64("user_id", userID),
				zap.Int64("product_id", it.ProductID), zap.Error(err))
		}
	}

	if err := s.store.TouchSession(ctx, sessionID); err != nil {
		s.log.Warn("failed to touch session", zap.Int64("session_id", sessionID), zap.Error(err))
	}

	return &dto.NudgeResponse{
		Delivered: true,
		SessionID: sessionID,
		Message:   text,
		Items:     items,
	}, nil
}

// SetCustomerRef binds an account to the shopper id its receipts carry.
func (s *Service) SetCustomerRef(
	ctx context.Context, actorID, targetID int64, req dto.CustomerRefRequest,
) (*dto.AdminUser, error) {
	if err := s.requireSuperadmin(ctx, actorID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	row, err := s.store.SetUserCustomerRef(ctx, sqlc.SetUserCustomerRefParams{
		ID:          targetID,
		CustomerRef: strings.TrimSpace(req.CustomerRef),
	})
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.NotFound("пользователь не найден")
		}
		return nil, apperr.Conflict("этот покупатель уже привязан к другому аккаунту")
	}

	return &dto.AdminUser{
		ID:        row.ID,
		Phone:     row.Phone,
		Name:      row.Name,
		Role:      dto.UserRole(row.Role),
		CreatedAt: row.CreatedAt.Time.Format(time.RFC3339),
		Grants:    []dto.UserGrant{},
	}, nil
}

// customerRefOf is how this account appears in the sales history.
//
// The same fallback as a sale writes, and it has to be: an account with no
// till history still buys through the chat, and those purchases have to
// accumulate under a name the prediction pass will find again.
func (s *Service) customerRefOf(ctx context.Context, userID int64) (string, error) {
	ref, err := s.store.GetUserCustomerRef(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", apperr.NotFound("пользователь не найден")
		}
		return "", apperr.Internal("failed to read the customer reference", err)
	}
	if ref != nil && *ref != "" {
		return *ref, nil
	}
	return fmt.Sprintf("user-%d", userID), nil
}

func (s *Service) nudgeSession(ctx context.Context, userID int64) (int64, error) {
	existing, err := s.store.LatestClarifyingSession(ctx, userID)
	if err == nil {
		return existing.ID, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, apperr.Internal("failed to find a chat for the reminder", err)
	}

	created, err := s.store.CreateSession(ctx, sqlc.CreateSessionParams{
		UserID: userID,
		Title:  nudgeSessionTitle,
	})
	if err != nil {
		return 0, apperr.Internal("failed to start a chat for the reminder", err)
	}
	return created.ID, nil
}

func nudgeOf(r sqlc.DueRepeatPredictionsRow, today time.Time) dto.RepeatNudge {
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}

	last := day(r.LastBought.Time)
	expected := day(r.ExpectedOn.Time)
	now := day(today)

	overdue := int(now.Sub(expected).Hours() / 24)
	overdue = max(overdue, 0)

	brand := ""
	if r.Brand != nil {
		brand = *r.Brand
	}

	price, _ := r.Price.Float64()

	return dto.RepeatNudge{
		ProductID:    r.ProductID,
		Product:      r.Name,
		Brand:        brand,
		Price:        price,
		InStock:      int(r.Stock),
		LastBought:   last.Format(time.DateOnly),
		DaysSince:    int(now.Sub(last).Hours() / 24),
		IntervalDays: int(r.MedianIntervalDays),
		Purchases:    int(r.Purchases),
		ExpectedOn:   expected.Format(time.DateOnly),
		DaysOverdue:  overdue,
		Confidence:   float64(r.Confidence),
	}
}

/* ---- Wording ------------------------------------------------------------ */

// nudgePrompt is the whole of the model's job here.
//
// The statistics have already decided that there is something to say, which
// product it is about, and what the numbers are. Nothing the model returns can
// change any of that; it is given the facts and asked for a sentence. That
// division is the project's, and it is what makes the fallback below a
// downgrade in tone rather than in truth.
const nudgePrompt = `Ты — ассистент косметического магазина. Пиши по-русски, на «вы».

Тебе дают факты из чеков покупателя. Напиши ОДНО короткое сообщение (1–3 предложения),
которым ассистент сам начинает разговор.

Правила, нарушать нельзя:
· Опирайся только на переданные факты. Ничего не придумывай: ни свойств товара,
  ни скидок, ни акций, ни причин покупки.
· НЕ утверждай, что товар закончился или заканчивается — ты этого не знаешь.
  Говори о том, что видно из чеков: когда покупали в прошлый раз и как часто берёте.
· Назови товар так, как он назван в фактах.
· Закончи вопросом, предлагающим отложить/добавить такой же в список.
· Без приветствий вроде «Здравствуйте», без эмодзи, без восклицательных знаков.`

// phraseNudge asks the cheap model for the sentence, and writes it itself when
// the model is unavailable.
//
// The light model, because this is one short sentence over a fixed fact sheet
// — the same shape of work as the digest's narration. And a fallback, because
// the alternative to a plainer sentence is silence, and silence here means the
// feature does not exist on the day the provider has an outage.
func (s *Service) phraseNudge(ctx context.Context, items []dto.RepeatNudge) string {
	fallback := renderNudge(items)

	if s.light == nil || !s.light.Enabled() {
		return fallback
	}

	facts, err := json.Marshal(struct {
		Today string            `json:"today"`
		Items []dto.RepeatNudge `json:"items"`
	}{
		Today: time.Now().UTC().Format(time.DateOnly),
		Items: items,
	})
	if err != nil {
		return fallback
	}

	var out struct {
		Text string `json:"text"`
	}
	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"required":             []string{"text"},
		"additionalProperties": false,
	}

	err = s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: nudgePrompt},
		{Role: llm.RoleUser, Content: string(facts)},
	}, "repeat_nudge", schema, &out)
	if err != nil {
		s.log.Warn("nudge phrasing failed, sending the plain wording", zap.Error(err))
		return fallback
	}

	if text := strings.TrimSpace(out.Text); text != "" {
		return text
	}
	return fallback
}

// renderNudge writes the reminder without a model.
//
// Every clause is a number the shop can show the buyer: the date on their last
// receipt and the middle gap between all of them. It says "судя по чекам"
// out loud because a claim about somebody's habits should carry its source,
// and because the sentence it is standing in for must not be allowed to be
// bolder than this one.
func renderNudge(items []dto.RepeatNudge) string {
	if len(items) == 0 {
		return ""
	}

	name := func(it dto.RepeatNudge) string {
		if it.Brand != "" && !strings.Contains(it.Product, it.Brand) {
			return it.Brand + " " + it.Product
		}
		return it.Product
	}

	if len(items) == 1 {
		it := items[0]
		return fmt.Sprintf(
			"Вы брали %s %s назад, а судя по чекам берёте примерно раз в %s. "+
				"Похоже, подходит срок — отложить такой же?",
			name(it), phraseDays(it.DaysSince), phraseDays(it.IntervalDays))
	}

	var b strings.Builder
	b.WriteString("Судя по вашим чекам, сейчас подходит срок сразу у нескольких вещей:\n")
	for _, it := range items {
		fmt.Fprintf(&b, "· %s — брали %s назад, обычно раз в %s\n",
			name(it), phraseDays(it.DaysSince), phraseDays(it.IntervalDays))
	}
	b.WriteString("Отложить что-нибудь из этого?")
	return b.String()
}

// phraseDays says a number of days the way a person would.
//
// Weeks above a fortnight, because "раз в 47 дней" is arithmetic read aloud
// and nobody thinks about shampoo that way — and because the precision is
// false: the estimate is a median with a spread of days around it.
func phraseDays(days int) string {
	switch {
	case days <= 0:
		return "сегодня"
	case days < 14:
		return fmt.Sprintf("%d %s", days, plural(days, "день", "дня", "дней"))
	default:
		weeks := (days + 3) / 7
		return fmt.Sprintf("%d %s", weeks, plural(weeks, "неделю", "недели", "недель"))
	}
}

func plural(n int, one, few, many string) string {
	n %= 100
	if n >= 11 && n <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	default:
		return many
	}
}
