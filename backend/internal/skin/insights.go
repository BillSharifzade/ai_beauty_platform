package skin

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	json "encoding/json/v2"
)

/* ---- Correlations ---------------------------------------------------------
 * «После тренировки у меня краснеет?» The diary can answer with a number and
 * the honest size of the sample behind it, and nothing more. */

// Correlation is one day-flag against the next day's readings.
type Correlation struct {
	Flag     string  `json:"flag"`
	Label    string  `json:"label"`
	Axis     string  `json:"axis"`
	AxisRU   string  `json:"axis_ru"`
	With     float64 `json:"with"`    // mean the day after a flagged day
	Without  float64 `json:"without"` // mean the day after an unflagged day
	Delta    float64 `json:"delta"`   // with − without
	NWith    int     `json:"n_with"`  // flagged days that had a next-day entry
	NWithout int     `json:"n_without"`
	Honest   string  `json:"honest"` // the caveat, always present
}

var axisRU = map[string]string{"irritation": "раздражение", "breakouts": "высыпания", "oiliness": "жирность", "hydration": "увлажнённость", "overall": "в целом"}

// Correlations reads the last 120 days and, for every flag a person has used,
// compares the next day's irritation, breakouts and oiliness after flagged
// days with the next day after the rest. Below five flagged days it still
// answers, and says the sample is thin.
func (s *Service) Correlations(ctx context.Context, userID int64) ([]Correlation, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT entry_date, irritation, breakouts, oiliness, context
		  FROM skin_diary_entries
		 WHERE user_id = $1 AND entry_date >= CURRENT_DATE - 120
		 ORDER BY entry_date`, userID)
	if err != nil {
		return nil, fmt.Errorf("read diary: %w", err)
	}
	defer rows.Close()
	type day struct {
		flags map[string]bool
		vals  map[string]*int
	}
	byDate := map[string]*day{}
	for rows.Next() {
		var d time.Time
		var irr, brk, oil *int
		var raw []byte
		if err := rows.Scan(&d, &irr, &brk, &oil, &raw); err != nil {
			return nil, err
		}
		f := map[string]bool{}
		for _, k := range flagsOf(raw) {
			f[k] = true
		}
		byDate[d.Format(time.DateOnly)] = &day{flags: f, vals: map[string]*int{"irritation": irr, "breakouts": brk, "oiliness": oil}}
	}
	out := []Correlation{}
	for _, flag := range DayFlags {
		for _, axis := range []string{"irritation", "breakouts", "oiliness"} {
			var with, without []float64
			for date, d := range byDate {
				t, _ := time.Parse(time.DateOnly, date)
				next, ok := byDate[t.AddDate(0, 0, 1).Format(time.DateOnly)]
				if !ok || next.vals[axis] == nil {
					continue
				}
				v := float64(*next.vals[axis])
				if d.flags[flag.Key] {
					with = append(with, v)
				} else {
					without = append(without, v)
				}
			}
			if len(with) == 0 {
				continue
			}
			c := Correlation{Flag: flag.Key, Label: flag.Label, Axis: axis, AxisRU: axisRU[axis],
				With: round1(mean(with)), Without: round1(mean(without)), NWith: len(with), NWithout: len(without)}
			c.Delta = round1(c.With - c.Without)
			switch {
			case len(with) < 5 || len(without) < 5:
				c.Honest = fmt.Sprintf("мало замеров: %d %s с отметкой и %d без — это ещё не закономерность", len(with), plural(len(with), "день", "дня", "дней"), len(without))
			case math.Abs(c.Delta) < 0.5:
				c.Honest = "разница в пределах шума"
			default:
				c.Honest = fmt.Sprintf("по %d и %d дням — заметно, но это ваши записи, а не вывод врача", len(with), len(without))
			}
			out = append(out, c)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := math.Abs(out[i].Delta), math.Abs(out[j].Delta)
		if (out[i].NWith >= 5) != (out[j].NWith >= 5) {
			return out[i].NWith >= 5
		}
		return ai > aj
	})
	return out, nil
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }

func plural(n int, one, few, many string) string {
	n = n % 100
	if n >= 11 && n <= 19 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}

/* ---- Cost -------------------------------------------------------------------
 * What the routine costs a month, step by step, and where the shelf has the
 * same job for less. «Похоже по составу» is not «то же самое», and the row
 * says so. */

type CostStep struct {
	StepNo     int     `json:"step_no"`
	Kind       string  `json:"kind"`
	TimeOfDay  string  `json:"time_of_day"`
	ProductID  int64   `json:"product_id"`
	Name       string  `json:"name"`
	Price      float64 `json:"price"`
	DaysSupply int     `json:"days_supply"` // 0 = unknown, then 60 is assumed
	Monthly    float64 `json:"monthly"`
	Assumed    bool    `json:"assumed"`

	Cheaper *CheaperOption `json:"cheaper,omitempty"`
}

type CheaperOption struct {
	ProductID int64    `json:"product_id"`
	Name      string   `json:"name"`
	Price     float64  `json:"price"`
	Monthly   float64  `json:"monthly"`
	Shared    []string `json:"shared_actives"`
	Note      string   `json:"note"`
}

type Cost struct {
	Steps   []CostStep `json:"steps"`
	Monthly float64    `json:"monthly"`
	Saving  float64    `json:"possible_saving"`
}

// Cost prices the morning and evening plans a month ahead. The jar's life is
// the guide's estimate; without one the row assumes two months and says so.
func (s *Service) Cost(ctx context.Context, sourceID int16, userID int64) (*Cost, error) {
	out := &Cost{Steps: []CostStep{}}
	for _, tod := range []string{"morning", "evening"} {
		r, err := s.CurrentRoutine(ctx, userID, tod)
		if err != nil || r == nil {
			continue
		}
		if err := s.Annotate(ctx, r); err != nil {
			return nil, err
		}
		for _, st := range r.Steps {
			if st.ProductID == 0 {
				continue
			}
			cs := CostStep{StepNo: st.StepNo, Kind: st.Kind, TimeOfDay: tod, ProductID: st.ProductID, Name: st.Name, Price: st.Price, DaysSupply: st.DaysSupply}
			days := st.DaysSupply
			if days <= 0 {
				days, cs.Assumed = 60, true
			}
			cs.Monthly = math.Round(st.Price/float64(days)*30*100) / 100
			if alt, ok := s.cheaperInStep(ctx, sourceID, st.ProductID, st.Price, days); ok {
				cs.Cheaper = alt
				if alt.Monthly < cs.Monthly {
					out.Saving += cs.Monthly - alt.Monthly
				}
			}
			out.Monthly += cs.Monthly
			out.Steps = append(out.Steps, cs)
		}
	}
	out.Monthly = math.Round(out.Monthly*100) / 100
	out.Saving = math.Round(out.Saving*100) / 100
	return out, nil
}

// cheaperInStep looks for an in-stock product of the same step and skin
// fit that shares at least one active with the current one and costs less.
func (s *Service) cheaperInStep(ctx context.Context, sourceID int16, productID int64, price float64, days int) (*CheaperOption, bool) {
	var id int64
	var name string
	var alt float64
	var shared []string
	err := s.pool.QueryRow(ctx, `
		WITH cur AS (
		    SELECT f.step, f.skin_types, f.texture,
		           ARRAY(SELECT lower(el->>'inci') FROM jsonb_array_elements(f.actives) el) AS inci
		      FROM products p JOIN product_profiles f ON f.ext_id = p.ext_id
		     WHERE p.id = $1
		)
		SELECT p.id, p.name, p.price,
		       ARRAY(SELECT lower(el->>'inci') FROM jsonb_array_elements(f.actives) el
		              WHERE lower(el->>'inci') = ANY(cur.inci))
		  FROM products p
		  JOIN product_profiles f ON f.ext_id = p.ext_id, cur
		 WHERE p.source = $2 AND p.deleted_at IS NULL AND p.stock > 0
		   AND p.id <> $1 AND p.price < $3
		   AND f.step = cur.step AND f.confidence >= 0.5 AND NOT f.is_decorative
		   AND (cardinality(cur.skin_types) = 0 OR cardinality(f.skin_types) = 0 OR f.skin_types && cur.skin_types)
		   AND EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) el WHERE lower(el->>'inci') = ANY(cur.inci))
		 ORDER BY (SELECT count(*) FROM jsonb_array_elements(f.actives) el WHERE lower(el->>'inci') = ANY(cur.inci)) DESC, p.price
		 LIMIT 1`, productID, sourceID, price).Scan(&id, &name, &alt, &shared)
	if err != nil {
		return nil, false
	}
	return &CheaperOption{ProductID: id, Name: name, Price: alt, Monthly: math.Round(alt/float64(days)*30*100) / 100, Shared: shared,
		Note: "похоже по составу (общие активы: " + strings.Join(shared, ", ") + "), но это не то же самое средство — концентрации и база отличаются"}, true
}

/* ---- Glossary ---------------------------------------------------------------
 * The actives in the routine, in the buyer's language: what it is, why it is
 * in their plan, and what it dislikes. */

type GlossaryItem struct {
	INCI      string   `json:"inci"`
	Name      string   `json:"name"`
	Why       string   `json:"why"`
	How       string   `json:"how,omitempty"`
	Conflicts []string `json:"conflicts,omitempty"`
	Strong    bool     `json:"strong"`
	In        []string `json:"in"` // product names in the routine
}

func (s *Service) Glossary(ctx context.Context, userID int64) ([]GlossaryItem, error) {
	rows, err := s.pool.Query(ctx, `
		WITH mine AS (
		    SELECT DISTINCT rs.product_id
		      FROM routines r JOIN routine_steps rs ON rs.routine_id = r.id
		     WHERE r.user_id = $1 AND r.ended_on IS NULL AND rs.product_id IS NOT NULL
		)
		SELECT lower(el->>'inci') AS inci, p.name
		  FROM mine m
		  JOIN products p ON p.id = m.product_id
		  JOIN product_profiles f ON f.ext_id = p.ext_id,
		       jsonb_array_elements(f.actives) el
		 ORDER BY 1`, userID)
	if err != nil {
		return nil, fmt.Errorf("read routine actives: %w", err)
	}
	defer rows.Close()
	in := map[string][]string{}
	var order []string
	for rows.Next() {
		var inci, name string
		if err := rows.Scan(&inci, &name); err != nil {
			return nil, err
		}
		if _, ok := in[inci]; !ok {
			order = append(order, inci)
		}
		in[inci] = append(in[inci], name)
	}
	out := []GlossaryItem{}
	for _, inci := range order {
		item := GlossaryItem{INCI: inci, In: in[inci]}
		var aliases []string
		if err := s.pool.QueryRow(ctx, `
			SELECT COALESCE(name_ru, ''), COALESCE(purpose, ''), COALESCE(usage_note, ''), COALESCE(conflicts, '{}'), COALESCE(strong, false), COALESCE(aliases, '{}')
			  FROM beauty_actives WHERE lower(inci) = $1 OR $1 = ANY(SELECT lower(a) FROM unnest(aliases) a)
			 LIMIT 1`, inci).Scan(&item.Name, &item.Why, &item.How, &item.Conflicts, &item.Strong, &aliases); err != nil {
			item.Name = inci
			item.Why = "в перечне активов магазина описания пока нет"
		}
		if item.Name == "" {
			item.Name = inci
		}
		out = append(out, item)
	}
	return out, nil
}

/* ---- Timeline ---------------------------------------------------------------
 * Every jar on the shelf and when it runs out or turns: the lifecycle rows,
 * in date order. */

type TimelineItem struct {
	ID        int64  `json:"id"`
	ProductID int64  `json:"product_id"`
	Name      string `json:"name"`
	Brand     string `json:"brand,omitempty"`
	ImageURL  string `json:"image_url,omitempty"`
	BoughtAt  string `json:"bought_at"`
	EndsOn    string `json:"ends_on"`
	ExpiresOn string `json:"expires_on"`
	DaysLeft  int    `json:"days_left"`
	Status    string `json:"status"`
	Basis     string `json:"basis"`
	Step      string `json:"step,omitempty"`
}

func (s *Service) Timeline(ctx context.Context, userID int64) ([]TimelineItem, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT lc.id, lc.product_id, p.name, COALESCE(p.brand, ''), COALESCE(p.image_url, ''),
		       lc.bought_at, lc.ends_on, lc.expires_on, lc.status, lc.basis, COALESCE(f.step, '')
		  FROM product_lifecycles lc
		  JOIN products p ON p.id = lc.product_id
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE lc.user_id = $1 AND lc.status IN ('active', 'ending', 'expired')
		   AND COALESCE(lc.answer, '') <> 'never'
		 ORDER BY LEAST(lc.ends_on, lc.expires_on)`, userID)
	if err != nil {
		return nil, fmt.Errorf("read lifecycles: %w", err)
	}
	defer rows.Close()
	out := []TimelineItem{}
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for rows.Next() {
		var it TimelineItem
		var bought time.Time
		var ends, expires time.Time
		if err := rows.Scan(&it.ID, &it.ProductID, &it.Name, &it.Brand, &it.ImageURL, &bought, &ends, &expires, &it.Status, &it.Basis, &it.Step); err != nil {
			return nil, err
		}
		it.BoughtAt = bought.Format(time.DateOnly)
		it.EndsOn = ends.Format(time.DateOnly)
		it.ExpiresOn = expires.Format(time.DateOnly)
		soonest := ends
		if expires.Before(ends) {
			soonest = expires
		}
		it.DaysLeft = int(soonest.Sub(today).Hours() / 24)
		out = append(out, it)
	}
	return out, nil
}

