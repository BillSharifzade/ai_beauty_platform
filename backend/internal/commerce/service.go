package commerce

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Durations the protocol publishes and then honours.
//
// Fifteen minutes to hold stock is long enough for an agent to check with a
// person and short enough that a crashed agent does not empty a shelf on paper
// for an afternoon. The quote expires with it: a price held after the
// reservation lapses is a price with nothing behind it.
const (
	ReservationTTL = 15 * time.Minute
	MaxLineItems   = 40
)

var (
	ErrUnauthorised = errors.New("ключ не распознан")
	ErrForbidden    = errors.New("недостаточно прав")
	ErrNotFound     = errors.New("сессия не найдена")
	ErrExpired      = errors.New("резерв истёк — соберите корзину заново")
)

// Service implements the protocol against the catalogue.
type Service struct {
	pool *pgxpool.Pool
}

func NewService(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Agent is a caller, once its key has been recognised.
type Agent struct {
	ID             int64
	TenantID       int64
	Name           string
	Scopes         []string
	MaxOrderAmount *float64
}

func (a *Agent) Can(scope string) bool {
	for _, s := range a.Scopes {
		if s == scope {
			return true
		}
	}
	return false
}

// Authenticate resolves an API key.
//
// The key is compared by hash, and the lookup is by hash too — so a key is
// never in a query parameter, a log line or an index that could be read back.
func (s *Service) Authenticate(ctx context.Context, key string) (*Agent, error) {
	if key == "" {
		return nil, ErrUnauthorised
	}

	sum := sha256.Sum256([]byte(key))
	hash := hex.EncodeToString(sum[:])

	a := &Agent{}
	err := s.pool.QueryRow(ctx, `
		UPDATE commerce_agents SET last_seen_at = now()
		 WHERE api_key_hash = $1 AND is_active
		 RETURNING id, tenant_id, name, scopes, max_order_amount`, hash,
	).Scan(&a.ID, &a.TenantID, &a.Name, &a.Scopes, &a.MaxOrderAmount)

	if err == pgx.ErrNoRows {
		return nil, ErrUnauthorised
	}
	if err != nil {
		return nil, fmt.Errorf("authenticate: %w", err)
	}
	return a, nil
}

// Manifest describes one shop to an agent.
func (s *Service) Manifest(ctx context.Context, a *Agent, sourceID int16) (*Manifest, error) {
	m := &Manifest{Protocol: "beauty-commerce", Version: "1.0"}

	err := s.pool.QueryRow(ctx, `
		SELECT src.code, src.name, t.currency, t.timezone
		  FROM sources src JOIN tenants t ON t.id = src.tenant_id
		 WHERE src.id = $1 AND src.tenant_id = $2`, sourceID, a.TenantID,
	).Scan(&m.Shop.Code, &m.Shop.Name, &m.Shop.Currency, &m.Shop.Timezone)
	if err != nil {
		return nil, ErrNotFound
	}

	m.Capabilities = []string{"catalogue", "search", "substitutes", "reservation", "checkout"}
	m.Limits.ReservationSeconds = int(ReservationTTL.Seconds())
	m.Limits.QuoteSeconds = int(ReservationTTL.Seconds())
	m.Limits.MaxLineItems = MaxLineItems
	if a.MaxOrderAmount != nil {
		m.Limits.MaxOrderAmount = *a.MaxOrderAmount
	}

	// The vocabularies are sent rather than assumed. A shop selling only
	// skincare has no shade families, and an agent that hard-codes the list
	// will ask for things that cannot exist here.
	if err := s.fillVocabularies(ctx, sourceID, m); err != nil {
		return nil, err
	}

	m.Endpoints = map[string]string{
		"manifest": "/commerce/manifest",
		"search":   "/commerce/search",
		"session":  "/commerce/sessions",
	}

	return m, nil
}

func (s *Service) fillVocabularies(ctx context.Context, sourceID int16, m *Manifest) error {
	queries := []struct {
		sql  string
		dest *[]string
		arg  bool
	}{
		{`SELECT DISTINCT product_type FROM products
		   WHERE source = $1 AND product_type IS NOT NULL AND deleted_at IS NULL
		   ORDER BY 1`, &m.Vocabularies.ProductTypes, true},
		{`SELECT code FROM skin_types ORDER BY code`, &m.Vocabularies.SkinTypes, false},
		{`SELECT code FROM skin_concerns ORDER BY code`, &m.Vocabularies.Concerns, false},
		{`SELECT inci FROM beauty_actives ORDER BY inci`, &m.Vocabularies.Actives, false},
	}

	for _, q := range queries {
		var rows pgx.Rows
		var err error
		if q.arg {
			rows, err = s.pool.Query(ctx, q.sql, sourceID)
		} else {
			rows, err = s.pool.Query(ctx, q.sql)
		}
		if err != nil {
			return fmt.Errorf("vocabulary: %w", err)
		}
		for rows.Next() {
			var v string
			if err := rows.Scan(&v); err != nil {
				rows.Close()
				return err
			}
			*q.dest = append(*q.dest, v)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
	}
	return nil
}

// Search answers a structured query with real availability.
func (s *Service) Search(ctx context.Context, a *Agent, sourceID int16, q Query) (*SearchResult, error) {
	limit := q.Limit
	if limit <= 0 || limit > 50 {
		limit = 12
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.ext_id, p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       p.qualifiers, COALESCE(p.texture,''), p.price,
		       COALESCE(av.available, 0)::int,
		       COALESCE(p.volume_ml, 0), p.unit_count, p.actives,
		       p.skin_types, p.concerns, COALESCE(p.spf, 0),
		       p.is_decorative, COALESCE(p.shade,''), COALESCE(p.shade_family,''),
		       COALESCE(p.finish,''), COALESCE(p.pao_months, 0),
		       (av.nearest_expiry - CURRENT_DATE)::int
		  FROM products p
		  LEFT JOIN product_availability av ON av.product_id = p.id
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND ($2 = '' OR p.product_type = $2)
		   AND ($3 = '' OR lower(COALESCE(p.brand,'')) = lower($3))
		   AND ($4 <= 0 OR p.price <= $4)
		   AND ($5 <= 0 OR COALESCE(p.spf, 0) >= $5)
		   AND (cardinality($6::text[]) = 0 OR p.skin_types && $6::text[])
		   AND (cardinality($7::text[]) = 0 OR p.concerns && $7::text[])
		   AND (cardinality($8::text[]) = 0 OR EXISTS (
		        SELECT 1 FROM jsonb_array_elements(p.actives) el
		         WHERE el->>'inci' = ANY($8::text[])
		   ))
		   AND (NOT $9 OR COALESCE(av.available, 0) > 0)
		   AND ($10 = '' OR p.name ILIKE '%' || $10 || '%')
		 ORDER BY COALESCE(av.available, 0) > 0 DESC, p.price
		 LIMIT $11`,
		sourceID, q.Type, q.Brand, q.MaxPrice, q.MinSPF,
		orEmpty(q.SkinTypes), orEmpty(q.Concerns), orEmpty(q.Actives),
		q.InStockOnly, q.Text, limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()

	res := &SearchResult{Products: []Product{}}
	currency := "TJS"

	for rows.Next() {
		var (
			p       Product
			actives []byte
			expires *int
		)
		if err := rows.Scan(&p.ID, &p.SKU, &p.Name, &p.Brand, &p.Type,
			&p.Qualifiers, &p.Texture, &p.Price, &p.Available,
			&p.VolumeML, &p.UnitCount, &actives,
			&p.SkinTypes, &p.Concerns, &p.SPF,
			&p.IsDecorative, &p.Shade, &p.ShadeFamily, &p.Finish, &p.PAOMonths,
			&expires); err != nil {
			return nil, err
		}

		p.Currency = currency
		p.ExpiresInDays = expires

		if len(actives) > 0 {
			var parsed []struct {
				INCI    string   `json:"inci"`
				RU      string   `json:"ru"`
				Percent *float64 `json:"percent"`
			}
			if err := json.Unmarshal(actives, &parsed); err == nil {
				for _, x := range parsed {
					p.Actives = append(p.Actives, Active{INCI: x.INCI, Name: x.RU, Percent: x.Percent})
				}
			}
		}

		if p.Available == 0 {
			res.Notices = append(res.Notices, Notice{
				Code: NoticeOutOfStock, ProductID: p.ID,
				Message: p.Name + " — сейчас нет в наличии",
			})
		}
		if expires != nil && *expires < 90 {
			res.Notices = append(res.Notices, Notice{
				Code: NoticeExpirySoon, ProductID: p.ID,
				Message: fmt.Sprintf("%s — ближайшая партия годна ещё %d дн.", p.Name, *expires),
			})
		}

		res.Products = append(res.Products, p)
	}

	if err := rows.Err(); err != nil {
		return nil, err
	}

	// The refusal that defines this protocol.
	//
	// An agent that asked for a shade and found nothing is told plainly that
	// we will not guess one — not offered "something similar" that will arrive
	// wrong on a face. The alternative is a protocol whose every answer must
	// be treated as possibly invented.
	if strings.Contains(strings.ToLower(q.Text), "оттен") && len(res.Products) == 0 {
		res.Notices = append(res.Notices, Notice{
			Code: NoticeShadeUnknown,
			Message: "Оттенок по описанию не подбираем: два похожих по названию тона могут " +
				"по-разному лечь. Запросите конкретный артикул или всю линейку.",
		})
	}

	return res, nil
}

// CreateSession opens a checkout.
func (s *Service) CreateSession(ctx context.Context, a *Agent, sourceID int16, mandateID *int64, idempotencyKey string) (*Session, error) {
	if !a.Can("checkout") {
		return nil, ErrForbidden
	}

	// A replayed create returns the original rather than a second session. An
	// agent that retries after a timeout must not end up holding two baskets
	// and two reservations of the same stock.
	if idempotencyKey != "" {
		var token string
		err := s.pool.QueryRow(ctx,
			`SELECT token FROM commerce_sessions WHERE agent_id = $1 AND idempotency_key = $2`,
			a.ID, idempotencyKey).Scan(&token)
		if err == nil {
			return s.GetSession(ctx, a, token)
		}
		if err != pgx.ErrNoRows {
			return nil, err
		}
	}

	token, err := newToken()
	if err != nil {
		return nil, err
	}

	var currency string
	if err := s.pool.QueryRow(ctx,
		`SELECT currency FROM tenants WHERE id = $1`, a.TenantID).Scan(&currency); err != nil {
		return nil, err
	}

	var id int64
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO commerce_sessions
		    (token, tenant_id, agent_id, mandate_id, source, currency, idempotency_key)
		VALUES ($1,$2,$3,$4,$5,$6,$7) RETURNING id`,
		token, a.TenantID, a.ID, mandateID, sourceID, currency,
		nullIfEmpty(idempotencyKey)).Scan(&id); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}

	return s.GetSession(ctx, a, token)
}

// AddItem puts a product in the basket and holds the stock.
//
// Reserving at add time rather than at checkout is the decision that makes
// "available" mean anything. An agent that is told five are available, spends
// ninety seconds confirming with a person and finds four has been given a
// number that was true and useless.
func (s *Service) AddItem(ctx context.Context, a *Agent, token string, productID int64, qty int) (*Session, error) {
	if qty <= 0 {
		return nil, fmt.Errorf("количество должно быть больше нуля")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var sessionID int64
	var status string
	if err := tx.QueryRow(ctx,
		`SELECT id, status::text FROM commerce_sessions
		  WHERE token = $1 AND agent_id = $2 FOR UPDATE`,
		token, a.ID).Scan(&sessionID, &status); err != nil {
		return nil, ErrNotFound
	}
	if status != "open" && status != "ready" {
		return nil, fmt.Errorf("сессия в состоянии %s — изменить нельзя", status)
	}

	var count int
	if err := tx.QueryRow(ctx,
		`SELECT count(*) FROM commerce_session_items WHERE session_id = $1`, sessionID).Scan(&count); err != nil {
		return nil, err
	}
	if count >= MaxLineItems {
		return nil, fmt.Errorf("в корзине уже %d позиций — это предел", MaxLineItems)
	}

	var price float64
	var name string
	if err := tx.QueryRow(ctx,
		`SELECT name, price FROM products WHERE id = $1 AND deleted_at IS NULL`,
		productID).Scan(&name, &price); err != nil {
		return nil, fmt.Errorf("товар не найден")
	}

	// Reserve FEFO, batch by batch, so the units held are the ones that would
	// actually be picked — and so a short-dated batch is not quietly left for
	// someone else while fresh stock is held for an agent.
	reserved, err := reserveFEFO(ctx, tx, sessionID, productID, qty)
	if err != nil {
		return nil, err
	}

	if reserved == 0 {
		return nil, fmt.Errorf("нет в наличии")
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO commerce_session_items (session_id, product_id, qty, unit_price)
		VALUES ($1,$2,$3,$4)
		ON CONFLICT (session_id, product_id) DO UPDATE
		   SET qty = commerce_session_items.qty + EXCLUDED.qty`,
		sessionID, productID, reserved, price); err != nil {
		return nil, err
	}

	notices := []Notice{}
	if reserved < qty {
		notices = append(notices, Notice{
			Code: NoticePartial, ProductID: productID,
			Message: fmt.Sprintf("%s — зарезервировано %d из %d запрошенных", name, reserved, qty),
		})
	}

	if err := retotal(ctx, tx, sessionID, notices); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return s.GetSession(ctx, a, token)
}

func reserveFEFO(ctx context.Context, tx pgx.Tx, sessionID, productID int64, want int) (int, error) {
	rows, err := tx.Query(ctx, `
		SELECT b.id,
		       b.qty_on_hand - COALESCE((
		           SELECT SUM(r.qty) FROM commerce_reservations r
		            WHERE r.batch_id = b.id AND r.released_at IS NULL AND r.expires_at > now()
		       ), 0) AS free
		  FROM inventory_batches b
		 WHERE b.product_id = $1 AND b.qty_on_hand > 0
		 ORDER BY b.expiry_date NULLS LAST
		 FOR UPDATE`, productID)
	if err != nil {
		return 0, fmt.Errorf("reserve: %w", err)
	}

	type slot struct {
		id   int64
		free int
	}
	var slots []slot
	for rows.Next() {
		var sl slot
		if err := rows.Scan(&sl.id, &sl.free); err != nil {
			rows.Close()
			return 0, err
		}
		if sl.free > 0 {
			slots = append(slots, sl)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}

	taken := 0
	for _, sl := range slots {
		if taken >= want {
			break
		}
		n := want - taken
		if n > sl.free {
			n = sl.free
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO commerce_reservations (session_id, batch_id, qty, expires_at)
			VALUES ($1, $2, $3, now() + $4::interval)`,
			sessionID, sl.id, n, ReservationTTL.String()); err != nil {
			return 0, err
		}
		taken += n
	}

	return taken, nil
}

func retotal(ctx context.Context, tx pgx.Tx, sessionID int64, notices []Notice) error {
	payload, err := json.Marshal(notices)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE commerce_sessions s
		   SET subtotal = COALESCE(x.total, 0),
		       total    = COALESCE(x.total, 0),
		       status   = CASE WHEN COALESCE(x.n, 0) > 0 THEN 'ready'::commerce_session_status
		                       ELSE 'open'::commerce_session_status END,
		       quote_expires_at = now() + $2::interval,
		       notices  = $3,
		       updated_at = now()
		  FROM (
		      SELECT SUM(qty * unit_price) AS total, count(*) AS n
		        FROM commerce_session_items WHERE session_id = $1
		  ) x
		 WHERE s.id = $1`, sessionID, ReservationTTL.String(), string(payload))
	return err
}

// GetSession reads a session back.
func (s *Service) GetSession(ctx context.Context, a *Agent, token string) (*Session, error) {
	out := &Session{Items: []SessionItem{}}

	var id int64
	var notices []byte

	err := s.pool.QueryRow(ctx, `
		SELECT id, token, status::text, currency, subtotal, total,
		       quote_expires_at, notices, created_at
		  FROM commerce_sessions WHERE token = $1 AND agent_id = $2`,
		token, a.ID,
	).Scan(&id, &out.Token, &out.Status, &out.Currency, &out.Subtotal, &out.Total,
		&out.QuoteExpiresAt, &notices, &out.CreatedAt)
	if err != nil {
		return nil, ErrNotFound
	}

	if len(notices) > 0 {
		_ = json.Unmarshal(notices, &out.Notices)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT i.product_id, p.name, i.qty, i.unit_price,
		       COALESCE(i.requested_product_id, 0), COALESCE(i.substitution_reason,'')
		  FROM commerce_session_items i
		  JOIN products p ON p.id = i.product_id
		 WHERE i.session_id = $1 ORDER BY i.id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var it SessionItem
		if err := rows.Scan(&it.ProductID, &it.Name, &it.Qty, &it.UnitPrice,
			&it.RequestedProductID, &it.SubstitutionReason); err != nil {
			return nil, err
		}
		it.LineTotal = float64(it.Qty) * it.UnitPrice
		out.Items = append(out.Items, it)
	}

	// A lapsed quote is reported, not silently refreshed. The agent has
	// already told a person a price; it needs to know that price is no longer
	// held so it can ask again rather than charge a different one.
	if out.QuoteExpiresAt != nil && time.Now().After(*out.QuoteExpiresAt) &&
		(out.Status == "open" || out.Status == "ready") {
		out.Status = "expired"
		out.Notices = append(out.Notices, Notice{
			Code:    NoticePriceChanged,
			Message: "резерв и цена истекли — соберите корзину заново",
		})
	}

	return out, rows.Err()
}

// Complete turns a session into an order.
func (s *Service) Complete(ctx context.Context, a *Agent, token string) (*Session, error) {
	if !a.Can("checkout") {
		return nil, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		id        int64
		status    string
		total     float64
		expiresAt *time.Time
		mandateID *int64
	)
	if err := tx.QueryRow(ctx, `
		SELECT id, status::text, total, quote_expires_at, mandate_id
		  FROM commerce_sessions WHERE token = $1 AND agent_id = $2 FOR UPDATE`,
		token, a.ID).Scan(&id, &status, &total, &expiresAt, &mandateID); err != nil {
		return nil, ErrNotFound
	}

	if status == "completed" {
		// Idempotent by design: a retried completion returns the same order
		// rather than charging twice.
		return s.GetSession(ctx, a, token)
	}
	if status != "ready" {
		return nil, fmt.Errorf("сессия в состоянии %s — оплатить нельзя", status)
	}
	if expiresAt != nil && time.Now().After(*expiresAt) {
		return nil, ErrExpired
	}

	if a.MaxOrderAmount != nil && total > *a.MaxOrderAmount {
		return nil, fmt.Errorf("сумма %.2f превышает потолок для этого агента", total)
	}

	// The mandate, if one was presented. Checked here rather than at add time
	// because the amount is only final now — and a person's authorisation is
	// about what is spent, not about what was browsed.
	if mandateID != nil {
		if err := consumeMandate(ctx, tx, *mandateID, total); err != nil {
			return nil, err
		}
	}

	// Stock leaves the shelf. The reservations are released in the same
	// statement that decrements the batches, so there is no instant in which
	// the units are neither held nor sold.
	if _, err := tx.Exec(ctx, `
		UPDATE inventory_batches b
		   SET qty_on_hand = b.qty_on_hand - r.qty, updated_at = now()
		  FROM commerce_reservations r
		 WHERE r.batch_id = b.id AND r.session_id = $1 AND r.released_at IS NULL`, id); err != nil {
		return nil, fmt.Errorf("decrement stock: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`UPDATE commerce_reservations SET released_at = now()
		  WHERE session_id = $1 AND released_at IS NULL`, id); err != nil {
		return nil, err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE commerce_sessions SET status = 'completed', completed_at = now(), updated_at = now()
		  WHERE id = $1`, id); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	return s.GetSession(ctx, a, token)
}

