package handler

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.uber.org/zap"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/http/middleware"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/push"
	"beauty-ai/internal/retrieve"
	"beauty-ai/internal/service"
	"beauty-ai/internal/skin"
	"beauty-ai/internal/vision"
)

// Beauty carries the routes that are new to this product rather than inherited.
//
// A separate handler with its own dependencies rather than more methods on the
// existing one. The inherited Service already holds nine fields and knows about
// carts, sessions, sync and the planner; adding photographs, speech and a skin
// diary to it would make one object that has to be understood in full before
// any part of it can be changed.
type Beauty struct {
	pool   *pgxpool.Pool
	llm    *llm.Client
	vision *vision.Recogniser
	match  *vision.Matcher
	skin   *skin.Service

	// Web Push, for the tracker's reminders. Disabled without VAPID keys;
	// every route that needs it says so rather than failing later.
	push      *push.Sender
	reminders *push.Reminders

	// The files store belongs to the chat service; the diary borrows it for
	// photos and marks them private. Set by main.
	Upload      func(ctx context.Context, ownerID int64, kind string, fh *multipart.FileHeader) (*service.GuideMedia, error)
	MarkPrivate func(ctx context.Context, id string) error
}

func NewBeauty(pool *pgxpool.Pool, client *llm.Client) *Beauty {
	sender := push.NewSenderFromEnv()
	ret := retrieve.New(pool, func(ctx context.Context, text string) ([]float32, error) {
		vecs, err := client.Embed(ctx, []string{text})
		if err != nil || len(vecs) == 0 {
			return nil, err
		}
		return vecs[0], nil
	})
	return &Beauty{
		pool:      pool,
		llm:       client,
		vision:    vision.New(client),
		match:     vision.NewMatcher(pool, ret),
		skin:      skin.New(pool),
		push:      sender,
		reminders: push.NewReminders(pool, zap.NewNop(), sender),
	}
}

// Media limits.
//
// Separate from maxBodyBytes, which is 64 KB and right for JSON. A photograph
// is three to six megabytes and a voice note about one; applying the JSON
// limit to them would reject every real request, and raising the JSON limit to
// suit them would let any endpoint accept an eight-megabyte body.
//
// maxPhotoUpload is the whole request — three photographs at the per-image
// limit vision enforces (vision.MaxImageBytes), and four real ones, which are
// nowhere near it. The two limits used to disagree: a ten-megabyte photograph
// passed here and died later inside recognition, under a message about
// something else entirely.
const (
	maxPhotoUpload = 24 << 20
	maxVoiceUpload = 10 << 20
)

// maxPhotoMemory is how much of a multipart upload is kept in RAM; the rest
// spills to a temporary file. Not a size limit — that is maxPhotoUpload.
const maxPhotoMemory = 8 << 20

// Routes mounts everything this handler owns.
func (b *Beauty) Routes(r chi.Router) {
	r.Post("/vision/recognise", b.Recognise)
	r.Post("/voice/transcribe", b.Transcribe)

	r.Get("/skin/profile", b.GetProfile)
	r.Put("/skin/profile", b.SaveProfile)
	r.Post("/skin/entries", b.SaveEntry)
	r.Get("/skin/entries", b.Entries)
	r.Get("/skin/trends", b.Trends)

	// GET reads the plan the person is on; POST replaces it.
	//
	// They were one route, and the one route rebuilt the routine from the
	// catalogue on every call. That is a different answer every time stock
	// moves — so «мой план» changed under the person between two page loads,
	// and the diary, whose whole purpose is to relate a change in routine to a
	// change in skin, never saw a routine that had lasted a day. Reading and
	// changing are different acts and now have different verbs.
	r.Get("/skin/routine", b.Routine)
	r.Post("/skin/routine", b.RebuildRoutine)
	r.Put("/skin/routine", b.SaveCustomRoutine)
	r.Get("/skin/progress", b.Progress)

	// The tracker on top of the diary: what was done, and the guides.
	// Insights over the diary and the shelf, the photos, the challenges.
	r.Get("/skin/correlations", b.Correlations)
	r.Get("/skin/cost", b.Cost)
	r.Get("/skin/glossary", b.Glossary)
	r.Get("/skin/timeline", b.Timeline)
	r.Get("/skin/challenges", b.Challenges)
	r.Post("/skin/challenges/{challengeID}/join", b.JoinChallenge)
	r.Delete("/skin/entries/{date}", b.DeleteEntry)
	r.Get("/me/photos", b.Photos)
	r.Post("/me/photos", b.AddPhoto)
	r.Get("/me/photos/{photoID}/file", b.PhotoFile)
	r.Delete("/me/photos/{photoID}", b.DeletePhoto)

	r.Get("/skin/checks", b.Checks)
	r.Put("/skin/checks", b.SetCheck)
	r.Get("/skin/streak", b.Streak)
	r.Get("/skin/makeup", b.Makeup)
	r.Post("/skin/compat", b.Compat)
	r.Get("/skin/products", b.SearchProducts)
	r.Get("/skin/context", b.Context)
	r.Put("/skin/context/day", b.SetDayFlag)
	r.Get("/skin/reminders", b.Reminders)
	r.Put("/skin/reminders", b.SaveReminders)
	r.Get("/skin/push/key", b.PushKey)
	r.Post("/skin/push/subscribe", b.Subscribe)
	r.Delete("/skin/push/subscribe", b.Unsubscribe)
	r.Post("/skin/push/test", b.PushTest)

	r.Get("/products/{productID}", b.Product)
}

