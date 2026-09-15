// Command procure runs the supply agent once and prints what it decided.
//
//	go run ./cmd/procure -tenant lumi
//
// In production this is a tick of the worker. Run by hand it is the shadow
// period made legible: every order the agent would have sent, every limit it
// hit, and the supplier comparison behind each choice.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"encoding/json/v2"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/procure"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		tenantCode = flag.String("tenant", brand.Tenant, "tenant code")
		verbose    = flag.Bool("v", false, "print every line and every supplier considered")
		holds      = flag.Int("holds", 12, "how many held decisions to list")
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

	var tenantID int64
	if err := pool.QueryRow(ctx,
		`SELECT id FROM tenants WHERE code = $1`, *tenantCode).Scan(&tenantID); err != nil {
		fmt.Fprintf(os.Stderr, "tenant %q not found: %v\n", *tenantCode, err)
		return 1
	}

	res, err := procure.New(pool).Run(ctx, tenantID, time.Now().UTC())
	if err != nil {
		fmt.Fprintln(os.Stderr, "procure:", err)
		return 1
	}

	mode := map[string]string{
		"shadow": "ТЕНЕВОЙ — решения принимаются, заявки не уходят",
		"live":   "БОЕВОЙ — заявки уходят поставщикам",
		"paused": "ПАУЗА — тормоз нажат",
	}[res.Mode]

	fmt.Printf("автопилот: %s\n", mode)
	fmt.Printf("бюджет месяца: %.0f, законтрактовано %.0f, свободно %.0f\n\n",
		res.BudgetTotal, res.BudgetCommitted, res.BudgetRemaining)

	fmt.Printf("просмотрено позиций    %d\n", res.Scanned)
	fmt.Printf("ниже точки заказа      %d\n", res.Candidates)
	fmt.Printf("вошло в заявки         %d\n", res.Ordered)
	fmt.Printf("удержано рамкой        %d\n\n", len(res.Held))

	if len(res.Orders) > 0 {
		sort.Slice(res.Orders, func(a, b int) bool {
			return res.Orders[a].Total > res.Orders[b].Total
		})

		fmt.Printf("%-26s %7s %10s %12s  %s\n", "поставщик", "позиций", "сумма", "прибыль", "статус")
		for _, o := range res.Orders {
			fmt.Printf("%-26s %7d %10.0f %12.0f  %s\n",
				trunc(o.SupplierName, 26), o.Lines, o.Total, o.ExpectedProfit, o.Status)
			if o.HeldReason != "" {
				fmt.Printf("%-26s %s\n", "", o.HeldReason)
			}
		}
		fmt.Println()
	}

	// The held decisions are the interesting half.
	//
	// An agent that orders is easy to read; an agent that declines to order is
	// where trust is either earned or lost, and "почему не заказал" has to be
	// answerable without opening the database.
	if len(res.Held) > 0 {
		byRule := map[string]int{}
		for _, h := range res.Held {
			byRule[h.Rule]++
		}

		fmt.Println("почему остальное не заказано:")
		type kv struct {
			rule string
			n    int
		}
		var rules []kv
		for r, n := range byRule {
			rules = append(rules, kv{r, n})
		}
		sort.Slice(rules, func(a, b int) bool { return rules[a].n > rules[b].n })

		for _, r := range rules {
			fmt.Printf("  %-20s %d\n", r.rule, r.n)
		}

		fmt.Println()
		shown := 0
		for _, h := range res.Held {
			if h.Rule == "not_needed" {
				continue
			}
			if shown >= *holds {
				break
			}
			fmt.Printf("  · %s\n    %s\n", trunc(h.Name, 70), h.Detail)
			shown++
		}
		fmt.Println()
	}

	if *verbose {
		if err := printPassports(ctx, pool, tenantID); err != nil {
			fmt.Fprintln(os.Stderr, "passports:", err)
		}
	}

	fmt.Printf("решение принято за %.2fs\n", res.Elapsed.Seconds())
	return 0
}

// printPassports shows the reasoning behind a few lines, losing suppliers
// included.
//
// This is exactly what the daily Telegram report will be generated from, and
// printing it here first is deliberate: if it does not read as an explanation
// in a terminal, no amount of prose from a language model will make it one in
// a chat.
func printPassports(ctx context.Context, pool *pgxpool.Pool, tenantID int64) error {
	rows, err := pool.Query(ctx, `
		SELECT p.name, l.qty, l.unit_cost, l.reason
		  FROM purchase_order_lines l
		  JOIN purchase_orders o ON o.id = l.order_id
		  JOIN products p        ON p.id = l.product_id
		 WHERE o.tenant_id = $1
		 ORDER BY l.qty * l.unit_cost DESC
		 LIMIT 5`, tenantID)
	if err != nil {
		return err
	}
	defer rows.Close()

	fmt.Println("разбор крупнейших позиций:")

	for rows.Next() {
		var (
			name     string
			qty      int
			cost     float64
			rawJSON  []byte
			passport map[string]any
		)
		if err := rows.Scan(&name, &qty, &cost, &rawJSON); err != nil {
			return err
		}
		if err := json.Unmarshal(rawJSON, &passport); err != nil {
			return err
		}

		fmt.Printf("\n  %s\n", name)
		fmt.Printf("    заказано %d шт по %.2f = %.0f\n", qty, cost, float64(qty)*cost)
		fmt.Printf("    на полке %v, точка заказа %.1f, до уровня %.1f\n",
			passport["available_now"], asFloat(passport["reorder_point"]), asFloat(passport["order_up_to"]))
		fmt.Printf("    прогноз на 21 день %.1f шт, метод %v, сезонный коэффициент %.2f\n",
			asFloat(passport["forecast_mean_21d"]), passport["forecast_method"],
			asFloat(passport["seasonal_factor"]))
		fmt.Printf("    маржа %.1f%%, запаса после поставки на %.0f дн.\n",
			asFloat(passport["margin_pct"]), asFloat(passport["cover_days_after"]))
		fmt.Printf("    выбор: %v\n", passport["supplier_choice"])

		if cmps, ok := passport["suppliers_compared"].([]any); ok {
			for _, c := range cmps {
				m, ok := c.(map[string]any)
				if !ok {
					continue
				}
				if r, _ := m["rejected"].(string); r != "" {
					fmt.Printf("      — %v: %s\n", m["name"], r)
					continue
				}
				fmt.Printf("      — %v: прайс %.2f, итого %.2f/шт, %v дн., надёжность %.0f%%\n",
					m["name"], asFloat(m["unit_price"]), asFloat(m["effective_unit_cost"]),
					m["lead_days"], asFloat(m["reliability"])*100)
			}
		}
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

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
