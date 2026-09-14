package service

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/lifecycle"
	"beauty-ai/internal/profile"
)

// The product that ran out, and the basket it goes into.
//
// The engine says which product is probably gone; this is the turn that
// asks, and the hand that puts it in the basket when the answer is yes. The
// basket is a chat's basket — every basket here belongs to a session — so
// the answer opens a session named for what it is, once, and adds to it.

// lifecycleSessionTitle names the session the answers go into.
const lifecycleSessionTitle = "Закончилось"

// LifecycleDue is the engine's due row with the card's words on it.
type LifecycleDue struct {
	lifecycle.Due
	Summary string `json:"summary,omitempty"`
}

// Lifecycle lists what to ask this person about now, and writes a
// notification for anything not yet written about.
func (s *Service) Lifecycle(ctx context.Context, userID int64) ([]LifecycleDue, error) {
	due, err := lifecycle.New(s.store.Pool()).DueFor(ctx, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read what runs out", err)
	}
	out := make([]LifecycleDue, 0, len(due))
	if len(due) == 0 {
		return out, nil
	}
	ext := make([]string, 0, len(due))
	for _, d := range due {
		ext = append(ext, d.ExtID)
	}
	cards, _ := profile.Load(ctx, s.store.Pool(), ext)
	for _, d := range due {
		row := LifecycleDue{Due: d}
		if c, ok := cards[d.ExtID]; ok {
			row.Summary = c.Summary
			row.StepRU = profile.StepRU[c.Step]
		}
		out = append(out, row)
		s.notifyLifecycle(ctx, userID, d)
	}
	return out, nil
}

// notifyLifecycle writes the notification once per lifecycle row.
func (s *Service) notifyLifecycle(ctx context.Context, userID int64, d lifecycle.Due) {
	title := "Похоже, заканчивается"
	body := fmt.Sprintf("%s: по нашим оценкам, хватит примерно до %s. Отложить такой же?", d.Name, ruDate(d.EndsOn))
	if d.Status == "expired" {
		title = "Срок годности вышел"
		body = fmt.Sprintf("%s: куплен %s, срок вышел %s. Заменить?", d.Name, d.BoughtAt.Format("02.01.2006"), ruDate(d.ExpiresOn))
	}
	payload, _ := json.Marshal(map[string]any{"lifecycle_id": d.ID, "product_id": d.ProductID})
	if _, err := s.store.Pool().Exec(ctx, `
		INSERT INTO notifications (user_id, kind, title, body, payload)
		SELECT $1, 'lifecycle', $2, $3, $4
		 WHERE NOT EXISTS (SELECT 1 FROM notifications
		                    WHERE user_id = $1 AND kind = 'lifecycle'
		                      AND (payload->>'lifecycle_id')::bigint = $5)`,
		userID, title, body, payload, d.ID); err != nil {
		s.log.Warn("lifecycle notification", zap.Error(err))
	}
	if _, err := s.store.Pool().Exec(ctx, `
		UPDATE product_lifecycles SET notified_at = COALESCE(notified_at, now()) WHERE id = $1`, d.ID); err != nil {
		s.log.Warn("lifecycle notified_at", zap.Error(err))
	}
}

// LifecycleAnswer is what the answer did.
type LifecycleAnswer struct {
	Answer    string `json:"answer"`
	SessionID int64  `json:"session_id,omitempty"`
	CartID    int64  `json:"cart_id,omitempty"`
	ItemID    int64  `json:"item_id,omitempty"`
	Product   string `json:"product,omitempty"`
	Message   string `json:"message"`
}

