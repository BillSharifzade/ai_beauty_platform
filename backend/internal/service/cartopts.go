package service

import (
	"context"
	"strings"
	"time"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
)

// SetCartOptions writes the gift and pickup choices onto the session's draft
// cart. Called by the confirm handler first, so a confirmed cart carries
// them; a failure here is the buyer's to fix (a bad slot), not the shop's.
func (s *Service) SetCartOptions(ctx context.Context, userID, sessionID int64, req dto.ConfirmCartRequest) error {
	if !req.GiftWrap && req.GiftCard == "" && req.PickupSource == "" && req.PickupSlot == "" {
		return nil
	}
	if _, err := s.ownedSession(ctx, userID, sessionID); err != nil {
		return err
	}
	if len(req.GiftCard) > 300 {
		return apperr.BadRequest("текст открытки — до 300 знаков")
	}
	var slot *time.Time
	if req.PickupSlot != "" {
		t, err := time.Parse(time.RFC3339, req.PickupSlot)
		if err != nil {
			return apperr.BadRequest("слот самовывоза: дата и время в формате RFC 3339")
		}
		if t.Before(time.Now().Add(-time.Hour)) {
			return apperr.BadRequest("слот самовывоза уже прошёл")
		}
		slot = &t
	}
	if req.PickupSource != "" {
		var n int
		if err := s.store.Pool().QueryRow(ctx, `SELECT count(*) FROM sources WHERE code = $1 AND status = 'live'`, req.PickupSource).Scan(&n); err != nil || n == 0 {
			return apperr.BadRequest("такого магазина для самовывоза нет")
		}
	}
	tag, err := s.store.Pool().Exec(ctx, `
		UPDATE carts SET gift_wrap = $2, gift_card = NULLIF($3, ''), pickup_source = NULLIF($4, ''), pickup_slot = $5, updated_at = now()
		 WHERE session_id = $1 AND status = 'draft'`,
		sessionID, req.GiftWrap, strings.TrimSpace(req.GiftCard), req.PickupSource, slot)
	if err != nil {
		return apperr.Internal("failed to save cart options", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound("нечего подтверждать: корзина не собрана")
	}
	return nil
}
