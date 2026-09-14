package service

import (
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"time"

	"beauty-ai/internal/dto"
	"beauty-ai/internal/skin"
)

/* ---- Small deterministic intents ----------------------------------------
 * Five questions the shop can answer from its own tables without a model:
 * tonight's plan, «объясни мой чек», «что изменилось», a cheaper twin by
 * composition, and an audit of a shelf photographed a moment ago. Each one
 * is a sentence or a list over rows, with the honest word where the rows
 * run out. */

var (
	tonightRe = regexp.MustCompile(`(?i)(что (мне )?(с)?делать (сегодня )?вечером|план на вечер|вечерний уход сегодня|что наносить вечером)`)
	receiptRe = regexp.MustCompile(`(?i)(объясни (мой )?чек|что я купил|расскажи про (мой )?чек|зачем (мне )?то, что я купил)`)
	changedRe = regexp.MustCompile(`(?i)(что (изменилось|нового) (с прошлого раза|с тех пор|у вас)|что новенького|что появилось)`)
	dupeRe    = regexp.MustCompile(`(?i)(дюп|аналог (по)?дешевле|подешевле такое же|такое же, но дешевле|замен[аи]? подешевле|дешевле по составу)`)
	auditRe   = regexp.MustCompile(`(?i)(аудит|что лишнее|чего не хватает|проверь (мою )?полку|что конфликтует|разбери (мою )?полку)`)
)

// fillerRe strips the words around a product name in a «дюп» question.
// RE2's \b is ASCII-only, so the words are matched between spaces.
var fillerRe = regexp.MustCompile(`(?i)\s(есть|ли|у|вас|для|к|на|мне|найди|подбери|хочу|нужен|нужна|нужно|что-то|такое|же|а|и|или)\s`)

// intentReply answers one of the small intents, or reports that this
// message is none of them.
func (s *Service) intentReply(ctx context.Context, userID, sessionID int64, text string, source dto.Source) (Consultation, bool) {
	t := strings.TrimSpace(text)
	switch {
	case tonightRe.MatchString(t):
		return s.tonightPlan(ctx, userID), true
	case receiptRe.MatchString(t):
		return s.explainReceipt(ctx, userID), true
	case changedRe.MatchString(t):
		return s.whatChanged(ctx, userID, sessionID), true
	case dupeRe.MatchString(t):
		return s.cheaperTwin(ctx, source, t), true
	case auditRe.MatchString(t):
		if c, ok := s.shelfAudit(ctx, sessionID, source); ok {
			return c, true
		}
	}
	return Consultation{}, false
}

func (s *Service) sourceID(ctx context.Context, source dto.Source) (int16, bool) {
	var id int16
	if err := s.store.Pool().QueryRow(ctx, `SELECT id FROM sources WHERE code = $1`, string(source)).Scan(&id); err != nil {
		if err := s.store.Pool().QueryRow(ctx, `SELECT id FROM sources WHERE status = 'live' ORDER BY id LIMIT 1`).Scan(&id); err != nil {
			return 0, false
		}
	}
	return id, true
}

// tonightPlan is the evening routine as steps, with tonight's weather notes
// where they apply — the tracker's plan read out in the chat.
func (s *Service) tonightPlan(ctx context.Context, userID int64) Consultation {
	sk := skin.New(s.store.Pool())
	r, err := sk.CurrentRoutine(ctx, userID, "evening")
	if err != nil || r == nil || len(r.Steps) == 0 {
		return Consultation{Text: "Вечернего плана у вас пока нет. Откройте бьюти-трекер — он соберёт вечерний уход из того, что есть на полке, а я потом смогу читать его здесь.",
			Options: []string{"Собери вечерний уход для моей кожи"}}
	}
	_ = sk.Annotate(ctx, r)
	var b strings.Builder
	b.WriteString("Сегодня вечером, по вашему плану:\n")
	for _, st := range r.Steps {
		if st.ProductID == 0 {
			fmt.Fprintf(&b, "%d. %s — на полке пока ничего не подобрано\n", st.StepNo, st.Kind)
			continue
		}
		fmt.Fprintf(&b, "%d. %s — %s", st.StepNo, st.Kind, st.Name)
		if st.Guide != nil && st.Guide.Amount != "" {
			fmt.Fprintf(&b, " (%s)", st.Guide.Amount)
		}
		b.WriteString("\n")
	}
	w, _ := skin.WeatherAt(ctx, skin.Location{})
	for _, tip := range skin.Tips(w, time.Now()) {
		if tip.Kind == "dry_air" || tip.Kind == "cold" || tip.Kind == "evening" {
			b.WriteString("\n" + tip.Text)
		}
	}
	if len(r.Notices) > 0 {
		b.WriteString("\n\n" + strings.Join(r.Notices, " "))
	}
	return Consultation{Text: strings.TrimSpace(b.String())}
}