func consumeMandate(ctx context.Context, tx pgx.Tx, mandateID int64, amount float64) error {
	m := &Mandate{}
	if err := tx.QueryRow(ctx, `
		SELECT id, max_amount, used_amount, allow_types, deny_types, expires_at
		  FROM commerce_mandates
		 WHERE id = $1 AND revoked_at IS NULL FOR UPDATE`, mandateID,
	).Scan(&m.ID, &m.MaxAmount, &m.UsedAmount, &m.AllowTypes, &m.DenyTypes, &m.ExpiresAt); err != nil {
		return fmt.Errorf("разрешение не найдено или отозвано")
	}

	if ok, why := m.Permits("", amount); !ok {
		return errors.New(why)
	}

	_, err := tx.Exec(ctx,
		`UPDATE commerce_mandates SET used_amount = used_amount + $2 WHERE id = $1`,
		mandateID, amount)
	return err
}

// Cancel abandons a session and returns the stock.
func (s *Service) Cancel(ctx context.Context, a *Agent, token string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	if err := tx.QueryRow(ctx,
		`SELECT id FROM commerce_sessions WHERE token = $1 AND agent_id = $2 FOR UPDATE`,
		token, a.ID).Scan(&id); err != nil {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx,
		`UPDATE commerce_reservations SET released_at = now()
		  WHERE session_id = $1 AND released_at IS NULL`, id); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`UPDATE commerce_sessions SET status = 'cancelled', updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// ReleaseExpired returns stock held by sessions nobody came back to.
//
// Called from the worker. Without it a crashed agent's basket holds units
// until the row is noticed by a human, and the shelf looks emptier than it is.
func (s *Service) ReleaseExpired(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE commerce_reservations SET released_at = now()
		 WHERE released_at IS NULL AND expires_at < now()`)
	if err != nil {
		return 0, err
	}

	if _, err := s.pool.Exec(ctx, `
		UPDATE commerce_sessions SET status = 'expired', updated_at = now()
		 WHERE status IN ('open','ready') AND quote_expires_at < now()`); err != nil {
		return 0, err
	}

	return tag.RowsAffected(), nil
}

// IssueKey creates an agent and returns its key once.
func (s *Service) IssueKey(ctx context.Context, tenantID int64, code, name string, scopes []string) (string, error) {
	key, err := newToken()
	if err != nil {
		return "", err
	}

	sum := sha256.Sum256([]byte(key))

	if _, err := s.pool.Exec(ctx, `
		INSERT INTO commerce_agents (tenant_id, code, name, api_key_hash, scopes)
		VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (tenant_id, code) DO UPDATE
		   SET api_key_hash = EXCLUDED.api_key_hash, scopes = EXCLUDED.scopes, is_active = true`,
		tenantID, code, name, hex.EncodeToString(sum[:]), scopes); err != nil {
		return "", err
	}

	return key, nil
}

func newToken() (string, error) {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}
