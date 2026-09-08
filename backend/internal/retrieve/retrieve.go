// Package retrieve finds products in a shop's catalogue the way a buyer
// asks for them.
//
// One question, four readings of it, fused by rank:
//
//   - the brand, by trigram similarity over the shop's own brand list, in
//     the buyer's spelling and in a Latin transliteration of it;
//   - the name, by trigram similarity, so «dr althea 345» and a misspelt
//     «раунд лаб» both land;
//   - the words, by Russian full-text search over name, kind and actives,
//     which is what turns «сыворотки» into «сыворотка» and «ниацинамид» into
//     the products that carry it;
//   - the meaning, by embedding distance, when a model is configured.
//
// The lists are merged with reciprocal-rank fusion, so a product that three
// readings agree on outranks one that a single reading loved, and a brand
// the buyer named pulls its products to the front. Nothing here talks to a
// language model except the optional embedding call, and nothing here
// invents: every hit is a row of products.
package retrieve

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
)

// Embedder turns one text into the same vectors the catalogue was embedded with.
type Embedder func(ctx context.Context, text string) ([]float32, error)

type Retriever struct {
	pool  *pgxpool.Pool
	embed Embedder
}

func New(pool *pgxpool.Pool, embed Embedder) *Retriever {
	return &Retriever{pool: pool, embed: embed}
}

// Query is what the buyer said, plus anything a photograph or a form
// already read for us.
type Query struct {
	Text string
	// A brand read off a label; matched fuzzily against the shop's spelling.
	Brand string
	// A kind read off a label («сыворотка»); matched against product_type.
	Type string
	// Actives read off a label, by Russian or INCI name.
	Actives []string
	Limit   int
	// Only what can be sold today.
	InStockOnly bool
	// The least name similarity worth reporting; zero means the default,
	// which is loose enough for a consultation. The planner asks for more,
	// because a name hit there replaces a search by kind.
	MinName float64
}

// BrandHit is a brand the query named, in the shop's spelling.
type BrandHit struct {
	Name     string  `json:"name"`
	Products int     `json:"products"`
	InStock  int     `json:"in_stock"`
	Score    float64 `json:"-"`
	// The words in the query the brand was read from, for the caller to drop
	// from the rest of the search.
	Matched string `json:"-"`
}

// Hit is one product and why it is here.
type Hit struct {
	ID       int64
	ExtID    string
	Name     string
	Brand    string
	Type     string
	Price    float64
	Stock    int32
	ImageURL string
	Score    float64
	// Which readings found it: «по бренду», «по названию», «по словам»,
	// «по смыслу». Handed to the consultant's fact sheet as matched_by.
	Why []string
}

type Result struct {
	Brand *BrandHit
	Hits  []Hit
}

const (
	listDepth     = 30
	rrfK          = 20.0
	vectorFloor   = 0.32
	nameThreshold = 0.45
)

// EmbedText is the query's vector, or nil when no model is configured or
// the call failed. Callers that order by meaning fall back to price.
func (r *Retriever) EmbedText(ctx context.Context, text string) []float32 {
	if r.embed == nil || strings.TrimSpace(text) == "" {
		return nil
	}
	vec, err := r.embed(ctx, text)
	if err != nil || len(vec) == 0 {
		return nil
	}
	return vec
}

/* ---- The search ------------------------------------------------------- */

type scored struct {
	id    int64
	score float64
	why   map[string]bool
}

