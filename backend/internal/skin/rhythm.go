package skin

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"sort"
	"time"
)

// The rhythm of the day: what happened that has nothing to do with a jar.
//
// A workout, a day in the sun, a short night, a trip. The diary already
// records these as context flags on an entry, because without them a good
// week gets credited to a serum that a holiday caused. Here they are read
// back and turned into the one or two things they mean for the routine.
//
// The plan itself does not change. A stored plan that rewrites itself every
// time the person goes to the gym is a plan nobody can follow, and the diary
// measures against it. What changes is the advice beside it, and a flag on
// the one step that is better left out today — the active after a day in the
// sun. Each sentence is a claim about products and conditions, never about
// the person; that rule is the package's, and this file keeps it.

// DayFlag is one thing that happened, as the person may record it.
type DayFlag struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// DayFlags is the vocabulary, in the order the chips are shown. Mirrored in
// the frontend's lib/dayFlags.ts; a key not in this list is refused.
var DayFlags = []DayFlag{
	{Key: "workout", Label: "Тренировка"},
	{Key: "sun", Label: "Много солнца"},
	{Key: "sleep_short", Label: "Мало спала"},
	{Key: "travel", Label: "Поездка"},
	{Key: "new_product", Label: "Новое средство"},
	{Key: "stress", Label: "Стресс"},
	{Key: "cycle", Label: "Цикл"},
	{Key: "sweets", Label: "Сладкое"},
}

// IsDayFlag reports whether a key is one the diary knows.
func IsDayFlag(key string) bool {
	for _, f := range DayFlags {
		if f.Key == key {
			return true
		}
	}
	return false
}

// StepNote is advice attached to one step of today's routine, by step kind.
type StepNote struct {
	Kind string `json:"kind"`
	Text string `json:"text"`
	// Skip says the step is better left out today. The tick stays enabled:
	// the tracker records what was done, it does not forbid.
	Skip bool `json:"skip"`
}

// Rhythm is today's flags, yesterday's, and what they mean for the routine.
type Rhythm struct {
	Today     []string   `json:"today"`
	Yesterday []string   `json:"yesterday"`
	Tips      []Tip      `json:"tips"`
	StepNotes []StepNote `json:"step_notes"`
}

// Rhythm reads the flags on today's and yesterday's entries and says what
// they mean. Yesterday matters for one thing only: a day in the sun is
// followed by a recovery day, and the diary should know it without being
// told twice.
func (s *Service) Rhythm(ctx context.Context, userID int64, now time.Time) (*Rhythm, error) {
	today := now.Format(time.DateOnly)
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)

	rows, err := s.pool.Query(ctx, `
		SELECT entry_date, context
		  FROM skin_diary_entries
		 WHERE user_id = $1 AND entry_date IN ($2::date, $3::date)`, userID, today, yesterday)
	if err != nil {
		return nil, fmt.Errorf("read day flags: %w", err)
	}
	defer rows.Close()

	r := &Rhythm{Today: []string{}, Yesterday: []string{}}
	for rows.Next() {
		var day time.Time
		var raw []byte
		if err := rows.Scan(&day, &raw); err != nil {
			return nil, err
		}
		flags := flagsOf(raw)
		if day.Format(time.DateOnly) == today {
			r.Today = flags
		} else {
			r.Yesterday = flags
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	r.Tips, r.StepNotes = RhythmTips(r.Today, r.Yesterday, now)
	return r, nil
}

// SetDayFlag turns one flag on or off for a day, touching nothing else on
// the entry. A day with no entry gets one holding only the flag; a day left
// with nothing at all — no scale answered, no note, no flag — loses its row,
// so the month strip does not show a dot for an entry that says nothing.
func (s *Service) SetDayFlag(ctx context.Context, userID int64, day, key string, on bool) error {
	d, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return fmt.Errorf("дата: %w", err)
	}
	if d.After(time.Now().UTC().AddDate(0, 0, 1)) {
		return fmt.Errorf("нельзя отметить день, который ещё не наступил")
	}
	if !IsDayFlag(key) {
		return fmt.Errorf("неизвестная отметка дня")
	}

	if on {
		_, err = s.pool.Exec(ctx, `
			INSERT INTO skin_diary_entries (user_id, entry_date, context)
			VALUES ($1, $2, jsonb_build_object($3::text, true))
			ON CONFLICT (user_id, entry_date) DO UPDATE
			   SET context = COALESCE(skin_diary_entries.context, '{}'::jsonb) || jsonb_build_object($3::text, true)`,
			userID, d, key)
		if err != nil {
			return fmt.Errorf("set day flag: %w", err)
		}
		return nil
	}

	_, err = s.pool.Exec(ctx, `
		UPDATE skin_diary_entries
		   SET context = COALESCE(context, '{}'::jsonb) - $3::text
		 WHERE user_id = $1 AND entry_date = $2`, userID, d, key)
	if err != nil {
		return fmt.Errorf("clear day flag: %w", err)
	}
	_, err = s.pool.Exec(ctx, `
		DELETE FROM skin_diary_entries
		 WHERE user_id = $1 AND entry_date = $2
		   AND hydration IS NULL AND oiliness IS NULL AND irritation IS NULL
		   AND breakouts IS NULL AND overall IS NULL
		   AND COALESCE(note, '') = '' AND COALESCE(context, '{}'::jsonb) = '{}'::jsonb`, userID, d)
	if err != nil {
		return fmt.Errorf("tidy empty entry: %w", err)
	}
	return nil
}

