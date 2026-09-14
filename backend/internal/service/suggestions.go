package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"go.uber.org/zap"

	"beauty-ai/internal/profile"
	"beauty-ai/internal/skin"
)

// The chips under an empty chat.
//
// They used to be six sentences written once. Now they are what people
// actually ask this shop — the most frequent requests of the last thirty
// days, one per meaning — and what this person in particular is likely to
// want: their skin, what they buy, the weather outside. The fixed six stay
// as the floor for a shop nobody has asked anything yet.

// Suggestion is one chip.
type Suggestion struct {
	Text string `json:"text"`
	// Kind is «popular» for what everybody asks, «personal» for what the
	// profile suggests, «default» for the floor.
	Kind string `json:"kind"`
}

const (
	suggestionsWanted  = 6
	popularWanted      = 3
	popularWindowDays  = 30
	popularMinHits     = 2
	popularMaxWords    = 14
	popularMinWords    = 3
	suggestionOverlap  = 0.6
	suggestionMaxRunes = 90
)

var defaultSuggestions = []string{
	"Кожа сухая, стягивает после умывания — что взять",
	"Уход из 5 шагов для жирной кожи, до 1000 сомони",
	"Вечерний макияж с акцентом на глаза",
	"Шампунь для жирных у корней волос",
	"Подарок маме, бюджет 500",
	"Сыворотка с ниацинамидом до 200 сомони",
}

// Suggestions builds the chips for one user.
func (s *Service) Suggestions(ctx context.Context, userID int64) []Suggestion {
	var out []Suggestion
	seen := func(text string) bool {
		for _, have := range out {
			if wordOverlap(have.Text, text) >= suggestionOverlap {
				return true
			}
		}
		return false
	}
	add := func(kind, text string) {
		text = strings.TrimSpace(text)
		if text == "" || seen(text) || len(out) >= suggestionsWanted {
			return
		}
		out = append(out, Suggestion{Text: text, Kind: kind})
	}

	for _, text := range s.personalSuggestions(ctx, userID) {
		add("personal", text)
	}
	popular := s.popularPrompts(ctx)
	taken := 0
	for _, text := range popular {
		if taken == popularWanted {
			break
		}
		before := len(out)
		add("popular", text)
		if len(out) > before {
			taken++
		}
	}
	for _, text := range defaultSuggestions {
		add("default", text)
	}
	return out
}

// popularPrompts is what people asked most in the window, cleaned: real
// requests only, one per meaning, readable as a chip.
func (s *Service) popularPrompts(ctx context.Context) []string {
	rows, err := s.store.Pool().Query(ctx, `
		SELECT content, count(*) AS hits
		  FROM chat_messages
		 WHERE role = 'user' AND created_at > now() - ($1 || ' days')::interval
		 GROUP BY content
		HAVING count(*) >= $2
		 ORDER BY hits DESC, max(created_at) DESC
		 LIMIT 60`, fmt.Sprint(popularWindowDays), popularMinHits)
	if err != nil {
		s.log.Warn("popular prompts", zap.Error(err))
		return nil
	}
	defer rows.Close()

	type hit struct {
		text string
		n    int
	}
	var hits []hit
	for rows.Next() {
		var h hit
		if err := rows.Scan(&h.text, &h.n); err != nil {
			return nil
		}
		text := chipText(h.text)
		if text == "" {
			continue
		}
		h.text = text
		hits = append(hits, h)
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].n > hits[j].n })

	var out []string
	for _, h := range hits {
		dup := false
		for _, have := range out {
			if wordOverlap(have, h.text) >= suggestionOverlap {
				dup = true
				break
			}
		}
		if !dup {
			out = append(out, h.text)
		}
	}
	return out
}

// chipText turns a message into a chip, or "" when it is not chip material:
// too short to mean anything, too long to read, an answer to a question, a
// bare acceptance, a number.
func chipText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	words := strings.Fields(text)
	if len(words) < popularMinWords || len(words) > popularMaxWords {
		return ""
	}
	if len([]rune(text)) > suggestionMaxRunes {
		return ""
	}
	if IsBareAcceptance(text) || WantsToBuyNamed(text) || DescribesReaction(text) {
		return ""
	}
	letters := 0
	for _, r := range text {
		if unicode.IsLetter(r) {
			letters++
		}
	}
	if letters < 10 {
		return ""
	}
	// First letter up, trailing period off: a chip reads as a prompt.
	r := []rune(strings.TrimRight(text, ". "))
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

