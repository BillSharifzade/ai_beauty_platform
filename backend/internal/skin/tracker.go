package skin

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The tracker: what was actually done, against the plan.
//
// The diary records how the skin felt; the routine says what to do about it;
// this is the third thing — whether it was done. A tick beside each step,
// a calendar of ticked days, and the streak, which is the number a person
// actually keeps a diary for.

// Check is one step of one half of one day, ticked or not.
type Check struct {
	Day       string `json:"day"`
	TimeOfDay string `json:"time_of_day"`
	StepNo    int    `json:"step_no"`
	Done      bool   `json:"done"`
	Note      string `json:"note,omitempty"`
}

// Checks lists the ticks for a day.
func (s *Service) Checks(ctx context.Context, userID int64, day string) ([]Check, error) {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return nil, fmt.Errorf("дата: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT time_of_day, step_no, done, COALESCE(note, '')
		  FROM routine_checks
		 WHERE user_id = $1 AND day = $2
		 ORDER BY time_of_day, step_no`, userID, d)
	if err != nil {
		return nil, fmt.Errorf("read checks: %w", err)
	}
	defer rows.Close()

	out := []Check{}
	for rows.Next() {
		c := Check{Day: day}
		if err := rows.Scan(&c.TimeOfDay, &c.StepNo, &c.Done, &c.Note); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SetCheck ticks or unticks a step, remembering which plan it belonged to.
func (s *Service) SetCheck(ctx context.Context, userID int64, c Check) error {
	d, err := time.Parse(time.DateOnly, c.Day)
	if err != nil {
		return fmt.Errorf("дата: %w", err)
	}
	if d.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return fmt.Errorf("нельзя отметить день, который ещё не наступил")
	}
	switch c.TimeOfDay {
	case "morning", "evening", "makeup":
	default:
		return fmt.Errorf("время суток должно быть morning, evening или makeup")
	}
	if c.StepNo <= 0 || c.StepNo > 20 {
		return fmt.Errorf("номер шага вне диапазона")
	}

	// The plan current on that day, if that half of the day has one.
	var routineID *int64
	if c.TimeOfDay != "makeup" {
		var id int64
		err := s.pool.QueryRow(ctx, `
			SELECT id FROM routines
			 WHERE user_id = $1 AND time_of_day = $2
			   AND started_on <= $3 AND (ended_on IS NULL OR ended_on > $3)
			 ORDER BY started_on DESC, id DESC
			 LIMIT 1`, userID, c.TimeOfDay, d).Scan(&id)
		if err == nil {
			routineID = &id
		} else if err != pgx.ErrNoRows {
			return fmt.Errorf("find routine: %w", err)
		}
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO routine_checks (user_id, day, time_of_day, step_no, routine_id, done, note)
		VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''))
		ON CONFLICT (user_id, day, time_of_day, step_no) DO UPDATE
		   SET done = EXCLUDED.done,
		       note = EXCLUDED.note,
		       routine_id = COALESCE(EXCLUDED.routine_id, routine_checks.routine_id),
		       updated_at = now()`,
		userID, d, c.TimeOfDay, c.StepNo, routineID, c.Done, strings.TrimSpace(c.Note))
	if err != nil {
		return fmt.Errorf("save check: %w", err)
	}
	return nil
}

// StreakDay is one day of the calendar: how much of each half was done.
type StreakDay struct {
	Day          string `json:"day"`
	Morning      int    `json:"morning"`
	MorningTotal int    `json:"morning_total"`
	Evening      int    `json:"evening"`
	EveningTotal int    `json:"evening_total"`
	Complete     bool   `json:"complete"`
}

// Streak is the calendar and the two numbers read off it.
type Streak struct {
	Days    []StreakDay `json:"days"`
	Current int         `json:"current"`
	Best    int         `json:"best"`
	Today   string      `json:"today"`
}

