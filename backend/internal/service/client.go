package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/profile"
)

// The client, as the assistant knows them.
//
// Everything below is read from what the app already writes — the skin
// profile, the routine, the receipts, the lifecycle rows, the chats — plus
// one thing it did not: short notes the light model takes after a chat. The
// card is the same text for every reader (planner, consultant, recommender),
// so no two of them can believe different things about the same person, and
// it is shown to the person in full on their own profile screen.

// ClientCard is the compact card, ready to be pasted into a prompt.
type ClientCard struct {
	SkinType    string   `json:"skin_type,omitempty"`
	Concerns    []string `json:"concerns,omitempty"`
	Avoid       []string `json:"avoid,omitempty"`
	Budget      float64  `json:"budget,omitempty"`
	Routine     []string `json:"routine,omitempty"`
	Brands      []string `json:"brands,omitempty"`
	Recent      []string `json:"recent_purchases,omitempty"`
	Families    []string `json:"buys,omitempty"`
	RunningOut  []string `json:"running_out,omitempty"`
	Notes       []string `json:"notes,omitempty"`
	Purchases   int      `json:"purchases"`
	Chats       int      `json:"chats"`
	MemoryOn    bool     `json:"memory_enabled"`
	Lang        string   `json:"lang,omitempty"`
	Family      []string `json:"family,omitempty"`
	Since       string   `json:"since,omitempty"`
	CheckStreak int      `json:"streak,omitempty"`
}

// Text is the card as a prompt reads it: facts about the buyer, never the
// buyer's words.
func (c ClientCard) Text() string {
	var parts []string
	if ru := profile.SkinTypeRU[c.SkinType]; ru != "" {
		parts = append(parts, "кожа: "+ru)
	}
	if len(c.Concerns) > 0 {
		names := make([]string, 0, len(c.Concerns))
		for _, x := range c.Concerns {
			if ru := profile.ConcernRU[x]; ru != "" {
				names = append(names, ru)
			} else {
				names = append(names, x)
			}
		}
		parts = append(parts, "беспокоит: "+strings.Join(names, ", "))
	}
	if len(c.Avoid) > 0 {
		parts = append(parts, "избегает: "+strings.Join(c.Avoid, ", "))
	}
	if c.Budget > 0 {
		parts = append(parts, fmt.Sprintf("обычный бюджет: %.0f сомони", c.Budget))
	}
	if len(c.Routine) > 0 {
		parts = append(parts, "в рутине: "+strings.Join(c.Routine, "; "))
	}
	if len(c.Brands) > 0 {
		parts = append(parts, "берёт марки: "+strings.Join(c.Brands, ", "))
	}
	if len(c.Families) > 0 {
		parts = append(parts, "покупает: "+strings.Join(c.Families, ", "))
	}
	if len(c.Family) > 0 {
		parts = append(parts, "покупает и для близких — "+strings.Join(c.Family, "; "))
	}
	if len(c.Recent) > 0 {
		parts = append(parts, "последние покупки: "+strings.Join(c.Recent, "; "))
	}
	if len(c.RunningOut) > 0 {
		parts = append(parts, "заканчивается: "+strings.Join(c.RunningOut, "; "))
	}
	if len(c.Notes) > 0 {
		parts = append(parts, "заметки: "+strings.Join(c.Notes, "; "))
	}
	if len(parts) == 0 {
		return ""
	}
	return strings.Join(parts, ". ") + "."
}

const (
	cardBrands    = 5
	cardRecent    = 5
	cardNotes     = 8
	cardRoutine   = 6
	cardRunning   = 4
	noteMaxLen    = 160
	noteMinWords  = 6
	notesPerTurn  = 3
	notesMaxTotal = 40
)

