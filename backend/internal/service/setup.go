package service

import (
	"context"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/push"
)

// SetupStatus reads the deployment for the settings page.
//
// Two queries of subselects rather than twenty round trips, and every status
// compared as text so the same SQL works whether a column is an enum or a
// string. Nothing here writes: the demo catalogue that this page used to
// load is gone with the two shops it belonged to, and the real one arrives
// through the sources and the loader in cmd/synth.
func (s *Service) SetupStatus(ctx context.Context) (*dto.SetupStatus, error) {
	pool := s.store.Pool()
	st := &dto.SetupStatus{}

	err := pool.QueryRow(ctx, `
		SELECT COALESCE((SELECT max(version_id) FROM goose_db_version WHERE is_applied), 0),
		       COALESCE((SELECT name FROM tenants ORDER BY id LIMIT 1), ''),
		       COALESCE((SELECT currency FROM tenants ORDER BY id LIMIT 1), ''),
		       (SELECT count(*) FROM products WHERE deleted_at IS NULL),
		       (SELECT count(*) FROM products p
		          JOIN product_availability av ON av.product_id = p.id
		         WHERE p.deleted_at IS NULL AND av.available > 0),
		       (SELECT count(*) FROM products WHERE deleted_at IS NULL AND COALESCE(enrich_hash, '') <> ''),
		       (SELECT count(*) FROM products WHERE deleted_at IS NULL AND embedding IS NOT NULL),
		       (SELECT count(*) FROM products WHERE deleted_at IS NULL AND COALESCE(name_tg, '') <> ''),
		       (SELECT count(*) FROM products WHERE deleted_at IS NULL AND COALESCE(image_url, '') <> ''),
		       (SELECT count(*) FROM sources WHERE status::text = 'live'),
		       (SELECT count(*) FROM sources WHERE status::text = 'draft'),
		       (SELECT count(*) FROM sources WHERE status::text = 'disabled'),
		       (SELECT count(*) FROM users),
		       (SELECT count(*) FROM users WHERE role::text IN ('admin', 'superadmin')),
		       (SELECT count(*) FROM push_subscriptions)`,
	).Scan(&st.SchemaVersion, &st.Tenant, &st.Currency,
		&st.Products, &st.InStock, &st.Structured, &st.Embedded, &st.Translated, &st.WithImages,
		&st.SourcesLive, &st.SourcesDraft, &st.SourcesDisabled,
		&st.Users, &st.Admins, &st.PushSubscriptions)
	if err != nil {
		return nil, apperr.Internal("failed to read setup status", err)
	}

	err = pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM receipts),
		       (SELECT min(sold_at) FROM receipts),
		       (SELECT max(sold_at) FROM receipts),
		       (SELECT count(*) FROM demand_forecasts),
		       (SELECT max(computed_at) FROM demand_forecasts),
		       (SELECT count(*) FROM markdowns WHERE status::text = 'active'),
		       (SELECT count(*) FROM repeat_predictions),
		       (SELECT max(computed_at) FROM repeat_predictions),
		       (SELECT count(*) FROM purchase_orders),
		       (SELECT count(*) FROM purchase_orders WHERE status::text = 'sent'),
		       (SELECT count(*) FROM digests),
		       (SELECT max(period_date)::timestamptz FROM digests)`,
	).Scan(&st.Receipts, &st.ReceiptsFrom, &st.ReceiptsTo,
		&st.Forecasts, &st.ForecastAt, &st.Markdowns,
		&st.RepeatPairs, &st.RepeatAt, &st.Orders, &st.OrdersSent,
		&st.Digests, &st.DigestAt)
	if err != nil {
		return nil, apperr.Internal("failed to read pass status", err)
	}

	st.PushConfigured = push.NewSenderFromEnv().Enabled()
	st.LLMConfigured = s.cfg.OpenAI.APIKey != ""
	st.LLMModel = s.cfg.OpenAI.Model
	st.Seeded = st.Products > 0
	return st, nil
}
