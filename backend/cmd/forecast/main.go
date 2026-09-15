// Command forecast runs the demand estimator, or scores it against a holdout.
//
//	go run ./cmd/forecast -tenant lumi                  # forecast and store
//	go run ./cmd/forecast -tenant lumi -backtest        # score, store nothing
//
// The backtest is the part that matters. A forecaster nobody has scored is a
// random number generator with good manners, and the autopilot is not allowed
// out of shadow mode on one.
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
	"beauty-ai/internal/forecast"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		tenantCode = flag.String("tenant", brand.Tenant, "tenant code")
		horizon    = flag.Int("horizon", 21, "days ahead to forecast")
		service    = flag.Float64("service", 0.95, "service level, 0..1")
		backtest   = flag.Bool("backtest", false, "score against a holdout instead of storing")
		folds      = flag.Int("folds", 4, "backtest cutoffs, walked forward")
		step       = flag.Int("step", 0, "days between cutoffs; defaults to the horizon")
		save       = flag.Bool("save", false, "persist backtest scores")
		real       = flag.String("real", "", "score against the shop's own month, e.g. 2026-08 (cmd/realsales must have run)")
		realSource = flag.String("real-source", brand.OnlineSource, "the source whose real sales the -real month describes")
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
	var from, to time.Time
	err = pool.QueryRow(ctx, `
		SELECT t.id, MIN(sd.day), MAX(sd.day)
		  FROM tenants t JOIN sales_daily sd ON sd.tenant_id = t.id
		 WHERE t.code = $1 GROUP BY t.id`, *tenantCode).Scan(&tenantID, &from, &to)
	if err != nil {
		fmt.Fprintf(os.Stderr, "tenant %q has no history: %v\n", *tenantCode, err)
		return 1
	}

	engine := forecast.New(pool)

	if !*backtest {
		opts := forecast.DefaultOptions(tenantID, to.AddDate(0, 0, 1))
		opts.HorizonDays = *horizon
		opts.ServiceLevel = *service

		res, err := engine.Run(ctx, opts)
		if err != nil {
			fmt.Fprintln(os.Stderr, "forecast:", err)
			return 1
		}

		fmt.Printf("прогноз на %d дней от %s\n", *horizon, opts.AsOf.Format("2006-01-02"))
		fmt.Printf("  товаров в работе   %d\n", res.Products)
		fmt.Printf("  записано прогнозов %d\n", res.Written)
		fmt.Printf("  с сезонностью      %d\n", res.Seasonal)
		fmt.Printf("  прерывистых рядов  %d\n", res.Intermitt)
		fmt.Printf("  за                 %.1fs\n", res.Elapsed.Seconds())
		return 0
	}

	// Walk-forward validation: several cutoffs, each scored on the window that
	// follows it. One cutoff is an anecdote — it can land on a quiet fortnight
	// and flatter any estimator. Several, spread across the year, cannot all
	// be lucky in the same direction.
	bt := forecast.NewBacktest(engine)

	// One real month. The cutoff is its first day, the horizon its length,
	// and the actuals are what the shop's own export says each product sold —
	// the one score that is not the simulator marking its own homework.
	if *real != "" {
		month, err := time.Parse("2006-01", *real)
		if err != nil {
			fmt.Fprintln(os.Stderr, "-real expects YYYY-MM:", err)
			return 1
		}
		days := month.AddDate(0, 1, 0).Sub(month).Hours() / 24
		actual, err := bt.RealActuals(ctx, tenantID, *realSource, month)
		if err != nil {
			fmt.Fprintln(os.Stderr, "real actuals:", err)
			return 1
		}
		if len(actual) == 0 {
			fmt.Fprintf(os.Stderr, "no products for %s; load the catalogue first\n", *realSource)
			return 1
		}
		var withSales int
		for _, u := range actual {
			if u > 0 {
				withSales++
			}
		}
		fmt.Printf("бэктест против реального месяца %s, магазин %s: %d товаров, из них с продажами %d\n\n",
			month.Format("2006-01"), *realSource, len(actual), withSales)
		s, err := bt.RunAgainst(ctx, forecast.BacktestOptions{
			TenantID: tenantID, Cutoff: month, HorizonDays: int(days), ServiceLevel: *service,
		}, actual)
		if err != nil {
			fmt.Fprintln(os.Stderr, "backtest:", err)
			return 1
		}
		fmt.Printf("%-12s %8s %9s %9s %9s %9s %9s %10s\n",
			"срез", "товаров", "MAE", "vs наив", "vs сезон", "vs средн", "смещение", "дефицит")
		fmt.Printf("%-12s %8d %9.2f %9.3f %9.3f %9.3f %9.3f %10.0f\n",
			s.Cutoff.Format("2006-01-02"), s.Products, s.MAE,
			s.RelMAENaive, s.RelMAESeasonal, s.RelMAEMovAvg, s.Bias, s.UnitsShort)
		fmt.Printf("\nфакт за месяц %.0f шт, прогноз %.0f шт (%+.0f%%); товаров с продажами среди оценённых %d; методы %v\n",
			s.ActualUnits, s.ForecastUnits, pctDiff(s.ForecastUnits, s.ActualUnits), s.WithSales, s.ByMethod)
		switch {
		case s.Products == 0:
			fmt.Println("вывод: оценивать нечего — у товаров нет 120 дней истории до среза")
		case s.RelMAESeasonal > 0 && s.RelMAESeasonal < 1:
			fmt.Println("вывод: на реальном месяце прогноз лучше сезонной наивной базы")
		default:
			fmt.Println("ВЫВОД: на реальном месяце прогноз НЕ лучше наивной базы — история, на которой он учился, не похожа на этот канал")
		}
		if *save {
			if err := bt.Persist(ctx, tenantID, "ensemble-real", s); err != nil {
				fmt.Fprintln(os.Stderr, "persist:", err)
				return 1
			}
		}
		return 0
	}

	fmt.Printf("бэктест: история %s — %s, горизонт %d дн., %d среза\n\n",
		from.Format("2006-01-02"), to.Format("2006-01-02"), *horizon, *folds)

	fmt.Printf("%-12s %8s %9s %9s %9s %9s %9s %10s\n",
		"срез", "товаров", "MAE", "vs наив", "vs сезон", "vs средн", "смещение", "дефицит")

	var sumSeasonalRel float64
	var counted int

	// Spacing the cutoffs matters more than their number.
	//
	// Four cutoffs a fortnight apart all sit inside one seasonal regime, and
	// an estimator that cannot see a season at all will score respectably on
	// them — the summer it is asked about looks exactly like the summer it
	// just watched. The months that separate a seasonal model from a flat one
	// are the transitions: February into the March spike, May into the sun
	// care ramp. A backtest that never crosses one has not tested the thing
	// the model exists for.
	gap := *step
	if gap <= 0 {
		gap = *horizon
	}

	for i := *folds; i >= 1; i-- {
		cutoff := to.AddDate(0, 0, -gap*i)
		if cutoff.Before(from.AddDate(0, 0, 400)) {
			fmt.Printf("%-12s пропущен: до среза меньше 400 дней истории, сезон не отделим от тренда\n",
				cutoff.Format("2006-01-02"))
			continue
		}

		s, err := bt.Run(ctx, forecast.BacktestOptions{
			TenantID:     tenantID,
			Cutoff:       cutoff,
			HorizonDays:  *horizon,
			ServiceLevel: *service,
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, "backtest:", err)
			return 1
		}

		fmt.Printf("%-12s %8d %9.2f %9.3f %9.3f %9.3f %9.3f %10.0f\n",
			cutoff.Format("2006-01-02"), s.Products, s.MAE,
			s.RelMAENaive, s.RelMAESeasonal, s.RelMAEMovAvg, s.Bias, s.UnitsShort)

		if s.RelMAESeasonal > 0 {
			sumSeasonalRel += s.RelMAESeasonal
			counted++
		}

		if *save {
			if err := bt.Persist(ctx, tenantID, "ensemble", s); err != nil {
				fmt.Fprintln(os.Stderr, "persist:", err)
				return 1
			}
		}
	}

	if counted > 0 {
		avg := sumSeasonalRel / float64(counted)
		fmt.Printf("\nсредняя ошибка относительно сезонной наивной базы: %.3f\n", avg)
		switch {
		case avg < 0.85:
			fmt.Println("вывод: прогнозист уверенно лучше базы — можно опираться на его числа")
		case avg < 1.0:
			fmt.Println("вывод: лучше базы, но с небольшим запасом — стоит смотреть на дефицит, а не только на MAE")
		default:
			fmt.Println("ВЫВОД: НЕ лучше наивной базы. Автопилот на этих числах включать нельзя")
		}
	}

	return 0
}

func pctDiff(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return (a/b - 1) * 100
}