/* ---- Photos -----------------------------------------------------------------
 * Rows only; the bytes live in the files store and are served to the owner. */

type Photo struct {
	ID      int64  `json:"id"`
	TakenOn string `json:"taken_on"`
	Label   string `json:"label"`
	FileID  string `json:"file_id"`
	Note    string `json:"note,omitempty"`
	URL     string `json:"url"`
}

func (s *Service) AddPhoto(ctx context.Context, userID int64, takenOn, label, fileID, note string) (*Photo, error) {
	if label != "before" && label != "after" {
		label = "checkin"
	}
	if _, err := time.Parse(time.DateOnly, takenOn); err != nil {
		takenOn = time.Now().Format(time.DateOnly)
	}
	p := &Photo{TakenOn: takenOn, Label: label, FileID: fileID, Note: note}
	if err := s.pool.QueryRow(ctx, `
		INSERT INTO skin_photos (user_id, taken_on, label, file_id, note) VALUES ($1, $2, $3, $4, NULLIF($5, ''))
		RETURNING id`, userID, takenOn, label, fileID, note).Scan(&p.ID); err != nil {
		return nil, fmt.Errorf("save photo: %w", err)
	}
	p.URL = fmt.Sprintf("/me/photos/%d/file", p.ID)
	return p, nil
}