/* ---- Photographs ------------------------------------------------------- */

type recogniseResponse struct {
	Kind    string         `json:"kind"`
	Notes   string         `json:"notes,omitempty"`
	Matches []vision.Match `json:"matches"`

	// A refusal about the picture as a whole rather than about one item in it:
	// today only the selfie case. Same shape as the per-match notice so the
	// client renders both the same way.
	Notice     string `json:"notice,omitempty"`
	NoticeCode string `json:"notice_code,omitempty"`
}

// Recognise reads photographs and answers whether the shop has what is in them.
//
// One request, two stages, and they are deliberately not separate endpoints. A
// client that could call recognition alone would be a client that shows a
// customer "мы нашли: Cerapure сыворотка" before checking whether it is on the
// shelf — which is the exact failure this product exists to avoid.
func (b *Beauty) Recognise(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxPhotoUpload)
	if err := r.ParseMultipartForm(maxPhotoMemory); err != nil {
		if _, ok := errors.AsType[*http.MaxBytesError](err); ok {
			WriteError(w, r, apperr.Validation(fmt.Sprintf(
				"фотографии весят больше %d МБ — пришлите их по одной", maxPhotoUpload>>20), nil))
			return
		}
		WriteError(w, r, apperr.BadRequest("не удалось прочитать загрузку"))
		return
	}

	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	files := r.MultipartForm.File["photo"]
	if len(files) == 0 {
		WriteError(w, r, apperr.Validation("приложите хотя бы одну фотографию", nil))
		return
	}

	images := make([][]byte, 0, len(files))
	for _, fh := range files {
		if fh.Size > vision.MaxImageBytes {
			WriteError(w, r, apperr.Validation(fmt.Sprintf(
				"фотография «%s» больше %d МБ — пришлите снимок поменьше",
				fh.Filename, vision.MaxImageBytes>>20), nil))
			return
		}

		f, err := fh.Open()
		if err != nil {
			WriteError(w, r, apperr.BadRequest("не удалось открыть файл"))
			return
		}
		data, err := io.ReadAll(io.LimitReader(f, vision.MaxImageBytes))
		_ = f.Close()
		if err != nil {
			WriteError(w, r, apperr.BadRequest("не удалось прочитать файл"))
			return
		}
		images = append(images, data)
	}

	reading, err := b.vision.Read(r.Context(), images, r.FormValue("hint"))
	if err != nil {
		// Two different failures with two different audiences. What the buyer
		// sent wrong is worth telling them; what the provider said about it is
		// English, describes our API call rather than their photograph, and is
		// how "You uploaded an unsupported image" once reached a customer.
		// WriteError logs the cause either way.
		if input, ok := errors.AsType[*vision.InputError](err); ok {
			WriteError(w, r, apperr.Validation(input.Error(), nil))
			return
		}
		WriteError(w, r, apperr.Unavailable(
			"не получилось распознать фото — попробуйте другой снимок в формате JPEG или PNG", err))
		return
	}

	// A selfie is the request this feature will get most and can serve least
	// honestly. Refused here rather than matched: there are no items to match,
	// and the notice is the whole answer.
	if reading.Kind == vision.KindFacePhoto {
		writeJSON(w, http.StatusOK, recogniseResponse{
			Kind:       reading.Kind,
			Matches:    []vision.Match{},
			Notice:     vision.FaceRefusalNotice,
			NoticeCode: vision.NoticeFaceRefused,
		})
		return
	}

	matches, err := b.match.MatchAll(r.Context(), sourceID, reading.Items)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	b.rememberReading(r, sourceID, matches)

	writeJSON(w, http.StatusOK, recogniseResponse{
		Kind:    reading.Kind,
		Notes:   reading.Notes,
		Matches: matches,
	})
}