// Card reads the client card for one person. Absent data is absent, not
// guessed.
func (s *Service) Card(ctx context.Context, userID int64) ClientCard {
	pool := s.store.Pool()
	var c ClientCard
	c.MemoryOn = true
	c.Lang = "ru"
	_ = pool.QueryRow(ctx, `SELECT memory_enabled, lang FROM user_settings WHERE user_id = $1`, userID).Scan(&c.MemoryOn, &c.Lang)
	c.Family = s.familyLines(ctx, userID)

	var budget *float64
	_ = pool.QueryRow(ctx, `
		SELECT COALESCE(skin_type, ''), COALESCE(concerns, '{}'), COALESCE(avoid_inci, '{}'), budget::float8
		  FROM skin_profiles WHERE user_id = $1`, userID).Scan(&c.SkinType, &c.Concerns, &c.Avoid, &budget)
	if budget != nil {
		c.Budget = *budget
	}

	rows, err := pool.Query(ctx, `
		SELECT rs.step_kind, COALESCE(p.name, '')
		  FROM routines r
		  JOIN routine_steps rs ON rs.routine_id = r.id
		  LEFT JOIN products p ON p.id = rs.product_id
		 WHERE r.user_id = $1 AND r.ended_on IS NULL
		 ORDER BY r.time_of_day, rs.step_no LIMIT $2`, userID, cardRoutine)
	if err == nil {
		for rows.Next() {
			var kind, name string
			if rows.Scan(&kind, &name) == nil {
				if name != "" {
					c.Routine = append(c.Routine, kind+" — "+name)
				} else {
					c.Routine = append(c.Routine, kind)
				}
			}
		}
		rows.Close()
	}

	_ = pool.QueryRow(ctx, `
		SELECT count(*), COALESCE(to_char(min(r.sold_at), 'YYYY-MM'), '')
		  FROM users u JOIN receipts r ON r.customer_ref = u.customer_ref
		 WHERE u.id = $1 AND u.customer_ref IS NOT NULL`, userID).Scan(&c.Purchases, &c.Since)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM chat_sessions WHERE user_id = $1`, userID).Scan(&c.Chats)

	rows, err = pool.Query(ctx, `
		SELECT p.brand, count(*) AS n
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		  JOIN products p ON p.id = l.product_id
		 WHERE u.id = $1 AND r.sold_at > now() - interval '365 days' AND COALESCE(p.brand, '') <> ''
		 GROUP BY p.brand ORDER BY n DESC LIMIT $2`, userID, cardBrands)
	if err == nil {
		for rows.Next() {
			var b string
			var n int
			if rows.Scan(&b, &n) == nil {
				c.Brands = append(c.Brands, b)
			}
		}
		rows.Close()
	}

	rows, err = pool.Query(ctx, `
		SELECT DISTINCT ON (p.name) p.name, r.sold_at
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		  JOIN products p ON p.id = l.product_id
		 WHERE u.id = $1
		 ORDER BY p.name, r.sold_at DESC`, userID)
	if err == nil {
		type rec struct {
			name string
			at   time.Time
		}
		var recs []rec
		for rows.Next() {
			var x rec
			if rows.Scan(&x.name, &x.at) == nil {
				recs = append(recs, x)
			}
		}
		rows.Close()
		for i := 0; i < len(recs); i++ {
			for j := i + 1; j < len(recs); j++ {
				if recs[j].at.After(recs[i].at) {
					recs[i], recs[j] = recs[j], recs[i]
				}
			}
		}
		for i, x := range recs {
			if i == cardRecent {
				break
			}
			c.Recent = append(c.Recent, fmt.Sprintf("%s (%s)", x.name, x.at.Format("01.2006")))
		}
	}

	rows, err = pool.Query(ctx, `
		SELECT f.step, count(*) AS n
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		  JOIN products p ON p.id = l.product_id
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE u.id = $1 AND r.sold_at > now() - interval '365 days' AND f.step <> 'none'
		 GROUP BY f.step ORDER BY n DESC LIMIT 6`, userID)
	if err == nil {
		for rows.Next() {
			var step string
			var n int
			if rows.Scan(&step, &n) == nil {
				if ru := profile.StepRU[step]; ru != "" {
					c.Families = append(c.Families, ru)
				}
			}
		}
		rows.Close()
	}

	rows, err = pool.Query(ctx, `
		SELECT p.name FROM product_lifecycles lc JOIN products p ON p.id = lc.product_id
		 WHERE lc.user_id = $1 AND lc.status IN ('ending', 'expired') AND lc.answer IS NULL
		 ORDER BY lc.ends_on LIMIT $2`, userID, cardRunning)
	if err == nil {
		for rows.Next() {
			var n string
			if rows.Scan(&n) == nil {
				c.RunningOut = append(c.RunningOut, n)
			}
		}
		rows.Close()
	}

	if c.MemoryOn {
		rows, err = pool.Query(ctx, `
			SELECT note FROM client_notes WHERE user_id = $1 AND deleted_at IS NULL
			 ORDER BY created_at DESC LIMIT $2`, userID, cardNotes)
		if err == nil {
			for rows.Next() {
				var n string
				if rows.Scan(&n) == nil {
					c.Notes = append(c.Notes, n)
				}
			}
			rows.Close()
		}
	}
	_ = pool.QueryRow(ctx, `
		SELECT count(*) FROM routine_checks WHERE user_id = $1 AND done AND day > CURRENT_DATE - 7`, userID).Scan(&c.CheckStreak)
	return c
}

// clientCardHeading names the note the prompts point at.
const clientCardHeading = "КАРТОЧКА КЛИЕНТА"

// withClientCard hands the planner what the shop knows about the buyer, as
// service context — facts about them, never their words.
func (s *Service) withClientCard(ctx context.Context, userID int64, conversation []dto.Message) []dto.Message {
	card := s.Card(ctx, userID)
	text := card.Text()
	out := make([]dto.Message, 0, len(conversation)+2)
	out = append(out, conversation...)
	if text != "" {
		out = append(out, dto.Message{Role: dto.RoleContext, Content: clientCardHeading +
			" (что магазин знает о покупателе по профилю, чекам и прошлым чатам; это не его слова в этом разговоре): " + text})
	}
	return out
}

/* ---- Remembering ------------------------------------------------------- */

const rememberPrompt = `Ты ведёшь короткие заметки о покупателе косметического магазина по его словам в чате — то, что пригодится консультанту в следующий раз.

Из последних реплик покупателя выпиши новые факты о нём самом или о тех, кому он покупает: предпочтения («не любит запах роз», «берёт только корейское»), реакции («от ретинола краснеет»), обстоятельства («кожа мужа сухая», «дочке 12»), привычки («красится редко»), ограничения («беременна», «не переносит отдушки»).

Правила:
- Только то, что сказал сам покупатель, своими словами и без домыслов. Не записывай то, что ассистент предположил или предложил.
- Не дублируй уже записанные заметки, не записывай тип кожи и задачи, если они уже в профиле, не записывай разовые просьбы («хочу тоник») и бюджеты на один список.
- Каждая заметка — одна фраза до 120 знаков, по-русски, в третьем лице.
- Нечего записать — пустой список. Это обычный случай.`

var rememberSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"notes": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required":             []string{"notes"},
	"additionalProperties": false,
}

// rememberClient takes notes after a turn worth taking notes on. Runs off
// the request; every failure is a log line.
func (s *Service) rememberClient(userID, sessionID int64, conversation []dto.Message) {
	if s.light == nil || !s.light.Enabled() || len(conversation) == 0 {
		return
	}
	last := lastUserMessage(conversation)
	if len(strings.Fields(last)) < noteMinWords {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
	defer cancel()
	pool := s.store.Pool()

	enabled := true
	_ = pool.QueryRow(ctx, `SELECT memory_enabled FROM user_settings WHERE user_id = $1`, userID).Scan(&enabled)
	if !enabled {
		return
	}
	var total int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM client_notes WHERE user_id = $1 AND deleted_at IS NULL`, userID).Scan(&total)
	if total >= notesMaxTotal {
		return
	}

	card := s.Card(ctx, userID)
	var b strings.Builder
	if len(card.Notes) > 0 {
		b.WriteString("Уже записано: " + strings.Join(card.Notes, "; ") + "\n")
	}
	if ru := profile.SkinTypeRU[card.SkinType]; ru != "" {
		b.WriteString("В профиле: кожа " + ru + "\n")
	}
	b.WriteString("\nПоследние реплики покупателя:\n")
	tail := conversation
	if len(tail) > 8 {
		tail = tail[len(tail)-8:]
	}
	for _, m := range tail {
		if m.Role == dto.RoleUser {
			b.WriteString("— " + m.Content + "\n")
		}
	}

	var reply struct {
		Notes []string `json:"notes"`
	}
	if err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: rememberPrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, "client_notes", rememberSchema, &reply); err != nil {
		s.log.Warn("client notes", zap.Error(err))
		return
	}
	written := 0
	for _, n := range reply.Notes {
		n = strings.TrimSpace(strings.TrimRight(n, "."))
		if n == "" || len([]rune(n)) > noteMaxLen {
			continue
		}
		dup := false
		for _, have := range card.Notes {
			if wordOverlap(have, n) >= 0.7 {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		if _, err := pool.Exec(ctx, `INSERT INTO client_notes (user_id, note, source, session_id) VALUES ($1, $2, 'chat', $3)`,
			userID, n, sessionID); err == nil {
			written++
		}
		if written == notesPerTurn {
			break
		}
	}
}

/* ---- The 360 view ------------------------------------------------------ */

type ClientNote struct {
	ID        int64     `json:"id"`
	Note      string    `json:"note"`
	Source    string    `json:"source"`
	CreatedAt time.Time `json:"created_at"`
}

type ClientPurchase struct {
	Name    string    `json:"name"`
	Brand   string    `json:"brand,omitempty"`
	Price   float64   `json:"price"`
	Qty     int       `json:"qty"`
	SoldAt  time.Time `json:"sold_at"`
	Product int64     `json:"product_id"`
}

type ClientSession struct {
	ID        int64     `json:"id"`
	Title     string    `json:"title"`
	Stage     string    `json:"stage"`
	UpdatedAt time.Time `json:"updated_at"`
	Messages  int       `json:"messages"`
}

type Client360 struct {
	UserID      int64            `json:"user_id"`
	Name        string           `json:"name,omitempty"`
	Phone       string           `json:"phone"`
	CustomerRef string           `json:"customer_ref,omitempty"`
	Role        string           `json:"role"`
	CreatedAt   time.Time        `json:"created_at"`
	Card        ClientCard       `json:"card"`
	CardText    string           `json:"card_text"`
	Notes       []ClientNote     `json:"notes"`
	Purchases   []ClientPurchase `json:"purchases"`
	Sessions    []ClientSession  `json:"sessions"`
	Lifecycle   []LifecycleDue   `json:"lifecycle"`
	Points      float64          `json:"points"`
	Checks30    int              `json:"checks_30d"`
	Events30    int              `json:"events_30d"`
}

// Profile360 is everything the app holds about a person, for the person and
// for the admin.
func (s *Service) Profile360(ctx context.Context, userID int64) (*Client360, error) {
	pool := s.store.Pool()
	out := &Client360{UserID: userID}
	var ref *string
	if err := pool.QueryRow(ctx, `SELECT name, phone, customer_ref, role::text, created_at FROM users WHERE id = $1`, userID).
		Scan(&out.Name, &out.Phone, &ref, &out.Role, &out.CreatedAt); err != nil {
		return nil, apperr.NotFound("пользователь не найден")
	}
	if ref != nil {
		out.CustomerRef = *ref
	}
	out.Card = s.Card(ctx, userID)
	out.CardText = out.Card.Text()

	out.Notes = []ClientNote{}
	rows, err := pool.Query(ctx, `SELECT id, note, source, created_at FROM client_notes WHERE user_id = $1 AND deleted_at IS NULL ORDER BY created_at DESC LIMIT 100`, userID)
	if err == nil {
		for rows.Next() {
			var n ClientNote
			if rows.Scan(&n.ID, &n.Note, &n.Source, &n.CreatedAt) == nil {
				out.Notes = append(out.Notes, n)
			}
		}
		rows.Close()
	}

	out.Purchases = []ClientPurchase{}
	rows, err = pool.Query(ctx, `
		SELECT p.name, COALESCE(p.brand, ''), l.unit_price::float8, l.qty, r.sold_at, p.id
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		  JOIN products p ON p.id = l.product_id
		 WHERE u.id = $1
		 ORDER BY r.sold_at DESC LIMIT 60`, userID)
	if err == nil {
		for rows.Next() {
			var x ClientPurchase
			if rows.Scan(&x.Name, &x.Brand, &x.Price, &x.Qty, &x.SoldAt, &x.Product) == nil {
				out.Purchases = append(out.Purchases, x)
			}
		}
		rows.Close()
	}

	out.Sessions = []ClientSession{}
	rows, err = pool.Query(ctx, `
		SELECT s.id, s.title, s.stage::text, s.updated_at,
		       (SELECT count(*) FROM chat_messages m WHERE m.session_id = s.id)
		  FROM chat_sessions s WHERE s.user_id = $1 ORDER BY s.updated_at DESC LIMIT 30`, userID)
	if err == nil {
		for rows.Next() {
			var x ClientSession
			if rows.Scan(&x.ID, &x.Title, &x.Stage, &x.UpdatedAt, &x.Messages) == nil {
				out.Sessions = append(out.Sessions, x)
			}
		}
		rows.Close()
	}

	if due, err := s.Lifecycle(ctx, userID); err == nil {
		out.Lifecycle = due
	} else {
		out.Lifecycle = []LifecycleDue{}
	}
	_ = pool.QueryRow(ctx, `SELECT COALESCE(sum(delta), 0)::float8 FROM refresh_ledger WHERE user_id = $1`, userID).Scan(&out.Points)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM routine_checks WHERE user_id = $1 AND done AND day > CURRENT_DATE - 30`, userID).Scan(&out.Checks30)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM events WHERE user_id = $1 AND at > now() - interval '30 days'`, userID).Scan(&out.Events30)
	return out, nil
}

