// Command lifecycle rebuilds the «what runs out when» rows from purchases.
//
//	go run ./cmd/lifecycle            # rebuild for every bound account
//	go run ./cmd/lifecycle -user 2    # show what one account would be asked
//
// The API runs the same rebuild once a day; this is for after a data load
// or a change of the defaults.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/lifecycle"
)

func main() { os.Exit(run()) }

func run() int {
	user := flag.Int64("user", 0, "print the due list of this user id after the rebuild")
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

	e := lifecycle.New(pool)
	n, err := e.Rebuild(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "rebuild:", err)
		return 1
	}
	fmt.Printf("строк пересчитано: %d\n", n)

	if *user > 0 {
		due, err := e.DueFor(ctx, *user)
		if err != nil {
			fmt.Fprintln(os.Stderr, "due:", err)
			return 1
		}
		for _, d := range due {
			fmt.Printf("  %-8s %-55s куплен %s, конец %s (%s, %d дн), в наличии %v\n",
				d.Status, clip(d.Name, 55), d.BoughtAt.Format("2006-01-02"), d.EndsOn, d.Basis, d.UsageDays, d.InStock)
		}
		if len(due) == 0 {
			fmt.Println("  спрашивать не о чем")
		}
	}
	return 0
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