func (s *Service) Photos(ctx context.Context, userID int64) ([]Photo, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT id, taken_on, label, file_id::text, COALESCE(note, '')
		  FROM skin_photos WHERE user_id = $1 ORDER BY taken_on DESC, id DESC LIMIT 200`, userID)
	if err != nil {
		return nil, fmt.Errorf("read photos: %w", err)
	}
	defer rows.Close()
	out := []Photo{}
	for rows.Next() {
		var p Photo
		var d time.Time
		if err := rows.Scan(&p.ID, &d, &p.Label, &p.FileID, &p.Note); err != nil {
			return nil, err
		}
		p.TakenOn = d.Format(time.DateOnly)
		p.URL = fmt.Sprintf("/me/photos/%d/file", p.ID)
		out = append(out, p)
	}
	return out, nil
}

// PhotoFile resolves a photo to its file for its owner only.
func (s *Service) PhotoFile(ctx context.Context, userID, photoID int64) (path, mime string, err error) {
	err = s.pool.QueryRow(ctx, `
		SELECT f.path, f.mime FROM skin_photos sp JOIN files f ON f.id = sp.file_id
		 WHERE sp.id = $1 AND sp.user_id = $2`, photoID, userID).Scan(&path, &mime)
	return
}

func (s *Service) DeletePhoto(ctx context.Context, userID, photoID int64) (fileID string, err error) {
	err = s.pool.QueryRow(ctx, `DELETE FROM skin_photos WHERE id = $1 AND user_id = $2 RETURNING file_id::text`, photoID, userID).Scan(&fileID)
	return
}

// DeleteEntry removes a day from the diary.
func (s *Service) DeleteEntry(ctx context.Context, userID int64, date string) error {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return fmt.Errorf("дата: %w", err)
	}
	_, err := s.pool.Exec(ctx, `DELETE FROM skin_diary_entries WHERE user_id = $1 AND entry_date = $2`, userID, date)
	return err
}

/* ---- Challenges ---------------------------------------------------------- */

type Challenge struct {
	ID        int64  `json:"id"`
	Title     string `json:"title"`
	Text      string `json:"text"`
	Rule      string `json:"rule"`
	Target    int    `json:"target"`
	Points    int    `json:"points"`
	StartsOn  string `json:"starts_on"`
	EndsOn    string `json:"ends_on"`
	Joined    bool   `json:"joined"`
	Progress  int    `json:"progress"`
	Completed bool   `json:"completed"`
	Awarded   bool   `json:"awarded"`
}

// Challenges lists the shop's open challenges with the person's live
// progress, and pays out the ones just completed — once, on the ledger.
func (s *Service) Challenges(ctx context.Context, tenantID, userID int64) ([]Challenge, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT c.id, c.title, c.text, c.rule, c.target, c.points, c.starts_on, c.ends_on,
		       cp.user_id IS NOT NULL, COALESCE(cp.completed_at IS NOT NULL, false), COALESCE(cp.points_awarded, false)
		  FROM challenges c
		  LEFT JOIN challenge_progress cp ON cp.challenge_id = c.id AND cp.user_id = $2
		 WHERE c.tenant_id = $1 AND c.ends_on >= CURRENT_DATE
		 ORDER BY c.id`, tenantID, userID)
	if err != nil {
		return nil, fmt.Errorf("read challenges: %w", err)
	}
	var list []Challenge
	for rows.Next() {
		var c Challenge
		var starts, ends time.Time
		if err := rows.Scan(&c.ID, &c.Title, &c.Text, &c.Rule, &c.Target, &c.Points, &starts, &ends, &c.Joined, &c.Completed, &c.Awarded); err != nil {
			rows.Close()
			return nil, err
		}
		c.StartsOn, c.EndsOn = starts.Format(time.DateOnly), ends.Format(time.DateOnly)
		list = append(list, c)
	}
	rows.Close()
	if list == nil {
		list = []Challenge{}
	}
	for i := range list {
		c := &list[i]
		if !c.Joined {
			continue
		}
		p, err := s.challengeProgress(ctx, userID, *c)
		if err != nil {
			return nil, err
		}
		c.Progress = p
		if p >= c.Target && !c.Completed {
			c.Completed = true
		}
		if c.Completed && !c.Awarded {
			if err := s.awardChallenge(ctx, tenantID, userID, *c); err == nil {
				c.Awarded = true
			}
		}
		_, _ = s.pool.Exec(ctx, `UPDATE challenge_progress SET progress = $3, completed_at = CASE WHEN $4 THEN COALESCE(completed_at, now()) ELSE completed_at END
		                          WHERE challenge_id = $1 AND user_id = $2`, c.ID, userID, p, c.Completed)
	}
	return list, nil
}