// flagsOf lists the keys set to true in an entry's context, sorted.
func flagsOf(raw []byte) []string {
	out := []string{}
	if len(raw) == 0 {
		return out
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return out
	}
	for k, v := range m {
		if b, ok := v.(bool); ok && b && IsDayFlag(k) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// RhythmTips turns the day's flags into advice.
//
// Every rule is a statement about products and conditions — what sweat does
// to a cream, what acids do after sun — and none is a statement about the
// person. Step notes name the step kind the routine uses («актив»), so the
// checklist can mark the line without the plan changing.
func RhythmTips(today, yesterday []string, now time.Time) ([]Tip, []StepNote) {
	has := func(flags []string, key string) bool {
		for _, f := range flags {
			if f == key {
				return true
			}
		}
		return false
	}

	var tips []Tip
	var notes []StepNote
	noted := map[string]bool{}
	note := func(n StepNote) {
		if noted[n.Kind] {
			return
		}
		noted[n.Kind] = true
		notes = append(notes, n)
	}

	switch {
	case has(today, "sun"):
		tips = append(tips, Tip{Kind: "recovery", Text: "После активного солнца — восстановительный вечер: без кислот и ретинола, мягкое очищение и успокаивающий крем (пантенол, алоэ, центелла). Завтра SPF с утра, без пропусков."})
		note(StepNote{Kind: "актив", Skip: true, Text: "Сегодня после солнца актив лучше пропустить: кислоты и ретинол на коже после загара раздражают сильнее."})
	case has(yesterday, "sun"):
		tips = append(tips, Tip{Kind: "recovery", Text: "Вчера было много солнца — сегодня ещё восстановительный день: активы отложите, увлажнение по плану, SPF утром обязательно."})
		note(StepNote{Kind: "актив", Skip: true, Text: "Второй день после солнца — актив ещё подождёт."})
	}

	if has(today, "workout") {
		tips = append(tips, Tip{Kind: "workout", Text: "После тренировки — очищение в течение получаса и лёгкое увлажнение: пот с плотным кремом сверху забивает поры. Активы — не сразу после нагрузки, а вечером по плану."})
		if now.Hour() < 15 {
			note(StepNote{Kind: "увлажнение", Text: "После тренировки — лёгкая текстура: флюид или гель вместо плотного крема."})
		}
	}

	if has(today, "travel") {
		tips = append(tips, Tip{Kind: "travel", Text: "В дороге — минимум: очищение, увлажнение, SPF. Активы подождут возвращения — в поездке реакцию не с чем сравнить."})
		note(StepNote{Kind: "актив", Skip: true, Text: "В поездке этот шаг можно отложить."})
	}

	if has(today, "sleep_short") {
		tips = append(tips, Tip{Kind: "sleep", Text: "После короткой ночи — тонер и увлажняющая сыворотка утром, ничего нового не вводить; вечером уход по плану, без экспериментов."})
	}

	if has(today, "new_product") {
		tips = append(tips, Tip{Kind: "new", Text: "Новое средство — вводите одно за раз и не в один вечер с активом: так понятно, на что именно была реакция."})
		note(StepNote{Kind: "актив", Text: "Новинку и актив — не в один вечер."})
	}

	if has(today, "stress") {
		tips = append(tips, Tip{Kind: "stress", Text: "Напряжённый день — не время для нового: привычный уход и полноценный сон делают для кожи больше, чем любая сыворотка."})
	}

	if has(today, "cycle") {
		tips = append(tips, Tip{Kind: "cycle", Text: "В эти дни — мягкое очищение, без новых активов и без скрабов."})
	}

	return tips, notes
}
