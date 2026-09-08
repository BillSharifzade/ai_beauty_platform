package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/llm"
	"beauty-ai/internal/retrieve"
)

/*
 * The spellings buyers use for the shop's brands.
 *
 * Written once per brand by the light model, kept in brand_aliases, read by
 * the retriever beside the catalogue's own spelling. Runs at start-up for
 * whatever brands have no spellings yet, so a freshly loaded catalogue is
 * answerable in Cyrillic after the first minute and a re-run costs nothing.
 */

const brandAliasPrompt = `Ты знаешь косметические и бытовые бренды, которые продают в магазинах СНГ.
Для каждого бренда из списка напиши, как его пишут русскоязычные покупатели в чате:
- кириллицей, как произносят (Vivienne Sabo → «вивьен сабо», «вивиен сабо»; Round Lab → «раунд лаб»);
- частые опечатки и сокращения латиницей (vivene sabo, viviene sabo);
- если бренд уже по-русски — латиницей, как его набирают на английской раскладке.
От одного до четырёх вариантов, строчными буквами, без пояснений и без самого исходного написания.
Не придумывай брендов, которых нет в списке, и сохраняй индексы.`

type brandAliasReply struct {
	Items []struct {
		Index   int      `json:"index"`
		Aliases []string `json:"aliases"`
	} `json:"items"`
}

func brandAliasSchema() any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"items": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":   map[string]any{"type": "integer"},
						"aliases": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
					},
					"required":             []string{"index", "aliases"},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"items"},
		"additionalProperties": false,
	}
}

// ensureBrandAliases writes spellings for every brand that has none.
func (s *Service) ensureBrandAliases(ctx context.Context) {
	if s.light == nil || !s.light.Enabled() {
		return
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT DISTINCT p.brand
		  FROM products p
		 WHERE p.deleted_at IS NULL AND p.brand IS NOT NULL AND length(p.brand) >= 2
		   AND NOT EXISTS (SELECT 1 FROM brand_aliases a WHERE lower(a.brand) = lower(p.brand))
		 ORDER BY p.brand`)
	if err != nil {
		s.log.Warn("brand aliases: list", zap.Error(err))
		return
	}
	var brands []string
	for rows.Next() {
		var b string
		if err := rows.Scan(&b); err == nil {
			brands = append(brands, b)
		}
	}
	rows.Close()
	if len(brands) == 0 {
		return
	}

	const batch = 40
	written := 0
	started := time.Now()
	for i := 0; i < len(brands); i += batch {
		if ctx.Err() != nil {
			return
		}
		chunk := brands[i:min(i+batch, len(brands))]
		n, err := s.writeBrandAliases(ctx, chunk)
		if err != nil {
			s.log.Warn("brand aliases: batch", zap.Error(err))
			continue
		}
		written += n
	}
	retrieve.Invalidate()
	s.log.Info("brand aliases written",
		zap.Int("brands", len(brands)), zap.Int("aliases", written),
		zap.Duration("took", time.Since(started)))
}

func (s *Service) writeBrandAliases(ctx context.Context, brands []string) (int, error) {
	var list strings.Builder
	for i, b := range brands {
		fmt.Fprintf(&list, "%d. %s\n", i, b)
	}
	var reply brandAliasReply
	if err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: brandAliasPrompt},
		{Role: llm.RoleUser, Content: list.String()},
	}, "brand_aliases", brandAliasSchema(), &reply); err != nil {
		return 0, err
	}

	written := 0
	for _, it := range reply.Items {
		if it.Index < 0 || it.Index >= len(brands) {
			continue
		}
		brand := brands[it.Index]
		seen := map[string]bool{}
		for _, a := range it.Aliases {
			a = strings.ToLower(strings.TrimSpace(a))
			if a == "" || seen[a] || strings.EqualFold(a, brand) || len([]rune(a)) > 60 {
				continue
			}
			seen[a] = true
			if _, err := s.store.Pool().Exec(ctx, `
				INSERT INTO brand_aliases (brand, alias) VALUES ($1, $2)
				ON CONFLICT DO NOTHING`, brand, a); err == nil {
				written++
			}
		}
		// A brand the model had nothing to say about still gets a row, so it
		// is not asked about at every start.
		if len(seen) == 0 {
			_, _ = s.store.Pool().Exec(ctx, `
				INSERT INTO brand_aliases (brand, alias) VALUES ($1, lower($1))
				ON CONFLICT DO NOTHING`, brand)
		}
	}
	return written, nil
}
