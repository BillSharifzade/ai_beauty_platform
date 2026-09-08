// retrievedbg prints what the retriever makes of a phrase: the brand it
// detects and the products it ranks. A development aid, not a service.
package main

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/retrieve"
)

func main() {
	ctx := context.Background()
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		url = "postgres://postgres:postgres@127.0.0.1:5533/beauty_ai?sslmode=disable"
	}
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		panic(err)
	}
	r := retrieve.New(pool, nil)
	for _, q := range os.Args[1:] {
		hit, err := r.DetectBrand(ctx, 15, q)
		if err != nil {
			panic(err)
		}
		fmt.Printf("== %q\n", q)
		if hit != nil {
			fmt.Printf("   brand: %s (score %.2f, matched %q, %d products, %d in stock)\n", hit.Name, hit.Score, hit.Matched, hit.Products, hit.InStock)
		} else {
			fmt.Println("   brand: -")
		}
		res, err := r.Find(ctx, 15, retrieve.Query{Text: q, Limit: 6})
		if err != nil {
			panic(err)
		}
		for _, h := range res.Hits {
			fmt.Printf("   %6d  %-70s %7.2f  stock %3d  %s\n", h.ID, trunc(h.Name, 70), h.Price, h.Stock, strings.Join(h.Why, ","))
		}
	}
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
