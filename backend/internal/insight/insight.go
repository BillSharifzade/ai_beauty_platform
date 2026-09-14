// Package insight is the admin's second sight: the boards and queues the
// roadmap's ideas asked for, each one a query over what the shop already
// records. Nothing here guesses; every number says what it was counted from.
package insight

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	json "encoding/json/v2"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Service struct{ pool *pgxpool.Pool }

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

/* ---- Dead stock: what auto-markdown would return if switched on today ---- */

type DeadStockRow struct {
	ProductID    int64   `json:"product_id"`
	Name         string  `json:"name"`
	Brand        string  `json:"brand,omitempty"`
	Kind         string  `json:"kind,omitempty"`
	Stock        int     `json:"stock"`
	Price        float64 `json:"price"`
	UnitCost     float64 `json:"unit_cost"`
	SilentDays   int     `json:"silent_days"`
	DiscountPct  int     `json:"discount_pct"`
	KindRate     float64 `json:"kind_rate_per_day"`
	ExpectedSold int     `json:"expected_sold_30d"`
	Recovered    float64 `json:"recovered"`
	AtRisk       float64 `json:"at_risk"`
}

type DeadStock struct {
	Mode         string         `json:"mode"`
	Rows         []DeadStockRow `json:"rows"`
	Positions    int            `json:"positions"`
	Units        int            `json:"units"`
	ValueAtCost  float64        `json:"value_at_cost"`
	ValueAtPrice float64        `json:"value_at_price"`
	Recovered    float64        `json:"recovered_if_on"`
	Method       string         `json:"method"`
}