// personalSuggestions is what this person's own data suggests asking.
func (s *Service) personalSuggestions(ctx context.Context, userID int64) []string {
	if userID == 0 {
		return nil
	}
	var out []string

	// Their skin, from the tracker's profile.
	var skinType string
	var concerns []string
	_ = s.store.Pool().QueryRow(ctx, `
		SELECT COALESCE(skin_type, ''), COALESCE(concerns, '{}')
		  FROM skin_profiles WHERE user_id = $1`, userID).Scan(&skinType, &concerns)
	if ru := profile.SkinTypeRU[skinType]; ru != "" {
		text := "Уход из 5 шагов для " + genitiveSkin(skinType) + " кожи"
		if len(concerns) > 0 {
			if c := profile.ConcernRU[concerns[0]]; c != "" {
				text += ": " + c
			}
		}
		out = append(out, text)
	}

	// What they buy: makeup buyers get a makeup chip, hair buyers a hair one.
	var makeup, hair int
	_ = s.store.Pool().QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE f.is_decorative),
		       count(*) FILTER (WHERE f.step LIKE 'hair_%')
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id
		  JOIN products p ON p.id = l.product_id
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE u.id = $1 AND r.sold_at > now() - interval '180 days'`, userID).Scan(&makeup, &hair)
	if makeup > 0 {
		out = append(out, "Макияж на вечер под мои привычные марки")
	}
	if makeup+hair > 0 || len(out) > 0 {
		out = append(out, "Что мне подойдёт к тому, что я обычно беру")
	}
	if hair > 0 {
		out = append(out, "Что взять к моему шампуню: кондиционер или маску")
	}

	// The weather outside: a high UV day is a chip about SPF.
	if w, err := skin.CurrentWeather(ctx); err == nil && w != nil && w.UVMax >= 6 {
		out = append(out, fmt.Sprintf("SPF на сегодня: UV-индекс %.0f — что подойдёт", w.UVMax))
	}
	return out
}

// PromptStat is one line of the admin's view of what people ask.
type PromptStat struct {
	Text string `json:"text"`
	Hits int    `json:"hits"`
}

// TopPrompts is what people asked most in the window, uncleaned: the
// shop's own view of demand for the assistant, misses beside it elsewhere.
func (s *Service) TopPrompts(ctx context.Context, limit int) ([]PromptStat, error) {
	if limit <= 0 {
		limit = 40
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT lower(btrim(content)) AS text, count(*) AS hits
		  FROM chat_messages
		 WHERE role = 'user' AND created_at > now() - ($1 || ' days')::interval
		   AND char_length(content) >= 8
		 GROUP BY lower(btrim(content))
		 ORDER BY hits DESC, max(created_at) DESC
		 LIMIT $2`, fmt.Sprint(popularWindowDays), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]PromptStat, 0, limit)
	for rows.Next() {
		var p PromptStat
		if err := rows.Scan(&p.Text, &p.Hits); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// genitiveSkin is the skin type in the case «уход для … кожи» takes.
func genitiveSkin(skin string) string {
	switch skin {
	case "oily":
		return "жирной"
	case "dry":
		return "сухой"
	case "combination":
		return "комбинированной"
	case "normal":
		return "нормальной"
	case "sensitive":
		return "чувствительной"
	}
	return "любой"
}

// wordOverlap is the share of the shorter text's words found in the other,
// for telling two phrasings of one request apart from two requests.
func wordOverlap(a, b string) float64 {
	wa, wb := chipWords(a), chipWords(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	set := make(map[string]bool, len(wb))
	for _, w := range wb {
		set[w] = true
	}
	hit := 0
	for _, w := range wa {
		if set[w] {
			hit++
		}
	}
	return float64(hit) / float64(len(wa))
}

// chipWords are the stems of a text's words, four letters and up.
func chipWords(text string) []string {
	var out []string
	for _, w := range splitWords(text) {
		r := []rune(w)
		if len(r) < 4 {
			continue
		}
		if len(r) > 5 {
			r = r[:5]
		}
		out = append(out, string(r))
	}
	return out
}
