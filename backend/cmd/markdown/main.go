// Command markdown runs the expiry-discount agent once and prints what it
// decided.
//
//	go run ./cmd/markdown -tenant lumi
//	go run ./cmd/markdown -tenant lumi -report
//	go run ./cmd/markdown -tenant lumi -mode active
//
// In production this is part of the forecast tick. Run by hand it is the shadow
// period made legible — every price the agent would move and every limit it hit
// — and, with -report, the argument for the whole feature: eighteen months of
// this shop's own history replayed to ask how much of what it actually threw
// away the agent would have caught in time.
package main

import (
	"context"
	"encoding/json/v2"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/markdown"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		tenantCode = flag.String("tenant", brand.Tenant, "tenant code")
		report     = flag.Bool("report", false, "replay history and score the predicate instead of deciding")
		mode       = flag.String("mode", "", "set the markdown mode first: off, shadow or active")
		holds      = flag.Int("holds", 10, "how many held decisions to list")
		show       = flag.Int("show", 12, "how many decisions to list")
		slow       = flag.Bool("slow", false, "run the slow-mover rule instead of the expiry autopilot")
		slowMode   = flag.String("slow-mode", "", "set the slow-mover mode first: off, shadow or active")
	)
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load config:", err)
		return 1
	}

	ctx := context.Background()

	pool, err := db.NewPool(ctx, cfg.Database.URL())
	if err != nil {
		fmt.Fprintln(os.Stderr, "connect:", err)
		return 1
	}
	defer pool.Close()

	var (
		tenantID int64
		currency string
	)
	if err := pool.QueryRow(ctx,
		`SELECT id, currency FROM tenants WHERE code = $1`, *tenantCode,
	).Scan(&tenantID, &currency); err != nil {
		fmt.Fprintf(os.Stderr, "tenant %q not found: %v\n", *tenantCode, err)
		return 1
	}

	engine := markdown.New(pool)

	if *slow || *slowMode != "" {
		if *slowMode != "" {
			_, days, _ := engine.SlowPolicy(ctx, tenantID)
			if days == 0 {
				days = 45
			}
			if err := engine.SetSlowMode(ctx, tenantID, *slowMode, days); err != nil {
				fmt.Fprintln(os.Stderr, "slow mode:", err)
				return 1
			}
		}
		res, err := engine.RunSlow(ctx, tenantID, time.Now().UTC().Truncate(24*time.Hour))
		if err != nil {
			fmt.Fprintln(os.Stderr, "slow movers:", err)
			return 1
		}
		fmt.Printf("залежалось: режим %s, окно %d дн, кандидатов %d, уценено %d, удержано по марже %d, снято %d\n",
			res.Mode, res.Days, res.Candidates, res.Decided, res.HeldMargin, res.Released)
		for i, r := range res.Rows {
			if i == *show {
				break
			}
			fmt.Printf("  %-6s %3d%%  %4d дн без продаж  %-55s остаток %d, цена %.0f\n", r.Status, r.DiscountPct, r.SilentDays, clipName(r.Name, 55), r.Stock, r.Price)
		}
		return 0
	}

	if *mode != "" {
		if !markdown.ValidMode(*mode) {
			fmt.Fprintln(os.Stderr, "mode must be off, shadow or active")
			return 1
		}
		change, err := markdown.SetMode(ctx, pool, tenantID, *mode)
		if err != nil {
			fmt.Fprintln(os.Stderr, "set mode:", err)
			return 1
		}
		fmt.Printf("режим уценки: %s → %s, затронуто решений: %d\n\n",
			change.From, change.To, change.Affected)
	}

	if *report {
		return printScore(ctx, engine, tenantID, currency)
	}

	res, err := engine.Run(ctx, tenantID, time.Now().UTC().Truncate(24*time.Hour), nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "markdown:", err)
		return 1
	}

	fmt.Printf("автопилот уценки: %s\n", markdown.ModeText[res.Mode])
	fmt.Printf("рамка месяца: %.0f, использовано %.0f, свободно %.0f\n\n",
		res.BudgetTotal, res.BudgetCommitted, res.BudgetRemaining)

	fmt.Printf("партий под риском      %d\n", res.AtRisk)
	fmt.Printf("позиций                %d\n", res.Positions)
	fmt.Printf("не разойдётся, шт      %d\n", res.SurplusUnits)
	fmt.Printf("под списанием          %.0f %s\n", res.ValueAtRisk, currency)
	fmt.Printf("решений принято        %d\n", res.Decided)
	fmt.Printf("скидка стоит           %.0f %s\n", res.DiscountValue, currency)
	fmt.Printf("удержано рамкой        %d\n", len(res.Held))
	fmt.Printf("закрыто по сроку       %d\n\n", res.Expired)

	if res.Braked {
		fmt.Println("ТОРМОЗ: месячная рамка исчерпана, остальное осталось без решения")
		fmt.Println()
	}

	if err := printDecisions(ctx, pool, tenantID, currency, *show); err != nil {
		fmt.Fprintln(os.Stderr, "decisions:", err)
	}

	// The refusals are the interesting half. An agent that discounts is easy to
	// read; an agent that declines to is where trust is won or lost, and
	// "почему не уценил" has to be answerable without opening the database.
	if len(res.Held) > 0 {
		byRule := map[string]int{}
		for _, h := range res.Held {
			byRule[h.Rule]++
		}

		type kv struct {
			rule string
			n    int
		}
		rules := make([]kv, 0, len(byRule))
		for r, n := range byRule {
			rules = append(rules, kv{r, n})
		}
		sort.Slice(rules, func(a, b int) bool { return rules[a].n > rules[b].n })

		fmt.Println("почему остальное не уценено:")
		for _, r := range rules {
			fmt.Printf("  %-20s %d\n", r.rule, r.n)
		}
		fmt.Println()

		shown := 0
		for _, h := range res.Held {
			if h.Rule == "not_urgent" || shown >= *holds {
				continue
			}
			fmt.Printf("  · %s\n    %s\n", trunc(h.Product, 70), h.Detail)
			shown++
		}
		fmt.Println()
	}

	fmt.Println(res.Sentence)
	fmt.Printf("решение принято за %.2fs\n", res.Elapsed.Seconds())
	return 0
}

