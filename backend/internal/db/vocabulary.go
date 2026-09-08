package db

import (
	"beauty-ai/internal/dto"
	"context"
	"fmt"
)

// KnownTerms keeps only the words that name something this shop can actually
// offer: either a concept alias the catalogue is tagged with, or a word that
// appears in a product name.
//
// The offline planner has no idea what a shop sells, so without this filter
// every word of a phrase becomes a shopping list position — "собираюсь" and
// "сша" included. Words are matched against the live catalogue instead, and a
// short honest list beats a long invented one.
func (s *Store) KnownTerms(ctx context.Context, sourceID int16, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}

	const query = `
SELECT t.term
FROM unnest($2::text[]) WITH ORDINALITY AS t(term, ord)
WHERE EXISTS (
        SELECT 1 FROM concept_aliases a WHERE a.alias = t.term
      )
   OR EXISTS (
        SELECT 1
        FROM products p
        WHERE p.source = $1
          AND p.deleted_at IS NULL
          AND p.stock > 0
          AND to_tsvector('russian', p.search_text) @@ plainto_tsquery('russian', t.term)
      )
ORDER BY t.ord`

	rows, err := s.pool.Query(ctx, query, sourceID, terms)
	if err != nil {
		return nil, fmt.Errorf("known terms: %w", err)
	}
	defer rows.Close()

	known := make([]string, 0, len(terms))
	for rows.Next() {
		var term string
		if err := rows.Scan(&term); err != nil {
			return nil, fmt.Errorf("known terms: %w", err)
		}
		known = append(known, term)
	}
	return known, rows.Err()
}

// KnownAliases keeps only the words the shop has a concept for.
//
// A concept is a group the catalogue was deliberately tagged with, so asking
// for one is a supported request: "овощи" and "канцтовары" resolve to a real
// shelf here. A category word with no concept behind it does not — it just
// picks whatever the text search stumbles on.
func (s *Store) KnownAliases(ctx context.Context, terms []string) ([]string, error) {
	if len(terms) == 0 {
		return nil, nil
	}

	const query = `
SELECT DISTINCT a.alias
FROM concept_aliases a
WHERE a.alias = ANY ($1::text[])`

	rows, err := s.pool.Query(ctx, query, terms)
	if err != nil {
		return nil, fmt.Errorf("known aliases: %w", err)
	}
	defer rows.Close()

	known := make([]string, 0, len(terms))
	for rows.Next() {
		var alias string
		if err := rows.Scan(&alias); err != nil {
			return nil, fmt.Errorf("known aliases: %w", err)
		}
		known = append(known, alias)
	}
	return known, rows.Err()
}

// ProductTypes is the shop's closed list of kinds, for the planner.
//
// The same table the enrichment writes to, so the vocabulary the planner is
// shown and the vocabulary products are filed under cannot drift apart.
func (s *Store) ProductTypes(ctx context.Context) ([]string, error) {
	// Kinds with something in stock, rather than the whole closed list. The
	// list keeps every kind any catalogue ever named — the generated one's
	// «патчи для глаз» stays after the real catalogue replaces it — and the
	// prompt tells the model that a kind on the list is a kind we sell. A
	// vocabulary that names shelves with nothing on them makes that a lie
	// the model then repeats to the buyer.
	rows, err := s.pool.Query(ctx, `
		SELECT t.name
		  FROM product_types t
		 WHERE EXISTS (
		         SELECT 1 FROM products p
		          WHERE p.product_type = t.name
		            AND p.deleted_at IS NULL
		            AND p.stock > 0)
		 ORDER BY t.name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}

// TypePrices is what each kind of product costs here, for the planner.
//
// Read off the products themselves rather than off product_types, because the
// question it answers is about money on the shelf and not about vocabulary: a
// kind the catalogue lists but has nothing priced under has no band, and
// prices.go leaves it out of the prompt rather than printing zeros.
//
// Only what is in stock counts. A band computed over sold-out rows would offer
// the model a ceiling it cannot reach — the whole point of showing it the money
// is to match a budget against what the buyer can actually be sold today, which
// is the same rule the search and the cart already apply.
func (s *Store) TypePrices(ctx context.Context) ([]dto.TypePrice, error) {
	rows, err := s.pool.Query(ctx, `
SELECT p.product_type,
       round(min(p.price))::int,
       round(percentile_cont(0.5) WITHIN GROUP (ORDER BY p.price))::int,
       round(max(p.price))::int,
       count(*)::int
  FROM products p
 WHERE p.deleted_at IS NULL
   AND p.product_type IS NOT NULL
   AND p.product_type <> ''
   AND p.price > 0
   AND p.stock > 0
 GROUP BY p.product_type
 ORDER BY p.product_type`)
	if err != nil {
		return nil, fmt.Errorf("type prices: %w", err)
	}
	defer rows.Close()

	out := []dto.TypePrice{}
	for rows.Next() {
		var band dto.TypePrice
		if err := rows.Scan(&band.Type, &band.Low, &band.Median, &band.High, &band.Count); err != nil {
			return nil, fmt.Errorf("type prices: %w", err)
		}
		out = append(out, band)
	}
	return out, rows.Err()
}
