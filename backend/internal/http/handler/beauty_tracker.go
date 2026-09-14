package handler

import (
	json "encoding/json/v2"
	"net/http"
	"strconv"
	"strings"
	"time"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/push"
	"beauty-ai/internal/skin"
)

// The tracker's routes: ticks, the streak, guides, compatibility, weather
// and reminders. Everything here is behind the same sign-in as the diary.

/* ---- Ticks and the streak ------------------------------------------------ */

func (b *Beauty) Checks(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	day := r.URL.Query().Get("day")
	if day == "" {
		day = time.Now().UTC().Format(time.DateOnly)
	}
	checks, err := b.skin.Checks(r.Context(), userID, day)
	if err != nil {
		WriteError(w, r, apperr.Validation(err.Error(), nil))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"day": day, "checks": checks})
}

func (b *Beauty) SetCheck(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var c skin.Check
	if err := decodeJSON(w, r, &c); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := b.skin.SetCheck(r.Context(), userID, c); err != nil {
		WriteError(w, r, apperr.Validation(err.Error(), nil))
		return
	}
	b.event(r.Context(), userID, "routine_check", map[string]any{"check": c})
	writeJSON(w, http.StatusOK, c)
}

func (b *Beauty) Streak(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	st, err := b.skin.Streak(r.Context(), userID, days)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

/* ---- Guides ------------------------------------------------------------- */

// Makeup is a basic face from the shelf, step by step.
func (b *Beauty) Makeup(w http.ResponseWriter, r *http.Request) {
	if _, err := userParam(r); err != nil {
		WriteError(w, r, err)
		return
	}
	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	routine, err := b.skin.Makeup(r.Context(), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, routine)
}

/* ---- Compatibility ------------------------------------------------------- */

type compatRequest struct {
	ProductIDs []int64  `json:"product_ids"`
	Names      []string `json:"names"`
}

func (b *Beauty) Compat(w http.ResponseWriter, r *http.Request) {
	if _, err := userParam(r); err != nil {
		WriteError(w, r, err)
		return
	}
	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req compatRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if len(req.ProductIDs)+len(req.Names) > 20 {
		WriteError(w, r, apperr.Validation("не больше двадцати средств за раз", nil))
		return
	}
	res, err := b.skin.Compat(r.Context(), sourceID, req.ProductIDs, req.Names)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (b *Beauty) SearchProducts(w http.ResponseWriter, r *http.Request) {
	if _, err := userParam(r); err != nil {
		WriteError(w, r, err)
		return
	}
	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	hits, err := b.skin.SearchProducts(r.Context(), sourceID, r.URL.Query().Get("q"), limit)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"products": hits})
}

/* ---- Weather and the day's tips ------------------------------------------ */

// Context is the day as the tracker sees it: the weather over the shop, the
// flags the person set on today and yesterday, and what both mean for the
// routine. The plan itself is not here — it does not change with the day.
func (b *Beauty) Context(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	now := shopNow()

	// The weather is a convenience; a day the feed is down is still a day
	// with a season and an evening.
	// The reading is for the person's own place when the client sent one
	// (with their consent, from the browser), the shop's city otherwise.
	loc := skin.Location{}
	if lat, err := strconv.ParseFloat(r.URL.Query().Get("lat"), 64); err == nil {
		if lon, err := strconv.ParseFloat(r.URL.Query().Get("lon"), 64); err == nil &&
			lat >= -90 && lat <= 90 && lon >= -180 && lon <= 180 && (lat != 0 || lon != 0) {
			loc = skin.Location{Lat: lat, Lon: lon}
		}
	}
	weather, _ := skin.WeatherAt(r.Context(), loc)
	tips := skin.Tips(weather, now)

	rhythm, err := b.skin.Rhythm(r.Context(), userID, now)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tips = append(tips, rhythm.Tips...)

	season := skin.SeasonOf(weather, now)
	if season.Key != "mid" {
		tips = append(tips, skin.Tip{Kind: "season", Text: season.Title + " — " + season.Why})
	}

	// The cycle, only where the person turned it on.
	var cycle *skin.Cycle
	var optIn bool
	var length int
	var lastOn string
	if err := b.pool.QueryRow(r.Context(), `SELECT cycle_opt_in, COALESCE(cycle_length, 0), COALESCE(cycle_last_on::text, '') FROM skin_profiles WHERE user_id = $1`, userID).
		Scan(&optIn, &length, &lastOn); err == nil && optIn {
		if c, ok := skin.CyclePhase(length, lastOn, now); ok {
			cycle = c
			tips = append(tips, skin.Tip{Kind: "cycle", Text: c.PhaseRU + ", день " + strconv.Itoa(c.Day) + ": " + c.Tip})
		}
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"weather": weather,
		"tips":    tips,
		"now":     now.Format(time.RFC3339),
		"today":   now.Format(time.DateOnly),
		"rhythm":  rhythm,
		"flags":   skin.DayFlags,
		"season":  season,
		"cycle":   cycle,
	})
}

