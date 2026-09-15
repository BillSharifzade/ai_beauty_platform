// Command repeat estimates when each shopper will need each product again, or
// scores that estimate against purchases it was not shown.
//
//	go run ./cmd/repeat -tenant lumi               # compute and store
//	go run ./cmd/repeat -tenant lumi -backtest     # score, store nothing
//
// The backtest is the part that matters. This estimate does not sit in a
// report waiting to be read: the assistant opens a conversation with it and
// tells a person when their shampoo runs out. A number that starts an
// unprompted sentence has to have been scored first, and against a baseline —
// "the next gap will match the last one" is what a shop assistant does from
// memory, and it is free.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/repeat"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		tenantCode = flag.String("tenant", brand.Tenant, "tenant code")
		history    = flag.Int("history", 540, "days of purchase history to read")
		backtest   = flag.Bool("backtest", false, "score against held-out purchases instead of storing")
		tolerance  = flag.Float64("tolerance", 0.25, "hit window, as a fraction of the median interval")
		floorFor   = flag.Float64("floor", repeat.NudgeConfidenceFloor,
			"confidence a prediction needs before the assistant says anything")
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

	engine := repeat.New(pool)
	asOf := time.Now().UTC()

	if !*backtest {
		opts := repeat.DefaultOptions(tenantID, asOf)
		opts.HistoryDays = *history

		res, err := engine.Run(ctx, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "predict:", err)
			return 1
		}

		fmt.Printf("повторные покупки на %s\n", asOf.Format(time.DateOnly))
		fmt.Printf("  пар покупатель–товар  %d\n", res.Pairs)
		fmt.Printf("  с оценкой цикла       %d\n", res.Estimated)
		fmt.Printf("  записано              %d\n", res.Written)
		fmt.Printf("  созрело сегодня       %d\n", res.Due)
		fmt.Printf("  за                    %.1fs\n", res.Elapsed.Seconds())
		return 0
	}

	modelTrials, naiveTrials, err := repeat.NewBacktest(engine).Trials(ctx, repeat.BacktestOptions{
		TenantID:    tenantID,
		AsOf:        asOf,
		HistoryDays: *history,
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "backtest:", err)
		return 1
	}

	if len(modelTrials) == 0 {
		fmt.Println("нечего проверять: ни одной пары с тремя покупками")
		return 1
	}

	fmt.Printf("бэктест: последняя покупка каждой пары спрятана, история %d дн., допуск ±%.0f%% цикла\n\n",
		*history, *tolerance*100)

	// The score is reported by confidence band rather than as one average,
	// because one average answers a question nobody asks. The assistant does
	// not remind a buyer about every pair the arithmetic admits; it reminds
	// them about the confident ones, and the honest number to quote is the
	// one measured on exactly those.
	fmt.Printf("%-14s %8s %8s %9s %9s %8s\n",
		"уверенность", "пар", "попал", "MAE, дн", "смещение", "медиана")

	line := func(label string, s repeat.Score) {
		if s.Pairs == 0 {
			fmt.Printf("%-14s %8s\n", label, "—")
			return
		}
		fmt.Printf("%-14s %8d %7.1f%% %9.1f %+9.1f %8.0f\n",
			label, s.Pairs, s.HitRate*100, s.MAEDays, s.BiasDays, s.MedianAbsErrorDays)
	}

	for _, floor := range []float64{0, 0.3, 0.5, 0.7} {
		label := "всё"
		if floor > 0 {
			label = fmt.Sprintf("от %.1f", floor)
		}
		line(label, repeat.ScoreTrials(repeat.AtLeast(modelTrials, floor), *tolerance))
	}

	fmt.Println()
	line("база (всё)", repeat.ScoreTrials(naiveTrials, *tolerance))
	line("база (от "+fmt.Sprintf("%.1f", *floorFor)+")",
		repeat.ScoreTrials(repeat.AtLeast(naiveTrials, *floorFor), *tolerance))

	model := repeat.ScoreTrials(repeat.AtLeast(modelTrials, *floorFor), *tolerance)
	naive := repeat.ScoreTrials(repeat.AtLeast(naiveTrials, *floorFor), *tolerance)

	fmt.Printf("\nна пороге уверенности %.1f, с которого уходит напоминание:\n", *floorFor)
	fmt.Printf("  попадание в ±%.0f%% цикла  %.1f%% (база %.1f%%)\n",
		*tolerance*100, model.HitRate*100, naive.HitRate*100)
	fmt.Printf("  средняя ошибка           %.0f дн. (база %.0f дн.)\n", model.MAEDays, naive.MAEDays)

	switch {
	case model.Pairs == 0:
		fmt.Println("ВЫВОД: на этом пороге не осталось ни одной пары")
	case model.HitRate > naive.HitRate*1.1:
		fmt.Println("вывод: медиана уверенно лучше памяти продавца — напоминания можно включать")
	case model.HitRate > naive.HitRate:
		fmt.Println("вывод: лучше базы, но с небольшим запасом")
	default:
		fmt.Println("ВЫВОД: НЕ лучше базы. Напоминания на этих числах включать нельзя")
	}

	return 0
}
