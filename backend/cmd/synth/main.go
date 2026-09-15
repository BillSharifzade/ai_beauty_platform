// Command synth builds a cosmetics chain and puts it in the database: a
// catalogue, its suppliers, and months of trading.
//
//	go run ./cmd/synth -months 18 -skus 900 -seed 42
//	go run ./cmd/synth -months 32 -catalogue data/catalogue
//
// Without -catalogue the chain never existed: the goods are invented along
// with everything else. With it the goods are a real retailer's, pulled off
// its public API by cmd/shopfeed, and only the trading is simulated — the shop
// publishes what it sells and not how it has sold, and three of the four
// things this system does read the how. See internal/shopfeed for the mapping.
//
// The seed is the point either way. The same seed produces the same world, so
// a forecast result can be reproduced, a regression can be bisected, and two
// runs of the backtest differ because the estimator changed and not because
// the dice did.
package main

import (
	"context"
	"flag"
	"fmt"
	"math/rand/v2"
	"os"
	"time"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/shopfeed"
	"beauty-ai/internal/synth"

	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	os.Exit(run())
}

func run() int {
	var (
		months     = flag.Int("months", 18, "months of history to simulate")
		skus       = flag.Int("skus", 900, "approximate catalogue size (ignored with -catalogue)")
		seed       = flag.Uint64("seed", 42, "random seed; the same seed rebuilds the same world")
		regulars   = flag.Int("regulars", 1800, "pseudonymous returning customers")
		tenantCode = flag.String("tenant", brand.Tenant, "tenant code to write into (destructive)")
		tenantName = flag.String("tenant-name", brand.Name, "tenant display name")

		catalogue = flag.String("catalogue", "", "directory pulled by cmd/shopfeed; the real goods instead of invented ones")
		demand    = flag.Float64("demand-scale", 1.0, "multiplier on every product's demand rate (with -catalogue)")
		dryRun    = flag.Bool("dry-run", false, "build the catalogue and report on it; simulate and write nothing")
		calibrate = flag.Bool("calibrate", false, "shape demand, hours and weekdays by the shop's own exports (run cmd/realsales first; with -catalogue)")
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

	// End yesterday rather than today: a partial day of trading at the edge of
	// the history is a dip the forecaster has to explain and nothing has told
	// it about.
	to := time.Now().UTC().AddDate(0, 0, -1).Truncate(24 * time.Hour)
	from := to.AddDate(0, -*months, 0)

	rng := rand.New(rand.NewPCG(*seed, *seed^0x9e3779b9))

	started := time.Now()

	var (
		products    []synth.GeneratedProduct
		shops       = synth.DefaultShops
		settle      func(shop, product int) (int, bool)
		calibration *calibrationData
	)

	if *catalogue == "" {
		fmt.Printf("каталог: ~%d SKU, период %s — %s, seed %d\n",
			*skus, from.Format("2006-01-02"), to.Format("2006-01-02"), *seed)
		products = synth.BuildCatalogue(rng, *skus)
	} else {
		fmt.Printf("каталог: %s, период %s — %s, seed %d\n",
			*catalogue, from.Format("2006-01-02"), to.Format("2006-01-02"), *seed)

		dump, err := shopfeed.Load(*catalogue)
		if err != nil {
			fmt.Fprintln(os.Stderr, "read catalogue:", err)
			return 1
		}
		fmt.Printf("  прочитано: %d товаров, %d брендов, %d магазинов\n",
			len(dump.Items), len(dump.Brands), len(dump.Shops))

		shops, err = shopfeed.Shops(dump)
		if err != nil {
			fmt.Fprintln(os.Stderr, "shops:", err)
			return 1
		}
		for _, s := range shops {
			fmt.Printf("    %-12s %-40s поток %.2f\n", s.Code, s.Name, s.Scale)
		}

		// The ingredient vocabulary the consultant uses, so a composition is
		// read into the same actives the fact sheet names.
		actives, err := knownActives(ctx, pool)
		if err != nil {
			fmt.Fprintln(os.Stderr, "actives:", err)
			return 1
		}

		opts := shopfeed.Options{
			Actives:     actives,
			DemandScale: *demand,
			From:        from,
		}
		if *calibrate {
			cal, err := loadCalibration(ctx, pool, *tenantCode, *tenantCode+":"+shopfeed.CodeOnline)
			if err != nil {
				fmt.Fprintln(os.Stderr, "calibrate:", err)
				return 1
			}
			opts.Calibration = cal.demand
			calibration = cal
			fmt.Printf("  калибровка: %s, %d товаров с реальными продажами, %d заказов в логе\n",
				cal.demand.Month.Format("2006-01"), len(cal.demand.Units), cal.orders)
		}
		products = shopfeed.Catalogue(rng, dump, shops, opts)

		settle = func(shop, product int) (int, bool) {
			p := products[product]
			if shop >= len(p.RealStock) {
				return 0, false
			}
			return p.RealStock[shop], true
		}

		report(products, from)
	}
	fmt.Printf("  собрано товаров: %d\n", len(products))

	if *dryRun {
		fmt.Println("\n-dry-run: симуляция и запись пропущены")
		return 0
	}

	params := synth.DefaultSimulateParams(from, to)
	params.Regulars = *regulars
	if calibration != nil {
		params.HourWeights = &calibration.hours
		params.WeekdayWeights = &calibration.weekdays
		params.WalkInJoin = 0.375
	}

	world := synth.Simulate(rng, products, shops, params)
	fmt.Printf("  симуляция: %d чеков, %d партий, %.1fs\n",
		len(world.Receipts), len(world.Batches), time.Since(started).Seconds())

	if settle != nil {
		added, removed := world.SettleStock(rng, settle)
		fmt.Printf("  остатки сведены к реальным: +%d, −%d шт\n", added, removed)
	}

	res, err := synth.NewWriter(pool).Write(ctx, rng, world, *tenantCode, *tenantName)
	if err != nil {
		fmt.Fprintln(os.Stderr, "write:", err)
		return 1
	}

	fmt.Printf("\nзаписано в тенант %q (id %d) за %.1fs\n",
		*tenantCode, res.TenantID, time.Since(started).Seconds())
	fmt.Printf("  магазинов        %d\n", res.Shops)
	fmt.Printf("  товаров          %d (× магазины = %d строк)\n", res.Products, res.Products*res.Shops)
	fmt.Printf("  поставщиков      %d\n", res.Suppliers)
	fmt.Printf("  партий           %d\n", res.Batches)
	fmt.Printf("  чеков            %d\n", res.Receipts)
	fmt.Printf("  строк в чеках    %d\n", res.ReceiptLines)
	fmt.Printf("  дней в ряду      %d\n", res.SalesDays)

	// What the simulated human buyer achieved. This is the bar: an autopilot
	// that does not beat it is not worth the risk of letting it spend.
	fmt.Printf("\nбаза для сравнения — как отработал обычный закупщик:\n")
	fmt.Printf("  упущено продаж   %d шт (пустая полка)\n", res.BaselineLostUnits)
	fmt.Printf("  списано по сроку %d шт\n", res.BaselineExpiredUnits)
	fmt.Printf("  заказов сделано  %d\n", res.BaselineOrders)

	return 0
}

// knownActives reads the consultant's ingredient vocabulary, so a composition
// is read into the same actives the fact sheet names.
func knownActives(ctx context.Context, pool *pgxpool.Pool) ([]shopfeed.Active, error) {
	rows, err := pool.Query(ctx, `SELECT inci, name_ru FROM beauty_actives ORDER BY inci`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []shopfeed.Active
	for rows.Next() {
		var a shopfeed.Active
		if err := rows.Scan(&a.INCI, &a.RU); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// report says what the mapping made of the catalogue, so a bad calibration is
// visible before the simulation has run, not after the database is written.
func report(products []synth.GeneratedProduct, from time.Time) {
	types := map[string]int{}
	profiles := map[string]int{}
	var perDay float64
	later, discounted, withInci, withShade, withImage := 0, 0, 0, 0, 0

	for _, p := range products {
		types[p.Type]++
		profiles[p.Profile]++
		perDay += p.BaseRate
		if p.LaunchedOn.After(from) {
			later++
		}
		if p.OldPrice > 0 {
			discounted++
		}
		if p.Ingredients != "" {
			withInci++
		}
		if p.Shade != "" {
			withShade++
		}
		if p.ImageURL != "" {
			withImage++
		}
	}

	fmt.Printf("  видов товара %d, профили спроса %v\n", len(types), profiles)
	fmt.Printf("  базовый спрос в магазине потока 1.0: %.0f шт/день по всему каталогу\n", perDay)
	fmt.Printf("  появились после начала истории %d, со скидкой %d, с составом %d, с оттенком %d, с фото %d\n",
		later, discounted, withInci, withShade, withImage)
}

// calibrationData is what the shop's own exports say about its trading:
// per-product monthly units, and when in the day and the week orders come.
type calibrationData struct {
	demand   *shopfeed.Calibration
	hours    [24]float64
	weekdays [7]float64
	orders   int
}

// loadCalibration reads the latest real month. It runs before the tenant is
// purged; the real tables carry no foreign keys and survive the reload.
func loadCalibration(ctx context.Context, pool *pgxpool.Pool, tenant, source string) (*calibrationData, error) {
	var month *time.Time
	if err := pool.QueryRow(ctx, `
		SELECT max(month) FROM real_sku_sales
		 WHERE tenant_code = $1 AND source_code = $2 AND ext_id IS NOT NULL`, tenant, source).Scan(&month); err != nil {
		return nil, err
	}
	if month == nil {
		return nil, fmt.Errorf("no real sales for %s — run cmd/realsales first", source)
	}
	cal := &calibrationData{demand: &shopfeed.Calibration{Month: *month, Units: map[string]float64{}, UnmatchedShare: 0.35}}

	rows, err := pool.Query(ctx, `
		SELECT ext_id, sum(units)::float8 FROM real_sku_sales
		 WHERE tenant_code = $1 AND source_code = $2 AND month = $3 AND ext_id IS NOT NULL
		 GROUP BY 1`, tenant, source, *month)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var ext string
		var u float64
		if err := rows.Scan(&ext, &u); err != nil {
			rows.Close()
			return nil, err
		}
		cal.demand.Units[ext] = u
	}
	rows.Close()

	// Hour and weekday shapes, each scaled to average one so they bend the
	// built-in rate rather than replace its level.
	rows, err = pool.Query(ctx, `
		SELECT extract(hour FROM placed_at AT TIME ZONE 'Asia/Dushanbe')::int,
		       extract(dow FROM placed_at AT TIME ZONE 'Asia/Dushanbe')::int,
		       count(*)::int
		  FROM online_orders WHERE tenant_code = $1 GROUP BY 1, 2`, tenant)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var h, d, n int
		if err := rows.Scan(&h, &d, &n); err != nil {
			rows.Close()
			return nil, err
		}
		if h >= 0 && h < 24 {
			cal.hours[h] += float64(n)
		}
		if d >= 0 && d < 7 {
			cal.weekdays[d] += float64(n)
		}
		cal.orders += n
	}
	rows.Close()
	if cal.orders == 0 {
		return nil, fmt.Errorf("no online orders loaded — run cmd/realsales first")
	}
	normalise(cal.hours[:])
	normalise(cal.weekdays[:])
	return cal, nil
}

func normalise(w []float64) {
	total := 0.0
	for _, v := range w {
		total += v
	}
	if total <= 0 {
		for i := range w {
			w[i] = 1
		}
		return
	}
	mean := total / float64(len(w))
	for i := range w {
		w[i] = w[i] / mean
	}
}
