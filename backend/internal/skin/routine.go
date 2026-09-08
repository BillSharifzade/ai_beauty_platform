package skin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Writing the plan down.
//
// Suggest built a routine in memory and handed it to whoever asked, and that
// was the whole life of it. Reload the page and the plan was gone; ask the
// assistant «что мне наносить утром» and it had nothing to read, so it either
// said nothing or made something up. Both are worse than the third option,
// which is that «мой план» is a row.
//
// It matters more than persistence usually does here, because 031 built the
// diary around a specific question: «стало лучше после того, как я поменяла
// уход». Answering it needs the date the routine changed, and a routine that
// is never written down has no dates at all. So a new plan does not edit the
// old one — it closes it and starts beside it, and the pair of dates is the
// thing the trend is read against.

// SaveRoutine makes this routine the current one for that half of the day.
//
// Everything happens in one transaction: closing the previous plan and opening
// this one are the same act, and a failure between them would leave a person
// with two current morning routines or with none.
func (s *Service) SaveRoutine(
	ctx context.Context, userID, tenantID int64, r *Routine,
) (*Routine, error) {
	if r == nil {
		return nil, fmt.Errorf("нечего сохранять")
	}
	if r.TimeOfDay != "morning" && r.TimeOfDay != "evening" {
		return nil, fmt.Errorf("время суток должно быть morning или evening")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("save routine: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Closed today rather than yesterday. The person changed their routine on
	// the day they changed it, and back-dating the end by a day to make the
	// intervals disjoint would put a change on a date nothing happened.
	if _, err := tx.Exec(ctx, `
		UPDATE routines
		   SET ended_on = CURRENT_DATE
		 WHERE user_id = $1 AND time_of_day = $2 AND ended_on IS NULL`,
		userID, r.TimeOfDay); err != nil {
		return nil, fmt.Errorf("close previous routine: %w", err)
	}

	var (
		id      int64
		started time.Time
	)
	if err := tx.QueryRow(ctx, `
		INSERT INTO routines (user_id, tenant_id, time_of_day, rationale)
		VALUES ($1, $2, $3, $4)
		RETURNING id, started_on`,
		userID, tenantID, r.TimeOfDay, r.Rationale,
	).Scan(&id, &started); err != nil {
		return nil, fmt.Errorf("insert routine: %w", err)
	}

	for _, step := range r.Steps {
		// A step with nothing on the shelf behind it is still a step: the
		// routine says the person needs cleansing and that we could not answer
		// it, and dropping the row would silently turn a gap into a plan that
		// never had that step.
		var productID any
		if step.ProductID != 0 {
			productID = step.ProductID
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO routine_steps
			    (routine_id, product_id, step_no, step_kind, days_of_week, note)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			id, productID, step.StepNo, step.Kind,
			daysOrAll(step.Days), step.Note); err != nil {
			return nil, fmt.Errorf("insert step %d: %w", step.StepNo, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit routine: %w", err)
	}

	r.ID = id
	r.StartedOn = started.Format("2006-01-02")
	return r, nil
}

// CurrentRoutine reads back the plan a person is currently on.
//
// Returns nil, nil when they have none — an absent routine is a person who has
// not asked for one yet, not an error, and every caller of this treats the two
// differently.
//
// Prices and names come from the catalogue at read time rather than from the
// routine, so a plan does not quote last month's price. The step itself — its
// order, its days, its instruction — comes from the row, because that is the
// advice as it was given and it must not drift when the shelf does.
func (s *Service) CurrentRoutine(ctx context.Context, userID int64, timeOfDay string) (*Routine, error) {
	if timeOfDay != "evening" {
		timeOfDay = "morning"
	}

	var (
		id        int64
		started   time.Time
		rationale string
	)
	err := s.pool.QueryRow(ctx, `
		SELECT id, started_on, rationale
		  FROM routines
		 WHERE user_id = $1 AND time_of_day = $2 AND ended_on IS NULL
		 ORDER BY started_on DESC, id DESC
		 LIMIT 1`, userID, timeOfDay).Scan(&id, &started, &rationale)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil, nil
		}
		return nil, fmt.Errorf("read routine: %w", err)
	}

	r := &Routine{
		ID:        id,
		TimeOfDay: timeOfDay,
		StartedOn: started.Format("2006-01-02"),
		Rationale: rationale,
	}

	rows, err := s.pool.Query(ctx, `
		SELECT s.step_no, s.step_kind, s.days_of_week, s.note,
		       COALESCE(p.id, 0), COALESCE(p.name, ''), COALESCE(p.price, 0),
		       COALESCE((SELECT array_agg(el->>'inci')
		                   FROM jsonb_array_elements(p.actives) el), '{}'::text[])
		  FROM routine_steps s
		  LEFT JOIN products p ON p.id = s.product_id AND p.deleted_at IS NULL
		 WHERE s.routine_id = $1
		 ORDER BY s.step_no`, id)
	if err != nil {
		return nil, fmt.Errorf("read routine steps: %w", err)
	}
	defer rows.Close()

	var inci []string
	for rows.Next() {
		var (
			step  RoutineStep
			days  []int16
			codes []string
		)
		if err := rows.Scan(&step.StepNo, &step.Kind, &days, &step.Note,
			&step.ProductID, &step.Name, &step.Price, &codes); err != nil {
			return nil, err
		}
		for _, d := range days {
			step.Days = append(step.Days, int(d))
		}

		r.Total += step.Price
		inci = append(inci, codes...)
		r.Steps = append(r.Steps, step)

		// Timing is re-read rather than stored, so a correction to the table
		// reaches a plan somebody is already following. The note beside it is
		// the sentence as it was given and is not re-read: those are two
		// different kinds of claim and only one of them is a live fact.
		usages, err := Usages(ctx, s.pool, codes)
		if err != nil {
			return nil, err
		}
		if lead := leadingUsage(usages); lead != nil {
			last := &r.Steps[len(r.Steps)-1]
			last.When = lead.When
			last.Frequency = lead.Frequency
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	notices, err := s.conflicts(ctx, inci)
	if err != nil {
		return nil, err
	}
	r.Notices = notices

	return r, nil
}

// Describe renders a routine as the sentences an assistant may repeat.
//
// Built here rather than in a prompt because these are the facts, and a model
// handed the raw rows would compose its own timing from what it remembers
// about skincare. The whole point of storing usage_time and usage_frequency is
// that it does not get to do that.
func (r *Routine) Describe() string {
	if r == nil || len(r.Steps) == 0 {
		return ""
	}

	half := "утренний уход"
	if r.TimeOfDay == "evening" {
		half = "вечерний уход"
	}

	var b strings.Builder
	fmt.Fprintf(&b, "%s, по шагам в этом порядке:", half)

	for _, s := range r.Steps {
		b.WriteString("\n")
		fmt.Fprintf(&b, "%d. %s", s.StepNo, s.Kind)

		if s.Name == "" {
			b.WriteString(" — средство не подобрано")
			if s.Note != "" {
				b.WriteString(" (" + s.Note + ")")
			}
			continue
		}

		fmt.Fprintf(&b, " — %s", s.Name)
		if s.Frequency != "" {
			fmt.Fprintf(&b, "; как часто: %s", s.Frequency)
		} else if len(s.Days) > 0 && len(s.Days) < 7 {
			fmt.Fprintf(&b, "; как часто: %d раза в неделю", len(s.Days))
		}
		if s.Note != "" {
			fmt.Fprintf(&b, "; %s", s.Note)
		}
	}

	for _, n := range r.Notices {
		b.WriteString("\n· " + n)
	}
	return b.String()
}

// daysOrAll keeps the column's own default when a step never set one. A NULL
// array here would read back as "no days", which is a routine that says never.
func daysOrAll(days []int) []int16 {
	if len(days) == 0 {
		days = []int{1, 2, 3, 4, 5, 6, 7}
	}
	out := make([]int16, 0, len(days))
	for _, d := range days {
		out = append(out, int16(d))
	}
	return out
}