// Streak reads the last `days` days. A day is complete when every half that
// had a plan with products was fully ticked; a day nothing was ticked on is
// simply not complete — the tracker does not guess.
func (s *Service) Streak(ctx context.Context, userID int64, days int) (*Streak, error) {
	if days <= 0 || days > 366 {
		days = 42
	}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	from := today.AddDate(0, 0, -(days - 1))

	rows, err := s.pool.Query(ctx, `
		SELECT c.day, c.time_of_day,
		       count(*) FILTER (WHERE c.done)::int,
		       COALESCE((SELECT count(*) FROM routine_steps rs
		                   WHERE rs.routine_id = c.routine_id AND rs.product_id IS NOT NULL), 0)::int
		  FROM routine_checks c
		 WHERE c.user_id = $1 AND c.day >= $2 AND c.time_of_day IN ('morning', 'evening')
		 GROUP BY c.day, c.time_of_day, c.routine_id`, userID, from)
	if err != nil {
		return nil, fmt.Errorf("read streak: %w", err)
	}
	defer rows.Close()

	byDay := map[string]*StreakDay{}
	out := make([]StreakDay, 0, days)
	for i := 0; i < days; i++ {
		d := from.AddDate(0, 0, i).Format(time.DateOnly)
		out = append(out, StreakDay{Day: d})
	}
	for i := range out {
		byDay[out[i].Day] = &out[i]
	}

	for rows.Next() {
		var day time.Time
		var half string
		var done, total int
		if err := rows.Scan(&day, &half, &done, &total); err != nil {
			return nil, err
		}
		d := byDay[day.Format(time.DateOnly)]
		if d == nil {
			continue
		}
		if half == "morning" {
			d.Morning, d.MorningTotal = done, total
		} else {
			d.Evening, d.EveningTotal = done, total
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for i := range out {
		d := &out[i]
		halves, ok := 0, 0
		if d.MorningTotal > 0 {
			halves++
			if d.Morning >= d.MorningTotal {
				ok++
			}
		}
		if d.EveningTotal > 0 {
			halves++
			if d.Evening >= d.EveningTotal {
				ok++
			}
		}
		d.Complete = halves > 0 && ok == halves
	}

	st := &Streak{Days: out, Today: today.Format(time.DateOnly)}

	// Current: walk back from today, or from yesterday if today is still open.
	i := len(out) - 1
	if i >= 0 && !out[i].Complete {
		i--
	}
	for ; i >= 0 && out[i].Complete; i-- {
		st.Current++
	}
	run := 0
	for _, d := range out {
		if d.Complete {
			run++
			st.Best = max(st.Best, run)
		} else {
			run = 0
		}
	}
	return st, nil
}

/* ---- Compatibility ------------------------------------------------------ */

// CompatProduct is one product the person uses, with what is in it.
type CompatProduct struct {
	ID       int64    `json:"id"`
	Name     string   `json:"name"`
	Brand    string   `json:"brand,omitempty"`
	ImageURL string   `json:"image_url,omitempty"`
	Actives  []string `json:"actives"`
	// Known is whether the shop has any composition for it at all: an INCI
	// list, enriched actives, or an active named in the product's own name.
	// A product with none is not «compatible», it is unread.
	Known bool `json:"known"`
	comp  Composition
}

// Conflict is one pair that should not go on together, and which of the
// person's products carry each side.
type Conflict struct {
	A         string   `json:"a"`
	B         string   `json:"b"`
	ProductsA []string `json:"products_a"`
	ProductsB []string `json:"products_b"`
	Text      string   `json:"text"`
}

// CompatResult is the verdict on a set of products.
type CompatResult struct {
	Products   []CompatProduct `json:"products"`
	Conflicts  []Conflict      `json:"conflicts"`
	Unresolved []string        `json:"unresolved"`
	// Products whose composition nobody has recorded and whose name says
	// nothing: the check could not see them, and says so instead of
	// counting them as fine.
	Unknown []string `json:"unknown"`
	// For each product that clashed, what to take instead so the rest fits.
	Alternatives []Alternative `json:"alternatives"`
	Verdict      string        `json:"verdict"`
}

// Compat answers «можно ли это вместе» for a set of products, by id or by
// name. Only the pairs the actives table calls conflicts are reported — the
// list is short on purpose, because a long one gets ignored.
//
// Compositions are read the way Catalogue reads them: enriched actives,
// then the INCI list, then the words of the name. The check used to read
// the enriched actives alone and called a retinol serum and a vitamin C
// serum compatible because neither had been enriched.
func (s *Service) Compat(ctx context.Context, sourceID int16, ids []int64, names []string) (*CompatResult, error) {
	res := &CompatResult{
		Products: []CompatProduct{}, Conflicts: []Conflict{}, Unresolved: []string{},
		Unknown: []string{}, Alternatives: []Alternative{},
	}

	seen := map[int64]bool{}
	for _, id := range ids {
		if id > 0 && !seen[id] {
			seen[id] = true
		}
	}
	for _, raw := range names {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		var id int64
		err := s.pool.QueryRow(ctx, `
			SELECT p.id
			  FROM products p
			 WHERE p.source = $1 AND p.deleted_at IS NULL
			   AND p.search_text ILIKE '%' || $2 || '%'
			 ORDER BY (p.stock > 0) DESC, length(p.name)
			 LIMIT 1`, sourceID, name).Scan(&id)
		if err != nil {
			res.Unresolved = append(res.Unresolved, name)
			continue
		}
		seen[id] = true
	}

	all := make([]int64, 0, len(seen))
	for id := range seen {
		all = append(all, id)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })

	if len(all) == 0 {
		res.Verdict = "Добавьте средства, которыми пользуетесь — и я скажу, что из этого нельзя наносить вместе."
		return res, nil
	}

	cat, err := LoadCatalogue(ctx, s.pool)
	if err != nil {
		return nil, fmt.Errorf("actives: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''),
		       COALESCE(p.ingredients, ''), COALESCE(p.actives::text, '[]')
		  FROM products p
		 WHERE p.id = ANY($1::bigint[]) AND p.deleted_at IS NULL
		 ORDER BY p.name`, all)
	if err != nil {
		return nil, fmt.Errorf("read products: %w", err)
	}
	for rows.Next() {
		var p CompatProduct
		var ingredients, blob string
		if err := rows.Scan(&p.ID, &p.Name, &p.Brand, &p.ImageURL, &ingredients, &blob); err != nil {
			rows.Close()
			return nil, err
		}
		p.comp = cat.Read(p.ID, p.Name, ingredients, blob)
		p.Known = p.comp.Recorded || len(p.comp.Actives) > 0
		p.Actives = []string{}
		for _, a := range p.comp.Actives {
			label := a.RU
			if a.From == "название" {
				label += " (по названию)"
			}
			p.Actives = append(p.Actives, label)
		}
		if !p.Known {
			res.Unknown = append(res.Unknown, p.Name)
		}
		res.Products = append(res.Products, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Every pair across products, one line per pair of actives, with the
	// products that carry each side. A conflict inside one product is the
	// maker's formulation, not a layering mistake, and is not reported.
	type key struct{ a, b string }
	byPair := map[key]*Conflict{}
	order := []key{}
	clashed := map[int64]bool{}
	for i := range res.Products {
		for j := i + 1; j < len(res.Products); j++ {
			x, y := res.Products[i], res.Products[j]
			for _, cl := range cat.Between(x.comp, y.comp) {
				a, b := cl.A, cl.B
				pa, pb := x.Name, y.Name
				if a.INCI > b.INCI {
					a, b = b, a
					pa, pb = pb, pa
				}
				k := key{a.INCI, b.INCI}
				c := byPair[k]
				if c == nil {
					c = &Conflict{A: a.RU, B: b.RU, ProductsA: []string{}, ProductsB: []string{}}
					c.Text = fmt.Sprintf("%s и %s не наносят в один приём — разнесите на утро и вечер или на разные дни.", a.RU, b.RU)
					byPair[k] = c
					order = append(order, k)
				}
				if !contains(c.ProductsA, pa) {
					c.ProductsA = append(c.ProductsA, pa)
				}
				if !contains(c.ProductsB, pb) {
					c.ProductsB = append(c.ProductsB, pb)
				}
				clashed[x.ID] = true
				clashed[y.ID] = true
			}
		}
	}
	for _, k := range order {
		res.Conflicts = append(res.Conflicts, *byPair[k])
	}

	// For each product that clashed: what to take instead, keeping the rest.
	for _, p := range res.Products {
		if !clashed[p.ID] || len(res.Alternatives) >= 4 {
			continue
		}
		var keep []Composition
		for _, other := range res.Products {
			if other.ID != p.ID {
				keep = append(keep, other.comp)
			}
		}
		alt, err := s.Alternatives(ctx, cat, sourceID, p.comp, keep, 3)
		if err != nil {
			return nil, err
		}
		res.Alternatives = append(res.Alternatives, alt)
	}

	switch n := len(res.Conflicts); {
	case n == 0 && len(res.Unknown) > 0 && len(res.Unknown) == len(res.Products):
		res.Verdict = "Состав этих средств не записан, и по названиям в них ничего не читается — проверить сочетаемость не могу."
	case n == 0 && len(res.Unknown) > 0:
		res.Verdict = fmt.Sprintf("Среди прочитанных составов пар, которые нельзя наносить вместе, нет. Но у %s состав не записан — за него поручиться не могу.", joinRU(res.Unknown))
	case n == 0:
		res.Verdict = "Известных конфликтов нет: среди этих средств нет пар, которые нельзя наносить вместе."
	case n == 1:
		res.Verdict = "Одна пара, которую стоит развести по времени. Ниже — чем заменить одно из средств, чтобы всё сочеталось."
	default:
		res.Verdict = fmt.Sprintf("%s, которые стоит развести по времени. Ниже — чем заменить одно из средств, чтобы всё сочеталось.", pairs(n))
	}
	return res, nil
}

func pairs(n int) string {
	switch {
	case n%10 == 1 && n%100 != 11:
		return fmt.Sprintf("%d пара", n)
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 10 || n%100 >= 20):
		return fmt.Sprintf("%d пары", n)
	}
	return fmt.Sprintf("%d пар", n)
}

// sameOnly is true when both sides name exactly one and the same product.
func sameOnly(a, b []string) bool {
	return len(a) == 1 && len(b) == 1 && a[0] == b[0]
}

/* ---- Product search ------------------------------------------------------ */

// ProductHit is a row of the picker.
type ProductHit struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	Brand       string  `json:"brand,omitempty"`
	ImageURL    string  `json:"image_url,omitempty"`
	ProductType string  `json:"product_type,omitempty"`
	Price       float64 `json:"price"`
	InStock     bool    `json:"in_stock"`
}

// SearchProducts finds products by a few typed letters, stocked ones first.
func (s *Service) SearchProducts(ctx context.Context, sourceID int16, q string, limit int) ([]ProductHit, error) {
	q = strings.TrimSpace(q)
	if len([]rune(q)) < 2 {
		return []ProductHit{}, nil
	}
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	rows, err := s.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''), COALESCE(p.product_type, ''),
		       p.price::float8, COALESCE(av.available, 0) > 0
		  FROM products p
		  LEFT JOIN product_availability av ON av.product_id = p.id
		 WHERE p.source = $1 AND p.deleted_at IS NULL
		   AND p.search_text ILIKE '%' || $2 || '%'
		 ORDER BY (COALESCE(av.available, 0) > 0) DESC, (p.image_url IS NOT NULL) DESC, length(p.name)
		 LIMIT $3`, sourceID, q, limit)
	if err != nil {
		return nil, fmt.Errorf("search: %w", err)
	}
	defer rows.Close()
	out := []ProductHit{}
	for rows.Next() {
		var h ProductHit
		if err := rows.Scan(&h.ID, &h.Name, &h.Brand, &h.ImageURL, &h.ProductType, &h.Price, &h.InStock); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

/* ---- Makeup ------------------------------------------------------------- */

// Makeup builds a basic face from what is on the shelf: one product per
// step, in the order the steps go on. Not stored — it is a guide, not a plan
// the diary measures against.
func (s *Service) Makeup(ctx context.Context, sourceID int16) (*Routine, error) {
	r := &Routine{TimeOfDay: "makeup", Rationale: "Базовый макияж из того, что есть в наличии: один продукт на шаг, в порядке нанесения."}

	for i, st := range makeupSteps {
		step := RoutineStep{StepNo: i + 1, Kind: st.Kind, Days: []int{1, 2, 3, 4, 5, 6, 7}}
		g := st.Guide
		step.Guide = &g

		// The middle of the kind's price range, with a photograph: neither the
		// cheapest miniature nor the flagship.
		var (
			id       int64
			name     string
			price    float64
			brand    string
			image    string
			ptype    string
			volumeML float64
		)
		err := s.pool.QueryRow(ctx, `
			WITH cand AS (
			    SELECT p.id, p.name, p.price, COALESCE(p.brand, '') AS brand, COALESCE(p.image_url, '') AS image_url,
			           COALESCE(p.product_type, '') AS product_type, COALESCE(p.volume_ml, 0)::float8 AS volume_ml
			      FROM products p
			      LEFT JOIN product_availability av ON av.product_id = p.id
			     WHERE p.source = $1 AND p.deleted_at IS NULL
			       AND p.product_type = ANY($2::text[])
			       AND COALESCE(av.available, 0) > 0
			),
			med AS (SELECT percentile_cont(0.5) WITHIN GROUP (ORDER BY price) AS m FROM cand)
			SELECT c.id, c.name, c.price::float8, c.brand, c.image_url, c.product_type, c.volume_ml
			  FROM cand c, med
			 ORDER BY (c.image_url = ''), abs(c.price - med.m), c.id
			 LIMIT 1`, sourceID, st.Types,
		).Scan(&id, &name, &price, &brand, &image, &ptype, &volumeML)
		if err != nil {
			if err == pgx.ErrNoRows {
				step.Note = "в наличии сейчас ничего не подошло под этот шаг"
				r.Steps = append(r.Steps, step)
				continue
			}
			return nil, fmt.Errorf("pick makeup: %w", err)
		}

		step.ProductID, step.Name, step.Price = id, name, price
		step.Brand, step.ImageURL, step.ProductType, step.VolumeML = brand, image, ptype, volumeML
		step.DaysSupply = DaysSupply(volumeML, g.DoseML, 1)
		r.Total += price
		r.Steps = append(r.Steps, step)
	}
	return r, nil
}

/* ---- Annotate ------------------------------------------------------------ */

// Annotate adds to a routine what the card needs beyond the plan: the
// photograph and brand of each product, how to apply it, and how long the
// jar will last at that rhythm.
func (s *Service) Annotate(ctx context.Context, r *Routine) error {
	if r == nil {
		return nil
	}
	ids := make([]int64, 0, len(r.Steps))
	for _, st := range r.Steps {
		if st.ProductID != 0 {
			ids = append(ids, st.ProductID)
		}
	}

	type meta struct {
		brand, image, ptype string
		volume              float64
		guide               *StepProductGuide
	}
	info := map[int64]meta{}
	if len(ids) > 0 {
		rows, err := s.pool.Query(ctx, `
			SELECT p.id, COALESCE(p.brand, ''), COALESCE(p.image_url, ''), COALESCE(p.product_type, ''), COALESCE(p.volume_ml, 0)::float8,
			       g.title, g.body, g.steps, g.media
			  FROM products p
			  LEFT JOIN product_guides g ON g.ext_id = p.ext_id
			 WHERE p.id = ANY($1::bigint[])`, ids)
		if err != nil {
			return fmt.Errorf("annotate: %w", err)
		}
		for rows.Next() {
			var id int64
			var m meta
			var title, body *string
			var steps, media []byte
			if err := rows.Scan(&id, &m.brand, &m.image, &m.ptype, &m.volume, &title, &body, &steps, &media); err != nil {
				rows.Close()
				return err
			}
			if title != nil || body != nil {
				g := &StepProductGuide{Steps: []GuideStepItem{}, Media: []GuideMediaItem{}}
				if title != nil {
					g.Title = *title
				}
				if body != nil {
					g.Body = *body
				}
				_ = json.Unmarshal(steps, &g.Steps)
				_ = json.Unmarshal(media, &g.Media)
				if g.Title != "" || g.Body != "" || len(g.Steps) > 0 || len(g.Media) > 0 {
					m.guide = g
				}
			}
			info[id] = m
		}
		rows.Close()
	}

	for i := range r.Steps {
		st := &r.Steps[i]
		m := info[st.ProductID]
		if st.ProductID != 0 {
			st.Brand, st.ImageURL, st.ProductType, st.VolumeML = m.brand, m.image, m.ptype, m.volume
			st.ProductGuide = m.guide
		}
		if r.TimeOfDay == "makeup" {
			if st.Guide != nil {
				st.DaysSupply = DaysSupply(st.VolumeML, st.Guide.DoseML, 1)
			}
			continue
		}
		g := GuideFor(st.Kind, m.ptype)
		st.Guide = &g
		st.DaysSupply = DaysSupply(st.VolumeML, g.DoseML, appsPerDay(st.Kind, st.Days, st.Frequency))
	}
	return nil
}