// DeadStock takes the slow-mover decisions (shadow or active) and prices the
// month ahead: at the kind's own selling pace, lifted by the discount, how
// many units would move and what that returns against the cost sitting on
// the shelf. A shop reads it as «включить сегодня — вернём столько».
func (s *Service) DeadStock(ctx context.Context, tenantID int64) (*DeadStock, error) {
	out := &DeadStock{Rows: []DeadStockRow{}, Method: "темп продаж вида за 90 дней × (1 + скидка/25), не больше остатка; себестоимость — средняя по чекам, иначе 60 % цены"}
	_ = s.pool.QueryRow(ctx, `SELECT COALESCE(slow_mode, 'off') FROM autopilot_policies WHERE tenant_id = $1`, tenantID).Scan(&out.Mode)
	rows, err := s.pool.Query(ctx, `
		WITH kind_rate AS (
		    SELECT p.product_type, SUM(sd.qty)::float8 / 90 AS rate
		      FROM sales_daily sd JOIN products p ON p.id = sd.product_id
		     WHERE sd.tenant_id = $1 AND sd.day >= CURRENT_DATE - 90
		     GROUP BY p.product_type
		),
		cost AS (
		    SELECT product_id, AVG(unit_cost) AS unit_cost FROM receipt_lines
		     WHERE tenant_id = $1 AND sold_at >= now() - interval '180 days' AND unit_cost > 0
		     GROUP BY product_id
		)
		SELECT DISTINCT ON (m.product_id)
		       m.product_id, p.name, COALESCE(p.brand, ''), COALESCE(p.product_type, ''), p.stock, p.price,
		       COALESCE(c.unit_cost, p.price * 0.6), COALESCE((m.reason->>'silent_days')::int, 0), m.discount_pct,
		       COALESCE(kr.rate, 0)
		  FROM markdowns m
		  JOIN products p ON p.id = m.product_id
		  LEFT JOIN cost c ON c.product_id = p.id
		  LEFT JOIN kind_rate kr ON kr.product_type = p.product_type
		 WHERE m.tenant_id = $1 AND m.status IN ('shadow', 'active') AND m.reason->>'kind' = 'slow'
		   AND p.deleted_at IS NULL AND p.stock > 0
		 ORDER BY m.product_id, m.created_at DESC`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("dead stock: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var r DeadStockRow
		if err := rows.Scan(&r.ProductID, &r.Name, &r.Brand, &r.Kind, &r.Stock, &r.Price, &r.UnitCost, &r.SilentDays, &r.DiscountPct, &r.KindRate); err != nil {
			return nil, err
		}
		lift := 1 + float64(r.DiscountPct)/25
		r.ExpectedSold = int(math.Min(float64(r.Stock), math.Round(r.KindRate*30*lift)))
		r.Recovered = math.Round(float64(r.ExpectedSold)*r.Price*(1-float64(r.DiscountPct)/100)*100) / 100
		r.AtRisk = math.Round(float64(r.Stock)*r.UnitCost*100) / 100
		out.Rows = append(out.Rows, r)
		out.Positions++
		out.Units += r.Stock
		out.ValueAtCost += r.AtRisk
		out.ValueAtPrice += float64(r.Stock) * r.Price
		out.Recovered += r.Recovered
	}
	sort.Slice(out.Rows, func(i, j int) bool { return out.Rows[i].AtRisk > out.Rows[j].AtRisk })
	out.ValueAtCost = math.Round(out.ValueAtCost*100) / 100
	out.ValueAtPrice = math.Round(out.ValueAtPrice*100) / 100
	out.Recovered = math.Round(out.Recovered*100) / 100
	return out, nil
}

/* ---- Assortment gaps: a step × skin type with nothing on the shelf ------ */

type GapCell struct {
	Step     string `json:"step"`
	StepRU   string `json:"step_ru"`
	SkinType string `json:"skin_type"`
	InStock  int    `json:"in_stock"`
	Total    int    `json:"total"`
}

type Gaps struct {
	Steps     []string  `json:"steps"`
	SkinTypes []string  `json:"skin_types"`
	Cells     []GapCell `json:"cells"`
	Holes     []GapCell `json:"holes"` // in_stock == 0
}

var stepRU = map[string]string{
	"cleanse": "очищение", "tone": "тонизирование", "serum": "сыворотка", "moisturize": "увлажнение", "spf": "защита от солнца",
	"exfoliate": "отшелушивание", "mask": "маска", "eyes": "уход за глазами", "lips": "уход за губами", "body_wash": "мытьё тела",
	"body_care": "уход за телом", "hands": "уход за руками", "feet": "уход за ногами", "hair_wash": "мытьё волос",
	"hair_condition": "кондиционер", "hair_mask": "маска для волос", "hair_treat": "уход за волосами", "hair_style": "укладка",
}

func (s *Service) Gaps(ctx context.Context) (*Gaps, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT f.step, st, count(*) FILTER (WHERE p.stock > 0), count(*)
		  FROM products p
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		  JOIN sources s ON s.id = p.source AND s.status = 'live',
		       unnest(CASE WHEN cardinality(f.skin_types) = 0 THEN ARRAY['any'] ELSE f.skin_types END) st
		 WHERE p.deleted_at IS NULL AND f.step <> '' AND f.step <> 'none' AND NOT f.is_decorative
		   AND f.step IN ('cleanse','tone','serum','moisturize','spf','exfoliate','mask','eyes','lips')
		 GROUP BY f.step, st ORDER BY f.step, st`)
	if err != nil {
		return nil, fmt.Errorf("gaps: %w", err)
	}
	defer rows.Close()
	out := &Gaps{Cells: []GapCell{}, Holes: []GapCell{}}
	steps := []string{"cleanse", "tone", "serum", "moisturize", "spf", "exfoliate", "mask", "eyes", "lips"}
	types := []string{"dry", "normal", "combination", "oily", "sensitive"}
	got := map[string]GapCell{}
	for rows.Next() {
		var c GapCell
		if err := rows.Scan(&c.Step, &c.SkinType, &c.InStock, &c.Total); err != nil {
			return nil, err
		}
		got[c.Step+"|"+c.SkinType] = c
	}
	out.Steps, out.SkinTypes = steps, types
	for _, st := range steps {
		anyc := got[st+"|any"]
		for _, ty := range types {
			c := got[st+"|"+ty]
			c.Step, c.SkinType, c.StepRU = st, ty, stepRU[st]
			// A card that names no skin type fits every skin type.
			c.InStock += anyc.InStock
			c.Total += anyc.Total
			out.Cells = append(out.Cells, c)
			if c.InStock == 0 {
				out.Holes = append(out.Holes, c)
			}
		}
	}
	return out, nil
}

/* ---- Supply: lead times from receipts of orders, price elasticity ------- */

type LeadTime struct {
	SupplierID int64   `json:"supplier_id"`
	Name       string  `json:"name"`
	Current    int     `json:"current_days"`
	Learned    float64 `json:"learned_days"`
	StdDev     float64 `json:"stddev_days"`
	N          int     `json:"n"`
}

func (s *Service) LeadTimes(ctx context.Context, tenantID int64) ([]LeadTime, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sp.id, sp.name, COALESCE(sp.lead_time_days, 0),
		       COALESCE(AVG(EXTRACT(EPOCH FROM (po.received_at - po.sent_at)) / 86400), 0),
		       COALESCE(STDDEV_POP(EXTRACT(EPOCH FROM (po.received_at - po.sent_at)) / 86400), 0),
		       count(po.id)
		  FROM suppliers sp
		  LEFT JOIN purchase_orders po ON po.supplier_id = sp.id AND po.sent_at IS NOT NULL AND po.received_at IS NOT NULL
		 WHERE sp.tenant_id = $1
		 GROUP BY sp.id ORDER BY sp.name`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("lead times: %w", err)
	}
	defer rows.Close()
	out := []LeadTime{}
	for rows.Next() {
		var l LeadTime
		if err := rows.Scan(&l.SupplierID, &l.Name, &l.Current, &l.Learned, &l.StdDev, &l.N); err != nil {
			return nil, err
		}
		l.Learned = math.Round(l.Learned*10) / 10
		l.StdDev = math.Round(l.StdDev*10) / 10
		out = append(out, l)
	}
	return out, nil
}

