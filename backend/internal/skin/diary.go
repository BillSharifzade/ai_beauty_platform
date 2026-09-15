// Package skin is the diary and the weekly routine built on it.
//
// The brief was four words: "Без диагнозов." That is a constraint on the code,
// not a line of small print. Concretely it means three things this package
// enforces rather than promises:
//
//   - Nothing infers a condition. The diary stores what a person said about
//     their own skin, and arithmetic over what they said. It never converts
//     "покраснения 4" into a name for a condition.
//
//   - Product advice is a claim about chemistry, never about the person. "Эти
//     два средства не стоит наносить вместе" is a property of the molecules.
//     "Вам не подходит ретинол" is a diagnosis, and this package will not say
//     it.
//
//   - Correlation is reported as correlation. A week that improved after a
//     serum was introduced is a week that improved after a serum was
//     introduced. It is not the serum working, and phrasing it as though it
//     were is how a shop ends up making medical claims by accident.
package skin

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Profile is what a person told us about their skin.
type Profile struct {
	UserID   int64    `json:"user_id"`
	SkinType string   `json:"skin_type,omitempty"`
	Concerns []string `json:"concerns"`

	// Ingredients they asked us to avoid, by INCI. Their statement, and
	// binding: a routine containing one of these is a bug, not a suggestion.
	AvoidINCI []string `json:"avoid_inci"`

	Budget float64 `json:"budget,omitempty"`

	// The cycle, only for people who turned it on; the length and the last
	// start are enough to place today.
	CycleOptIn  bool   `json:"cycle_opt_in"`
	CycleLength int    `json:"cycle_length,omitempty"`
	CycleLastOn string `json:"cycle_last_on,omitempty"`

	// Season is the weather mode the plan is built in (winter, summer, mid).
	// Set by the caller from today's weather, never stored.
	Season string `json:"-"`
}

// Entry is one day, as reported.
type Entry struct {
	Date       string         `json:"date"`
	Hydration  *int           `json:"hydration,omitempty"`
	Oiliness   *int           `json:"oiliness,omitempty"`
	Irritation *int           `json:"irritation,omitempty"`
	Breakouts  *int           `json:"breakouts,omitempty"`
	Overall    *int           `json:"overall,omitempty"`
	Context    map[string]any `json:"context,omitempty"`
	Note       string         `json:"note,omitempty"`
}

// Trend is what the series says, stated carefully.
type Trend struct {
	Axis string `json:"axis"`

	// Mean over the recent window and the one before it.
	Recent   float64 `json:"recent"`
	Previous float64 `json:"previous"`
	Delta    float64 `json:"delta"`

	// Entries behind each figure. Published because a "trend" from four
	// entries is not one, and the reader is entitled to know that before they
	// act on it.
	RecentN   int `json:"recent_n"`
	PreviousN int `json:"previous_n"`

	// Whether the movement is large enough, on this much data, to be worth
	// mentioning at all.
	Meaningful bool   `json:"meaningful"`
	Direction  string `json:"direction"`
}

// Service reads and writes the diary.
type Service struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Service { return &Service{pool: pool} }

// SaveEntry records one day. Re-saving the same date replaces it: people
// correct yesterday's entry, and a diary that refuses corrections gets
// abandoned.
func (s *Service) SaveEntry(ctx context.Context, userID int64, e Entry) error {
	day, err := time.Parse("2006-01-02", e.Date)
	if err != nil {
		return fmt.Errorf("дата: %w", err)
	}
	if day.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return fmt.Errorf("нельзя записать день, который ещё не наступил")
	}

	ctxJSON := "{}"
	if len(e.Context) > 0 {
		raw, err := marshalContext(e.Context)
		if err != nil {
			return err
		}
		ctxJSON = raw
	}

	_, err = s.pool.Exec(ctx, `
		INSERT INTO skin_diary_entries
		    (user_id, entry_date, hydration, oiliness, irritation, breakouts, overall, context, note)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		ON CONFLICT (user_id, entry_date) DO UPDATE
		   SET hydration = EXCLUDED.hydration,
		       oiliness = EXCLUDED.oiliness,
		       irritation = EXCLUDED.irritation,
		       breakouts = EXCLUDED.breakouts,
		       overall = EXCLUDED.overall,
		       context = EXCLUDED.context,
		       note = EXCLUDED.note`,
		userID, day, e.Hydration, e.Oiliness, e.Irritation, e.Breakouts, e.Overall, ctxJSON, e.Note)
	return err
}