// rememberReading keeps what the picture said, for the chat that follows.
//
// The card is drawn on the client and the consultant never saw it, so «а этот
// товар у вас есть?» one message later had nothing to refer to. The reading
// is written per person, with the session when the client knows it (a photo
// often arrives before the first message creates one), and the consultation
// reads the newest one back for a few hours. Failure here is logged and
// swallowed: the card is the answer, the memory is a courtesy.
func (b *Beauty) rememberReading(r *http.Request, sourceID int16, matches []vision.Match) {
	userID := middleware.UserID(r.Context())
	if userID == 0 || len(matches) == 0 {
		return
	}
	type item struct {
		RawLabel    string   `json:"raw_label,omitempty"`
		Brand       string   `json:"brand,omitempty"`
		ProductType string   `json:"product_type,omitempty"`
		VolumeML    float64  `json:"volume_ml,omitzero"`
		Actives     []string `json:"actives,omitempty"`
		Shade       string   `json:"shade,omitempty"`
		SPF         int      `json:"spf,omitzero"`
	}
	type reading struct {
		Items       []item  `json:"items"`
		ExactIDs    []int64 `json:"exact_ids"`
		AnalogueIDs []int64 `json:"analogue_ids"`
		Notice      string  `json:"notice,omitempty"`
	}
	rd := reading{ExactIDs: []int64{}, AnalogueIDs: []int64{}}
	for _, m := range matches {
		it := item{
			RawLabel: m.Item.RawLabel, Brand: m.Item.Brand, ProductType: m.Item.ProductType,
			VolumeML: m.Item.VolumeML, Shade: m.Item.Shade, SPF: m.Item.SPF,
		}
		for _, a := range m.Item.Actives {
			if n := strings.TrimSpace(a.Name); n != "" {
				if a.Percent > 0 {
					n = fmt.Sprintf("%s %g%%", n, a.Percent)
				}
				it.Actives = append(it.Actives, n)
			}
		}
		rd.Items = append(rd.Items, it)
		for _, c := range m.Exact {
			rd.ExactIDs = append(rd.ExactIDs, c.ProductID)
		}
		for _, c := range m.Analogues {
			rd.AnalogueIDs = append(rd.AnalogueIDs, c.ProductID)
		}
		if m.Notice != "" && rd.Notice == "" {
			rd.Notice = m.Notice
		}
	}
	payload, err := json.Marshal(rd)
	if err != nil {
		return
	}
	var session any
	if raw := strings.TrimSpace(r.FormValue("session_id")); raw != "" {
		if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
			session = id
		}
	}
	if _, err := b.pool.Exec(r.Context(), `
		INSERT INTO photo_readings (user_id, session_id, source_id, reading)
		VALUES ($1, $2, $3, $4)`, userID, session, sourceID, payload); err != nil {
		zap.L().Warn("photo reading not stored", zap.Error(err))
	}
}

/* ---- Voice ------------------------------------------------------------- */

type transcribeResponse struct {
	Text string `json:"text"`
}