// ApplyLeadTimes writes the learned days onto suppliers that have at least
// three received orders; the rest keep what a person typed.
func (s *Service) ApplyLeadTimes(ctx context.Context, tenantID int64) (int, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE suppliers sp SET
		    lead_time_days = GREATEST(1, ROUND(l.avg_days)::int),
		    lead_time_stddev_days = ROUND(l.sd_days::numeric, 1),
		    updated_at = now()
		  FROM (
		    SELECT supplier_id, AVG(EXTRACT(EPOCH FROM (received_at - sent_at)) / 86400) AS avg_days,
		           STDDEV_POP(EXTRACT(EPOCH FROM (received_at - sent_at)) / 86400) AS sd_days, count(*) AS n
		      FROM purchase_orders WHERE tenant_id = $1 AND sent_at IS NOT NULL AND received_at IS NOT NULL
		     GROUP BY supplier_id HAVING count(*) >= 3
		  ) l
		 WHERE sp.id = l.supplier_id AND sp.tenant_id = $1`, tenantID)
	if err != nil {
		return 0, fmt.Errorf("apply lead times: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

type Elasticity struct {
	Kind       string  `json:"kind"`
	N          int     `json:"n"`
	Elasticity float64 `json:"elasticity"` // %Δ units per %Δ price, negative is normal
	QBefore    float64 `json:"units_before_per_day"`
	QAfter     float64 `json:"units_after_per_day"`
	Note       string  `json:"note"`
}

// Elasticity compares fourteen days of sales before a markdown with fourteen
// after, per product kind. Thin kinds are shown with their n and a caveat.
func (s *Service) Elasticity(ctx context.Context, tenantID int64) ([]Elasticity, error) {
	rows, err := s.pool.Query(ctx, `
		WITH md AS (
		    SELECT m.product_id, m.discount_pct, m.starts_on, COALESCE(p.product_type, '') AS kind
		      FROM markdowns m JOIN products p ON p.id = m.product_id
		     WHERE m.tenant_id = $1 AND m.discount_pct > 0 AND m.status IN ('active', 'expired')
		       AND m.starts_on BETWEEN CURRENT_DATE - 365 AND CURRENT_DATE - 14
		),
		q AS (
		    SELECT md.kind, md.discount_pct,
		           COALESCE(SUM(sd.qty) FILTER (WHERE sd.day < md.starts_on), 0)::float8 / 14 AS before,
		           COALESCE(SUM(sd.qty) FILTER (WHERE sd.day >= md.starts_on), 0)::float8 / 14 AS after
		      FROM md LEFT JOIN sales_daily sd ON sd.product_id = md.product_id AND sd.tenant_id = $1
		           AND sd.day BETWEEN md.starts_on - 14 AND md.starts_on + 13
		     GROUP BY md.product_id, md.kind, md.discount_pct, md.starts_on
		)
		SELECT kind, count(*), AVG(before), AVG(after),
		       AVG(CASE WHEN before > 0 THEN ((after - before) / before) / (-discount_pct / 100.0) ELSE NULL END)
		  FROM q GROUP BY kind HAVING count(*) >= 1 ORDER BY count(*) DESC LIMIT 40`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("elasticity: %w", err)
	}
	defer rows.Close()
	out := []Elasticity{}
	for rows.Next() {
		var e Elasticity
		var el *float64
		if err := rows.Scan(&e.Kind, &e.N, &e.QBefore, &e.QAfter, &el); err != nil {
			return nil, err
		}
		if el != nil {
			e.Elasticity = math.Round(*el*100) / 100
		}
		e.QBefore = math.Round(e.QBefore*100) / 100
		e.QAfter = math.Round(e.QAfter*100) / 100
		switch {
		case e.N < 5:
			e.Note = fmt.Sprintf("мало уценок (%d) — ориентир, не правило", e.N)
		case el == nil:
			e.Note = "до уценки не продавалось — эластичность не посчитать"
		case e.Elasticity < -1:
			e.Note = "спрос отзывчив: скидка окупается объёмом"
		default:
			e.Note = "спрос вялый: скидка почти не добавляет продаж"
		}
		out = append(out, e)
	}
	return out, nil
}

/* ---- Dialogues: refusals, drop-offs, votes ------------------------------ */

type Dialogue struct {
	SessionID int64  `json:"session_id"`
	UserID    int64  `json:"user_id"`
	Phone     string `json:"phone"`
	Title     string `json:"title"`
	Kind      string `json:"kind"` // refusal | dropoff | vote
	Vote      int    `json:"vote,omitempty"`
	Note      string `json:"note,omitempty"`
	Snippet   string `json:"snippet"`
	At        string `json:"at"`
}

func (s *Service) Dialogues(ctx context.Context, kind string, days int) ([]Dialogue, error) {
	if days <= 0 {
		days = 30
	}
	var q string
	switch kind {
	case "refusals":
		q = `SELECT m.session_id, s.user_id, u.phone, s.title, 'refusal', 0, '', left(m.content, 240), m.created_at
		       FROM chat_messages m JOIN chat_sessions s ON s.id = m.session_id JOIN users u ON u.id = s.user_id
		      WHERE m.role = 'assistant' AND m.created_at >= now() - ($1 || ' days')::interval
		        AND m.content ~* '(не нашл[оа]сь|не нашёл|ничего не подошло|нет в наличии ничего|не смог[ла]? собрать)'
		      ORDER BY m.created_at DESC LIMIT 200`
	case "votes":
		q = `SELECT m.session_id, s.user_id, u.phone, s.title, 'vote', m.vote, COALESCE(m.vote_note, ''), left(m.content, 240), m.voted_at
		       FROM chat_messages m JOIN chat_sessions s ON s.id = m.session_id JOIN users u ON u.id = s.user_id
		      WHERE m.vote IS NOT NULL AND m.voted_at >= now() - ($1 || ' days')::interval
		      ORDER BY m.voted_at DESC LIMIT 200`
	default:
		q = `SELECT s.id, s.user_id, u.phone, s.title, 'dropoff', 0, '',
		            COALESCE((SELECT left(m2.content, 240) FROM chat_messages m2 WHERE m2.session_id = s.id AND m2.role = 'user' ORDER BY m2.id DESC LIMIT 1), ''),
		            s.updated_at
		       FROM chat_sessions s JOIN users u ON u.id = s.user_id
		      WHERE s.updated_at BETWEEN now() - ($1 || ' days')::interval AND now() - interval '1 day'
		        AND EXISTS (SELECT 1 FROM chat_messages m WHERE m.session_id = s.id AND m.plan IS NOT NULL)
		        AND NOT EXISTS (SELECT 1 FROM carts c WHERE c.session_id = s.id AND c.status = 'confirmed')
		      ORDER BY s.updated_at DESC LIMIT 200`
	}
	rows, err := s.pool.Query(ctx, q, fmt.Sprint(days))
	if err != nil {
		return nil, fmt.Errorf("dialogues: %w", err)
	}
	defer rows.Close()
	out := []Dialogue{}
	for rows.Next() {
		var d Dialogue
		var at *time.Time
		if err := rows.Scan(&d.SessionID, &d.UserID, &d.Phone, &d.Title, &d.Kind, &d.Vote, &d.Note, &d.Snippet, &at); err != nil {
			return nil, err
		}
		if at != nil {
			d.At = at.Format(time.RFC3339)
		}
		out = append(out, d)
	}
	return out, nil
}

/* ---- Card quality queue --------------------------------------------------- */

type CardRow struct {
	ExtID      string   `json:"ext_id"`
	Name       string   `json:"name"`
	Brand      string   `json:"brand,omitempty"`
	ShopType   string   `json:"shop_type,omitempty"`
	Step       string   `json:"step"`
	Kind       string   `json:"kind"`
	SkinTypes  []string `json:"skin_types"`
	Decorative bool     `json:"is_decorative"`
	Confidence float64  `json:"confidence"`
	Verified   bool     `json:"verified"`
	Summary    string   `json:"summary"`
	Reason     string   `json:"reason"`
	ImageURL   string   `json:"image_url,omitempty"`
}

func (s *Service) CardQueue(ctx context.Context, limit int) ([]CardRow, error) {
	if limit <= 0 || limit > 500 {
		limit = 150
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (f.ext_id) f.ext_id, p.name, COALESCE(p.brand, ''), COALESCE(p.product_type, ''), f.step, f.kind, f.skin_types,
		       f.is_decorative, f.confidence, f.verified, COALESCE(f.summary, ''), COALESCE(p.image_url, '')
		  FROM product_profiles f JOIN products p ON p.ext_id = f.ext_id
		 WHERE p.deleted_at IS NULL AND (NOT f.verified OR f.confidence < 0.6
		        OR (f.step = 'none' AND NOT f.is_decorative AND p.product_type ~* '(крем|сыворотк|тонер|тоник|гель|пенк|маск|spf)'))
		 ORDER BY f.ext_id, p.stock DESC`)
	if err != nil {
		return nil, fmt.Errorf("card queue: %w", err)
	}
	defer rows.Close()
	out := []CardRow{}
	for rows.Next() {
		var c CardRow
		if err := rows.Scan(&c.ExtID, &c.Name, &c.Brand, &c.ShopType, &c.Step, &c.Kind, &c.SkinTypes, &c.Decorative, &c.Confidence, &c.Verified, &c.Summary, &c.ImageURL); err != nil {
			return nil, err
		}
		switch {
		case c.Step == "none" && !c.Decorative:
			c.Reason = "магазин говорит «уход», карточка — «не шаг»"
		case c.Confidence < 0.6:
			c.Reason = fmt.Sprintf("низкая уверенность %.2f", c.Confidence)
		default:
			c.Reason = "не проверена"
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := out[i].Reason[:2] == "ма", out[j].Reason[:2] == "ма"
		if ri != rj {
			return ri
		}
		return out[i].Confidence < out[j].Confidence
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// SaveCard is the one-click fix: step, kind, skin types, decorative — and
// the card is marked verified so the rules never overwrite a person.
func (s *Service) SaveCard(ctx context.Context, extID, step, kind string, skinTypes []string, decorative bool) error {
	if skinTypes == nil {
		skinTypes = []string{}
	}
	tag, err := s.pool.Exec(ctx, `
		UPDATE product_profiles SET step = $2, kind = COALESCE(NULLIF($3, ''), kind), skin_types = $4, is_decorative = $5,
		       verified = true, confidence = GREATEST(confidence, 0.9)
		 WHERE ext_id = $1`, extID, step, kind, skinTypes, decorative)
	if err != nil {
		return fmt.Errorf("save card: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("карточки нет")
	}
	return nil
}

/* ---- Variants: sizes and shades of one product as one line -------------- */

type Variant struct {
	ExtID    string  `json:"ext_id"`
	Name     string  `json:"name"`
	VolumeML float64 `json:"volume_ml,omitempty"`
	Shade    string  `json:"shade,omitempty"`
	Price    float64 `json:"price"`
	Stock    int     `json:"stock"`
}

type VariantFamily struct {
	Family   string    `json:"family"`
	Brand    string    `json:"brand,omitempty"`
	Items    []Variant `json:"items"`
	PriceMin float64   `json:"price_min"`
	PriceMax float64   `json:"price_max"`
	Stock    int       `json:"stock"`
}

var sizeRe = regexp.MustCompile(`(?i)[\s,]*\b\d+([.,]\d+)?\s*(мл|ml|г|гр|g|кг|kg|л|l|шт|pcs|x\d+)\b.*$`)

func (s *Service) Variants(ctx context.Context, q string, limit int) ([]VariantFamily, error) {
	if limit <= 0 || limit > 300 {
		limit = 120
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (p.ext_id) p.ext_id, p.name, COALESCE(p.brand, ''), COALESCE(p.volume_ml, 0), COALESCE(p.shade, ''), p.price, SUM(p.stock) OVER (PARTITION BY p.ext_id)
		  FROM products p JOIN sources s ON s.id = p.source AND s.status = 'live'
		 WHERE p.deleted_at IS NULL AND ($1 = '' OR p.name ILIKE '%' || $1 || '%' OR p.brand ILIKE '%' || $1 || '%')
		 ORDER BY p.ext_id, p.stock DESC LIMIT 5000`, strings.TrimSpace(q))
	if err != nil {
		return nil, fmt.Errorf("variants: %w", err)
	}
	defer rows.Close()
	fam := map[string]*VariantFamily{}
	var order []string
	for rows.Next() {
		var v Variant
		var brand string
		if err := rows.Scan(&v.ExtID, &v.Name, &brand, &v.VolumeML, &v.Shade, &v.Price, &v.Stock); err != nil {
			return nil, err
		}
		key := strings.TrimSpace(sizeRe.ReplaceAllString(strings.ToLower(v.Name), ""))
		if v.Shade != "" {
			key = strings.TrimSpace(strings.Replace(key, strings.ToLower(v.Shade), "", 1))
		}
		if key == "" {
			continue
		}
		f, ok := fam[key]
		if !ok {
			f = &VariantFamily{Family: key, Brand: brand, PriceMin: v.Price, PriceMax: v.Price}
			fam[key] = f
			order = append(order, key)
		}
		f.Items = append(f.Items, v)
		f.Stock += v.Stock
		f.PriceMin = math.Min(f.PriceMin, v.Price)
		f.PriceMax = math.Max(f.PriceMax, v.Price)
	}
	out := []VariantFamily{}
	for _, k := range order {
		if len(fam[k].Items) >= 2 {
			out = append(out, *fam[k])
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i].Items) > len(out[j].Items) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

/* ---- Brands ------------------------------------------------------------- */

type BrandRow struct {
	Brand     string  `json:"brand"`
	SKUs      int     `json:"skus"`
	InStock   int     `json:"in_stock"`
	Revenue30 float64 `json:"revenue_30d"`
	Units30   int     `json:"units_30d"`
	AvgPrice  float64 `json:"avg_price"`
}

func (s *Service) Brands(ctx context.Context, tenantID int64) ([]BrandRow, error) {
	rows, err := s.pool.Query(ctx, `
		WITH sku AS (
		    SELECT p.brand, count(DISTINCT p.ext_id) AS skus, count(DISTINCT p.ext_id) FILTER (WHERE p.stock > 0) AS in_stock, AVG(p.price) AS avg_price
		      FROM products p WHERE p.deleted_at IS NULL AND COALESCE(p.brand, '') <> '' GROUP BY p.brand
		),
		sales AS (
		    SELECT p.brand, SUM(rl.qty * rl.unit_price) AS revenue, SUM(rl.qty) AS units
		      FROM receipt_lines rl JOIN products p ON p.id = rl.product_id
		     WHERE rl.tenant_id = $1 AND rl.sold_at >= now() - interval '30 days' AND COALESCE(p.brand, '') <> ''
		     GROUP BY p.brand
		)
		SELECT sku.brand, sku.skus, sku.in_stock, COALESCE(sales.revenue, 0), COALESCE(sales.units, 0), sku.avg_price
		  FROM sku LEFT JOIN sales ON sales.brand = sku.brand
		 ORDER BY COALESCE(sales.revenue, 0) DESC, sku.skus DESC LIMIT 400`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("brands: %w", err)
	}
	defer rows.Close()
	out := []BrandRow{}
	for rows.Next() {
		var b BrandRow
		if err := rows.Scan(&b.Brand, &b.SKUs, &b.InStock, &b.Revenue30, &b.Units30, &b.AvgPrice); err != nil {
			return nil, err
		}
		b.AvgPrice = math.Round(b.AvgPrice*100) / 100
		b.Revenue30 = math.Round(b.Revenue30*100) / 100
		out = append(out, b)
	}
	return out, nil
}

type BrandProduct struct {
	ExtID    string         `json:"ext_id"`
	Name     string         `json:"name"`
	Price    float64        `json:"price"`
	OldPrice float64        `json:"old_price,omitempty"`
	ImageURL string         `json:"image_url,omitempty"`
	Stock    map[string]int `json:"stock_by_shop"`
	History  []PricePoint   `json:"history"`
}

type PricePoint struct {
	At    string  `json:"at"`
	Price float64 `json:"price"`
}

type BrandDetail struct {
	Brand    string         `json:"brand"`
	Shops    []string       `json:"shops"`
	Products []BrandProduct `json:"products"`
}

func (s *Service) Brand(ctx context.Context, brand string) (*BrandDetail, error) {
	out := &BrandDetail{Brand: brand, Products: []BrandProduct{}}
	shops, err := s.pool.Query(ctx, `SELECT code FROM sources WHERE status = 'live' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	for shops.Next() {
		var c string
		_ = shops.Scan(&c)
		out.Shops = append(out.Shops, c)
	}
	shops.Close()
	rows, err := s.pool.Query(ctx, `
		SELECT p.ext_id, p.name, p.price, COALESCE(p.old_price, 0), COALESCE(p.image_url, ''), s.code, p.stock, p.id
		  FROM products p JOIN sources s ON s.id = p.source
		 WHERE p.deleted_at IS NULL AND p.brand = $1
		 ORDER BY p.name, s.id`, brand)
	if err != nil {
		return nil, fmt.Errorf("brand: %w", err)
	}
	defer rows.Close()
	idx := map[string]int{}
	ids := map[string][]int64{}
	for rows.Next() {
		var ext, name, img, shop string
		var price, old float64
		var stock int
		var id int64
		if err := rows.Scan(&ext, &name, &price, &old, &img, &shop, &stock, &id); err != nil {
			return nil, err
		}
		i, ok := idx[ext]
		if !ok {
			out.Products = append(out.Products, BrandProduct{ExtID: ext, Name: name, Price: price, OldPrice: old, ImageURL: img, Stock: map[string]int{}, History: []PricePoint{}})
			i = len(out.Products) - 1
			idx[ext] = i
		}
		out.Products[i].Stock[shop] = stock
		ids[ext] = append(ids[ext], id)
	}
	for ext, list := range ids {
		hist, err := s.pool.Query(ctx, `
			SELECT date_trunc('day', seen_at), MIN(price) FROM price_history
			 WHERE product_id = ANY($1) AND seen_at >= now() - interval '180 days'
			 GROUP BY 1 ORDER BY 1`, list)
		if err != nil {
			continue
		}
		for hist.Next() {
			var at time.Time
			var price float64
			if err := hist.Scan(&at, &price); err == nil {
				out.Products[idx[ext]].History = append(out.Products[idx[ext]].History, PricePoint{At: at.Format(time.DateOnly), Price: price})
			}
		}
		hist.Close()
	}
	return out, nil
}

/* ---- Promotions ---------------------------------------------------------- */

type Promotion struct {
	ID        int64          `json:"id"`
	Title     string         `json:"title"`
	Kind      string         `json:"kind"`
	Brand     string         `json:"brand"`
	Step      string         `json:"step"`
	Percent   int            `json:"percent"`
	StartsOn  string         `json:"starts_on"`
	EndsOn    string         `json:"ends_on"`
	Segment   map[string]any `json:"segment"`
	Status    string         `json:"status"`
	SentAt    string         `json:"sent_at,omitempty"`
	SentCount int            `json:"sent_count"`
	Audience  int            `json:"audience"`
}

func (s *Service) Promotions(ctx context.Context, tenantID int64) ([]Promotion, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, title, kind, brand, step, percent, starts_on, ends_on, segment, status, sent_at, sent_count
		  FROM promotions WHERE tenant_id = $1 ORDER BY id DESC LIMIT 100`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("promotions: %w", err)
	}
	defer rows.Close()
	out := []Promotion{}
	for rows.Next() {
		var p Promotion
		var starts, ends time.Time
		var sent *time.Time
		var seg []byte
		if err := rows.Scan(&p.ID, &p.Title, &p.Kind, &p.Brand, &p.Step, &p.Percent, &starts, &ends, &seg, &p.Status, &sent, &p.SentCount); err != nil {
			return nil, err
		}
		p.StartsOn, p.EndsOn = starts.Format(time.DateOnly), ends.Format(time.DateOnly)
		_ = json.Unmarshal(seg, &p.Segment)
		if p.Segment == nil {
			p.Segment = map[string]any{}
		}
		if sent != nil {
			p.SentAt = sent.Format(time.RFC3339)
		}
		p.Audience, _ = s.audience(ctx, tenantID, p.Segment)
		out = append(out, p)
	}
	return out, nil
}

func (s *Service) SavePromotion(ctx context.Context, tenantID, by int64, p Promotion) (*Promotion, error) {
	if strings.TrimSpace(p.Title) == "" {
		return nil, fmt.Errorf("нужно название")
	}
	if p.Kind != "two_for_one" && p.Kind != "percent" {
		return nil, fmt.Errorf("вид акции: two_for_one или percent")
	}
	if p.Kind == "percent" && (p.Percent <= 0 || p.Percent > 70) {
		return nil, fmt.Errorf("скидка от 1 до 70 %%")
	}
	if p.StartsOn == "" {
		p.StartsOn = time.Now().Format(time.DateOnly)
	}
	if p.EndsOn == "" {
		p.EndsOn = time.Now().AddDate(0, 0, 14).Format(time.DateOnly)
	}
	if p.Status == "" {
		p.Status = "draft"
	}
	seg, _ := json.Marshal(p.Segment)
	if p.ID == 0 {
		err := s.pool.QueryRow(ctx, `
			INSERT INTO promotions (tenant_id, title, kind, brand, step, percent, starts_on, ends_on, segment, status, created_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7::date, $8::date, $9, $10, $11) RETURNING id`,
			tenantID, p.Title, p.Kind, p.Brand, p.Step, p.Percent, p.StartsOn, p.EndsOn, seg, p.Status, by).Scan(&p.ID)
		if err != nil {
			return nil, fmt.Errorf("save promotion: %w", err)
		}
	} else if _, err := s.pool.Exec(ctx, `
			UPDATE promotions SET title = $3, kind = $4, brand = $5, step = $6, percent = $7, starts_on = $8::date, ends_on = $9::date, segment = $10, status = $11
			 WHERE id = $1 AND tenant_id = $2`, p.ID, tenantID, p.Title, p.Kind, p.Brand, p.Step, p.Percent, p.StartsOn, p.EndsOn, seg, p.Status); err != nil {
		return nil, fmt.Errorf("save promotion: %w", err)
	}
	p.Audience, _ = s.audience(ctx, tenantID, p.Segment)
	return &p, nil
}

// audience counts the people a segment reaches: skin type from the profile,
// «давно не покупали» from the receipts, a brand from the receipts.
func (s *Service) audience(ctx context.Context, tenantID int64, seg map[string]any) (int, error) {
	ids, err := s.segmentUsers(ctx, tenantID, seg)
	return len(ids), err
}

func (s *Service) segmentUsers(ctx context.Context, tenantID int64, seg map[string]any) ([]int64, error) {
	skin, _ := seg["skin_type"].(string)
	brand, _ := seg["brand_bought"].(string)
	var minDays int
	switch v := seg["days_since_purchase_min"].(type) {
	case float64:
		minDays = int(v)
	case int:
		minDays = v
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id
		  FROM users u
		  LEFT JOIN skin_profiles sp ON sp.user_id = u.id
		  LEFT JOIN LATERAL (
		      SELECT MAX(r.sold_at) AS last_at FROM receipts r WHERE r.customer_ref = u.customer_ref AND u.customer_ref IS NOT NULL
		  ) lr ON true
		 WHERE u.role = 'customer'
		   AND ($1 = '' OR sp.skin_type = $1)
		   AND ($2 = 0 OR lr.last_at IS NULL OR lr.last_at < now() - ($2 || ' days')::interval)
		   AND ($3 = '' OR EXISTS (
		       SELECT 1 FROM receipts r JOIN receipt_lines rl ON rl.receipt_id = r.id JOIN products p ON p.id = rl.product_id
		        WHERE r.customer_ref = u.customer_ref AND p.brand ILIKE $3))`, skin, minDays, brand)
	if err != nil {
		return nil, fmt.Errorf("segment: %w", err)
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err == nil {
			out = append(out, id)
		}
	}
	return out, nil
}

// Send writes the promotion into every matching person's notification
// centre and hands each one to the pusher; it never sends the same
// promotion twice.
func (s *Service) SendPromotion(ctx context.Context, tenantID, id int64, push func(ctx context.Context, userID int64, title, body, url string)) (int, error) {
	var p Promotion
	var seg []byte
	var sent *time.Time
	if err := s.pool.QueryRow(ctx, `SELECT title, kind, brand, step, percent, ends_on::text, segment, sent_at FROM promotions WHERE id = $1 AND tenant_id = $2`, id, tenantID).
		Scan(&p.Title, &p.Kind, &p.Brand, &p.Step, &p.Percent, &p.EndsOn, &seg, &sent); err != nil {
		return 0, fmt.Errorf("акции нет")
	}
	if sent != nil {
		return 0, fmt.Errorf("акция уже разослана")
	}
	_ = json.Unmarshal(seg, &p.Segment)
	users, err := s.segmentUsers(ctx, tenantID, p.Segment)
	if err != nil {
		return 0, err
	}
	body := promoText(p)
	payload, _ := json.Marshal(map[string]any{"promotion_id": id})
	n := 0
	for _, uid := range users {
		if _, err := s.pool.Exec(ctx, `INSERT INTO notifications (user_id, kind, title, body, payload) VALUES ($1, 'promo', $2, $3, $4)`, uid, p.Title, body, payload); err != nil {
			continue
		}
		if push != nil {
			push(ctx, uid, p.Title, body, "/app")
		}
		n++
	}
	_, _ = s.pool.Exec(ctx, `UPDATE promotions SET sent_at = now(), sent_count = $3, status = 'active' WHERE id = $1 AND tenant_id = $2`, id, tenantID, n)
	return n, nil
}

func promoText(p Promotion) string {
	what := "весь уход"
	if p.Brand != "" {
		what = p.Brand
	}
	if p.Step != "" {
		what += " · " + stepRU[p.Step]
	}
	if p.Kind == "two_for_one" {
		return fmt.Sprintf("Два по цене одного: %s — до %s", what, p.EndsOn)
	}
	return fmt.Sprintf("−%d%% на %s — до %s", p.Percent, what, p.EndsOn)
}

/* ---- The till: a receipt to a person ------------------------------------- */

type ReceiptLine struct {
	ProductID int64   `json:"product_id"`
	Name      string  `json:"name"`
	Qty       int     `json:"qty"`
	UnitPrice float64 `json:"unit_price"`
}

type TillReceipt struct {
	ID          int64         `json:"id"`
	SoldAt      string        `json:"sold_at"`
	Total       float64       `json:"total"`
	Shop        string        `json:"shop"`
	CustomerRef string        `json:"customer_ref,omitempty"`
	Customer    *TillCustomer `json:"customer,omitempty"`
	Lines       []ReceiptLine `json:"lines"`
}

type TillCustomer struct {
	UserID int64           `json:"user_id"`
	Name   string          `json:"name"`
	Phone  string          `json:"phone"`
	Ending []TillLifecycle `json:"ending"`
}

type TillLifecycle struct {
	Name     string `json:"name"`
	EndsOn   string `json:"ends_on"`
	Status   string `json:"status"`
	DaysLeft int    `json:"days_left"`
}

func (s *Service) Receipt(ctx context.Context, tenantID, id int64) (*TillReceipt, error) {
	r := &TillReceipt{ID: id, Lines: []ReceiptLine{}}
	var sold time.Time
	var ref *string
	if err := s.pool.QueryRow(ctx, `
		SELECT r.sold_at, r.total, COALESCE(s.code, ''), r.customer_ref FROM receipts r LEFT JOIN sources s ON s.id = r.source
		 WHERE r.id = $1 AND r.tenant_id = $2`, id, tenantID).Scan(&sold, &r.Total, &r.Shop, &ref); err != nil {
		return nil, fmt.Errorf("чека нет")
	}
	r.SoldAt = sold.Format(time.RFC3339)
	if ref != nil {
		r.CustomerRef = *ref
	}
	rows, err := s.pool.Query(ctx, `
		SELECT rl.product_id, p.name, rl.qty, rl.unit_price FROM receipt_lines rl JOIN products p ON p.id = rl.product_id
		 WHERE rl.receipt_id = $1 ORDER BY rl.id`, id)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var l ReceiptLine
		if err := rows.Scan(&l.ProductID, &l.Name, &l.Qty, &l.UnitPrice); err == nil {
			r.Lines = append(r.Lines, l)
		}
	}
	rows.Close()
	if r.CustomerRef != "" {
		r.Customer, _ = s.customerByRef(ctx, r.CustomerRef)
	}
	return r, nil
}

func (s *Service) customerByRef(ctx context.Context, ref string) (*TillCustomer, error) {
	c := &TillCustomer{Ending: []TillLifecycle{}}
	if err := s.pool.QueryRow(ctx, `SELECT id, COALESCE(name, ''), phone FROM users WHERE customer_ref = $1 LIMIT 1`, ref).Scan(&c.UserID, &c.Name, &c.Phone); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.name, lc.ends_on, lc.status FROM product_lifecycles lc JOIN products p ON p.id = lc.product_id
		 WHERE lc.user_id = $1 AND lc.status IN ('ending', 'expired') AND lc.answer IS NULL
		 ORDER BY lc.ends_on LIMIT 6`, c.UserID)
	if err != nil {
		return c, nil
	}
	defer rows.Close()
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for rows.Next() {
		var l TillLifecycle
		var ends time.Time
		if err := rows.Scan(&l.Name, &ends, &l.Status); err == nil {
			l.EndsOn = ends.Format(time.DateOnly)
			l.DaysLeft = int(ends.Sub(today).Hours() / 24)
			c.Ending = append(c.Ending, l)
		}
	}
	return c, nil
}

// Link ties a receipt to the person at the till by phone. A person without
// a customer reference gets one, so their next receipts follow too.
func (s *Service) Link(ctx context.Context, tenantID, receiptID int64, phone string) (*TillReceipt, error) {
	phone = strings.TrimSpace(strings.TrimPrefix(phone, "+"))
	var userID int64
	var ref *string
	if err := s.pool.QueryRow(ctx, `SELECT id, customer_ref FROM users WHERE phone = $1`, phone).Scan(&userID, &ref); err != nil {
		return nil, fmt.Errorf("покупателя с таким телефоном нет")
	}
	cref := ""
	if ref != nil {
		cref = *ref
	}
	if cref == "" {
		cref = fmt.Sprintf("cust-u%d", userID)
		if _, err := s.pool.Exec(ctx, `UPDATE users SET customer_ref = $2 WHERE id = $1`, userID, cref); err != nil {
			return nil, fmt.Errorf("link: %w", err)
		}
	}
	tag, err := s.pool.Exec(ctx, `UPDATE receipts SET customer_ref = $3 WHERE id = $1 AND tenant_id = $2`, receiptID, tenantID, cref)
	if err != nil {
		return nil, fmt.Errorf("link: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil, fmt.Errorf("чека нет")
	}
	return s.Receipt(ctx, tenantID, receiptID)
}

/* ---- Anomalies: a kind that jumped or fell yesterday ------------------- */

type Anomaly struct {
	Kind      string  `json:"kind"`
	Day       string  `json:"day"`
	Units     int     `json:"units"`
	Expected  float64 `json:"expected"`
	Z         float64 `json:"z"`
	Direction string  `json:"direction"` // spike | drop
}

// Anomalies compares a day's units per product kind with the same weekday
// over the previous four weeks. |z| ≥ 2 and at least five units of
// difference — the morning message needs a reason to exist.
func (s *Service) Anomalies(ctx context.Context, tenantID int64, day time.Time) ([]Anomaly, error) {
	rows, err := s.pool.Query(ctx, `
		WITH d AS (
		    SELECT COALESCE(p.product_type, '') AS kind, SUM(sd.qty) AS units
		      FROM sales_daily sd JOIN products p ON p.id = sd.product_id
		     WHERE sd.tenant_id = $1 AND sd.day = $2::date GROUP BY 1
		),
		base AS (
		    SELECT COALESCE(p.product_type, '') AS kind, sd.day, SUM(sd.qty) AS units
		      FROM sales_daily sd JOIN products p ON p.id = sd.product_id
		     WHERE sd.tenant_id = $1 AND sd.day IN ($2::date - 7, $2::date - 14, $2::date - 21, $2::date - 28)
		     GROUP BY 1, 2
		),
		stats AS (
		    SELECT kind, AVG(units) AS mean, COALESCE(STDDEV_POP(units), 0) AS sd, count(*) AS n FROM base GROUP BY kind
		)
		SELECT d.kind, d.units, stats.mean, stats.sd
		  FROM d JOIN stats ON stats.kind = d.kind
		 WHERE stats.n >= 3 AND d.kind <> ''`, tenantID, day.Format(time.DateOnly))
	if err != nil {
		return nil, fmt.Errorf("anomalies: %w", err)
	}
	defer rows.Close()
	out := []Anomaly{}
	for rows.Next() {
		var a Anomaly
		var mean, sd float64
		if err := rows.Scan(&a.Kind, &a.Units, &mean, &sd); err != nil {
			return nil, err
		}
		if sd < 1 {
			sd = 1
		}
		a.Day = day.Format(time.DateOnly)
		a.Expected = math.Round(mean*10) / 10
		a.Z = math.Round((float64(a.Units)-mean)/sd*10) / 10
		if math.Abs(a.Z) < 2 || math.Abs(float64(a.Units)-mean) < 5 {
			continue
		}
		if a.Z > 0 {
			a.Direction = "spike"
		} else {
			a.Direction = "drop"
		}
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return math.Abs(out[i].Z) > math.Abs(out[j].Z) })
	if len(out) > 8 {
		out = out[:8]
	}
	return out, nil
}

/* ---- Web Vitals, as the browsers reported them --------------------------- */

type Vital struct {
	Metric string  `json:"metric"`
	Screen string  `json:"screen"`
	P75    float64 `json:"p75"`
	N      int     `json:"n"`
}

// Vitals is the 75th percentile of each metric per screen over the last
// seven days — the number Google grades a page by, from real visits.
func (s *Service) Vitals(ctx context.Context) ([]Vital, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT payload->>'metric', COALESCE(payload->>'screen', ''),
		       percentile_cont(0.75) WITHIN GROUP (ORDER BY (payload->>'value')::float8), count(*)
		  FROM events WHERE kind = 'web_vital' AND at >= now() - interval '7 days'
		   AND payload->>'metric' IS NOT NULL AND (payload->>'value') ~ '^[0-9.]+$'
		 GROUP BY 1, 2 ORDER BY 1, 2`)
	if err != nil {
		return nil, fmt.Errorf("vitals: %w", err)
	}
	defer rows.Close()
	out := []Vital{}
	for rows.Next() {
		var v Vital
		if err := rows.Scan(&v.Metric, &v.Screen, &v.P75, &v.N); err != nil {
			return nil, err
		}
		v.P75 = math.Round(v.P75*1000) / 1000
		out = append(out, v)
	}
	return out, nil
}
