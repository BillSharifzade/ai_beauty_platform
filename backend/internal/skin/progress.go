package skin

import (
	"context"
	"fmt"
	"math"
	"time"
)

// What happened over the care, in numbers a person can check.
//
// Every figure here is arithmetic over rows the person wrote themselves —
// diary entries, check-ins — against the date their routine changed. The
// only interpretation is «improved», «worsened» or «too few entries to
// say», and the third is said as often as it is true.

// AxisProgress is one axis of the diary before and after the routine
// change.
type AxisProgress struct {
	Axis      string  `json:"axis"`
	Label     string  `json:"label"`
	Before    float64 `json:"before"`
	After     float64 `json:"after"`
	BeforeN   int     `json:"before_n"`
	AfterN    int     `json:"after_n"`
	Delta     float64 `json:"delta"`
	Direction string  `json:"direction"` // improved | worsened | same | unknown
	// LowerIsBetter says which way a fall is good: oiliness, irritation and
	// breakouts fall when the skin gets better; hydration and overall rise.
	LowerIsBetter bool `json:"lower_is_better"`
}

// Progress is the whole picture.
type Progress struct {
	Since      string         `json:"since,omitempty"`
	SinceWhat  string         `json:"since_what,omitempty"`
	Days       int            `json:"days"`
	Axes       []AxisProgress `json:"axes"`
	Entries    int            `json:"entries"`
	Adherence  float64        `json:"adherence"`
	Checks     int            `json:"checks"`
	CheckSlots int            `json:"check_slots"`
	Streak     int            `json:"streak"`
	Products   int            `json:"products_in_routine"`
	Finished   int            `json:"products_finished"`
	Enough     bool           `json:"enough_data"`
}

var axisLabels = []struct {
	key, label    string
	lowerIsBetter bool
}{
	{"hydration", "увлажнённость", false},
	{"oiliness", "жирность", true},
	{"irritation", "раздражение", true},
	{"breakouts", "высыпания", true},
	{"overall", "общее состояние", false},
}

// minProgressEntries is how many entries each side needs before a change
// is called one.
const minProgressEntries = 3

// Progress reads the picture for a person: since the current routine
// started, or over the last 30 days when there is no routine.
func (s *Service) Progress(ctx context.Context, userID int64) (*Progress, error) {
	out := &Progress{Axes: []AxisProgress{}}

	var since *time.Time
	var what string
	_ = s.pool.QueryRow(ctx, `
		SELECT started_on, time_of_day FROM routines
		 WHERE user_id = $1 AND ended_on IS NULL ORDER BY started_on DESC LIMIT 1`, userID).Scan(&since, &what)
	cut := time.Now().AddDate(0, 0, -30)
	if since != nil {
		cut = *since
		out.Since = since.Format("2006-01-02")
		out.SinceWhat = map[string]string{"morning": "утренний уход", "evening": "вечерний уход", "makeup": "макияж"}[what]
	}
	out.Days = int(time.Since(cut).Hours()/24) + 1

	rows, err := s.pool.Query(ctx, `
		SELECT entry_date, hydration, oiliness, irritation, breakouts, overall
		  FROM skin_diary_entries WHERE user_id = $1 AND entry_date >= $2::date - 60
		 ORDER BY entry_date`, userID, cut)
	if err != nil {
		return nil, fmt.Errorf("read diary: %w", err)
	}
	type entry struct {
		day  time.Time
		vals [5]*int
	}
	var entries []entry
	for rows.Next() {
		var e entry
		if err := rows.Scan(&e.day, &e.vals[0], &e.vals[1], &e.vals[2], &e.vals[3], &e.vals[4]); err != nil {
			rows.Close()
			return nil, err
		}
		entries = append(entries, e)
		if !e.day.Before(cut) {
			out.Entries++
		}
	}
	rows.Close()

	for i, ax := range axisLabels {
		var before, after []float64
		for _, e := range entries {
			if e.vals[i] == nil {
				continue
			}
			if e.day.Before(cut) {
				before = append(before, float64(*e.vals[i]))
			} else {
				after = append(after, float64(*e.vals[i]))
			}
		}
		a := AxisProgress{Axis: ax.key, Label: ax.label, BeforeN: len(before), AfterN: len(after), LowerIsBetter: ax.lowerIsBetter}
		a.Before, a.After = mean(before), mean(after)
		a.Delta = math.Round((a.After-a.Before)*100) / 100
		switch {
		case len(before) < minProgressEntries || len(after) < minProgressEntries:
			a.Direction = "unknown"
		case math.Abs(a.Delta) < 0.5:
			a.Direction = "same"
		case (a.Delta < 0) == ax.lowerIsBetter:
			a.Direction = "improved"
		default:
			a.Direction = "worsened"
		}
		if a.Direction != "unknown" {
			out.Enough = true
		}
		out.Axes = append(out.Axes, a)
	}

	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE done), count(*) FROM routine_checks
		 WHERE user_id = $1 AND day >= $2::date AND day <= CURRENT_DATE`, userID, cut).Scan(&out.Checks, &out.CheckSlots)
	if out.CheckSlots > 0 {
		out.Adherence = math.Round(float64(out.Checks)/float64(out.CheckSlots)*100) / 100
	}
	if st, err := s.Streak(ctx, userID, 42); err == nil && st != nil {
		out.Streak = st.Current
	}
	_ = s.pool.QueryRow(ctx, `
		SELECT count(DISTINCT rs.product_id) FROM routines r JOIN routine_steps rs ON rs.routine_id = r.id
		 WHERE r.user_id = $1 AND r.ended_on IS NULL AND rs.product_id IS NOT NULL`, userID).Scan(&out.Products)
	_ = s.pool.QueryRow(ctx, `
		SELECT count(*) FROM product_lifecycles WHERE user_id = $1 AND status = 'ended' AND answered_at >= $2`, userID, cut).Scan(&out.Finished)
	return out, nil
}