func (s *Service) DeleteNote(ctx context.Context, userID, id int64) error {
	tag, err := s.store.Pool().Exec(ctx, `UPDATE client_notes SET deleted_at = now() WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`, id, userID)
	if err != nil {
		return apperr.Internal("failed to delete note", err)
	}
	if tag.RowsAffected() == 0 {
		return apperr.NotFound("заметки нет")
	}
	return nil
}

func (s *Service) AddNote(ctx context.Context, userID int64, note, source string) (*ClientNote, error) {
	note = strings.TrimSpace(note)
	if note == "" || len([]rune(note)) > noteMaxLen {
		return nil, apperr.BadRequest("заметка должна быть от 1 до 160 знаков")
	}
	var n ClientNote
	if err := s.store.Pool().QueryRow(ctx, `INSERT INTO client_notes (user_id, note, source) VALUES ($1, $2, $3) RETURNING id, note, source, created_at`,
		userID, note, source).Scan(&n.ID, &n.Note, &n.Source, &n.CreatedAt); err != nil {
		return nil, apperr.Internal("failed to add note", err)
	}
	return &n, nil
}

func (s *Service) SetMemory(ctx context.Context, userID int64, enabled bool) error {
	_, err := s.store.Pool().Exec(ctx, `
		INSERT INTO user_settings (user_id, memory_enabled) VALUES ($1, $2)
		ON CONFLICT (user_id) DO UPDATE SET memory_enabled = $2, updated_at = now()`, userID, enabled)
	if err != nil {
		return apperr.Internal("failed to save settings", err)
	}
	return nil
}
