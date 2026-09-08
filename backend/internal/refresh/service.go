package refresh

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/apperr"
)

// Service reads and writes the programme.
type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// Tenant is the chain the programme belongs to. One per deployment for now,
// resolved in one place for the reason the analytics resolve it in one
// place: the day a second chain connects, every query here must filter.
func (s *Service) Tenant(ctx context.Context) (int64, error) {
	var id int64
	if err := s.pool.QueryRow(ctx, `SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		return 0, apperr.NotFound("ни один магазин ещё не подключён")
	}
	return id, nil
}

/* ---- Shapes -------------------------------------------------------------- */

// Item is one line of a bag: what, of what, how many, worth how much.
type Item struct {
	ID          int64  `json:"id"`
	ProductID   *int64 `json:"product_id,omitempty"`
	ProductName string `json:"product_name"`
	Brand       string `json:"brand,omitempty"`
	ImageURL    string `json:"image_url,omitempty"`
	Material    string `json:"material"`
	Qty         int    `json:"qty"`
	Points      int    `json:"points"`
}

// Customer is who brought the bag, for the counter.
type Customer struct {
	UserID int64  `json:"user_id"`
	Phone  string `json:"phone"`
	Name   string `json:"name"`
}

// Return is one bag: declared, then decided.
type Return struct {
	ID             int64      `json:"id"`
	Code           string     `json:"code"`
	Status         string     `json:"status"`
	Source         *int16     `json:"source,omitempty"`
	SourceName     string     `json:"source_name,omitempty"`
	PointsExpected int        `json:"points_expected"`
	Points         int        `json:"points"`
	Note           string     `json:"note"`
	StaffNote      string     `json:"staff_note"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at,omitempty"`
	Items          []Item     `json:"items"`
	Customer       *Customer  `json:"customer,omitempty"`
}

// MonthPoint is one month of a person's returns.
type MonthPoint struct {
	Month      string `json:"month"`
	Containers int    `json:"containers"`
	Points     int    `json:"points"`
}

// Suggestion is a product the person plausibly has an empty of: something
// in their routine, or something they bought here.
type Suggestion struct {
	ProductID   int64   `json:"product_id"`
	Name        string  `json:"name"`
	Brand       string  `json:"brand,omitempty"`
	ImageURL    string  `json:"image_url,omitempty"`
	ProductType string  `json:"product_type,omitempty"`
	VolumeML    float64 `json:"volume_ml,omitempty"`
	Origin      string  `json:"origin"`
}

// Summary is the programme from one person's side.
type Summary struct {
	Balance       int          `json:"balance"`
	PendingPoints int          `json:"pending_points"`
	Containers    int          `json:"containers"`
	Earned        int          `json:"earned"`
	EarnedRefresh int          `json:"earned_refresh"`
	EarnedBuying  int          `json:"earned_buying"`
	Redeemed      int          `json:"redeemed"`
	Rules         Rules        `json:"rules"`
	Returns       []Return     `json:"returns"`
	Months        []MonthPoint `json:"months"`
	Suggestions   []Suggestion `json:"suggestions"`
}

/* ---- The buyer's side ----------------------------------------------------- */

// Balance is the ledger's sum for one person.
func (s *Service) Balance(ctx context.Context, tenantID, userID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta), 0)::int FROM refresh_ledger
		 WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("balance: %w", err)
	}
	return n, nil
}

// Summary reads everything the tracker's section shows.
func (s *Service) Summary(ctx context.Context, tenantID, userID int64) (*Summary, error) {
	out := &Summary{Rules: CurrentRules(), Returns: []Return{}, Months: []MonthPoint{}, Suggestions: []Suggestion{}}

	var err error
	if out.Balance, err = s.Balance(ctx, tenantID, userID); err != nil {
		return nil, err
	}

	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(points_expected) FILTER (WHERE status = 'pending'), 0)::int,
		       COALESCE((SELECT SUM(i.qty) FROM refresh_items i
		                   JOIN refresh_returns r2 ON r2.id = i.return_id
		                  WHERE r2.user_id = $2 AND r2.tenant_id = $1 AND r2.status = 'accepted'), 0)::int
		  FROM refresh_returns
		 WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID,
	).Scan(&out.PendingPoints, &out.Containers)
	if err != nil {
		return nil, fmt.Errorf("summary: %w", err)
	}

	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta) FILTER (WHERE kind = 'return'), 0)::int,
		       COALESCE(SUM(delta) FILTER (WHERE kind = 'purchase'), 0)::int,
		       COALESCE(-SUM(delta) FILTER (WHERE kind = 'redeem'), 0)::int
		  FROM refresh_ledger WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID,
	).Scan(&out.EarnedRefresh, &out.EarnedBuying, &out.Redeemed)
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}
	out.Earned = out.EarnedRefresh + out.EarnedBuying

	out.Returns, err = s.loadReturns(ctx, false,
		`r.tenant_id = $1 AND r.user_id = $2 ORDER BY r.created_at DESC LIMIT 20`, tenantID, userID)
	if err != nil {
		return nil, err
	}

	out.Months, err = s.months(ctx, tenantID, userID)
	if err != nil {
		return nil, err
	}

	// Best effort: a suggestion list that fails is an empty picker, not a
	// broken page.
	out.Suggestions, _ = s.suggestions(ctx, userID)

	return out, nil
}

