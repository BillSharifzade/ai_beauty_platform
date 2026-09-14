package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
	"github.com/shopspring/decimal"

	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/profile"
)

// Answering a face-care position from the cards.
//
// The name search that answers every other position cannot answer these.
// «Тоник» is one letter from «тонирующий», «сыворотка для лица» is most of
// «сыворотка для волос», and «крем для лица» is printed on the box of a CC
// cream; ranked by name similarity and then picked by price, a routine came
// back with a foundation for its tonic step and a hair serum for its serum.
// The shop's own kind was never consulted, and neither was the description.
//
// A card says what step a product is, which skin it is made for and what it
// addresses. The position says which step it wants, which skin the buyer has
// and what bothers them. The match is the overlap, and it is computed in SQL
// so the shelf is ordered before the price ever looks at it.

// profileCandidates answers one care position with the shelf ordered by fit,
// and the index of the product the fit chooses — or -1 when the cards have
// nothing for it, in which case the ordinary search takes the position.
//
// The chosen index is the same rule the rest of the file uses inside a tier:
// among the best-fitting products, the one whose price sits nearest their
// average. The best tier is decided by the card; the price only breaks ties.
func (s *Service) profileCandidates(
	ctx context.Context,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	ask profile.Ask,
	limit int32,
) ([]sqlc.PriceCandidatesRow, int, error) {
	return CardCandidates(ctx, s.store.Pool(), source, excludeRx, item, ask, s.queryVector(ctx, item, ask), limit)
}

// queryVector embeds a position in the shape of a card, buyer's words
// included, so the cards can be ranked by meaning. Nil when no model is
// configured or the call failed; the fit alone orders the shelf then.
//
// Cached by text: the approval resolves the same positions the proposal
// did, and an embedding call per position per turn is a second of latency
// spent asking the same question.
func (s *Service) queryVector(ctx context.Context, item dto.SearchItem, ask profile.Ask) []float32 {
	if s.retriever == nil {
		return nil
	}
	text := profile.QueryText(ask, item.SkinType, item.Concerns, item.Need)
	if text == "" {
		return nil
	}
	s.embedMu.Lock()
	vec, ok := s.embedCache[text]
	s.embedMu.Unlock()
	if ok {
		return vec
	}
	vec = s.retriever.EmbedText(ctx, text)
	if vec == nil {
		return nil
	}
	s.embedMu.Lock()
	if s.embedCache == nil || len(s.embedCache) > embedCacheSize {
		s.embedCache = make(map[string][]float32, 256)
	}
	s.embedCache[text] = vec
	s.embedMu.Unlock()
	return vec
}

// embedCacheSize bounds the query-vector cache; past it the map is simply
// started again, which is what a cache of one day's positions can afford.
const embedCacheSize = 4096

