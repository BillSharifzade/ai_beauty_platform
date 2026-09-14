package service

import (
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"

	"beauty-ai/internal/profile"
)

// What to offer a person who has bought something.
//
// Three sources, each with the sentence it owes the buyer:
//
//   - completes: a gap in the routine the purchases describe — a serum
//     bought, no moisturiser; a shampoo, no conditioner — filled from the
//     same family, the same brand line first;
//   - same brand: the brands they keep buying, other steps of them;
//   - bought together: what other buyers of the same product took in the
//     same receipt.
//
// Every candidate is in stock, not something they already have and are
// not running out of, not something they asked to avoid, and never
// invented: a recommendation with no product behind it is not one.

// Recommendation is one thing to offer, and why.
type Recommendation struct {
	ProductID int64   `json:"product_id"`
	ExtID     string  `json:"ext_id"`
	Name      string  `json:"name"`
	Brand     string  `json:"brand,omitempty"`
	Price     float64 `json:"price"`
	ImageURL  string  `json:"image_url,omitempty"`
	Step      string  `json:"step,omitempty"`
	StepRU    string  `json:"step_ru,omitempty"`
	Summary   string  `json:"summary,omitempty"`
	// Kind is «completes», «brand» or «together»; Reason is the sentence.
	Kind   string `json:"kind"`
	Reason string `json:"reason"`
}

const recommendWanted = 6

// Recommendations builds the list for one person.
func (s *Service) Recommendations(ctx context.Context, userID int64) []Recommendation {
	pool := s.store.Pool()
	src := s.preferredShopID()
	if src == 0 {
		return nil
	}
	card := s.Card(ctx, userID)
	avoid := make([]string, 0, len(card.Avoid))
	for _, a := range card.Avoid {
		avoid = append(avoid, strings.ToLower(a))
	}

	var out []Recommendation
	seen := map[string]bool{}
	add := func(r Recommendation) {
		if r.ProductID == 0 || seen[r.ExtID] || len(out) >= recommendWanted {
			return
		}
		seen[r.ExtID] = true
		out = append(out, r)
	}

	// The steps this person has bought, by family, with the brand of the
	// latest purchase of each: the shape of their routine as receipts see
	// it. What is missing from a family they buy is the gap.
	type bought struct {
		step  string
		brand string
	}
	var purchases []bought
	owned := map[string]bool{}
	rows, err := pool.Query(ctx, `
		SELECT DISTINCT ON (f.step) f.step, COALESCE(p.brand, ''), p.ext_id
		  FROM users u
		  JOIN receipts r ON r.customer_ref = u.customer_ref
		  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		  JOIN products p ON p.id = l.product_id
		  JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE u.id = $1 AND r.sold_at > now() - interval '365 days' AND f.step <> 'none'
		 ORDER BY f.step, r.sold_at DESC`, userID)
	if err != nil {
		s.log.Warn("recommend: purchases", zap.Error(err))
		return nil
	}
	for rows.Next() {
		var b bought
		var ext string
		if rows.Scan(&b.step, &b.brand, &ext) == nil {
			purchases = append(purchases, b)
			owned[b.step] = true
		}
	}
	rows.Close()
	if len(purchases) == 0 {
		return nil
	}

	// 1. Completes: the missing step of a family they buy.
	families := map[string][]string{
		profile.FamilyFace: {profile.StepCleanse, profile.StepTone, profile.StepTreat, profile.StepMoisturise, profile.StepProtect},
		profile.FamilyHair: {profile.StepHairWash, profile.StepHairCondition, profile.StepHairMask},
		profile.FamilyBody: {profile.StepBodyWash, profile.StepBodyCare},
	}
	brandOf := map[string]string{}
	for _, b := range purchases {
		if fam := profile.Family(b.step); fam != "" && brandOf[fam] == "" && b.brand != "" {
			brandOf[fam] = b.brand
		}
	}
	for fam, steps := range families {
		bought := 0
		for _, st := range steps {
			if owned[st] {
				bought++
			}
		}
		if bought == 0 {
			continue
		}
		for _, st := range steps {
			if owned[st] || len(out) >= recommendWanted {
				continue
			}
			r, ok := s.recommendOne(ctx, src, st, brandOf[fam], card.SkinType, card.Concerns, avoid)
			if !ok {
				continue
			}
			r.Kind = "completes"
			had := ""
			for _, b := range purchases {
				if profile.Family(b.step) == fam {
					had = profile.StepRU[b.step]
					break
				}
			}
			r.Reason = fmt.Sprintf("у вас есть %s, а шага «%s» в покупках нет", had, profile.StepRU[st])
			if brandOf[fam] != "" && strings.EqualFold(r.Brand, brandOf[fam]) {
				r.Reason += " — той же марки, что вы берёте"
			}
			add(r)
		}
	}

	// 2. Bought together: what the same product's other buyers took in
	// the same receipt.
	rows, err = pool.Query(ctx, `
		WITH mine AS (
		    SELECT DISTINCT l.product_id
		      FROM users u
		      JOIN receipts r ON r.customer_ref = u.customer_ref
		      JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
		     WHERE u.id = $1 AND r.sold_at > now() - interval '365 days'
		),
		pairs AS (
		    SELECT b.product_id AS other, count(DISTINCT a.receipt_id) AS n
		      FROM receipt_lines a
		      JOIN receipt_lines b ON b.receipt_id = a.receipt_id AND b.sold_at = a.sold_at AND b.product_id <> a.product_id
		     WHERE a.product_id IN (SELECT product_id FROM mine)
		       AND b.product_id NOT IN (SELECT product_id FROM mine)
		       AND a.sold_at > now() - interval '365 days'
		     GROUP BY b.product_id
		    HAVING count(DISTINCT a.receipt_id) >= 3
		)
		SELECT p.id, p.ext_id, p.name, COALESCE(p.brand, ''), p.price::float8, COALESCE(p.image_url, ''),
		       COALESCE(f.step, ''), COALESCE(f.summary, ''), pairs.n
		  FROM pairs
		  JOIN products p ON p.ext_id = (SELECT ext_id FROM products WHERE id = pairs.other) AND p.source = $2
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE p.deleted_at IS NULL AND p.stock > 0 AND NOT COALESCE(f.is_decorative, false)
		 ORDER BY pairs.n DESC LIMIT 6`, userID, src)
	if err == nil {
		for rows.Next() {
			var r Recommendation
			var n int
			if rows.Scan(&r.ProductID, &r.ExtID, &r.Name, &r.Brand, &r.Price, &r.ImageURL, &r.Step, &r.Summary, &n) == nil {
				if avoids(r.Name, r.Summary, avoid) {
					continue
				}
				r.StepRU = profile.StepRU[r.Step]
				r.Kind = "together"
				r.Reason = fmt.Sprintf("берут вместе с тем, что покупаете вы — %d %s", n, plural(n, "чек", "чека", "чеков"))
				add(r)
			}
		}
		rows.Close()
	}

	// 3. Same brand: another step of a brand they keep buying.
	for _, brand := range card.Brands {
		if len(out) >= recommendWanted {
			break
		}
		for _, st := range []string{profile.StepTreat, profile.StepMoisturise, profile.StepCleanse, profile.StepMask, profile.StepHairCondition} {
			if owned[st] {
				continue
			}
			r, ok := s.recommendOne(ctx, src, st, brand, card.SkinType, card.Concerns, avoid)
			if !ok || !strings.EqualFold(r.Brand, brand) {
				continue
			}
			r.Kind = "brand"
			r.Reason = fmt.Sprintf("%s — марка, которую вы берёте; это её %s", brand, profile.StepRU[st])
			add(r)
			break
		}
	}
	return out
}