// Find answers a query with ranked products.
func (r *Retriever) Find(ctx context.Context, sourceID int16, q Query) (*Result, error) {
	res := &Result{}
	limit := q.Limit
	if limit <= 0 {
		limit = 8
	}

	norm := Normalize(q.Text)
	if q.Brand != "" {
		norm = strings.TrimSpace(Normalize(q.Brand) + " " + norm)
	}
	if q.Type != "" {
		norm = strings.TrimSpace(norm + " " + Normalize(q.Type))
	}
	for _, a := range q.Actives {
		norm = strings.TrimSpace(norm + " " + Normalize(a))
	}
	// The searchable part of the sentence: «мне нужен vivene sabo» is
	// searched as «vivene sabo». Similarity over the whole sentence would be
	// diluted by the words every sentence has.
	clean := strings.Join(Words(norm), " ")
	if clean == "" {
		return res, nil
	}
	lat := Translit(clean)

	brand, err := r.DetectBrand(ctx, sourceID, clean)
	if err != nil {
		return nil, err
	}
	res.Brand = brand

	// The rest of the sentence, once the brand's own words are taken out:
	// what kind of thing, which active, which line.
	rest := clean
	if brand != nil && brand.Matched != "" {
		for _, w := range strings.Fields(brand.Matched) {
			rest = strings.ReplaceAll(" "+rest+" ", " "+w+" ", " ")
		}
		rest = strings.TrimSpace(rest)
	}
	restWords := Words(rest)

	acc := map[int64]*scored{}
	add := func(list []int64, weight float64, why string) {
		for rank, id := range list {
			s := acc[id]
			if s == nil {
				s = &scored{id: id, why: map[string]bool{}}
				acc[id] = s
			}
			s.score += weight / (rrfK + float64(rank+1))
			s.why[why] = true
		}
	}

	// 1. By name, in both spellings.
	minName := q.MinName
	if minName <= 0 {
		minName = nameThreshold
	}
	names, err := r.byName(ctx, sourceID, clean, lat, q.InStockOnly, minName)
	if err != nil {
		return nil, err
	}
	add(names, 1.0, "по названию")

	// 2. By words, over name, kind and actives.
	if words := Words(norm); len(words) > 0 {
		full, err := r.byWords(ctx, sourceID, words, q.InStockOnly)
		if err != nil {
			return nil, err
		}
		add(full, 0.9, "по словам")
	}

	// 3. By brand: everything the brand has, the asked kind first.
	if brand != nil {
		list, err := r.byBrand(ctx, sourceID, brand.Name, restWords, q.InStockOnly)
		if err != nil {
			return nil, err
		}
		add(list, 1.1, "по бренду")
	}

	// 4. By meaning, when a model is there to read it.
	if r.embed != nil {
		if vec, err := r.embed(ctx, q.Text); err == nil && len(vec) > 0 {
			near, err := r.byVector(ctx, sourceID, vec, q.InStockOnly)
			if err != nil {
				return nil, err
			}
			add(near, 0.8, "по смыслу")
		}
	}

	if len(acc) == 0 {
		return res, nil
	}

	ids := make([]int64, 0, len(acc))
	for id := range acc {
		ids = append(ids, id)
	}
	details, err := r.details(ctx, ids)
	if err != nil {
		return nil, err
	}

	hits := make([]Hit, 0, len(acc))
	for id, s := range acc {
		d, ok := details[id]
		if !ok {
			continue
		}
		score := s.score
		// A named brand is a filter in all but name: products of another
		// brand may stay, but only far behind.
		if brand != nil {
			if strings.EqualFold(d.Brand, brand.Name) {
				score *= 1.6
			} else {
				score *= 0.5
			}
		}
		if d.Stock > 0 {
			score += 0.004
		}
		d.Score = score
		for why := range s.why {
			d.Why = append(d.Why, why)
		}
		sort.Strings(d.Why)
		hits = append(hits, d)
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Score != hits[j].Score {
			return hits[i].Score > hits[j].Score
		}
		return hits[i].ID < hits[j].ID
	})
	if len(hits) > limit {
		hits = hits[:limit]
	}
	res.Hits = hits
	return res, nil
}

func (r *Retriever) byName(ctx context.Context, sourceID int16, clean, lat string, inStock bool, min float64) ([]int64, error) {
	// The query as a needle in the name, in both scripts. Never the name as a
	// needle in the query: a short name («Anua тонер») sits inside many
	// sentences that are not about it.
	rows, err := r.pool.Query(ctx, `
		SELECT id
		  FROM (
		    SELECT id,
		           GREATEST(word_similarity($2, name), word_similarity($3, name)) AS s
		      FROM products
		     WHERE source = $1 AND deleted_at IS NULL
		       AND (NOT $4::bool OR stock > 0)
		  ) t
		 WHERE s >= $6
		 ORDER BY s DESC
		 LIMIT $5`, sourceID, clean, lat, inStock, listDepth, min)
	if err != nil {
		return nil, fmt.Errorf("by name: %w", err)
	}
	defer rows.Close()
	return scanIDs(rows)
}