// CardCandidates is the card query itself, over a pool: exported so the
// evals can put the same question to the same query without a Service.
//
// The fit — skin, concerns, kind, confidence — is the integer the tiers are
// read off; within a tier the query vector orders by meaning when there is
// one, and the price is the last word. With a vector the pick is the first
// row: the best tier's closest card to what the buyer said. Without one it
// is the middle of the best tier's prices, as before.
func CardCandidates(
	ctx context.Context,
	pool *pgxpool.Pool,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	ask profile.Ask,
	vec []float32,
	limit int32,
) ([]sqlc.PriceCandidatesRow, int, error) {
	var qv any
	if len(vec) > 0 {
		qv = pgvector.NewVector(vec)
	}
	kinds := ask.Kinds
	if kinds == nil {
		kinds = []string{}
	}
	concerns := item.Concerns
	if concerns == nil {
		concerns = []string{}
	}
	avoid := make([]string, 0, len(item.Avoid))
	for _, a := range item.Avoid {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			avoid = append(avoid, a)
		}
	}

	rows, err := pool.Query(ctx, `
		SELECT p.id, p.ext_id, p.name,
		       (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
		       p.price AS list_price,
		       COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
		       md.ends_on AS discount_until,
		       p.stock, p.is_rx,
		       p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf,
		       p.fragrance_family,
		       -- The fit, as an integer the tiers are read off.
		       --
		       --   skin: made for this skin 3, made for any 1, made for another
		       --         skin -1 — a mismatch is worse than an unknown, for the
		       --         reason the fragrance rank makes the same distinction;
		       --   concerns: two per stated concern the card addresses;
		       --   kind: the exact kind asked for («пенка», not «гель») 2, a
		       --         kind that starts the same way 1;
		       --   confidence: a card read off a real description 1, a card the
		       --         text did not support -2.
		       (CASE WHEN $4::text = '' THEN 1
		             WHEN cardinality(f.skin_types) = 0 THEN 1
		             WHEN $4 = ANY(f.skin_types) THEN 3
		             ELSE -1 END)
		       + 2 * (SELECT count(*) FROM unnest(f.concerns) c WHERE c = ANY($5::text[]))
		       + (CASE WHEN cardinality($6::text[]) = 0 THEN 0
		               WHEN f.kind = $6[1] THEN 2
		               WHEN f.kind = ANY($6::text[]) THEN 1
		               ELSE 0 END)
		       + (CASE WHEN f.confidence >= 0.6 THEN 1 WHEN f.confidence < 0.3 THEN -2 ELSE 0 END) AS fit,
		       CASE WHEN $10::vector IS NULL OR f.embedding IS NULL THEN 0
		            ELSE 1 - (f.embedding <=> $10::vector) END AS sim
		  FROM products p
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		  LEFT JOIN product_markdowns md ON md.product_id = p.id
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		   AND (NOT $2::bool OR NOT p.is_rx)
		   AND f.step = $3
		   AND (f.area = $7 OR f.area = 'any' OR $7 = ''
		        OR ($7 = 'hair' AND f.area = 'scalp'))
		   -- The decorative half of the shelf answers makeup steps and only
		   -- those: a foundation with SPF is not the SPF step, a serum is not
		   -- the tone step.
		   AND f.is_decorative = $11::bool
		   -- What the buyer asked to keep out, by the card's actives and by the
		   -- name on the box.
		   AND NOT EXISTS (
		       SELECT 1 FROM unnest($8::text[]) a
		        WHERE lower(p.name) LIKE '%' || a || '%'
		           OR EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) el
		                       WHERE lower(el->>'inci') LIKE '%' || a || '%'
		                          OR lower(el->>'ru') LIKE '%' || a || '%'))
		 ORDER BY fit DESC, sim DESC, p.stock > 0 DESC,
		          (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)
		 LIMIT $9`,
		source, excludeRx, ask.Step, item.SkinType, concerns, kinds, ask.Area, avoid, limit, qv,
		profile.IsMakeup(ask.Step))
	if err != nil {
		return nil, -1, fmt.Errorf("card candidates: %w", err)
	}
	defer rows.Close()

	var out []sqlc.PriceCandidatesRow
	var fits []int64
	for rows.Next() {
		var r sqlc.PriceCandidatesRow
		var fit int64
		var sim float64
		if err := rows.Scan(&r.ID, &r.ExtID, &r.Name, &r.Price, &r.ListPrice, &r.DiscountPct,
			&r.DiscountUntil, &r.Stock, &r.IsRx, &r.ImageUrl, &r.ImageAlt, &r.Brand,
			&r.VolumeMl, &r.Actives, &r.Spf, &r.FragranceFamily, &fit, &sim); err != nil {
			return nil, -1, err
		}
		// A card match is the specific one: the shop's own reading of what the
		// product is, which is what by_name has always meant to the callers.
		r.ByName = true
		out = append(out, r)
		fits = append(fits, fit)
	}
	if err := rows.Err(); err != nil {
		return nil, -1, err
	}
	if len(out) == 0 {
		return nil, -1, nil
	}

	// The best tier; its closest card by meaning when there is a vector,
	// the middle of its prices when there is not.
	if qv != nil {
		return out, 0, nil
	}
	tier := 0
	for tier < len(fits) && fits[tier] == fits[0] {
		tier++
	}
	return out, nearestToAverage(out[:tier]), nil
}