// Transcribe turns a voice note into text and returns it for confirmation.
//
// Returned rather than acted on. Speech recognition on a noisy shop floor gets
// brand names wrong, and a system that silently searched for whatever it
// thought it heard would produce baffling results with no way for the customer
// to see why. They read the transcript, correct it if needed, and send it.
func (b *Beauty) Transcribe(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(maxVoiceUpload); err != nil {
		WriteError(w, r, apperr.BadRequest("не удалось прочитать загрузку"))
		return
	}

	file, header, err := r.FormFile("audio")
	if err != nil {
		WriteError(w, r, apperr.Validation("приложите аудиофайл в поле audio", nil))
		return
	}
	defer func() { _ = file.Close() }()

	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// The decoder is biased toward this shop's own vocabulary. A general
	// speech model has never seen "Cerapure" or "ниацинамид" and will render
	// them as whatever Russian words sound closest — discarding the only part
	// of the sentence that identifies a product.
	prompt, err := b.vocabularyHint(r, sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// Language deliberately unset. It was pinned to "ru", and half the people
	// this shop serves speak Tajik: forcing Russian does not fail, it
	// transliterates — Tajik speech comes back as Russian-looking words that
	// mean nothing, which is harder to notice than an error.
	text, err := b.llm.Transcribe(r.Context(), file, llm.TranscribeOptions{
		Filename: header.Filename,
		Prompt:   prompt,
	})
	if err != nil {
		WriteError(w, r, apperr.Unavailable(
			"не удалось распознать голосовое — попробуйте записать ещё раз", err))
		return
	}

	writeJSON(w, http.StatusOK, transcribeResponse{Text: text})
}

// vocabularyHint builds a short list of the shop's brands and actives.
func (b *Beauty) vocabularyHint(r *http.Request, sourceID int16) (string, error) {
	rows, err := b.pool.Query(r.Context(), `
		(SELECT DISTINCT brand FROM products
		  WHERE source = $1 AND brand IS NOT NULL AND deleted_at IS NULL LIMIT 40)
		UNION
		(SELECT name_ru FROM beauty_actives LIMIT 40)`, sourceID)
	if err != nil {
		return "", fmt.Errorf("vocabulary: %w", err)
	}
	defer rows.Close()

	var words []string
	for rows.Next() {
		var w string
		if err := rows.Scan(&w); err != nil {
			return "", err
		}
		words = append(words, w)
	}
	if err := rows.Err(); err != nil {
		return "", err
	}

	if len(words) == 0 {
		return "", nil
	}
	return "Возможные названия и слова: " + clip(strings.Join(words, ", "), maxVocabularyHint), nil
}

// maxVocabularyHint bounds the prompt sent with a voice note.
//
// The model's prompt window for transcription is small, and a shop with a
// large catalogue overflows it — at which point the request fails or the tail
// of the list is silently dropped, and the brands at the end of the alphabet
// are exactly the ones that stop being recognised.
const maxVocabularyHint = 600

// clip cuts a list of words to length without leaving half a brand name.
func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := s[:limit]
	if i := strings.LastIndex(cut, ", "); i > 0 {
		return cut[:i]
	}
	// One word longer than the whole budget: cut mid-rune is the only risk
	// here, and a half-encoded character in a prompt is worse than a short one.
	return strings.ToValidUTF8(cut, "")
}

/* ---- Skin diary -------------------------------------------------------- */

func (b *Beauty) GetProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var p skin.Profile
	p.UserID = userID

	err = b.pool.QueryRow(r.Context(), `
		SELECT COALESCE(skin_type,''), concerns, avoid_inci, COALESCE(budget, 0),
		       cycle_opt_in, COALESCE(cycle_length, 0), COALESCE(cycle_last_on::text, '')
		  FROM skin_profiles WHERE user_id = $1`, userID,
	).Scan(&p.SkinType, &p.Concerns, &p.AvoidINCI, &p.Budget, &p.CycleOptIn, &p.CycleLength, &p.CycleLastOn)

	if err != nil {
		// An absent profile is a new user, not an error. Returning an empty
		// one lets the client render the form without a special case.
		writeJSON(w, http.StatusOK, skin.Profile{
			UserID: userID, Concerns: []string{}, AvoidINCI: []string{},
		})
		return
	}

	writeJSON(w, http.StatusOK, p)
}