// months is the last six months of accepted containers, gaps included.
func (s *Service) months(ctx context.Context, tenantID, userID int64) ([]MonthPoint, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT to_char(date_trunc('month', r.decided_at), 'YYYY-MM'),
		       COALESCE(SUM(i.qty), 0)::int, COALESCE(SUM(i.points), 0)::int
		  FROM refresh_returns r
		  JOIN refresh_items i ON i.return_id = r.id
		 WHERE r.tenant_id = $1 AND r.user_id = $2 AND r.status = 'accepted'
		   AND r.decided_at >= date_trunc('month', now()) - interval '5 months'
		 GROUP BY 1`, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("months: %w", err)
	}
	defer rows.Close()
	by := map[string]MonthPoint{}
	for rows.Next() {
		var m MonthPoint
		if err := rows.Scan(&m.Month, &m.Containers, &m.Points); err != nil {
			return nil, err
		}
		by[m.Month] = m
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]MonthPoint, 0, 6)
	now := time.Now()
	first := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -5, 0)
	for i := 0; i < 6; i++ {
		key := first.AddDate(0, i, 0).Format("2006-01")
		m := by[key]
		m.Month = key
		out = append(out, m)
	}
	return out, nil
}

// suggestions lists products the person has a plan for or has bought here.
func (s *Service) suggestions(ctx context.Context, userID int64) ([]Suggestion, error) {
	rows, err := s.pool.Query(ctx, `
		WITH mine AS (
		    SELECT rs.product_id, 'в плане ухода' AS origin, 0 AS rank
		      FROM routines rt
		      JOIN routine_steps rs ON rs.routine_id = rt.id
		     WHERE rt.user_id = $1 AND rt.ended_on IS NULL AND rs.product_id IS NOT NULL
		    UNION ALL
		    SELECT sel.product_id, 'покупали здесь', 1
		      FROM cart_item_products sel
		      JOIN cart_items ci ON ci.id = sel.item_id
		      JOIN carts c ON c.id = ci.cart_id
		     WHERE c.user_id = $1 AND c.status = 'confirmed'
		),
		best AS (
		    SELECT DISTINCT ON (product_id) product_id, origin
		      FROM mine ORDER BY product_id, rank
		)
		SELECT b.product_id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''),
		       COALESCE(p.product_type, ''), COALESCE(p.volume_ml, 0)::float8, b.origin
		  FROM best b
		  JOIN products p ON p.id = b.product_id
		 WHERE p.deleted_at IS NULL
		 ORDER BY (b.origin = 'в плане ухода') DESC, p.name
		 LIMIT 8`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Suggestion{}
	for rows.Next() {
		var g Suggestion
		if err := rows.Scan(&g.ProductID, &g.Name, &g.Brand, &g.ImageURL, &g.ProductType, &g.VolumeML, &g.Origin); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// ItemInput is one declared line.
type ItemInput struct {
	ProductID int64  `json:"product_id,omitempty"`
	Material  string `json:"material"`
	Qty       int    `json:"qty"`
}

// Declare writes a bag down and hands back its code.
func (s *Service) Declare(ctx context.Context, tenantID, userID int64, items []ItemInput, note string) (*Return, error) {
	if len(items) == 0 {
		return nil, apperr.Validation("добавьте хотя бы одну баночку", nil)
	}
	if len(items) > MaxItemsPerReturn {
		return nil, apperr.Validation(fmt.Sprintf("не больше %d позиций в одной заявке", MaxItemsPerReturn), nil)
	}
	for _, it := range items {
		m, ok := MaterialByCode(it.Material)
		if !ok {
			return nil, apperr.Validation("неизвестный вид тары", nil)
		}
		if !m.Accepted {
			return nil, apperr.Validation(fmt.Sprintf("%s не принимаем: %s", strings.ToLower(m.Label), strings.ToLower(m.How)), nil)
		}
		if it.Qty <= 0 || it.Qty > MaxQtyPerLine {
			return nil, apperr.Validation(fmt.Sprintf("количество от 1 до %d", MaxQtyPerLine), nil)
		}
	}
	note = strings.TrimSpace(note)
	if len([]rune(note)) > 300 {
		return nil, apperr.Validation("заметка до 300 знаков", nil)
	}

	var open int
	if err := s.pool.QueryRow(ctx, `
		SELECT count(*) FROM refresh_returns
		 WHERE tenant_id = $1 AND user_id = $2 AND status = 'pending'`, tenantID, userID).Scan(&open); err != nil {
		return nil, fmt.Errorf("open returns: %w", err)
	}
	if open >= MaxOpenReturns {
		return nil, apperr.Conflict(fmt.Sprintf(
			"у вас уже %d несданных заявки — сдайте или отмените одну, прежде чем заводить новую", open))
	}

	// Product names by value, read once here.
	names := map[int64]string{}
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		if it.ProductID > 0 {
			ids = append(ids, it.ProductID)
		}
	}
	if len(ids) > 0 {
		rows, err := s.pool.Query(ctx, `SELECT id, name FROM products WHERE id = ANY($1::bigint[])`, ids)
		if err != nil {
			return nil, fmt.Errorf("products: %w", err)
		}
		for rows.Next() {
			var id int64
			var name string
			if err := rows.Scan(&id, &name); err != nil {
				rows.Close()
				return nil, err
			}
			names[id] = name
		}
		rows.Close()
		for _, id := range ids {
			if _, ok := names[id]; !ok {
				return nil, apperr.NotFound("такого товара нет в каталоге")
			}
		}
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("declare: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	for attempt := 0; ; attempt++ {
		code, err := NewCode()
		if err != nil {
			return nil, err
		}
		err = tx.QueryRow(ctx, `
			INSERT INTO refresh_returns (tenant_id, user_id, code, note)
			VALUES ($1, $2, $3, $4) RETURNING id`, tenantID, userID, code, note).Scan(&id)
		if err == nil {
			break
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && attempt < 5 {
			continue
		}
		return nil, fmt.Errorf("declare: %w", err)
	}

	expected := 0
	for _, it := range items {
		pts := PointsFor(it.Material, it.Qty)
		expected += pts
		var pid *int64
		if it.ProductID > 0 {
			v := it.ProductID
			pid = &v
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO refresh_items (return_id, product_id, product_name, material, qty, points)
			VALUES ($1, $2, $3, $4, $5, $6)`, id, pid, names[it.ProductID], it.Material, it.Qty, pts); err != nil {
			return nil, fmt.Errorf("declare items: %w", err)
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE refresh_returns SET points_expected = $2 WHERE id = $1`, id, expected); err != nil {
		return nil, fmt.Errorf("declare: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("declare: %w", err)
	}
	return s.get(ctx, false, id)
}

// Cancel withdraws a bag that has not been decided. Only the owner, only
// while pending: a decided bag is the counter's record now.
func (s *Service) Cancel(ctx context.Context, userID, returnID int64) error {
	tag, err := s.pool.Exec(ctx, `
		UPDATE refresh_returns SET status = 'cancelled', decided_at = now()
		 WHERE id = $1 AND user_id = $2 AND status = 'pending'`, returnID, userID)
	if err != nil {
		return fmt.Errorf("cancel: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.Conflict("эту заявку уже нельзя отменить")
	}
	return nil
}

/* ---- The counter's side --------------------------------------------------- */

// List is the queue: pending bags oldest first, anything else newest first,
// optionally one code.
func (s *Service) List(ctx context.Context, tenantID int64, status, code string, limit int) ([]Return, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	where := "r.tenant_id = $1"
	args := []any{tenantID}
	if code = NormalizeCode(code); code != "" {
		args = append(args, code)
		where += fmt.Sprintf(" AND r.code = $%d", len(args))
	} else if status != "" && status != "all" {
		switch status {
		case "pending", "accepted", "rejected", "cancelled":
		default:
			return nil, apperr.Validation("неизвестный статус", nil)
		}
		args = append(args, status)
		where += fmt.Sprintf(" AND r.status = $%d::refresh_status", len(args))
	}
	order := "r.created_at DESC"
	if status == "pending" && code == "" {
		order = "r.created_at ASC"
	}
	return s.loadReturns(ctx, true, fmt.Sprintf("%s ORDER BY %s LIMIT %d", where, order, limit), args...)
}

// DecisionItem is a line as the counter saw it.
type DecisionItem struct {
	ID       int64  `json:"id"`
	Material string `json:"material"`
	Qty      int    `json:"qty"`
}

// Decision is what the counter decided about a bag.
type Decision struct {
	Accept    bool           `json:"accept"`
	Source    *int16         `json:"source,omitempty"`
	StaffNote string         `json:"staff_note"`
	Items     []DecisionItem `json:"items"`
}

// Decide accepts or rejects a bag. Accepting credits the ledger with what
// the counter actually found — the declared lines corrected by the person
// who looked in the bag, never the estimate.
func (s *Service) Decide(ctx context.Context, tenantID, staffID, returnID int64, d Decision) (*Return, error) {
	d.StaffNote = strings.TrimSpace(d.StaffNote)
	if len([]rune(d.StaffNote)) > 300 {
		return nil, apperr.Validation("комментарий до 300 знаков", nil)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("decide: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var status string
	var userID int64
	err = tx.QueryRow(ctx, `
		SELECT status::text, user_id FROM refresh_returns
		 WHERE id = $1 AND tenant_id = $2 FOR UPDATE`, returnID, tenantID).Scan(&status, &userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.NotFound("заявка не найдена")
	}
	if err != nil {
		return nil, fmt.Errorf("decide: %w", err)
	}
	if status != "pending" {
		return nil, apperr.Conflict("по этой заявке решение уже принято")
	}

	if !d.Accept {
		if _, err := tx.Exec(ctx, `
			UPDATE refresh_returns
			   SET status = 'rejected', points = 0, staff_note = $2, decided_by = $3, decided_at = now(),
			       source = COALESCE($4, source)
			 WHERE id = $1`, returnID, d.StaffNote, staffID, d.Source); err != nil {
			return nil, fmt.Errorf("reject: %w", err)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, fmt.Errorf("reject: %w", err)
		}
		return s.get(ctx, true, returnID)
	}

	if d.Source != nil {
		var ok bool
		if err := tx.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM sources WHERE id = $1 AND tenant_id = $2)`, *d.Source, tenantID).Scan(&ok); err != nil {
			return nil, fmt.Errorf("decide: %w", err)
		}
		if !ok {
			return nil, apperr.Validation("такого магазина нет в этой сети", nil)
		}
	}

	// The counter's corrections, line by line; lines it did not touch stay
	// as declared. Every line is re-priced from the rules either way.
	for _, it := range d.Items {
		m, ok := MaterialByCode(it.Material)
		if !ok || !m.Accepted {
			return nil, apperr.Validation("такую тару программа не принимает", nil)
		}
		if it.Qty <= 0 || it.Qty > MaxQtyPerLine {
			return nil, apperr.Validation(fmt.Sprintf("количество от 1 до %d", MaxQtyPerLine), nil)
		}
		tag, err := tx.Exec(ctx, `
			UPDATE refresh_items SET material = $3, qty = $4
			 WHERE id = $1 AND return_id = $2`, it.ID, returnID, it.Material, it.Qty)
		if err != nil {
			return nil, fmt.Errorf("decide items: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return nil, apperr.NotFound("такой строки в заявке нет")
		}
	}

	rows, err := tx.Query(ctx, `SELECT id, material, qty FROM refresh_items WHERE return_id = $1`, returnID)
	if err != nil {
		return nil, fmt.Errorf("decide: %w", err)
	}
	type line struct {
		id  int64
		pts int
	}
	var lines []line
	total := 0
	for rows.Next() {
		var id int64
		var material string
		var qty int
		if err := rows.Scan(&id, &material, &qty); err != nil {
			rows.Close()
			return nil, err
		}
		pts := PointsFor(material, qty)
		total += pts
		lines = append(lines, line{id, pts})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, l := range lines {
		if _, err := tx.Exec(ctx, `UPDATE refresh_items SET points = $2 WHERE id = $1`, l.id, l.pts); err != nil {
			return nil, fmt.Errorf("decide items: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `
		UPDATE refresh_returns
		   SET status = 'accepted', points = $2, staff_note = $3, decided_by = $4, decided_at = now(),
		       source = COALESCE($5, source)
		 WHERE id = $1`, returnID, total, d.StaffNote, staffID, d.Source); err != nil {
		return nil, fmt.Errorf("accept: %w", err)
	}
	if total > 0 {
		if _, err := tx.Exec(ctx, `
			INSERT INTO refresh_ledger (tenant_id, user_id, delta, kind, return_id, note)
			VALUES ($1, $2, $3, 'return', $4, 'приём тары')`, tenantID, userID, total, returnID); err != nil {
			return nil, fmt.Errorf("credit: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("accept: %w", err)
	}
	return s.get(ctx, true, returnID)
}

/* ---- Figures --------------------------------------------------------------- */

type WeekPoint struct {
	Week       string `json:"week"`
	Containers int    `json:"containers"`
}

type MaterialCount struct {
	Material   string `json:"material"`
	Label      string `json:"label"`
	Containers int    `json:"containers"`
}

type TopRow struct {
	Label      string `json:"label"`
	Containers int    `json:"containers"`
	Points     int    `json:"points"`
}

type Store struct {
	ID   int16  `json:"id"`
	Name string `json:"name"`
}

// Stats is the programme from the shop's side.
type Stats struct {
	Pending             int             `json:"pending"`
	Containers          int             `json:"containers"`
	ContainersMonth     int             `json:"containers_month"`
	ContainersPrevMonth int             `json:"containers_prev_month"`
	PointsIssued        int             `json:"points_issued"`
	PointsRedeemed      int             `json:"points_redeemed"`
	Participants        int             `json:"participants"`
	Weeks               []WeekPoint     `json:"weeks"`
	Materials           []MaterialCount `json:"materials"`
	Top                 []TopRow        `json:"top"`
	Stores              []Store         `json:"stores"`
	Rules               Rules           `json:"rules"`
	Recent              []Return        `json:"recent"`
}

// Stats reads the shop's figures.
func (s *Service) Stats(ctx context.Context, tenantID int64) (*Stats, error) {
	st := &Stats{Rules: CurrentRules(), Weeks: []WeekPoint{}, Materials: []MaterialCount{}, Top: []TopRow{}, Stores: []Store{}, Recent: []Return{}}

	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE r.status = 'pending')::int,
		       count(DISTINCT r.user_id) FILTER (WHERE r.status = 'accepted')::int
		  FROM refresh_returns r WHERE r.tenant_id = $1`, tenantID).Scan(&st.Pending, &st.Participants)
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}

	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(i.qty), 0)::int,
		       COALESCE(SUM(i.qty) FILTER (WHERE r.decided_at >= date_trunc('month', now())), 0)::int,
		       COALESCE(SUM(i.qty) FILTER (WHERE r.decided_at >= date_trunc('month', now()) - interval '1 month'
		                                     AND r.decided_at <  date_trunc('month', now())), 0)::int
		  FROM refresh_returns r
		  JOIN refresh_items i ON i.return_id = r.id
		 WHERE r.tenant_id = $1 AND r.status = 'accepted'`, tenantID,
	).Scan(&st.Containers, &st.ContainersMonth, &st.ContainersPrevMonth)
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}

	err = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta) FILTER (WHERE kind = 'return'), 0)::int,
		       COALESCE(-SUM(delta) FILTER (WHERE kind = 'redeem'), 0)::int
		  FROM refresh_ledger WHERE tenant_id = $1`, tenantID).Scan(&st.PointsIssued, &st.PointsRedeemed)
	if err != nil {
		return nil, fmt.Errorf("stats: %w", err)
	}

	// Twelve weeks of accepted containers, gaps included.
	rows, err := s.pool.Query(ctx, `
		SELECT to_char(date_trunc('week', r.decided_at), 'YYYY-MM-DD'), COALESCE(SUM(i.qty), 0)::int
		  FROM refresh_returns r
		  JOIN refresh_items i ON i.return_id = r.id
		 WHERE r.tenant_id = $1 AND r.status = 'accepted'
		   AND r.decided_at >= date_trunc('week', now()) - interval '11 weeks'
		 GROUP BY 1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("stats weeks: %w", err)
	}
	byWeek := map[string]int{}
	for rows.Next() {
		var w string
		var n int
		if err := rows.Scan(&w, &n); err != nil {
			rows.Close()
			return nil, err
		}
		byWeek[w] = n
	}
	rows.Close()
	now := time.Now()
	monday := now.AddDate(0, 0, -((int(now.Weekday()) + 6) % 7))
	monday = time.Date(monday.Year(), monday.Month(), monday.Day(), 0, 0, 0, 0, time.UTC)
	for i := 11; i >= 0; i-- {
		key := monday.AddDate(0, 0, -7*i).Format("2006-01-02")
		st.Weeks = append(st.Weeks, WeekPoint{Week: key, Containers: byWeek[key]})
	}

	rows, err = s.pool.Query(ctx, `
		SELECT i.material, COALESCE(SUM(i.qty), 0)::int
		  FROM refresh_returns r
		  JOIN refresh_items i ON i.return_id = r.id
		 WHERE r.tenant_id = $1 AND r.status = 'accepted'
		 GROUP BY 1`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("stats materials: %w", err)
	}
	byMat := map[string]int{}
	for rows.Next() {
		var m string
		var n int
		if err := rows.Scan(&m, &n); err != nil {
			rows.Close()
			return nil, err
		}
		byMat[m] = n
	}
	rows.Close()
	for _, m := range Materials {
		if !m.Accepted {
			continue
		}
		st.Materials = append(st.Materials, MaterialCount{Material: m.Code, Label: m.Label, Containers: byMat[m.Code]})
	}

	rows, err = s.pool.Query(ctx, `
		SELECT COALESCE(NULLIF(u.name, ''), '···' || right(u.phone, 4)),
		       COALESCE(SUM(i.qty), 0)::int, COALESCE(SUM(i.points), 0)::int
		  FROM refresh_returns r
		  JOIN users u ON u.id = r.user_id
		  JOIN refresh_items i ON i.return_id = r.id
		 WHERE r.tenant_id = $1 AND r.status = 'accepted'
		 GROUP BY r.user_id, u.name, u.phone
		 ORDER BY 2 DESC, 3 DESC
		 LIMIT 8`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("stats top: %w", err)
	}
	for rows.Next() {
		var t TopRow
		if err := rows.Scan(&t.Label, &t.Containers, &t.Points); err != nil {
			rows.Close()
			return nil, err
		}
		st.Top = append(st.Top, t)
	}
	rows.Close()

	rows, err = s.pool.Query(ctx, `
		SELECT id, name FROM sources WHERE tenant_id = $1 AND status = 'live' ORDER BY id`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("stats stores: %w", err)
	}
	for rows.Next() {
		var sr Store
		if err := rows.Scan(&sr.ID, &sr.Name); err != nil {
			rows.Close()
			return nil, err
		}
		st.Stores = append(st.Stores, sr)
	}
	rows.Close()

	st.Recent, err = s.loadReturns(ctx, true,
		`r.tenant_id = $1 AND r.status IN ('accepted', 'rejected') ORDER BY r.decided_at DESC LIMIT 10`, tenantID)
	if err != nil {
		return nil, err
	}
	return st, nil
}

/* ---- Redemption ------------------------------------------------------------ */

// Redeem spends points on a basket, inside the basket's own transaction.
// The cap is the rules' share of the total and the balance, whichever is
// lower; asking for more is refused rather than trimmed, so the buyer is
// never charged a discount they did not see.
func (s *Service) Redeem(ctx context.Context, tx pgx.Tx, tenantID, userID, cartID int64, points int, total float64) (int, error) {
	if points <= 0 {
		return 0, nil
	}
	// Serialise the person's ledger for the length of the transaction.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, userID); err != nil {
		return 0, fmt.Errorf("redeem: %w", err)
	}
	var balance int
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta), 0)::int FROM refresh_ledger
		 WHERE tenant_id = $1 AND user_id = $2`, tenantID, userID).Scan(&balance); err != nil {
		return 0, fmt.Errorf("redeem: %w", err)
	}
	cap := MaxRedeem(total, balance)
	if points > cap {
		return 0, apperr.Conflict(fmt.Sprintf(
			"на этот список можно списать не больше %d баллов (у вас %d, лимит %.0f%% суммы)",
			cap, balance, MaxRedeemShare*100))
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO refresh_ledger (tenant_id, user_id, delta, kind, cart_id, note)
		VALUES ($1, $2, $3, 'redeem', $4, 'списано при подтверждении списка')`,
		tenantID, userID, -points, cartID); err != nil {
		return 0, fmt.Errorf("redeem: %w", err)
	}
	return points, nil
}

// Accrue credits a paid basket with points, inside the basket's transaction.
// Recorded against the cart so the receipt can say what it earned.
func (s *Service) Accrue(ctx context.Context, tx pgx.Tx, tenantID, userID, cartID int64, paid float64) (int, error) {
	pts := AccrualFor(paid)
	if pts <= 0 {
		return 0, nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO refresh_ledger (tenant_id, user_id, delta, kind, cart_id, note)
		VALUES ($1, $2, $3, 'purchase', $4, 'начислено за покупку')`,
		tenantID, userID, pts, cartID); err != nil {
		return 0, fmt.Errorf("accrue: %w", err)
	}
	return pts, nil
}

