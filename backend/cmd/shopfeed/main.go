// Command shopfeed pulls the retailer's public catalogue down to files.
//
//	go run ./cmd/shopfeed -out data/catalogue
//
// It writes four things into the output directory: shops.json, categories.json
// and brands.json exactly as the API returned them, and items.jsonl with one
// item detail per line — every field the shop publishes for every SKU it
// lists, eleven thousand of them.
//
// The pull is resumable. Ids already present in items.jsonl are skipped, so a
// run interrupted at item 7,000 picks up at 7,001 rather than at 1. That is
// worth more than it sounds: at a polite pace the detail pass takes a quarter
// of an hour, and the reason to be polite — the shop's backend is one process,
// see the client — is the same reason not to start it over.
//
// Nothing here touches the database. Loading the files is cmd/synth's job,
// with -catalogue, and the two are separate so the catalogue can be pulled
// once and loaded many times: every change to the mapping or the simulation
// would otherwise cost a fresh quarter-hour against somebody else's server.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"beauty-ai/internal/shopfeed"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		out     = flag.String("out", "data/catalogue", "directory to write into")
		workers = flag.Int("workers", 6, "parallel detail requests")
		delay   = flag.Duration("delay", 80*time.Millisecond, "pause after each request, per worker")
		limit   = flag.Int("limit", 0, "stop after this many new items (0 = all); for trying the mapping on a sample")
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	if err := os.MkdirAll(*out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "mkdir:", err)
		return 1
	}

	client, err := shopfeed.NewClient(*delay)
	if err != nil {
		fmt.Fprintln(os.Stderr, "client:", err)
		return 1
	}

	started := time.Now()

	// The small endpoints first. They are cheap, they are what the mapping
	// needs before it can read a single item, and a failure here says the API
	// has moved before a quarter-hour has been spent finding that out.
	shops, err := client.Shops(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "shops:", err)
		return 1
	}
	if err := writeJSON(filepath.Join(*out, "shops.json"), shops); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("магазинов: %d\n", len(shops))

	rawCats, cats, err := client.Categories(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "categories:", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(*out, "categories.json"), rawCats, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("разделов каталога: %d верхнего уровня\n", len(cats))

	rawBrands, brands, err := client.Brands(ctx)
	if err != nil {
		fmt.Fprintln(os.Stderr, "brands:", err)
		return 1
	}
	if err := os.WriteFile(filepath.Join(*out, "brands.json"), rawBrands, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("брендов: %d\n", len(brands))

	// The list, for ids only.
	ids, err := client.ItemIDs(ctx, func(have, total int) {
		if have%1000 == 0 || have == total {
			fmt.Printf("  список: %d / %d\n", have, total)
		}
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "items list:", err)
		return 1
	}
	fmt.Printf("товаров в списке: %d\n", len(ids))

	// What is already on disk, so the pull resumes rather than restarts.
	itemsPath := filepath.Join(*out, "items.jsonl")
	have, err := shopfeed.ItemIDsOnDisk(itemsPath)
	if err != nil {
		fmt.Fprintln(os.Stderr, "items.jsonl:", err)
		return 1
	}

	todo := make([]int64, 0, len(ids))
	for _, id := range ids {
		if _, ok := have[id]; !ok {
			todo = append(todo, id)
		}
	}
	if *limit > 0 && len(todo) > *limit {
		todo = todo[:*limit]
	}
	fmt.Printf("уже на диске: %d, осталось забрать: %d\n", len(have), len(todo))

	if len(todo) == 0 {
		fmt.Printf("готово за %.0fs\n", time.Since(started).Seconds())
		return 0
	}

	f, err := os.OpenFile(itemsPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer f.Close()
	w := bufio.NewWriterSize(f, 1<<20)
	defer w.Flush()

	// One writer, many fetchers. Lines are appended whole by the one
	// goroutine that owns the file, so a line is never half of one item and
	// half of another — which is the property the resume above depends on.
	type fetched struct {
		id   int64
		body []byte
		err  error
	}
	results := make(chan fetched, *workers*2)
	queue := make(chan int64)

	var wg sync.WaitGroup
	for i := 0; i < *workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range queue {
				body, err := client.Item(ctx, id)
				results <- fetched{id: id, body: body, err: err}
			}
		}()
	}
	go func() {
		defer close(queue)
		for _, id := range todo {
			select {
			case queue <- id:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	done, missing, failed := 0, 0, 0
	lastReport := time.Now()

	for r := range results {
		switch {
		case r.err == shopfeed.ErrNotFound:
			missing++
		case r.err != nil:
			failed++
			fmt.Fprintf(os.Stderr, "  item %d: %v\n", r.id, r.err)
		default:
			// Compact so one item is one line, whatever the API's whitespace.
			if !json.Valid(r.body) {
				failed++
				fmt.Fprintf(os.Stderr, "  item %d: not JSON\n", r.id)
				continue
			}
			w.Write(r.body)
			w.WriteByte('\n')
			done++
		}

		if time.Since(lastReport) > 10*time.Second {
			lastReport = time.Now()
			rate := float64(done) / time.Since(started).Seconds()
			fmt.Printf("  забрано %d / %d (%.1f/с, ещё ~%.0fs)\n",
				done, len(todo), rate, float64(len(todo)-done)/rate)
			w.Flush()
		}
	}

	if err := w.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, "flush:", err)
		return 1
	}

	fmt.Printf("\nзабрано %d, пропало между списком и деталью %d, не удалось %d, за %.0fs\n",
		done, missing, failed, time.Since(started).Seconds())
	fmt.Printf("файлы в %s: shops.json, categories.json, brands.json, items.jsonl\n", *out)

	if ctx.Err() != nil {
		fmt.Println("прервано — запустите ещё раз, чтобы продолжить с места остановки")
		return 130
	}
	if failed > 0 {
		return 1
	}
	return 0
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", " ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