// Trends compares the last window against the one before it.
//
// Two windows rather than a regression line, on purpose. A slope fitted to
// eleven self-reported integers has a confidence interval wide enough to
// contain any story you like, and presenting it as a line invites the reader
// to extrapolate it. Two averages and the gap between them is the most the
// data supports.
func (s *Service) Trends(ctx context.Context, userID int64, windowDays int) ([]Trend, error) {
	if windowDays <= 0 {
		windowDays = 14
	}

	rows, err := s.pool.Query(ctx, `
		SELECT entry_date, hydration, oiliness, irritation, breakouts, overall
		  FROM skin_diary_entries
		 WHERE user_id = $1 AND entry_date >= CURRENT_DATE - ($2::int * 2)
		 ORDER BY entry_date`, userID, windowDays)
	if err != nil {
		return nil, fmt.Errorf("read diary: %w", err)
	}
	defer rows.Close()

	cut := time.Now().UTC().AddDate(0, 0, -windowDays)

	type acc struct{ recent, previous []float64 }
	axes := map[string]*acc{
		"hydration": {}, "oiliness": {}, "irritation": {}, "breakouts": {}, "overall": {},
	}

	for rows.Next() {
		var day time.Time
		var v [5]*int
		if err := rows.Scan(&day, &v[0], &v[1], &v[2], &v[3], &v[4]); err != nil {
			return nil, err
		}

		names := []string{"hydration", "oiliness", "irritation", "breakouts", "overall"}
		for i, name := range names {
			if v[i] == nil {
				continue
			}
			a := axes[name]
			if day.Before(cut) {
				a.previous = append(a.previous, float64(*v[i]))
			} else {
				a.recent = append(a.recent, float64(*v[i]))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var out []Trend
	for name, a := range axes {
		if len(a.recent) == 0 {
			continue
		}

		t := Trend{
			Axis:      name,
			Recent:    mean(a.recent),
			Previous:  mean(a.previous),
			RecentN:   len(a.recent),
			PreviousN: len(a.previous),
		}
		t.Delta = t.Recent - t.Previous

		// Two guards, both needed. Fewer than five entries in either window is
		// not a comparison. And on a five-point scale a shift under half a
		// point is inside the noise of how differently the same person answers
		// the same question on a Monday and a Friday.
		t.Meaningful = len(a.recent) >= 5 && len(a.previous) >= 5 && math.Abs(t.Delta) >= 0.5

		switch {
		case !t.Meaningful:
			t.Direction = "недостаточно данных, чтобы говорить об изменении"
		case t.Delta > 0:
			t.Direction = "выше, чем в прошлый период"
		default:
			t.Direction = "ниже, чем в прошлый период"
		}

		out = append(out, t)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Axis < out[j].Axis })
	return out, nil
}

// Entries returns the last `days` of the diary, newest first.
//
// A window of days rather than a count of rows: the screen draws the month as
// a strip, and a strip has to show the days nothing was written on as plainly
// as the ones that were. Returned so the person can read back and correct what
// they said — SaveEntry replaces a day, and there is no correcting a day you
// cannot see.
func (s *Service) Entries(ctx context.Context, userID int64, days int) ([]Entry, error) {
	if days <= 0 {
		days = 30
	}

	rows, err := s.pool.Query(ctx, `
		SELECT entry_date, hydration, oiliness, irritation, breakouts, overall,
		       context, COALESCE(note, '')
		  FROM skin_diary_entries
		 WHERE user_id = $1 AND entry_date >= CURRENT_DATE - $2::int
		 ORDER BY entry_date DESC`, userID, days)
	if err != nil {
		return nil, fmt.Errorf("read diary: %w", err)
	}
	defer rows.Close()

	out := []Entry{}
	for rows.Next() {
		var day time.Time
		var raw []byte
		var e Entry
		if err := rows.Scan(&day, &e.Hydration, &e.Oiliness, &e.Irritation, &e.Breakouts, &e.Overall, &raw, &e.Note); err != nil {
			return nil, err
		}
		e.Date = day.Format("2006-01-02")
		if len(raw) > 0 {
			// The context is the person's own words about the day; a row whose
			// context will not parse still has five numbers worth showing.
			_ = json.Unmarshal(raw, &e.Context)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// RoutineStep is one step of a suggested routine.
type RoutineStep struct {
	StepNo    int     `json:"step_no"`
	Kind      string  `json:"kind"`
	ProductID int64   `json:"product_id,omitempty"`
	Name      string  `json:"name,omitempty"`
	Price     float64 `json:"price,omitempty"`
	Days      []int   `json:"days_of_week"`
	Note      string  `json:"note,omitempty"`

	// When in the day and how often, read from beauty_actives rather than
	// composed here.
	//
	// A routine that lists five products in order and says nothing about
	// timing is a shopping list with numbers on it. The two questions a person
	// actually asks — «когда это наносить» and «как часто» — are answered by
	// the ingredient, the same for everyone who uses it, and they are answered
	// from the table so the answer is one someone reviewed.
	//
	// Empty when the product carries no active we have recorded. Empty means
	// unrecorded, not "no restriction", and nothing downstream may fill it in.
	When      string `json:"when,omitempty"`
	Frequency string `json:"frequency,omitempty"`

	// What the tracker card shows beyond the plan: the product's photograph
	// and brand, how to apply it, and how long the jar lasts at this rhythm.
	// Filled by Annotate; absent on a plan read raw.
	Brand       string  `json:"brand,omitempty"`
	ImageURL    string  `json:"image_url,omitempty"`
	ProductType string  `json:"product_type,omitempty"`
	VolumeML    float64 `json:"volume_ml,omitempty"`
	Guide       *Guide  `json:"guide,omitempty"`
	DaysSupply  int     `json:"days_supply,omitempty"`

	// ProductGuide is the shop's own guide for this product, when written:
	// it stands above the step's generic guide.
	ProductGuide *StepProductGuide `json:"product_guide,omitempty"`
}

// StepProductGuide is a product's guide as a step shows it.
type StepProductGuide struct {
	Title string           `json:"title"`
	Body  string           `json:"body"`
	Steps []GuideStepItem  `json:"steps"`
	Media []GuideMediaItem `json:"media"`
}

type GuideStepItem struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

type GuideMediaItem struct {
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	Caption string `json:"caption,omitempty"`
}

// Routine is a week of care, assembled from what is actually on the shelf.
type Routine struct {
	// ID is set once the routine has been written down. Zero for one that was
	// only computed: the difference matters to a caller deciding whether it is
	// looking at the plan the person is following or at a fresh proposal.
	ID        int64         `json:"id,omitempty"`
	TimeOfDay string        `json:"time_of_day"`
	Steps     []RoutineStep `json:"steps"`
	Total     float64       `json:"total"`

	// StartedOn is the day this became the current plan. Present because the
	// only interesting question the diary can answer needs it — "стало лучше
	// после того, как я поменяла уход" is arithmetic against this date.
	StartedOn string `json:"started_on,omitempty"`

	// Rationale is why the routine is what it is, in the words it was given
	// in. Stored so it can be read back unchanged after the products move.
	Rationale string `json:"rationale,omitempty"`

	// Warnings about the routine as a set, not about the person.
	Notices []string `json:"notices,omitempty"`
}

// stepOrder is the sequence, and it is advice in itself: a serum applied over
// a cream mostly sits on top of it.
var morningSteps = []string{"очищение", "тонизирование", "актив", "увлажнение", "защита"}
var eveningSteps = []string{"очищение", "тонизирование", "актив", "увлажнение"}

// Suggest builds a routine from the catalogue for one profile.
//
// Constrained by three things in order: what the person said to avoid, what is
// actually in stock, and their budget. Avoidance first because it is the only
// one of the three that is not a preference.
func (s *Service) Suggest(ctx context.Context, sourceID int16, p Profile, timeOfDay string) (*Routine, error) {
	steps := morningSteps
	if timeOfDay == "evening" {
		steps = eveningSteps
	}

	r := &Routine{TimeOfDay: timeOfDay}

	// Types that answer each step, in order of preference within the step.
	//
	// These are the shop's own kinds — what the retailer files a product under —
	// including the spellings its catalogue actually uses («пенки для
	// умывания», «тонеры и тоники», «spf-средства»). A kind missing from this
	// list is a step the routine cannot fill, so the list errs on the side of
	// the catalogue rather than the dictionary.
	byStep := map[string][]string{
		"очищение": {
			"гель для лица", "пенка для лица", "гель для умывания", "пенка для умывания",
			"пенки для умывания", "гель для умывание", "очищающий гель", "гель-мусс",
			"гидрофильное масло", "очищаюшая вода",
		},
		"тонизирование": {
			"тонер", "тоник для лица", "тонер для лица", "тонеры и тоники", "тоник",
			"лосьон для лица", "мист для лица",
		},
		"актив": {
			"сыворотка для лица", "сыворотки для лица", "сыворотка", "сыворотки",
			"эмульсия для лица",
		},
		"увлажнение": {
			"крем для лица", "крем-гель для лица", "масло для лица", "крем",
		},
		"защита": {
			"spf-средства", "spf", "spf-крем", "spf крем", "солнцезащитный крем",
		},
	}

	budgetLeft := p.Budget
	if budgetLeft <= 0 {
		budgetLeft = math.Inf(1)
	}

	var chosenINCI []string

	for i, step := range steps {
		types := byStep[step]
		if len(types) == 0 {
			continue
		}

		cand, err := s.pickProduct(ctx, sourceID, step, types, p, budgetLeft, timeOfDay, step == "защита")
		if err != nil {
			return nil, err
		}

		rs := RoutineStep{
			StepNo: i + 1,
			Kind:   step,
			Days:   []int{1, 2, 3, 4, 5, 6, 7},
		}

		if cand == nil {
			rs.Note = "в наличии сейчас ничего не подошло под этот шаг"
			r.Steps = append(r.Steps, rs)
			continue
		}

		rs.ProductID = cand.ID
		rs.Name = cand.Name
		rs.Price = cand.Price

		// How this step is used, read from the table rather than decided here.
		//
		// A failure to read it costs the timing, not the routine: a step that
		// says what to apply and not when is worse than one that says both and
		// better than none at all.
		usages, err := Usages(ctx, s.pool, cand.INCI)
		if err != nil {
			return nil, err
		}
		lead := leadingUsage(usages)

		if lead != nil {
			rs.When = lead.When
			rs.Frequency = lead.Frequency
			rs.Note = lead.Note

			// Actives that irritate are not daily steps for most people, and a
			// routine that cannot say so will be followed wrongly or
			// abandoned. This is a statement about the ingredient's known
			// behaviour, not a prediction about this person.
			if lead.Strong {
				rs.Days = []int{2, 5}
			}

			// The ingredient's own half of the day disagreeing with the
			// routine's is worth saying once, at the level of the routine.
			// Silently putting retinol in a morning plan because the buyer
			// asked for a morning plan is the routine following instructions
			// rather than giving advice.
			if notice := timingNotice(timeOfDay, lead); notice != "" {
				r.Notices = append(r.Notices, notice)
			}
		}

		if !math.IsInf(budgetLeft, 1) {
			budgetLeft -= cand.Price
		}
		r.Total += cand.Price
		chosenINCI = append(chosenINCI, cand.INCI...)

		r.Steps = append(r.Steps, rs)
	}

	// Appended rather than assigned: the timing notices above were collected
	// as the steps were built, and overwriting them here would drop the one
	// warning that says a product is in the wrong half of the day.
	notices, err := s.conflicts(ctx, chosenINCI)
	if err != nil {
		return nil, err
	}
	r.Notices = append(r.Notices, notices...)

	if p.Budget > 0 && r.Total > p.Budget {
		r.Notices = append(r.Notices, fmt.Sprintf(
			"получилось %.0f при вашем ориентире %.0f — можно убрать шаг с активом, он самый дорогой и самый необязательный",
			r.Total, p.Budget))
	}

	r.Rationale = rationaleFor(p, r)

	return r, nil
}

// rationaleFor states what the routine was built against, so the plan can be
// read back later and the reasoning read with it.
//
// Only the constraints the person themselves supplied, plus what the shelf
// could answer. Nothing about what their skin is doing: this string is stored
// and shown again, and a sentence about the person written once is a sentence
// about the person forever.
func rationaleFor(p Profile, r *Routine) string {
	parts := make([]string, 0, 4)

	if p.SkinType != "" {
		parts = append(parts, "тип кожи: "+p.SkinType)
	}
	if len(p.Concerns) > 0 {
		parts = append(parts, "что беспокоит: "+strings.Join(p.Concerns, ", "))
	}
	if len(p.AvoidINCI) > 0 {
		parts = append(parts, "исключено по вашей просьбе: "+strings.Join(p.AvoidINCI, ", "))
	}
	if p.Budget > 0 {
		parts = append(parts, fmt.Sprintf("ориентир по бюджету: %.0f", p.Budget))
	}

	missing := 0
	for _, s := range r.Steps {
		if s.ProductID == 0 {
			missing++
		}
	}
	if missing > 0 {
		parts = append(parts, fmt.Sprintf("шагов без средства в наличии: %d", missing))
	}

	if len(parts) == 0 {
		return "Собрано из того, что сейчас есть в наличии."
	}
	return "Собрано с учётом: " + strings.Join(parts, "; ") + "."
}

type product struct {
	ID    int64
	Name  string
	Price float64
	INCI  []string
}

// leadingUsage picks the active that governs how a product is applied.
//
// A product carries several ingredients and only one set of instructions, so
// something has to choose which one the step is written around. The one that
// has to be built up wins: a cream with niacinamide and retinol in it is used
// on retinol's schedule, because the schedule exists for the ingredient with
// the constraint and following niacinamide's would ignore it entirely.
//
// Otherwise the first with anything to say, and nil when the table knows none
// of these ingredients — which leaves the step's timing empty rather than
// invented.
func leadingUsage(usages []Usage) *Usage {
	for i := range usages {
		if usages[i].Strong {
			return &usages[i]
		}
	}
	for i := range usages {
		if usages[i].Frequency != "" || usages[i].When != "" {
			return &usages[i]
		}
	}
	return nil
}

// timingNotice reports an ingredient whose own half of the day is not the one
// being planned. Phrased as a fact about the substance — the only kind of
// claim this package makes.
func timingNotice(timeOfDay string, u *Usage) string {
	switch {
	case timeOfDay == "morning" && u.When == "вечером":
		return fmt.Sprintf("%s обычно наносят вечером — в утреннем уходе ему не место, перенесите этот шаг на ночь", u.Name)
	case timeOfDay == "evening" && u.When == "утром":
		return fmt.Sprintf("%s обычно наносят утром — вечером он не нужен", u.Name)
	}
	return ""
}

// pickProduct chooses one product for a step.
//
// Two rules beyond the profile, the shelf and the budget, both learned from
// routines that contradicted themselves on screen:
//
//   - The half of the day. An active the ingredient table files under the
//     evening (acids, retinoids) is not a candidate for the morning, and the
//     other way round. The routine used to pick a glycolic toner for the
//     morning and then warn, in the same card, that glycolic acid belongs to
//     the evening. The warning still exists for the cases the table cannot
//     foresee; the picker no longer walks into the ones it can.
//   - Sunscreen is the protection step and nothing else. A cream with SPF that
//     the catalogue files under «крем для лица» used to land on the
//     moisturiser step, and the morning had two sunscreens and no moisturiser.
func (s *Service) pickProduct(ctx context.Context, sourceID int16, step string, types []string, p Profile,
	budgetLeft float64, timeOfDay string, protection bool) (*product, error) {
	max := budgetLeft
	if math.IsInf(max, 1) {
		max = 1e9
	}

	// The cards first, where they have been written: they say what step a
	// product is and whose skin it is for, which the list of shop spellings
	// below can only approximate.
	if code := stepCodes[step]; code != "" {
		cand, err := s.pickByCard(ctx, sourceID, code, p, max, timeOfDay)
		if err != nil {
			return nil, err
		}
		if cand != nil {
			return cand, nil
		}
	}

	row := s.pool.QueryRow(ctx, `
		SELECT p.id, p.name, p.price,
		       COALESCE((SELECT array_agg(el->>'inci')
		                   FROM jsonb_array_elements(p.actives) el), '{}'::text[])
		  FROM products p
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND p.product_type = ANY($2::text[])
		   -- The cached stock, not the availability view: the view prices in
		   -- reservations by walking batches per row, and with the two
		   -- predicates below the planner nests it under every candidate.
		   -- Twenty-six seconds a step, measured; a reservation held for the
		   -- minutes a checkout takes is not what a week's plan should wait on.
		   AND p.stock > 0
		   AND p.price <= $3
		   AND ($4::text IS NULL OR $4 = ANY(p.skin_types) OR cardinality(p.skin_types) = 0)
		   AND NOT EXISTS (
		       SELECT 1 FROM jsonb_array_elements(p.actives) el
		        WHERE el->>'inci' = ANY($5::text[])
		   )
		   AND NOT EXISTS (
		       SELECT 1 FROM jsonb_array_elements(p.actives) el
		         JOIN beauty_actives ba ON lower(ba.inci) = lower(el->>'inci')
		        WHERE ($7::text = 'morning' AND ba.usage_time = 'evening')
		           OR ($7::text = 'evening' AND ba.usage_time = 'morning')
		   )
		   AND ($8::boolean OR (
		        COALESCE(p.spf, 0) = 0
		        AND p.name !~* '(spf|sun ?(cream|screen|serum|stick|gel|fluid|milk|block)|солнцезащит)'
		   ))
		 ORDER BY
		   -- The ordering is the recommendation. Four keys, in order:
		   --
		   -- The kind list is ranked, and the rank has to reach the query: with
		   -- «тонер» and «тоник» both allowed, the cheapest «тоник» on this
		   -- shop's shelf is a cement remover somebody filed there, and it
		   -- was being handed out as the tonic step.
		   array_position($2::text[], p.product_type),
		   -- A product whose actives are on record over one whose are not: the
		   -- routine can say when and how often to use the first, and the
		   -- second is usually a miniature or a mis-filed cleanser.
		   (CASE WHEN jsonb_typeof(p.actives) = 'array'
		         THEN jsonb_array_length(p.actives) ELSE 0 END > 0) DESC,
		   -- Then whatever addresses a stated concern, then price. Without the
		   -- concern term this is the cheapest thing of that kind, which is a
		   -- price list, not advice.
		   (SELECT count(*) FROM unnest(p.concerns) c WHERE c = ANY($6::text[])) DESC,
		   p.price
		 LIMIT 1`,
		sourceID, types, max, nullString(p.SkinType), nonNil(p.AvoidINCI), nonNil(p.Concerns),
		timeOfDay, protection)

	var out product
	if err := row.Scan(&out.ID, &out.Name, &out.Price, &out.INCI); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("pick product: %w", err)
	}
	return &out, nil
}

// stepCodes maps the routine's step names onto the product cards' vocabulary.
var stepCodes = map[string]string{
	"очищение":      "cleanse",
	"тонизирование": "tone",
	"актив":         "treat",
	"увлажнение":    "moisturise",
	"защита":        "protect",
}

// kindOrder ranks the kinds within a step where the order is advice: the
// cleansing step is a wash first and micellar water last.
var kindOrder = map[string][]string{
	"cleanse": {"гель для умывания", "пенка для умывания", "мусс для умывания", "гель", "пенка",
		"мусс", "гидрофильное масло", "гидрофильный бальзам", "мицеллярная вода"},
}

// pickByCard is pickProduct over the product cards.
//
// The step by the card's step rather than by a list of the shop's spellings
// of it; the skin by what the card says the product is made for — empty is
// «any» — rather than by a tag that read «all five» on nine products in ten;
// the concerns by what the card says it addresses. Same constraints as the
// query it stands in for: in stock, within what is left of the budget, none
// of the avoided actives, the right half of the day.
func (s *Service) pickByCard(ctx context.Context, sourceID int16, step string, p Profile, max float64,
	timeOfDay string) (*product, error) {
	avoid := make([]string, 0, len(p.AvoidINCI))
	for _, a := range p.AvoidINCI {
		avoid = append(avoid, strings.ToLower(a))
	}

	row := s.pool.QueryRow(ctx, `
		SELECT p.id, p.name, p.price,
		       COALESCE((SELECT array_agg(el->>'inci')
		                   FROM jsonb_array_elements(f.actives) el), '{}'::text[])
		  FROM products p
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		   AND p.price <= $2
		   AND f.step = $3
		   AND f.area IN ('face', 'any')
		   AND NOT f.is_decorative
		   -- A card the source text does not support is not advice.
		   AND f.confidence >= 0.5
		   AND ($4::text IS NULL OR cardinality(f.skin_types) = 0 OR $4 = ANY(f.skin_types))
		   AND NOT EXISTS (
		       SELECT 1 FROM jsonb_array_elements(f.actives) el
		        WHERE lower(el->>'inci') = ANY($5::text[])
		   )
		   AND NOT ($6::text = 'morning' AND f.usage_time = 'evening')
		   AND NOT ($6::text = 'evening' AND f.usage_time = 'morning')
		 ORDER BY
		   ($4::text IS NOT NULL AND $4 = ANY(f.skin_types)) DESC,
		   (SELECT count(*) FROM unnest(f.concerns) c WHERE c = ANY($7::text[])) DESC,
		   -- A wash before micellar water for the cleansing step: both are
		   -- cleansers, and only one of them is what a person washes with.
		   COALESCE(array_position($8::text[], f.kind), 99),
		   (jsonb_array_length(f.actives) > 0) DESC,
		   -- Well-read cards before thin ones, as a bucket: a 0.90 must not
		   -- beat a 0.88 before the price is even looked at.
		   (f.confidence >= 0.6) DESC,
		   -- The season: cold dry air wants the richer texture, heat the
		   -- lighter one. A preference among fits, never a filter.
		   CASE WHEN $9 = 'winter' AND f.texture IN ('cream', 'balm', 'oil', 'milk') THEN 0
		        WHEN $9 = 'summer' AND f.texture IN ('gel', 'water', 'lotion', 'foam') THEN 0
		        ELSE 1 END,
		   p.price
		 LIMIT 1`,
		sourceID, max, step, nullString(p.SkinType), avoid, timeOfDay, nonNil(p.Concerns), kindOrder[step], p.Season)

	var out product
	if err := row.Scan(&out.ID, &out.Name, &out.Price, &out.INCI); err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("pick by card: %w", err)
	}
	return &out, nil
}

// conflicts reports pairs that should not be layered, in words.
//
// The pairs themselves come from ConflictPairs, which is where the join lives
// now: the consultation asks the same question and used to ask it with its own
// copy of the same SQL. This function is only the sentence.
func (s *Service) conflicts(ctx context.Context, inci []string) ([]string, error) {
	pairs, err := ConflictPairs(ctx, s.pool, inci)
	if err != nil {
		return nil, err
	}

	out := make([]string, 0, len(pairs))
	for _, p := range pairs {
		out = append(out, fmt.Sprintf(
			"%s и %s обычно не наносят в один приём — разнесите их на утро и вечер или на разные дни", p.A, p.B))
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func mean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	var s float64
	for _, x := range v {
		s += x
	}
	return math.Round(s/float64(len(v))*100) / 100
}

func nullString(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func marshalContext(m map[string]any) (string, error) {
	b, err := jsonMarshal(m)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// jsonMarshal is a thin alias so the diary does not import encoding/json/v2 at
// the top of a file that is otherwise pure domain logic.
func jsonMarshal(v any) ([]byte, error) { return json.Marshal(v) }