// semanticCandidates answers a kind the step tables do not know — «сыворотка
// для ресниц», «мист для тела с блёстками», «набор в дорогу» — from the
// cards by meaning, grounded by words: a card must share a word of the
// request in its text or its kind, and rank by how close its text sits to
// the position, buyer's words included. Nothing is answered by meaning
// alone: a card about a different kind of thing that happens to sound
// alike is exactly the substitution the shop must not make.
func (s *Service) semanticCandidates(
	ctx context.Context,
	source int16,
	excludeRx bool,
	item dto.SearchItem,
	limit int32,
) ([]sqlc.PriceCandidatesRow, error) {
	ask := profile.Read(item.Query)
	if ask.Kind == "" {
		ask.Kind = strings.ToLower(strings.TrimSpace(item.Query))
	}
	vec := s.queryVector(ctx, item, ask)
	if vec == nil {
		return nil, nil
	}
	avoid := make([]string, 0, len(item.Avoid))
	for _, a := range item.Avoid {
		if a = strings.ToLower(strings.TrimSpace(a)); a != "" {
			avoid = append(avoid, a)
		}
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, p.ext_id, p.name,
		       (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)::numeric(12,2) AS price,
		       p.price AS list_price,
		       COALESCE(md.discount_pct, 0)::smallint AS discount_pct,
		       md.ends_on AS discount_until,
		       p.stock, p.is_rx,
		       p.image_url, p.image_alt, p.brand, p.volume_ml, p.actives, p.spf,
		       p.fragrance_family
		  FROM products p
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		  LEFT JOIN product_markdowns md ON md.product_id = p.id
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND p.stock > 0
		   AND (NOT $2::bool OR NOT p.is_rx)
		   AND f.embedding IS NOT NULL
		   AND (f.card_tsv @@ plainto_tsquery('russian', $3)
		        OR word_similarity($3, f.kind) >= 0.5)
		   AND (1 - (f.embedding <=> $4::vector)) >= 0.4
		   AND NOT EXISTS (
		       SELECT 1 FROM unnest($5::text[]) a
		        WHERE lower(p.name) LIKE '%' || a || '%'
		           OR EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) el
		                       WHERE lower(el->>'inci') LIKE '%' || a || '%'
		                          OR lower(el->>'ru') LIKE '%' || a || '%'))
		 ORDER BY f.embedding <=> $4::vector,
		          (p.price * (100 - COALESCE(md.discount_pct, 0)::numeric) / 100)
		 LIMIT $6`,
		source, excludeRx, item.Query, pgvector.NewVector(vec), avoid, limit)
	if err != nil {
		return nil, fmt.Errorf("semantic candidates: %w", err)
	}
	defer rows.Close()
	var out []sqlc.PriceCandidatesRow
	for rows.Next() {
		var r sqlc.PriceCandidatesRow
		if err := rows.Scan(&r.ID, &r.ExtID, &r.Name, &r.Price, &r.ListPrice, &r.DiscountPct,
			&r.DiscountUntil, &r.Stock, &r.IsRx, &r.ImageUrl, &r.ImageAlt, &r.Brand,
			&r.VolumeMl, &r.Actives, &r.Spf, &r.FragranceFamily); err != nil {
			return nil, err
		}
		r.ByName = true
		out = append(out, r)
	}
	return out, rows.Err()
}

// nearestToAverage is pickByAveragePrice's rule as an index.
func nearestToAverage(rows []sqlc.PriceCandidatesRow) int {
	if len(rows) == 0 {
		return -1
	}
	total := decimal.Zero
	for _, r := range rows {
		total = total.Add(r.Price)
	}
	average := total.Div(decimal.NewFromInt(int64(len(rows))))
	best := 0
	bestDistance := rows[0].Price.Sub(average).Abs()
	for i := 1; i < len(rows); i++ {
		if d := rows[i].Price.Sub(average).Abs(); d.LessThan(bestDistance) {
			best, bestDistance = i, d
		}
	}
	return best
}

// namesProduct reports whether a position names a maker or a product rather
// than a kind: a brand the planner read out, or Latin letters and digits in
// the query — «dr althea 345», «anua тонер». Those are the positions the
// name search exists for; a kind on its own has no name to be similar to.
func namesProduct(item dto.SearchItem) bool {
	if strings.TrimSpace(item.Brand) != "" {
		return true
	}
	for _, r := range item.Query {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			return true
		}
	}
	return false
}