func (r *Retriever) byWords(ctx context.Context, sourceID int16, words []string, inStock bool) ([]int64, error) {
	// OR of the words: a question with one misspelt word still finds the
	// products the other words name. Ranking rewards the rows more words hit.
	parts := make([]string, 0, len(words))
	for _, w := range words {
		w = strings.NewReplacer("'", "", "&", " ", "|", " ", "!", " ", "(", " ", ")", " ", ":", " ", "*", " ").Replace(w)
		w = strings.TrimSpace(w)
		if w == "" {
			continue
		}
		parts = append(parts, "'"+w+"'")
	}
	if len(parts) == 0 {
		return nil, nil
	}
	tsq := strings.Join(parts, " | ")

	rows, err := r.pool.Query(ctx, `
		SELECT id
		  FROM products,
		       to_tsquery('russian', $2) AS q
		 WHERE source = $1 AND deleted_at IS NULL
		   AND (NOT $3::bool OR stock > 0)
		   AND to_tsvector('russian', search_text) @@ q
		 ORDER BY ts_rank_cd(to_tsvector('russian', search_text), q) DESC, stock > 0 DESC, price
		 LIMIT $4`, sourceID, tsq, inStock, listDepth)
	if err != nil {
		return nil, fmt.Errorf("by words: %w", err)
	}
	defer rows.Close()
	return scanIDs(rows)
}

func (r *Retriever) byBrand(ctx context.Context, sourceID int16, brand string, restWords []string, inStock bool) ([]int64, error) {
	// The asked kind first: «vivienne sabo сыворотка» is the brand's serums,
	// then the rest of the brand by availability.
	rest := strings.Join(restWords, " ")
	rows, err := r.pool.Query(ctx, `
		SELECT id
		  FROM products
		 WHERE source = $1 AND deleted_at IS NULL
		   AND lower(brand) = lower($2)
		   AND (NOT $4::bool OR stock > 0)
		 ORDER BY
		   CASE WHEN $3 = '' THEN 0
		        ELSE GREATEST(word_similarity($3, lower(product_type)), word_similarity($3, lower(name))) END DESC,
		   stock > 0 DESC,
		   price
		 LIMIT $5`, sourceID, brand, rest, inStock, listDepth)
	if err != nil {
		return nil, fmt.Errorf("by brand: %w", err)
	}
	defer rows.Close()
	return scanIDs(rows)
}

func (r *Retriever) byVector(ctx context.Context, sourceID int16, vec []float32, inStock bool) ([]int64, error) {
	v := pgvector.NewVector(vec)
	rows, err := r.pool.Query(ctx, `
		SELECT id
		  FROM products
		 WHERE source = $1 AND deleted_at IS NULL AND embedding IS NOT NULL
		   AND (NOT $3::bool OR stock > 0)
		   AND (1 - (embedding <=> $2)) >= $4
		 ORDER BY embedding <=> $2
		 LIMIT $5`, sourceID, v, inStock, vectorFloor, listDepth)
	if err != nil {
		return nil, fmt.Errorf("by vector: %w", err)
	}
	defer rows.Close()
	return scanIDs(rows)
}

func (r *Retriever) details(ctx context.Context, ids []int64) (map[int64]Hit, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, ext_id, name, COALESCE(brand, ''), COALESCE(product_type, ''),
		       price::float8, stock, COALESCE(image_url, '')
		  FROM products
		 WHERE id = ANY($1::bigint[])`, ids)
	if err != nil {
		return nil, fmt.Errorf("details: %w", err)
	}
	defer rows.Close()
	out := make(map[int64]Hit, len(ids))
	for rows.Next() {
		var h Hit
		if err := rows.Scan(&h.ID, &h.ExtID, &h.Name, &h.Brand, &h.Type, &h.Price, &h.Stock, &h.ImageURL); err != nil {
			return nil, err
		}
		out[h.ID] = h
	}
	return out, rows.Err()
}

func scanIDs(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
}) ([]int64, error) {
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

/* ---- Kinds ------------------------------------------------------------- */

// SameKind reports whether two product kinds name the same thing, allowing
// for number and phrasing: «сыворотка», «сыворотки» and «сыворотка для лица»
// are one kind to a buyer holding a bottle.
func SameKind(a, b string) bool {
	a, b = Normalize(a), Normalize(b)
	if a == "" || b == "" {
		return false
	}
	if a == b || strings.HasPrefix(a, b) || strings.HasPrefix(b, a) {
		return true
	}
	ha, hb := kindHead(a), kindHead(b)
	return ha != "" && ha == hb
}

// kindHead is the first five letters of the first word: the stem that
// survives Russian number and case endings.
func kindHead(kind string) string {
	w := strings.Fields(kind)
	if len(w) == 0 {
		return ""
	}
	r := []rune(w[0])
	if len(r) > 5 {
		r = r[:5]
	}
	return string(r)
}