// recommendOne picks one in-stock product of a step, the brand first, by
// the same fit the cart uses.
func (s *Service) recommendOne(ctx context.Context, src int16, step, brand, skin string, concerns, avoid []string) (Recommendation, bool) {
	if concerns == nil {
		concerns = []string{}
	}
	var r Recommendation
	err := s.store.Pool().QueryRow(ctx, `
		SELECT p.id, p.ext_id, p.name, COALESCE(p.brand, ''), p.price::float8, COALESCE(p.image_url, ''), f.step, f.summary
		  FROM products p JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE p.source = $1 AND p.deleted_at IS NULL AND p.stock > 0
		   AND f.step = $2 AND NOT f.is_decorative AND f.confidence >= 0.5
		   AND NOT EXISTS (SELECT 1 FROM unnest($6::text[]) a
		                    WHERE lower(p.name) LIKE '%' || a || '%'
		                       OR EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) el
		                                   WHERE lower(el->>'inci') LIKE '%' || a || '%' OR lower(el->>'ru') LIKE '%' || a || '%'))
		 ORDER BY (lower(COALESCE(p.brand, '')) = lower($3)) DESC,
		          (CASE WHEN $4 = '' THEN 1 WHEN cardinality(f.skin_types) = 0 THEN 1 WHEN $4 = ANY(f.skin_types) THEN 3 ELSE -1 END) DESC,
		          (SELECT count(*) FROM unnest(f.concerns) c WHERE c = ANY($5::text[])) DESC,
		          p.price
		 LIMIT 1`, src, step, brand, skin, concerns, avoid).Scan(&r.ProductID, &r.ExtID, &r.Name, &r.Brand, &r.Price, &r.ImageURL, &r.Step, &r.Summary)
	if err != nil {
		return r, false
	}
	r.StepRU = profile.StepRU[r.Step]
	return r, true
}

func avoids(name, summary string, avoid []string) bool {
	t := strings.ToLower(name + " " + summary)
	for _, a := range avoid {
		if a != "" && strings.Contains(t, a) {
			return true
		}
	}
	return false
}

// preferredShopID is the live shop with the most stock: where a
// recommendation is priced.
func (s *Service) preferredShopID() int16 {
	src, err := s.resolveSource(s.preferredSource())
	if err != nil {
		return 0
	}
	return src.ID
}