func (b *Beauty) SaveProfile(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var p skin.Profile
	if err := decodeJSON(w, r, &p); err != nil {
		WriteError(w, r, err)
		return
	}

	tenantID, err := b.tenantOf(r, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// The cycle is opt-in: off means the numbers are dropped, not kept.
	if !p.CycleOptIn {
		p.CycleLength, p.CycleLastOn = 0, ""
	} else if p.CycleLength < 20 || p.CycleLength > 40 {
		WriteError(w, r, apperr.BadRequest("длина цикла — от 20 до 40 дней"))
		return
	}
	var cycleLength any
	if p.CycleLength > 0 {
		cycleLength = p.CycleLength
	}
	if _, err := b.pool.Exec(r.Context(), `
		INSERT INTO skin_profiles (user_id, tenant_id, skin_type, concerns, avoid_inci, budget, cycle_opt_in, cycle_length, cycle_last_on)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9::date)
		ON CONFLICT (user_id) DO UPDATE
		   SET skin_type = EXCLUDED.skin_type,
		       concerns = EXCLUDED.concerns,
		       avoid_inci = EXCLUDED.avoid_inci,
		       budget = EXCLUDED.budget,
		       cycle_opt_in = EXCLUDED.cycle_opt_in,
		       cycle_length = EXCLUDED.cycle_length,
		       cycle_last_on = EXCLUDED.cycle_last_on,
		       updated_at = now()`,
		userID, tenantID, nullIfEmpty(p.SkinType),
		orEmpty(p.Concerns), orEmpty(p.AvoidINCI), nullIfZero(p.Budget),
		p.CycleOptIn, cycleLength, nullIfEmpty(p.CycleLastOn)); err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, p)
}

// event writes one line of tracker activity for the analytics; a failure is
// logged and never returned, the check-in itself already happened.
func (b *Beauty) event(ctx context.Context, userID int64, kind string, payload map[string]any) {
	raw, _ := json.Marshal(payload)
	if _, err := b.pool.Exec(ctx, `INSERT INTO events (user_id, kind, payload) VALUES ($1, $2, $3)`, userID, kind, raw); err != nil {
		zap.L().Warn("event", zap.String("kind", kind), zap.Error(err))
	}
}

func (b *Beauty) SaveEntry(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var e skin.Entry
	if err := decodeJSON(w, r, &e); err != nil {
		WriteError(w, r, err)
		return
	}

	if err := b.skin.SaveEntry(r.Context(), userID, e); err != nil {
		WriteError(w, r, apperr.Validation(err.Error(), nil))
		return
	}
	b.event(r.Context(), userID, "diary_entry", map[string]any{"date": e.Date})

	writeJSON(w, http.StatusOK, e)
}

// Entries returns the recent diary, newest first. The window defaults to a
// month, which is what the diary page draws.
func (b *Beauty) Entries(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	days, _ := strconv.Atoi(r.URL.Query().Get("days"))

	entries, err := b.skin.Entries(r.Context(), userID, days)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (b *Beauty) Trends(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	window, _ := strconv.Atoi(r.URL.Query().Get("days"))

	trends, err := b.skin.Trends(r.Context(), userID, window)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"trends": trends})
}

// Routine returns the plan this person is currently following.
//
// Builds one on the first ask and writes it down, so a buyer who has never
// opened the diary still gets an answer — and gets the same answer when they
// come back tomorrow. Everything after that is a read.
func (b *Beauty) Routine(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	timeOfDay := routineTime(r)

	saved, err := b.skin.CurrentRoutine(r.Context(), userID, timeOfDay)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if saved != nil {
		if err := b.skin.Annotate(r.Context(), saved); err != nil {
			WriteError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, saved)
		return
	}

	b.buildAndSaveRoutine(w, r, userID, timeOfDay)
}

// RebuildRoutine picks a new plan from what is on the shelf today and makes it
// the current one, closing whatever came before it.
func (b *Beauty) RebuildRoutine(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	b.buildAndSaveRoutine(w, r, userID, routineTime(r))
}

