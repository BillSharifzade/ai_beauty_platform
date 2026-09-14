package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/llm"
	"beauty-ai/internal/skin"
)

// The month in words, over the numbers and nothing else.
//
// The progress screen shows what the diary says; this is the paragraph
// under it, written by the light model from the same figures with the
// instruction to name numbers and dates and to say «мало данных» where the
// figures are thin. Cached per day so the same screen reads the same twice.

const narrativePrompt = `Ты пишешь короткий итог ухода за кожей для человека по его собственным записям — 3–4 фразы по-русски, на «вы», тепло, но без обещаний и без диагнозов.

Правила:
- Только по числам ниже. Каждое утверждение об изменении — с числом или направлением из данных («раздражение снизилось с 3,4 до 2,1 за 18 записей»).
- Где записей меньше трёх с любой стороны — скажи, что данных пока мало, и предложи записывать чаще. Не додумывай.
- Одна фраза о дисциплине: доля выполненных шагов и серия, если они есть.
- Ничего не советуй покупать. Не упоминай, что ты модель.`

// ProgressNarrative is the paragraph for today, written once.
func (s *Service) ProgressNarrative(ctx context.Context, userID int64) (string, *skin.Progress, error) {
	p, err := skin.New(s.store.Pool()).Progress(ctx, userID)
	if err != nil {
		return "", nil, err
	}
	var cached string
	if err := s.store.Pool().QueryRow(ctx, `SELECT text FROM progress_narratives WHERE user_id = $1 AND day = CURRENT_DATE`, userID).Scan(&cached); err == nil && cached != "" {
		return cached, p, nil
	}
	if s.light == nil || !s.light.Enabled() || p.Entries == 0 {
		return "", p, nil
	}

	var b strings.Builder
	if p.Since != "" {
		fmt.Fprintf(&b, "Текущий %s начат %s, прошло %d дней.\n", p.SinceWhat, p.Since, p.Days)
	} else {
		fmt.Fprintf(&b, "Плана ухода пока нет; окно — последние %d дней.\n", p.Days)
	}
	fmt.Fprintf(&b, "Записей в дневнике за это время: %d.\n", p.Entries)
	for _, a := range p.Axes {
		better := "выше — лучше"
		if a.LowerIsBetter {
			better = "ниже — лучше"
		}
		fmt.Fprintf(&b, "%s (%s): до %.1f по %d записям, после %.1f по %d записям, изменение %+.1f, вывод: %s.\n",
			a.Label, better, a.Before, a.BeforeN, a.After, a.AfterN, a.Delta, map[string]string{
				"improved": "улучшилось", "worsened": "ухудшилось", "same": "без изменений", "unknown": "мало данных"}[a.Direction])
	}
	fmt.Fprintf(&b, "Выполнено шагов ухода: %d из %d (%.0f%%). Серия дней подряд: %d. Средств в плане: %d, закончилось за период: %d.\n",
		p.Checks, p.CheckSlots, p.Adherence*100, p.Streak, p.Products, p.Finished)

	var reply struct {
		Text string `json:"text"`
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := s.light.Complete(cctx, []llm.Message{
		{Role: llm.RoleSystem, Content: narrativePrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, "progress_narrative", map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"text": map[string]any{"type": "string"}},
		"required":             []string{"text"},
		"additionalProperties": false,
	}, &reply); err != nil {
		s.log.Warn("progress narrative", zap.Error(err))
		return "", p, nil
	}
	text := strings.TrimSpace(reply.Text)
	if text != "" {
		_, _ = s.store.Pool().Exec(ctx, `
			INSERT INTO progress_narratives (user_id, day, text) VALUES ($1, CURRENT_DATE, $2)
			ON CONFLICT (user_id, day) DO UPDATE SET text = $2`, userID, text)
	}
	return text, p, nil
}