// EarnedFor is how many points a basket earned, read from the ledger.
func (s *Service) EarnedFor(ctx context.Context, cartID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(delta), 0)::int FROM refresh_ledger
		 WHERE cart_id = $1 AND kind = 'purchase'`, cartID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("earned: %w", err)
	}
	return n, nil
}

// RedeemedFor is how many points a basket spent, read from the ledger.
func (s *Service) RedeemedFor(ctx context.Context, cartID int64) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		SELECT COALESCE(-SUM(delta), 0)::int FROM refresh_ledger
		 WHERE cart_id = $1 AND kind = 'redeem'`, cartID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("redeemed: %w", err)
	}
	return n, nil
}

/* ---- Loading --------------------------------------------------------------- */

func (s *Service) get(ctx context.Context, withCustomer bool, id int64) (*Return, error) {
	list, err := s.loadReturns(ctx, withCustomer, "r.id = $1", id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, apperr.NotFound("заявка не найдена")
	}
	return &list[0], nil
}

// loadReturns reads bags matching a tail («WHERE» clause onwards) and their
// lines. Two queries rather than a join: a bag with ten lines is one row
// here, not ten.
func (s *Service) loadReturns(ctx context.Context, withCustomer bool, tail string, args ...any) ([]Return, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.code, r.status::text, r.source, COALESCE(src.name, ''),
		       r.points_expected, r.points, r.note, r.staff_note, r.created_at, r.decided_at,
		       u.id, u.phone, COALESCE(u.name, '')
		  FROM refresh_returns r
		  JOIN users u ON u.id = r.user_id
		  LEFT JOIN sources src ON src.id = r.source
		 WHERE `+tail, args...)
	if err != nil {
		return nil, fmt.Errorf("returns: %w", err)
	}
	out := []Return{}
	ids := []int64{}
	for rows.Next() {
		var r Return
		var c Customer
		if err := rows.Scan(&r.ID, &r.Code, &r.Status, &r.Source, &r.SourceName,
			&r.PointsExpected, &r.Points, &r.Note, &r.StaffNote, &r.CreatedAt, &r.DecidedAt,
			&c.UserID, &c.Phone, &c.Name); err != nil {
			rows.Close()
			return nil, err
		}
		r.Items = []Item{}
		if withCustomer {
			r.Customer = &c
		}
		out = append(out, r)
		ids = append(ids, r.ID)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) == 0 {
		return out, nil
	}

	irows, err := s.pool.Query(ctx, `
		SELECT i.id, i.return_id, i.product_id, i.product_name,
		       COALESCE(p.brand, ''), COALESCE(p.image_url, ''), i.material, i.qty, i.points
		  FROM refresh_items i
		  LEFT JOIN products p ON p.id = i.product_id
		 WHERE i.return_id = ANY($1::bigint[])
		 ORDER BY i.id`, ids)
	if err != nil {
		return nil, fmt.Errorf("return items: %w", err)
	}
	defer irows.Close()
	index := map[int64]int{}
	for i := range out {
		index[out[i].ID] = i
	}
	for irows.Next() {
		var it Item
		var rid int64
		if err := irows.Scan(&it.ID, &rid, &it.ProductID, &it.ProductName, &it.Brand, &it.ImageURL, &it.Material, &it.Qty, &it.Points); err != nil {
			return nil, err
		}
		if i, ok := index[rid]; ok {
			out[i].Items = append(out[i].Items, it)
		}
	}
	return out, irows.Err()
}