// explainReceipt reads the person's last receipt and says what each line is
// for, from the cards, and which pairs on it should not meet in one go.
func (s *Service) explainReceipt(ctx context.Context, userID int64) Consultation {
	pool := s.store.Pool()
	var ref *string
	_ = pool.QueryRow(ctx, `SELECT customer_ref FROM users WHERE id = $1`, userID).Scan(&ref)
	if ref == nil || *ref == "" {
		return Consultation{Text: "Ваши чеки к профилю ещё не привязаны — назовите номер телефона на кассе, и следующий чек я уже смогу объяснить."}
	}
	var receiptID int64
	var soldAt time.Time
	if err := pool.QueryRow(ctx, `SELECT id, sold_at FROM receipts WHERE customer_ref = $1 ORDER BY sold_at DESC LIMIT 1`, *ref).Scan(&receiptID, &soldAt); err != nil {
		return Consultation{Text: "Чеков за вами пока не записано."}
	}
	rows, err := pool.Query(ctx, `
		SELECT p.name, rl.qty, COALESCE(f.summary, ''), COALESCE(f.step, ''), COALESCE(f.usage_time, ''),
		       COALESCE((SELECT array_agg(lower(el->>'inci')) FROM jsonb_array_elements(f.actives) el), '{}'::text[])
		  FROM receipt_lines rl JOIN products p ON p.id = rl.product_id LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE rl.receipt_id = $1 ORDER BY rl.id`, receiptID)
	if err != nil {
		return Consultation{Text: "Не смог прочитать чек."}
	}
	defer rows.Close()
	var b strings.Builder
	fmt.Fprintf(&b, "Ваш чек от %s:\n", soldAt.Format("02.01.2006"))
	var inci []string
	n := 0
	for rows.Next() {
		var name, summary, step, when string
		var qty int
		var act []string
		if err := rows.Scan(&name, &qty, &summary, &step, &when, &act); err != nil {
			continue
		}
		n++
		fmt.Fprintf(&b, "• %s", name)
		if qty > 1 {
			fmt.Fprintf(&b, " ×%d", qty)
		}
		if summary != "" {
			b.WriteString(" — " + strings.TrimSuffix(summary, "."))
		}
		if when == "morning" || when == "evening" {
			b.WriteString(map[string]string{"morning": " (утром)", "evening": " (вечером)"}[when])
		}
		b.WriteString("\n")
		inci = append(inci, act...)
	}
	if n == 0 {
		return Consultation{Text: "В последнем чеке нет позиций, которые я знаю."}
	}
	if pairs, err := skin.ConflictPairs(ctx, pool, inci); err == nil && len(pairs) > 0 {
		b.WriteString("\nЧто не наносить в один приём: ")
		var ps []string
		for _, p := range pairs {
			ps = append(ps, p.A+" и "+p.B)
		}
		b.WriteString(strings.Join(ps, "; ") + " — разнесите по утру и вечеру.")
	} else {
		b.WriteString("\nМежду этими средствами конфликтов по составу нет.")
	}
	return Consultation{Text: strings.TrimSpace(b.String()), Options: []string{"Как это всё сочетать по шагам?"}}
}