func (b *Beauty) buildAndSaveRoutine(
	w http.ResponseWriter, r *http.Request, userID int64, timeOfDay string,
) {
	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	tenantID, err := b.tenantOf(r, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var p skin.Profile
	p.UserID = userID
	_ = b.pool.QueryRow(r.Context(), `
		SELECT COALESCE(skin_type,''), concerns, avoid_inci, COALESCE(budget, 0)
		  FROM skin_profiles WHERE user_id = $1`, userID,
	).Scan(&p.SkinType, &p.Concerns, &p.AvoidINCI, &p.Budget)

	// Today's weather picks the mode (winter: richer textures; summer: lighter
	// ones); the rationale says which and why.
	weather, _ := skin.WeatherAt(r.Context(), skin.Location{})
	season := skin.SeasonOf(weather, shopNow())
	p.Season = season.Key
	routine, err := b.skin.Suggest(r.Context(), sourceID, p, timeOfDay)
	if err == nil && routine != nil && season.Key != "mid" {
		routine.Rationale = strings.TrimSpace(routine.Rationale + " " + season.Title + ": " + season.Why + ".")
	}
	if err != nil {
		WriteError(w, r, err)
		return
	}

	saved, err := b.skin.SaveRoutine(r.Context(), userID, tenantID, routine)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := b.skin.Annotate(r.Context(), saved); err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, saved)
}

func routineTime(r *http.Request) string {
	if r.URL.Query().Get("time") == "evening" {
		return "evening"
	}
	return "morning"
}

/* ---- One product ------------------------------------------------------- */

// productResponse is what a QR code on a shelf resolves to.
//
// Deliberately thin: a name, a price and whether it is there. It exists so the
// chat can open on a product the buyer is holding, and the chat needs the name
// to ask about it. Everything else about the product is already answered
// better by the consultation than by another JSON field.
type productResponse struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	NameTG    string  `json:"name_tg,omitempty"`
	Brand     string  `json:"brand,omitempty"`
	Type      string  `json:"product_type,omitempty"`
	Price     float64 `json:"price"`
	Available int     `json:"available"`
}

// Product answers "what is this", by id.
//
// A shelf QR encodes an id and nothing else, because the label is printed once
// and a name printed into a URL would be wrong the first time the shop renames
// anything. So the id has to be resolvable, and this is the route that does
// it. Behind the same auth as the rest of the buyer surface: it reads one row
// of a catalogue that is not public.
func (b *Beauty) Product(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "productID"), 10, 64)
	if err != nil || id <= 0 {
		WriteError(w, r, apperr.Validation("нужен числовой идентификатор товара", nil))
		return
	}

	var p productResponse
	p.ID = id

	err = b.pool.QueryRow(r.Context(), `
		SELECT p.name, COALESCE(p.name_tg, ''), COALESCE(p.brand, ''),
		       COALESCE(p.product_type, ''), p.price,
		       COALESCE(av.available, 0)::int
		  FROM products p
		  LEFT JOIN product_availability av ON av.product_id = p.id
		 WHERE p.id = $1 AND p.deleted_at IS NULL`, id,
	).Scan(&p.Name, &p.NameTG, &p.Brand, &p.Type, &p.Price, &p.Available)
	if err != nil {
		WriteError(w, r, apperr.NotFound("товар не найден"))
		return
	}

	writeJSON(w, http.StatusOK, p)
}

/* ---- Shared ------------------------------------------------------------ */

func (b *Beauty) tenantOf(r *http.Request, userID int64) (int64, error) {
	var id int64
	err := b.pool.QueryRow(r.Context(),
		`SELECT id FROM tenants ORDER BY id LIMIT 1`).Scan(&id)
	if err != nil {
		return 0, apperr.BadRequest("не настроен ни один магазин")
	}
	_ = userID
	return id, nil
}