// printDecisions shows the reasoning behind the largest decisions.
//
// Read back from the table rather than printed out of the run result, because
// this is the same row the admin screen and the buyer's price both come from —
// if it does not read as an explanation here, it will not read as one there.
func printDecisions(
	ctx context.Context, pool *pgxpool.Pool, tenantID int64, currency string, limit int,
) error {
	rows, err := pool.Query(ctx, `
		SELECT p.name, COALESCE(src.name, ''), m.discount_pct, m.status::text,
		       m.ends_on, b.qty_on_hand, p.price, m.reason
		  FROM markdowns m
		  JOIN products p          ON p.id = m.product_id
		  JOIN sources  src        ON src.id = p.source
		  JOIN inventory_batches b ON b.id = m.batch_id
		 WHERE m.tenant_id = $1 AND m.status IN ('shadow', 'active')
		 ORDER BY (m.reason->>'value_at_risk')::numeric DESC NULLS LAST
		 LIMIT $2`, tenantID, limit)
	if err != nil {
		return err
	}
	defer rows.Close()

	fmt.Println("что уценено (крупнейшее под списанием сверху):")

	for rows.Next() {
		var (
			name, shop, status string
			pct                int
			ends               time.Time
			onHand             int
			price              float64
			raw                []byte
		)
		if err := rows.Scan(&name, &shop, &pct, &status, &ends, &onHand, &price, &raw); err != nil {
			return err
		}

		var passport map[string]any
		_ = json.Unmarshal(raw, &passport)

		fmt.Printf("\n  %s — %s\n", trunc(name, 60), shop)
		fmt.Printf("    %.2f → %.2f %s (−%d%%), до %s\n",
			price, price*float64(100-pct)/100, currency, pct, ends.Format("02.01.2006"))
		fmt.Printf("    на полке %d шт, продаётся по %.2f шт/день, сезон ×%.2f\n",
			onHand, asFloat(passport["daily_rate"]), asFloat(passport["seasonal_factor"]))
		fmt.Printf("    до срока успеет уйти %.0f шт, останется %v — это %.0f %s\n",
			asFloat(passport["expected_sales"]), passport["surplus_units"],
			asFloat(passport["value_at_risk"]), currency)
		fmt.Printf("    покупателю: «%v»\n", passport["reason_for_buyer"])
	}
	fmt.Println()

	return rows.Err()
}

func asFloat(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case int:
		return float64(n)
	case int64:
		return float64(n)
	default:
		return 0
	}
}

func printScore(ctx context.Context, engine *markdown.Engine, tenantID int64, currency string) int {
	score, err := engine.Score(ctx, tenantID, time.Now().UTC(), markdown.ScoreLeadDays)
	if err != nil {
		fmt.Fprintln(os.Stderr, "score:", err)
		return 1
	}

	fmt.Printf("история: %s — %s, партий %d\n",
		score.From.Format("02.01.2006"), score.To.Format("02.01.2006"), score.Batches)
	fmt.Printf("проверка симуляции: остаток по пересчёту %d шт, в базе %d шт\n\n",
		score.FidelityReplayed, score.FidelityActual)

	fmt.Printf("истекло непроданным   %d партий, %d шт, %.0f %s\n",
		score.ExpiredBatches, score.ExpiredUnits, score.ExpiredValue, currency)
	fmt.Printf("автопилот увидел бы   %d партий, %d шт, %.0f %s\n",
		score.CaughtBatches, score.CaughtUnits, score.CaughtValue, currency)
	fmt.Printf("доля                  %.1f%% штук, %.1f%% денег, за %d дней до срока\n\n",
		score.UnitsPct(), score.ValuePct(), score.LeadDays)

	fmt.Println(score.Line(currency))
	fmt.Printf("\nпосчитано за %.1fs\n", score.Elapsed.Seconds())
	return 0
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

func clipName(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