type dayFlagRequest struct {
	Key string `json:"key"`
	On  bool   `json:"on"`
}

// SetDayFlag turns one of the day's flags on or off — «тренировка», «много
// солнца» — without opening the whole entry, and answers with the refreshed
// context so the tips beside the routine change in the same round trip.
func (b *Beauty) SetDayFlag(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req dayFlagRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if !skin.IsDayFlag(req.Key) {
		WriteError(w, r, apperr.Validation("неизвестная отметка дня", nil))
		return
	}
	if err := b.skin.SetDayFlag(r.Context(), userID, shopNow().Format(time.DateOnly), req.Key, req.On); err != nil {
		WriteError(w, r, apperr.Validation(err.Error(), nil))
		return
	}
	b.Context(w, r)
}

// shopNow is the clock the tracker keeps: the shop's own. Reminders,
// "today" and "yesterday" are all read off it, so a person opening the page
// at one in the morning is still on the day they think they are.
func shopNow() time.Time {
	loc, err := time.LoadLocation("Asia/Dushanbe")
	if err != nil {
		loc = time.UTC
	}
	return time.Now().In(loc)
}

/* ---- Reminders ----------------------------------------------------------- */

type reminderSettings struct {
	Enabled     bool   `json:"enabled"`
	TZ          string `json:"tz"`
	MorningAt   string `json:"morning_at"`
	EveningAt   string `json:"evening_at"`
	SPFEnabled  bool   `json:"spf_enabled"`
	SPFEveryMin int    `json:"spf_every_min"`
	SPFFrom     string `json:"spf_from"`
	SPFTo       string `json:"spf_to"`

	// What the server can do and what this person has done about it.
	PushConfigured bool `json:"push_configured"`
	PushSubscribed bool `json:"push_subscribed"`
}

func defaultReminders() reminderSettings {
	return reminderSettings{
		Enabled: true, TZ: "Asia/Dushanbe", MorningAt: "08:00", EveningAt: "21:00",
		SPFEnabled: true, SPFEveryMin: 120, SPFFrom: "10:00", SPFTo: "18:00",
	}
}

func (b *Beauty) Reminders(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	s := defaultReminders()
	_ = b.pool.QueryRow(r.Context(), `
		SELECT enabled, tz, to_char(morning_at, 'HH24:MI'), to_char(evening_at, 'HH24:MI'),
		       spf_enabled, spf_every_min, to_char(spf_from, 'HH24:MI'), to_char(spf_to, 'HH24:MI')
		  FROM reminder_settings WHERE user_id = $1`, userID,
	).Scan(&s.Enabled, &s.TZ, &s.MorningAt, &s.EveningAt, &s.SPFEnabled, &s.SPFEveryMin, &s.SPFFrom, &s.SPFTo)

	s.PushConfigured = b.push.Enabled()
	_ = b.pool.QueryRow(r.Context(),
		`SELECT EXISTS(SELECT 1 FROM push_subscriptions WHERE user_id = $1)`, userID).Scan(&s.PushSubscribed)

	writeJSON(w, http.StatusOK, s)
}