// AnswerLifecycle records the answer; «ended» puts the same product in the
// basket of the «Закончилось» session, creating it the first time.
func (s *Service) AnswerLifecycle(ctx context.Context, userID, id int64, answer string) (*LifecycleAnswer, error) {
	answer = strings.ToLower(strings.TrimSpace(answer))
	switch answer {
	case "ended", "still", "never":
	default:
		return nil, apperr.BadRequest("answer must be ended, still or never")
	}
	engine := lifecycle.New(s.store.Pool())
	due, err := engine.Answer(ctx, userID, id, answer)
	if err != nil {
		return nil, apperr.NotFound("такой записи нет")
	}
	s.recordEvent(ctx, userID, "lifecycle_answer", map[string]any{"lifecycle_id": id, "answer": answer, "product_id": due.ProductID})
	_, _ = s.store.Pool().Exec(ctx, `
		UPDATE notifications SET acted_at = now(), read_at = COALESCE(read_at, now())
		 WHERE user_id = $1 AND kind = 'lifecycle' AND (payload->>'lifecycle_id')::bigint = $2`, userID, id)

	out := &LifecycleAnswer{Answer: answer, Product: due.Name}
	switch answer {
	case "still":
		out.Message = "Хорошо, спрошу позже."
		return out, nil
	case "never":
		out.Message = "Больше не буду напоминать об этом средстве."
		return out, nil
	}

	// Into the basket.
	sessionID, err := s.lifecycleSession(ctx, userID)
	if err != nil {
		return nil, err
	}
	cart, err := s.draftCart(ctx, userID, sessionID)
	if err != nil {
		return nil, err
	}
	product, err := s.store.GetProduct(ctx, due.ProductID)
	if err != nil {
		return nil, apperr.NotFound("товара больше нет в каталоге")
	}
	src, ok := s.sources.ByID(product.Source)
	if !ok {
		return nil, apperr.Conflict("магазин этого товара сейчас недоступен")
	}
	goal, err := s.goalFor(ctx, cart.ID, lifecycleSessionTitle, nil)
	if err != nil {
		return nil, err
	}
	// Already in the basket: nothing to add twice.
	held, err := s.heldIndex(ctx, cart.ID, goal.ID)
	if err != nil {
		return nil, err
	}
	if have, dup := held.byProduct[product.ID]; dup && have != nil {
		out.SessionID, out.CartID, out.ItemID = sessionID, cart.ID, have.ItemID
		out.Message = "Уже в корзине."
		return out, nil
	}
	position, err := s.store.NextCartPosition(ctx, cart.ID)
	if err != nil {
		return nil, apperr.Internal("failed to read cart position", err)
	}
	// The position's query is the kind, so «добавь ещё один такой» and the
	// alternatives read as the kind rather than as the whole name.
	query := product.Name
	var productType string
	_ = s.store.Pool().QueryRow(ctx, `SELECT COALESCE(product_type, '') FROM products WHERE id = $1`, product.ID).Scan(&productType)
	if ask := profile.Read(strings.ToLower(productType)); ask.Kind != "" {
		query = ask.Kind
	} else if productType != "" {
		query = strings.ToLower(productType)
	}
	row := sqlc.PriceCandidatesRow{
		ID: product.ID, ExtID: product.ExtID, Name: product.Name, Price: product.Price,
		ListPrice: product.ListPrice, DiscountPct: product.DiscountPct, DiscountUntil: product.DiscountUntil,
		Stock: product.Stock, IsRx: product.IsRx, ImageUrl: product.ImageUrl, ImageAlt: product.ImageAlt,
		Brand: product.Brand, VolumeMl: product.VolumeMl, Actives: product.Actives, Spf: product.Spf, ByName: true,
	}
	itemID, err := s.store.AddCartItem(ctx, sqlc.AddCartItemParams{
		CartID: cart.ID, GoalID: goal.ID, SourceID: src.ID, Query: query,
		RequestedQty: decimal.NewFromInt(1), RequestedUnit: "шт", Role: sqlc.ItemRoleCore,
		Options: s.encodeOptions([]sqlc.PriceCandidatesRow{row}), Position: position,
	})
	if err != nil {
		return nil, apperr.Internal("failed to add cart item", err)
	}
	if product.Stock > 0 {
		if err := s.store.SelectProduct(ctx, sqlc.SelectProductParams{
			ItemID: itemID, ProductID: product.ID, Price: product.Price, Qty: 1,
		}); err != nil {
			return nil, apperr.Internal("failed to select product", err)
		}
	}
	_ = s.store.TouchCart(ctx, cart.ID)
	_, _ = s.store.Pool().Exec(ctx, `UPDATE product_lifecycles SET cart_id = $2 WHERE id = $1`, id, cart.ID)

	out.SessionID, out.CartID, out.ItemID = sessionID, cart.ID, itemID
	if product.Stock > 0 {
		out.Message = "Отложил такой же в корзину."
	} else {
		out.Message = "Добавил в корзину, но сейчас его нет в наличии — подберу замену в чате."
	}
	return out, nil
}

// lifecycleSession is the one session the answers go into: the newest one
// with that title, or a new one.
func (s *Service) lifecycleSession(ctx context.Context, userID int64) (int64, error) {
	var id int64
	err := s.store.Pool().QueryRow(ctx, `
		SELECT id FROM chat_sessions
		 WHERE user_id = $1 AND title = $2 AND stage <> 'locked'
		 ORDER BY id DESC LIMIT 1`, userID, lifecycleSessionTitle).Scan(&id)
	if err == nil {
		return id, nil
	}
	created, err := s.CreateSession(ctx, userID)
	if err != nil {
		return 0, err
	}
	_ = s.store.SetSessionTitle(ctx, sqlc.SetSessionTitleParams{ID: created.ID, Title: lifecycleSessionTitle})
	_ = s.setStage(ctx, created.ID, sqlc.SessionStageCart)
	return created.ID, nil
}

// clientEventKinds is what the app itself may report; everything else the
// server records from its own handlers, so a client cannot forge a purchase.
var clientEventKinds = map[string]bool{"app_open": true, "screen_open": true, "web_vital": true}

// RecordEvent is the app's own ping: opened, which screen. Unknown kinds are
// refused rather than stored, so the events table stays a vocabulary.
func (s *Service) RecordEvent(ctx context.Context, userID int64, kind string, payload map[string]any) error {
	if !clientEventKinds[kind] {
		return apperr.BadRequest("unknown event kind")
	}
	if len(payload) > 8 {
		return apperr.BadRequest("payload too large")
	}
	s.recordEvent(ctx, userID, kind, payload)
	return nil
}

