package service

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"beauty-ai/internal/db"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
)

// A set the chooser might have left: a retinol serum first, an acid toner
// after it. harmonise must re-pick the toner from its own shelf to one that
// does not conflict, write the pick into the plan, and say so.
//
// Runs against the catalogue on 5533 and skips without it, the way the
// evals do: the conflicts are rows of beauty_actives and the products are
// rows with cards, and a fake of either would test the fake.
func TestHarmoniseRepicksConflicts(t *testing.T) {
	dsn := strings.TrimSpace(os.Getenv("EVAL_DB"))
	if dsn == "" {
		dsn = "postgres://postgres:postgres@localhost:5533/beauty_ai?sslmode=disable"
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil || pool.Ping(ctx) != nil {
		t.Skip("no database")
	}
	defer pool.Close()
	s := &Service{store: db.NewStore(pool), log: zap.NewNop()}

	// One in-stock product with retinol and one with an AHA/BHA, plus one
	// of the acid's kind without either, all from the same shop.
	find := func(inci, not string) (sqlc.PriceCandidatesRow, bool) {
		var r sqlc.PriceCandidatesRow
		var price float64
		err := pool.QueryRow(ctx, `
			SELECT p.id, p.ext_id, p.name, p.price::float8, p.stock
			  FROM products p JOIN product_profiles f ON f.ext_id = p.ext_id
			 WHERE p.source = 15 AND p.deleted_at IS NULL AND p.stock > 0 AND NOT f.is_decorative
			   AND f.step IN ('tone', 'treat', 'exfoliate')
			   AND ($1 = '' OR EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) a WHERE lower(a->>'inci') = $1))
			   AND ($2 = '' OR (NOT f.strong AND NOT EXISTS (SELECT 1 FROM jsonb_array_elements(f.actives) a
			                               WHERE lower(a->>'inci') IN ('retinol', 'glycolic acid', 'salicylic acid'))))
			 ORDER BY p.price LIMIT 1`, inci, not).Scan(&r.ID, &r.ExtID, &r.Name, &price, &r.Stock)
		if err != nil {
			return r, false
		}
		r.Price = decimal.NewFromFloat(price)
		return r, true
	}
	retinol, ok1 := find("retinol", "")
	acid, ok2 := find("glycolic acid", "")
	if !ok2 {
		acid, ok2 = find("salicylic acid", "")
	}
	plain, ok3 := find("", "x")
	if !ok1 || !ok2 || !ok3 {
		t.Skip("catalogue lacks a retinol product, an acid product or a plain one")
	}

	plan := &planner.Plan{Items: []dto.SearchItem{{Query: "сыворотка для лица"}, {Query: "тоник"}}}
	resolved := []resolvedItem{
		{item: plan.Items[0], viaCard: true, chosen: &retinol, options: []sqlc.PriceCandidatesRow{retinol}},
		{item: plan.Items[1], viaCard: true, chosen: &acid, options: []sqlc.PriceCandidatesRow{acid, plain}},
	}

	note := s.harmonise(ctx, plan, resolved)
	if resolved[1].chosen == nil || resolved[1].chosen.ID != plain.ID {
		t.Fatalf("the acid was not re-picked to %q: chosen %+v, note %q", plain.Name, resolved[1].chosen, note)
	}
	if plan.Items[1].Pick != plain.ID {
		t.Fatalf("the swap was not written into the plan: %+v", plan.Items[1])
	}
	if !strings.Contains(note, "заменил") || !strings.Contains(note, "не наносят в один приём") {
		t.Fatalf("the note does not say what happened: %q", note)
	}
	if resolved[0].chosen.ID != retinol.ID {
		t.Fatal("the earlier position must keep its pick")
	}

	// Nothing to swap to: the pick stays and the note says to separate them.
	plan2 := &planner.Plan{Items: []dto.SearchItem{{Query: "сыворотка для лица"}, {Query: "тоник"}}}
	resolved2 := []resolvedItem{
		{item: plan2.Items[0], viaCard: true, chosen: &retinol, options: []sqlc.PriceCandidatesRow{retinol}},
		{item: plan2.Items[1], viaCard: true, chosen: &acid, options: []sqlc.PriceCandidatesRow{acid}},
	}
	note = s.harmonise(ctx, plan2, resolved2)
	if resolved2[1].chosen.ID != acid.ID || !strings.Contains(note, "разнесите") {
		t.Fatalf("with no alternative the pick stays and the buyer is told: %+v, %q", resolved2[1].chosen, note)
	}
}