func (s *Service) challengeProgress(ctx context.Context, userID int64, c Challenge) (int, error) {
	switch c.Rule {
	case "streak":
		st, err := s.Streak(ctx, userID, 42)
		if err != nil {
			return 0, err
		}
		return st.Current, nil
	case "entries":
		var n int
		err := s.pool.QueryRow(ctx, `SELECT count(*) FROM skin_diary_entries WHERE user_id = $1 AND entry_date BETWEEN $2::date AND $3::date`, userID, c.StartsOn, c.EndsOn).Scan(&n)
		return n, err
	default:
		var n int
		err := s.pool.QueryRow(ctx, `SELECT count(*) FROM routine_checks WHERE user_id = $1 AND done AND day BETWEEN $2::date AND $3::date`, userID, c.StartsOn, c.EndsOn).Scan(&n)
		return n, err
	}
}

func (s *Service) awardChallenge(ctx context.Context, tenantID, userID int64, c Challenge) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE challenge_progress SET points_awarded = true, completed_at = COALESCE(completed_at, now())
	                           WHERE challenge_id = $1 AND user_id = $2 AND NOT points_awarded`, c.ID, userID)
	if err != nil || tag.RowsAffected() == 0 {
		return fmt.Errorf("already awarded")
	}
	if _, err := tx.Exec(ctx, `INSERT INTO refresh_ledger (tenant_id, user_id, delta, kind, note) VALUES ($1, $2, $3, 'challenge', $4)`,
		tenantID, userID, c.Points, "челлендж «"+c.Title+"»"); err != nil {
		return err
	}
	raw, _ := json.Marshal(map[string]any{"challenge_id": c.ID, "points": c.Points})
	_, _ = tx.Exec(ctx, `INSERT INTO notifications (user_id, kind, title, body, payload) VALUES ($1, 'challenge', $2, $3, $4)`,
		userID, "Челлендж пройден", fmt.Sprintf("«%s» — %d баллов на счёт Refresh", c.Title, c.Points), raw)
	return tx.Commit(ctx)
}

func (s *Service) JoinChallenge(ctx context.Context, userID, challengeID int64) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO challenge_progress (challenge_id, user_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, challengeID, userID)
	return err
}

// CheaperTwin is the shelf's cheaper neighbour of a product: same step,
// shared actives, lower price. Days are irrelevant here — the caller
// compares prices, not months.
func (s *Service) CheaperTwin(ctx context.Context, sourceID int16, productID int64, price float64) (*CheaperOption, bool) {
	return s.cheaperInStep(ctx, sourceID, productID, price, 60)
}