// recordEvent writes one line of what a person did; failures are logged,
// never returned — an event is a fact about the past, not a step of the
// present.
func (s *Service) recordEvent(ctx context.Context, userID int64, kind string, payload map[string]any) {
	raw, _ := json.Marshal(payload)
	if _, err := s.store.Pool().Exec(ctx, `INSERT INTO events (user_id, kind, payload) VALUES ($1, $2, $3)`, userID, kind, raw); err != nil {
		s.log.Warn("event", zap.String("kind", kind), zap.Error(err))
	}
}

// RebuildLifecycles is the daily pass, exposed for the sync loop and the
// admin.
func (s *Service) RebuildLifecycles(ctx context.Context) (int, error) {
	return lifecycle.New(s.store.Pool()).Rebuild(ctx)
}

/* ---- Notifications ------------------------------------------------------ */

type Notification struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	Title     string          `json:"title"`
	Body      string          `json:"body"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
	ReadAt    *time.Time      `json:"read_at,omitempty"`
	ActedAt   *time.Time      `json:"acted_at,omitempty"`
}

func (s *Service) Notifications(ctx context.Context, userID int64, limit int) ([]Notification, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT id, kind, title, body, payload, created_at, read_at, acted_at
		  FROM notifications
		 WHERE user_id = $1 AND dismissed_at IS NULL
		 ORDER BY created_at DESC LIMIT $2`, userID, limit)
	if err != nil {
		return nil, apperr.Internal("failed to read notifications", err)
	}
	defer rows.Close()
	out := make([]Notification, 0, limit)
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.Kind, &n.Title, &n.Body, &n.Payload, &n.CreatedAt, &n.ReadAt, &n.ActedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Service) MarkNotification(ctx context.Context, userID, id int64, action string) error {
	col := "read_at"
	if action == "dismiss" {
		col = "dismissed_at"
	}
	_, err := s.store.Pool().Exec(ctx, `UPDATE notifications SET `+col+` = COALESCE(`+col+`, now()) WHERE id = $1 AND user_id = $2`, id, userID)
	if err != nil {
		return apperr.Internal("failed to mark notification", err)
	}
	return nil
}

/* ---- Admin -------------------------------------------------------------- */

func (s *Service) LifecycleDefaults(ctx context.Context) ([]lifecycle.Default, error) {
	rows, err := lifecycle.New(s.store.Pool()).Defaults(ctx)
	if err != nil {
		return nil, apperr.Internal("failed to read lifecycle defaults", err)
	}
	for i := range rows {
		rows[i].StepRU = profile.StepRU[rows[i].Step]
		if rows[i].Step == "default" {
			rows[i].StepRU = "всё остальное"
		}
	}
	return rows, nil
}

func (s *Service) SetLifecycleDefault(ctx context.Context, d lifecycle.Default) error {
	if err := lifecycle.New(s.store.Pool()).SetDefault(ctx, d); err != nil {
		return apperr.BadRequest(err.Error())
	}
	return nil
}

func (s *Service) SetProductLifecycle(ctx context.Context, productID int64, usageDays, shelfLifeDays int) error {
	if usageDays < 0 || shelfLifeDays < 0 || usageDays > 3650 || shelfLifeDays > 3650 {
		return apperr.BadRequest("сроки должны быть от 0 до 3650 дней")
	}
	if err := lifecycle.New(s.store.Pool()).SetProduct(ctx, productID, usageDays, shelfLifeDays); err != nil {
		return apperr.Internal("failed to set lifecycle", err)
	}
	return nil
}

// lifecycleInfo reads the numbers for a page of catalogue rows.
func (s *Service) lifecycleInfo(ctx context.Context, ids []int64) map[int64]dto.ProductLifecycleInfo {
	out := map[int64]dto.ProductLifecycleInfo{}
	if len(ids) == 0 {
		return out
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, COALESCE(p.usage_days, 0), COALESCE(p.shelf_life_days, 0),
		       COALESCE(p.usage_days, d.usage_days, dd.usage_days),
		       COALESCE(p.shelf_life_days, d.shelf_life_days, dd.shelf_life_days),
		       COALESCE(f.step, '')
		  FROM products p
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		  LEFT JOIN lifecycle_defaults d ON d.step = f.step
		  LEFT JOIN lifecycle_defaults dd ON dd.step = 'default'
		 WHERE p.id = ANY($1::bigint[])`, ids)
	if err != nil {
		s.log.Warn("lifecycle info", zap.Error(err))
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var info dto.ProductLifecycleInfo
		if err := rows.Scan(&id, &info.UsageDays, &info.ShelfLifeDays, &info.EffectiveUsage, &info.EffectiveShelf, &info.Step); err != nil {
			continue
		}
		info.StepRU = profile.StepRU[info.Step]
		out[id] = info
	}
	return out
}

// ruDate prints an ISO date the way a sentence does.
func ruDate(iso string) string {
	t, err := time.Parse("2006-01-02", iso)
	if err != nil {
		return iso
	}
	months := []string{"января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
	return fmt.Sprintf("%d %s", t.Day(), months[t.Month()-1])
}