func (b *Beauty) SaveReminders(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var s reminderSettings
	if err := decodeJSON(w, r, &s); err != nil {
		WriteError(w, r, err)
		return
	}

	for _, t := range []string{s.MorningAt, s.EveningAt, s.SPFFrom, s.SPFTo} {
		if _, err := time.Parse("15:04", t); err != nil {
			WriteError(w, r, apperr.Validation("время в формате ЧЧ:ММ", nil))
			return
		}
	}
	if s.TZ == "" {
		s.TZ = "Asia/Dushanbe"
	}
	if _, err := time.LoadLocation(s.TZ); err != nil {
		WriteError(w, r, apperr.Validation("неизвестный часовой пояс", nil))
		return
	}
	if s.SPFEveryMin < 30 || s.SPFEveryMin > 720 {
		WriteError(w, r, apperr.Validation("SPF обновляют раз в 30 минут — 12 часов", nil))
		return
	}

	if _, err := b.pool.Exec(r.Context(), `
		INSERT INTO reminder_settings
		    (user_id, enabled, tz, morning_at, evening_at, spf_enabled, spf_every_min, spf_from, spf_to)
		VALUES ($1, $2, $3, $4::time, $5::time, $6, $7, $8::time, $9::time)
		ON CONFLICT (user_id) DO UPDATE
		   SET enabled = EXCLUDED.enabled, tz = EXCLUDED.tz,
		       morning_at = EXCLUDED.morning_at, evening_at = EXCLUDED.evening_at,
		       spf_enabled = EXCLUDED.spf_enabled, spf_every_min = EXCLUDED.spf_every_min,
		       spf_from = EXCLUDED.spf_from, spf_to = EXCLUDED.spf_to,
		       updated_at = now()`,
		userID, s.Enabled, s.TZ, s.MorningAt, s.EveningAt, s.SPFEnabled, s.SPFEveryMin, s.SPFFrom, s.SPFTo); err != nil {
		WriteError(w, r, err)
		return
	}
	b.Reminders(w, r)
}

/* ---- Push subscriptions -------------------------------------------------- */

func (b *Beauty) PushKey(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled": b.push.Enabled(),
		"key":     b.push.PublicKey(),
	})
}

type subscribeRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

func (b *Beauty) Subscribe(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req subscribeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if !strings.HasPrefix(req.Endpoint, "https://") || req.Keys.P256dh == "" || req.Keys.Auth == "" {
		WriteError(w, r, apperr.Validation("неполная подписка на уведомления", nil))
		return
	}

	if _, err := b.pool.Exec(r.Context(), `
		INSERT INTO push_subscriptions (user_id, endpoint, p256dh, auth, user_agent)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (endpoint) DO UPDATE
		   SET user_id = EXCLUDED.user_id, p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth,
		       user_agent = EXCLUDED.user_agent, last_error = NULL`,
		userID, req.Endpoint, req.Keys.P256dh, req.Keys.Auth, r.UserAgent()); err != nil {
		WriteError(w, r, err)
		return
	}
	// A subscription without settings would never fire; the defaults are
	// what the person just agreed to by turning notifications on.
	_, _ = b.pool.Exec(r.Context(),
		`INSERT INTO reminder_settings (user_id) VALUES ($1) ON CONFLICT (user_id) DO NOTHING`, userID)

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (b *Beauty) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req subscribeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if _, err := b.pool.Exec(r.Context(),
		`DELETE FROM push_subscriptions WHERE user_id = $1 AND endpoint = $2`, userID, req.Endpoint); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// PushTest sends one notification now, so a person turning reminders on sees
// one arrive instead of waiting for the morning.
func (b *Beauty) PushTest(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if !b.push.Enabled() {
		WriteError(w, r, apperr.Unavailable("уведомления на сервере не настроены", nil))
		return
	}
	payload, _ := json.Marshal(push.Payload{
		Title: "Уведомления включены",
		Body:  "Напомню утром и вечером про уход, а на солнце — обновить SPF.",
		URL:   "/app/diary",
		Tag:   "test",
	})
	n, err := b.reminders.SendToUser(r.Context(), userID, payload)
	if err != nil && n == 0 {
		WriteError(w, r, apperr.Unavailable("не удалось отправить уведомление", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": n})
}