// whatChanged is the returning buyer's briefing: since their last chat —
// prices that fell on what they buy, new arrivals in their brands, jars
// that ran out by the estimate.
func (s *Service) whatChanged(ctx context.Context, userID, sessionID int64) Consultation {
	pool := s.store.Pool()
	var since *time.Time
	_ = pool.QueryRow(ctx, `SELECT MAX(updated_at) FROM chat_sessions WHERE user_id = $1 AND id <> $2`, userID, sessionID).Scan(&since)
	if since == nil {
		t := time.Now().AddDate(0, -1, 0)
		since = &t
	}
	var b strings.Builder
	fmt.Fprintf(&b, "С %s:\n", since.Format("02.01"))
	found := false
	// Prices that fell on what the person has bought.
	rows, err := pool.Query(ctx, `
		WITH mine AS (
		    SELECT DISTINCT rl.product_id FROM receipts r JOIN receipt_lines rl ON rl.receipt_id = r.id
		     WHERE r.customer_ref = (SELECT customer_ref FROM users WHERE id = $1)
		)
		SELECT p.name, MAX(h.price), p.price
		  FROM mine JOIN products p ON p.id = mine.product_id
		  JOIN price_history h ON h.product_id = p.id AND h.seen_at >= $2
		 WHERE p.deleted_at IS NULL AND p.stock > 0
		 GROUP BY p.id, p.name, p.price HAVING p.price < MAX(h.price)
		 ORDER BY (MAX(h.price) - p.price) DESC LIMIT 5`, userID, *since)
	if err == nil {
		for rows.Next() {
			var name string
			var was, now float64
			if err := rows.Scan(&name, &was, &now); err == nil {
				fmt.Fprintf(&b, "• подешевело: %s — %.0f → %.0f с.\n", name, was, now)
				found = true
			}
		}
		rows.Close()
	}
	rows, err = pool.Query(ctx, `
		WITH brands AS (
		    SELECT DISTINCT p.brand FROM receipts r JOIN receipt_lines rl ON rl.receipt_id = r.id JOIN products p ON p.id = rl.product_id
		     WHERE r.customer_ref = (SELECT customer_ref FROM users WHERE id = $1) AND COALESCE(p.brand, '') <> ''
		)
		SELECT DISTINCT ON (p.ext_id) p.name, p.brand, p.price FROM products p JOIN brands b ON b.brand = p.brand
		 WHERE p.listed_on >= $2::date AND p.deleted_at IS NULL AND p.stock > 0
		 ORDER BY p.ext_id, p.listed_on DESC LIMIT 5`, userID, *since)
	if err == nil {
		for rows.Next() {
			var name, brand string
			var price float64
			if err := rows.Scan(&name, &brand, &price); err == nil {
				fmt.Fprintf(&b, "• новое у %s: %s — %.0f с.\n", brand, name, price)
				found = true
			}
		}
		rows.Close()
	}
	rows, err = pool.Query(ctx, `
		SELECT p.name, lc.ends_on FROM product_lifecycles lc JOIN products p ON p.id = lc.product_id
		 WHERE lc.user_id = $1 AND lc.status IN ('ending', 'expired') AND lc.answer IS NULL ORDER BY lc.ends_on LIMIT 4`, userID)
	if err == nil {
		for rows.Next() {
			var name string
			var ends time.Time
			if err := rows.Scan(&name, &ends); err == nil {
				fmt.Fprintf(&b, "• по расчёту заканчивается: %s (около %s)\n", name, ends.Format("02.01"))
				found = true
			}
		}
		rows.Close()
	}
	if !found {
		return Consultation{Text: "С прошлого раза ничего важного для вас не изменилось: цены на ваши средства те же, новинок в ваших марках нет, ничего не заканчивается."}
	}
	return Consultation{Text: strings.TrimSpace(b.String()), Options: []string{"Собери то, что заканчивается"}}
}

