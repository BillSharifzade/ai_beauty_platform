package service

import (
	"context"
	"time"

	"beauty-ai/internal/apperr"
)

// PriceAlert is «сообщить, когда подешевеет» for one product.
type PriceAlert struct {
	ID        int64   `json:"id"`
	ProductID int64   `json:"product_id"`
	Name      string  `json:"name"`
	ImageURL  string  `json:"image_url,omitempty"`
	PriceAt   float64 `json:"price_at"`
	PriceNow  float64 `json:"price_now"`
	CreatedAt string  `json:"created_at"`
	FiredAt   string  `json:"fired_at,omitempty"`
}

func (s *Service) SetPriceAlert(ctx context.Context, userID, productID int64) (*PriceAlert, error) {
	var a PriceAlert
	var created time.Time
	err := s.store.Pool().QueryRow(ctx, `
		INSERT INTO product_alerts (user_id, product_id, price_at)
		SELECT $1, p.id, p.price FROM products p WHERE p.id = $2 AND p.deleted_at IS NULL
		ON CONFLICT (user_id, product_id) DO UPDATE SET price_at = EXCLUDED.price_at, fired_at = NULL, created_at = now()
		RETURNING id, product_id, price_at, created_at`, userID, productID).Scan(&a.ID, &a.ProductID, &a.PriceAt, &created)
	if err != nil {
		return nil, apperr.NotFound("товара нет")
	}
	a.CreatedAt = created.Format(time.RFC3339)
	a.PriceNow = a.PriceAt
	_ = s.store.Pool().QueryRow(ctx, `SELECT name, COALESCE(image_url, '') FROM products WHERE id = $1`, productID).Scan(&a.Name, &a.ImageURL)
	return &a, nil
}

func (s *Service) DeletePriceAlert(ctx context.Context, userID, productID int64) error {
	_, err := s.store.Pool().Exec(ctx, `DELETE FROM product_alerts WHERE user_id = $1 AND product_id = $2`, userID, productID)
	if err != nil {
		return apperr.Internal("failed to delete alert", err)
	}
	return nil
}

func (s *Service) PriceAlerts(ctx context.Context, userID int64) ([]PriceAlert, error) {
	rows, err := s.store.Pool().Query(ctx, `
		SELECT a.id, a.product_id, p.name, COALESCE(p.image_url, ''), a.price_at, p.price, a.created_at, a.fired_at
		  FROM product_alerts a JOIN products p ON p.id = a.product_id
		 WHERE a.user_id = $1 ORDER BY a.created_at DESC`, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read alerts", err)
	}
	defer rows.Close()
	out := []PriceAlert{}
	for rows.Next() {
		var a PriceAlert
		var created time.Time
		var fired *time.Time
		if err := rows.Scan(&a.ID, &a.ProductID, &a.Name, &a.ImageURL, &a.PriceAt, &a.PriceNow, &created, &fired); err != nil {
			return nil, apperr.Internal("failed to read alerts", err)
		}
		a.CreatedAt = created.Format(time.RFC3339)
		if fired != nil {
			a.FiredAt = fired.Format(time.RFC3339)
		}
		out = append(out, a)
	}
	return out, nil
}

// VoteMessage records 👍/👎 on one of the assistant's answers.
func (s *Service) VoteMessage(ctx context.Context, userID, sessionID, messageID int64, vote int, note string) error {
	if vote != 1 && vote != -1 {
		return apperr.BadRequest("оценка: 1 или -1")
	}
	if len(note) > 300 {
		return apperr.BadRequest("слишком длинная заметка")
	}
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return err
	}
	tag, err := s.store.Pool().Exec(ctx, `
		UPDATE chat_messages SET vote = $3, vote_note = NULLIF($4, ''), voted_at = now()
		 WHERE id = $1 AND session_id = $2 AND role = 'assistant'`, messageID, sessionID, vote, note)
	if err != nil {
		return apperr.Internal("failed to save the vote", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound("сообщения нет")
	}
	s.recordEvent(ctx, userID, "message_vote", map[string]any{"session_id": sessionID, "message_id": messageID, "vote": vote})
	return nil
}

// SetLang stores the language the assistant answers in.
func (s *Service) SetLang(ctx context.Context, userID int64, lang string) error {
	if lang != "ru" && lang != "tg" {
		return apperr.BadRequest("язык: ru или tg")
	}
	_, err := s.store.Pool().Exec(ctx, `
		INSERT INTO user_settings (user_id, lang) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET lang = EXCLUDED.lang, updated_at = now()`, userID, lang)
	if err != nil {
		return apperr.Internal("failed to save the language", err)
	}
	return nil
}
