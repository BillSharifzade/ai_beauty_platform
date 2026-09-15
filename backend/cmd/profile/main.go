// Command profile reads the shop's rows into product cards.
//
//	go run ./cmd/profile -source lumi:online -face          # face care in stock, first pass
//	go run ./cmd/profile -source lumi:online                # everything in stock there
//	go run ./cmd/profile -all                                   # the whole catalogue, any stock
//	go run ./cmd/profile -dry-run -face                         # count and show what would be read
//	go run ./cmd/profile -show 12345                            # print one card
//
// Safe to rerun: a good is read again only when its name, description,
// composition or shop kind changed. -force re-reads regardless.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/profile"
)

func main() { os.Exit(run()) }

func run() int {
	var (
		sourceCode = flag.String("source", brand.OnlineSource, "shop code; ignored with -all")
		all        = flag.Bool("all", false, "every shop, any stock")
		anyStock   = flag.Bool("any-stock", false, "include goods with no stock")
		face       = flag.Bool("face", false, "only the kinds a face routine is built from")
		types      = flag.String("types", "", "comma-separated ILIKE patterns over product_type")
		ext        = flag.String("ext", "", "comma-separated ext_ids to read")
		limit      = flag.Int("limit", 0, "read at most this many goods")
		workers    = flag.Int("workers", 4, "batches read at once")
		force      = flag.Bool("force", false, "re-read goods that already have a current card")
		dryRun     = flag.Bool("dry-run", false, "count what would be read and show a few")
		show       = flag.String("show", "", "print the card of one ext_id and exit")
		reconcile  = flag.Bool("reconcile", false, "re-check written cards against names and shop kinds, no model call")
		verify     = flag.Bool("verify", false, "ask the narrow question about suspicious cards not yet asked about")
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

	if *show != "" {
		cards, err := profile.Load(ctx, pool, []string{*show})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		c, ok := cards[*show]
		if !ok {
			fmt.Println("no card")
			return 1
		}
		fmt.Printf("%+v\n\n%s\n", c, c.Text())
		return 0
	}

	f := profile.Filter{InStock: !*anyStock, Force: *force, Limit: *limit}
	if !*all {
		var id int16
		if err := pool.QueryRow(ctx, `SELECT id FROM sources WHERE code = $1`, *sourceCode).Scan(&id); err != nil {
			fmt.Fprintf(os.Stderr, "source %q: %v\n", *sourceCode, err)
			return 1
		}
		f.Source = id
	} else {
		f.InStock = false
	}
	if *face {
		f.Types = profile.FaceTypes
	}
	if *types != "" {
		for _, t := range strings.Split(*types, ",") {
			if t = strings.TrimSpace(t); t != "" {
				f.Types = append(f.Types, t)
			}
		}
	}
	if *ext != "" {
		for _, e := range strings.Split(*ext, ",") {
			if e = strings.TrimSpace(e); e != "" {
				f.ExtIDs = append(f.ExtIDs, e)
			}
		}
	}

	light := llm.New(llm.Config{
		APIKey:      cfg.OpenAI.APIKey,
		Model:       cfg.OpenAI.LightModel(),
		Endpoint:    cfg.OpenAI.LightEndpoint(),
		Temperature: cfg.OpenAI.Temperature,
		Timeout:     3 * time.Minute,
	})
	p := profile.New(pool, light, nil)
	p.Workers = *workers

	if *verify {
		asked, settled, err := p.VerifyPass(ctx, func(a, s int) {
			fmt.Printf("  спрошено %d, решено %d\n", a, s)
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "verify:", err)
			return 1
		}
		fmt.Printf("спрошено %d карточек, решено %d\n", asked, settled)
		return 0
	}

	if *reconcile {
		total, changed, err := p.ReconcilePass(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, "reconcile:", err)
			return 1
		}
		fmt.Printf("проверено %d карточек, исправлено %d\n", total, changed)
		return 0
	}

	if *dryRun {
		pending, err := p.Pending(ctx, f)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		fmt.Printf("к прочтению: %d товаров (≈%d вызовов модели)\n", len(pending), (len(pending)+profile.Batch-1)/profile.Batch)
		for i, r := range pending {
			if i == 8 {
				break
			}
			fmt.Printf("  %s  %-60s  %s\n", r.ExtID, clip(r.Name, 60), r.ProductType)
		}
		return 0
	}

	fmt.Printf("модель %s, %d потоков\n", light.Model(), p.Workers)
	last := time.Now()
	stats, err := p.Run(ctx, f, func(s profile.Stats) {
		if time.Since(last) < 5*time.Second {
			return
		}
		last = time.Now()
		fmt.Printf("  прочитано %d / %d, с вектором %d, сбоев %d, %s\n",
			s.Written, s.Read, s.Embedded, s.Failed, s.Took.Round(time.Second))
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "profile:", err)
		return 1
	}
	fmt.Printf("готово: %d товаров, записано %d, с вектором %d, сбоев %d, %s\n",
		stats.Read, stats.Written, stats.Embedded, stats.Failed, stats.Took.Round(time.Second))
	return 0
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