// cheaperTwin finds the product named in the message and a cheaper
// neighbour of the same step sharing its actives. «Похоже по составу» is
// the claim; «то же самое» is never said.
func (s *Service) cheaperTwin(ctx context.Context, source dto.Source, text string) Consultation {
	sourceID, ok := s.sourceID(ctx, source)
	if !ok {
		return Consultation{Text: "Не вижу, с каким магазином работать."}
	}
	sk := skin.New(s.store.Pool())
	q := dupeRe.ReplaceAllString(text, " ")
	// RE2's \b is ASCII-only, so the filler words are matched between spaces.
	q = " " + strings.Trim(q, "?!. ") + " "
	for i := 0; i < 2; i++ {
		q = fillerRe.ReplaceAllString(q, " ")
	}
	q = strings.TrimSpace(regexp.MustCompile(`\s+`).ReplaceAllString(q, " "))
	if len([]rune(q)) < 3 {
		return Consultation{Text: "Назовите средство, к которому ищете аналог подешевле — марку и название, как на упаковке."}
	}
	hits, err := sk.SearchProducts(ctx, sourceID, q, 3)
	if err != nil || len(hits) == 0 {
		return Consultation{Text: fmt.Sprintf("«%s» на полке не нашёл — назовите марку и название точнее.", q)}
	}
	h := hits[0]
	alt, ok := sk.CheaperTwin(ctx, sourceID, h.ID, h.Price)
	if !ok {
		return Consultation{Text: fmt.Sprintf("К «%s» (%.0f с.) аналога дешевле с теми же активами в наличии нет. Могу подобрать другое средство того же шага под вашу кожу.", h.Name, h.Price),
			Options: []string{"Подбери другое средство того же шага"}}
	}
	return Consultation{
		Text: fmt.Sprintf("Похоже по составу на «%s» (%.0f с.): %s — %.0f с., общие активы: %s. Это не то же самое средство: концентрации и база отличаются, и обещаний бренда я не переношу.",
			h.Name, h.Price, alt.Name, alt.Price, strings.Join(alt.Shared, ", ")),
		Options: []string{"Беру " + alt.Name, "Сравни их по сочетаемости"},
	}
}

// shelfAudit reads the shelf photographed a moment ago: which core steps it
// covers, which are doubled, and which pairs clash.
func (s *Service) shelfAudit(ctx context.Context, sessionID int64, source dto.Source) (Consultation, bool) {
	photo, _ := s.recentPhoto(ctx, sessionID)
	if photo == nil || len(photo.ExactIDs) < 2 {
		return Consultation{}, false
	}
	sourceID, ok := s.sourceID(ctx, source)
	if !ok {
		return Consultation{}, false
	}
	pool := s.store.Pool()
	rows, err := pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(f.step, ''), COALESCE(f.is_decorative, false)
		  FROM products p LEFT JOIN product_profiles f ON f.ext_id = p.ext_id WHERE p.id = ANY($1)`, photo.ExactIDs)
	if err != nil {
		return Consultation{}, false
	}
	byStep := map[string][]string{}
	for rows.Next() {
		var id int64
		var name, step string
		var deco bool
		if err := rows.Scan(&id, &name, &step, &deco); err == nil && !deco && step != "" && step != "none" {
			byStep[step] = append(byStep[step], name)
		}
	}
	rows.Close()
	core := []string{"cleanse", "tone", "serum", "moisturize", "spf"}
	ru := map[string]string{"cleanse": "очищение", "tone": "тонизирование", "serum": "актив/сыворотка", "moisturize": "увлажнение", "spf": "защита от солнца"}
	var missing, doubled []string
	for _, st := range core {
		switch n := len(byStep[st]); {
		case n == 0:
			missing = append(missing, ru[st])
		case n > 1:
			doubled = append(doubled, ru[st]+" ("+strings.Join(byStep[st], ", ")+")")
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "На полке узнал %d средств.\n", len(photo.ExactIDs))
	if len(missing) > 0 {
		b.WriteString("Не хватает: " + strings.Join(missing, ", ") + ".\n")
	}
	if len(doubled) > 0 {
		b.WriteString("Дублируется: " + strings.Join(doubled, "; ") + " — на один шаг хватит одного.\n")
	}
	if res, err := skin.New(pool).Compat(ctx, sourceID, photo.ExactIDs, nil); err == nil {
		if len(res.Conflicts) > 0 {
			var ps []string
			for _, c := range res.Conflicts {
				ps = append(ps, c.A+" × "+c.B)
			}
			sort.Strings(ps)
			b.WriteString("Конфликтует: " + strings.Join(ps, "; ") + " — разнесите по утру и вечеру.\n")
		} else {
			b.WriteString("Конфликтов по составу между ними нет.\n")
		}
	}
	if len(missing) == 0 && len(doubled) == 0 {
		b.WriteString("Базовые шаги закрыты, лишнего нет.")
	}
	opts := []string{}
	if len(missing) > 0 {
		opts = append(opts, "Подбери то, чего не хватает")
	}
	return Consultation{Text: strings.TrimSpace(b.String()), Options: opts}, true
}