// sourceParam resolves which shop a request is about.
//
// Optional, and it accepts either the numeric id or the code an admin typed
// (brand.OnlineSource). Both concessions come from the same place: the buyer's
// chat never picks a shop — the planner does, server-side — so the browser has
// no id to send, and the only endpoint that would tell it one is behind the
// admin role. Requiring the parameter would have made the photo and voice
// features unreachable from the surface they exist for.
//
// With nothing supplied, the live shop with the most on its shelves answers.
// It was the lowest id, which is whichever shop was connected first — and on
// this deployment that is a demo supermarket with nothing in stock, so every
// routine came back with five empty steps while four cosmetics shops sat
// beside it. Stock is the only honest tie-break: a shop the routine can be
// built from.
func (b *Beauty) sourceParam(r *http.Request) (int16, error) {
	raw := r.URL.Query().Get("source")
	if raw == "" {
		raw = r.FormValue("source")
	}

	if raw == "" {
		var id int16
		err := b.pool.QueryRow(r.Context(), `
			SELECT s.id
			  FROM sources s
			 WHERE s.status = 'live'
			 ORDER BY (SELECT count(*)
			             FROM product_availability av
			             JOIN products p ON p.id = av.product_id
			            WHERE av.source = s.id
			              AND av.available > 0
			              AND p.deleted_at IS NULL) DESC,
			          s.id
			 LIMIT 1`).Scan(&id)
		if err != nil {
			return 0, apperr.NotFound("ни один магазин не подключён")
		}
		return id, nil
	}

	if v, err := strconv.ParseInt(raw, 10, 16); err == nil {
		return int16(v), nil
	}

	var id int16
	if err := b.pool.QueryRow(r.Context(),
		`SELECT id FROM sources WHERE code = $1`, raw).Scan(&id); err != nil {
		return 0, apperr.Validation("магазин не найден: "+raw, nil)
	}
	return id, nil
}

// userParam reads the authenticated user from the request context.
//
// Falls back to an explicit query parameter only outside production, so the
// diary can be exercised from a terminal during development without standing
// up a session — and cannot be in a deployment, where the fallback is the
// obvious way to read someone else's diary.
func userParam(r *http.Request) (int64, error) {
	if id := middleware.UserID(r.Context()); id != 0 {
		return id, nil
	}
	return 0, apperr.Unauthorized("нужна авторизация")
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullIfZero(v float64) any {
	if v == 0 {
		return nil
	}
	return v
}

func orEmpty(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

// SaveCustomRoutine writes the routine the person edited by hand: their
// steps, their products, their days. The routine that was current closes
// today, as it does when the plan is rebuilt, so the diary keeps the date.
func (b *Beauty) SaveCustomRoutine(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tenantID, err := b.tenantOf(r, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		TimeOfDay string `json:"time_of_day"`
		Steps     []struct {
			Kind      string `json:"kind"`
			ProductID int64  `json:"product_id"`
			Days      []int  `json:"days_of_week"`
			Note      string `json:"note"`
		} `json:"steps"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if req.TimeOfDay != "morning" && req.TimeOfDay != "evening" {
		WriteError(w, r, apperr.BadRequest("time_of_day должен быть morning или evening"))
		return
	}
	if len(req.Steps) == 0 || len(req.Steps) > 12 {
		WriteError(w, r, apperr.BadRequest("в рутине от одного до двенадцати шагов"))
		return
	}
	routine := &skin.Routine{TimeOfDay: req.TimeOfDay, Rationale: "составлено вручную"}
	for i, st := range req.Steps {
		kind := strings.TrimSpace(st.Kind)
		if kind == "" {
			WriteError(w, r, apperr.BadRequest("у каждого шага должно быть название"))
			return
		}
		step := skin.RoutineStep{StepNo: i + 1, Kind: kind, Days: st.Days, Note: strings.TrimSpace(st.Note)}
		if len(step.Days) == 0 {
			step.Days = []int{1, 2, 3, 4, 5, 6, 7}
		}
		if st.ProductID > 0 {
			var name string
			var price float64
			if err := b.pool.QueryRow(r.Context(), `SELECT name, price::float8 FROM products WHERE id = $1 AND deleted_at IS NULL`, st.ProductID).
				Scan(&name, &price); err != nil {
				WriteError(w, r, apperr.BadRequest("товара с таким id нет"))
				return
			}
			step.ProductID, step.Name, step.Price = st.ProductID, name, price
			routine.Total += price
		}
		routine.Steps = append(routine.Steps, step)
	}
	saved, err := b.skin.SaveRoutine(r.Context(), userID, tenantID, routine)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := b.skin.Annotate(r.Context(), saved); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

// Progress is what happened over the care, in numbers.
func (b *Beauty) Progress(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := b.skin.Progress(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}
