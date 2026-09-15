// realsales loads the shop's own exports next to the simulated world.
//
//	go run ./cmd/realsales -dir ../real_docs -tenant lumi
//
// Two kinds of file are understood, told apart by their sheets: the customer
// report («Заказы по клиентам» — one row per online order) and the monthly
// ABC («ABC по единицам» — one row per product sold). Orders go to
// online_orders as they are. ABC lines go to real_sku_sales, joined to our
// catalogue by name: the report prints the product name with its volume
// appended («… cream 50мл»), the catalogue keeps the volume in its own column,
// so the join strips the trailing size and compares the rest.
//
// Loading is idempotent per month: the month's rows are replaced, never
// appended to. Nothing here touches receipts, sales_daily or anything the
// simulator writes; the real numbers sit beside the simulation and are read
// by the backtest, the online-channel page and the simulator's calibration.
package main

import (
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"beauty-ai/internal/brand"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/shopfeed"
)

func main() { os.Exit(run()) }

func run() int {
	var (
		dir    = flag.String("dir", "../real_docs", "folder with the shop's xlsx exports")
		tenant = flag.String("tenant", brand.Tenant, "tenant code")
		source = flag.String("source", brand.OnlineSource, "source code the online orders and the ABC belong to")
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

	files, _ := filepath.Glob(filepath.Join(*dir, "*.xlsx"))
	if len(files) == 0 {
		fmt.Fprintf(os.Stderr, "no .xlsx files in %s\n", *dir)
		return 1
	}
	sort.Strings(files)

	cat, err := loadCatalogue(ctx, pool, *source)
	if err != nil {
		fmt.Fprintln(os.Stderr, "catalogue:", err)
		return 1
	}
	fmt.Printf("каталог %s: %d товаров для сопоставления\n", *source, len(cat.exact))

	for _, f := range files {
		x, err := excelize.OpenFile(f)
		if err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", filepath.Base(f), err)
			return 1
		}
		sheets := x.GetSheetList()
		switch {
		case contains(sheets, "Заказы по клиентам"):
			if err := importOrders(ctx, pool, x, *tenant, filepath.Base(f)); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", filepath.Base(f), err)
				return 1
			}
		case contains(sheets, "ABC по единицам"):
			if err := importABC(ctx, pool, x, cat, *tenant, *source, filepath.Base(f)); err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", filepath.Base(f), err)
				return 1
			}
		default:
			fmt.Printf("%s: листы %v — не отчёт по клиентам и не ABC, пропущен\n", filepath.Base(f), sheets)
		}
		_ = x.Close()
	}
	return 0
}

/* ---- Orders ---------------------------------------------------------------- */

var dushanbe = mustLoad("Asia/Dushanbe")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func importOrders(ctx context.Context, pool *pgxpool.Pool, x *excelize.File, tenant, file string) error {
	rows, err := x.GetRows("Заказы по клиентам", excelize.Options{RawCellValue: true})
	if err != nil {
		return err
	}
	if len(rows) < 3 {
		return fmt.Errorf("orders sheet is empty")
	}
	month, ok := monthOf(cell(rows[0], 0))
	if !ok {
		month, ok = monthOf(file)
	}
	if !ok {
		return fmt.Errorf("cannot tell which month this is from %q", cell(rows[0], 0))
	}

	type order struct {
		name, ref, extID, method, pickup, status, outcome, sourceCode string
		at                                                            time.Time
		total, points                                                 float64
	}
	var orders []order
	for _, r := range rows[2:] {
		ref := strings.TrimSpace(cell(r, 1))
		extID := strings.TrimSpace(cell(r, 8))
		if !strings.HasPrefix(ref, "CL-") || extID == "" {
			continue
		}
		at, ok := excelTime(cell(r, 2))
		if !ok {
			continue
		}
		status := strings.TrimSpace(cell(r, 7))
		method := strings.TrimSpace(cell(r, 5))
		pickup := strings.TrimSpace(cell(r, 6))
		if pickup == "—" || pickup == "-" {
			pickup = ""
		}
		o := order{
			name: strings.TrimSpace(cell(r, 0)), ref: ref, extID: extID,
			at: at, total: num(cell(r, 3)), points: num(cell(r, 4)),
			method: deliveryOf(method), pickup: pickup, status: status,
			outcome: outcomeOf(status), sourceCode: storeOf(pickup),
		}
		orders = append(orders, o)
	}
	if len(orders) == 0 {
		return fmt.Errorf("no orders recognised")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `DELETE FROM online_orders WHERE tenant_code = $1 AND month = $2`, tenant, month); err != nil {
		return err
	}
	src := make([][]any, 0, len(orders))
	for _, o := range orders {
		var sc any
		if o.sourceCode != "" {
			sc = o.sourceCode
		}
		src = append(src, []any{tenant, month, o.extID, o.ref, o.name, o.at, o.total, o.points, o.method, o.pickup, sc, o.status, o.outcome})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"online_orders"},
		[]string{"tenant_code", "month", "ext_id", "customer_ref", "customer_name", "placed_at", "total", "points_used", "delivery", "pickup_point", "source_code", "status", "outcome"},
		pgx.CopyFromRows(src)); err != nil {
		return fmt.Errorf("copy orders: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	var canc, done int
	var sum, cancSum float64
	for _, o := range orders {
		sum += o.total
		switch o.outcome {
		case "cancelled":
			canc++
			cancSum += o.total
		case "completed":
			done++
		}
	}
	fmt.Printf("%s → %s: %d заказов на %.0f, выполнено %d, отменено %d (%.0f%% заказов, %.0f%% суммы)\n",
		file, month.Format("2006-01"), len(orders), sum, done, canc,
		100*float64(canc)/float64(len(orders)), 100*cancSum/math.Max(sum, 1))
	return nil
}

func deliveryOf(method string) string {
	m := strings.ToLower(method)
	switch {
	case strings.Contains(m, "самовывоз"), strings.Contains(m, "pickup"):
		return "pickup"
	default:
		return "delivery"
	}
}

func outcomeOf(status string) string {
	s := strings.ToLower(status)
	switch {
	case strings.Contains(s, "отмен"), strings.Contains(s, "не забран"):
		return "cancelled"
	case strings.Contains(s, "доставлен"), strings.Contains(s, "выдан"):
		return "completed"
	default:
		return "open"
	}
}

// storeOf maps the pickup point as the back office spells it to our store.
func storeOf(pickup string) string {
	p := strings.ToLower(pickup)
	switch {
	case strings.Contains(p, "ватан"), strings.Contains(p, "дехлави"):
		return brand.Tenant + ":" + shopfeed.CodeShop3
	case strings.Contains(p, "сиёма"), strings.Contains(p, "сиема"), strings.Contains(p, "siema"):
		return brand.Tenant + ":" + shopfeed.CodeShop1
	case strings.Contains(p, "садбарг"), strings.Contains(p, "sadbarg"):
		return brand.Tenant + ":" + shopfeed.CodeShop2
	}
	return ""
}

/* ---- ABC --------------------------------------------------------------------- */

func importABC(ctx context.Context, pool *pgxpool.Pool, x *excelize.File, cat *catalogue, tenant, source, file string) error {
	rows, err := x.GetRows("ABC по единицам", excelize.Options{RawCellValue: true})
	if err != nil {
		return err
	}
	month, ok := monthOf(file)
	if !ok {
		return fmt.Errorf("cannot tell the month from the file name %q", file)
	}

	type line struct {
		name, brand, extID string
		units, orders      int
		revenue, avg       float64
		packaging          bool
	}
	var lines []line
	var matched, unmatched int
	var samples []string
	for _, r := range rows {
		// The row number comes back as "1.0": a whole number written as a float.
		if v, err := strconv.ParseFloat(strings.TrimSpace(cell(r, 0)), 64); err != nil || v <= 0 || v != math.Trunc(v) {
			continue // headers, totals, packaging summary
		}
		name := strings.TrimSpace(cell(r, 2))
		if name == "" {
			continue
		}
		brand := strings.TrimSpace(cell(r, 1))
		l := line{
			name: name, brand: brand,
			units: int(math.Round(num(cell(r, 3)))), revenue: num(cell(r, 5)), avg: num(cell(r, 6)),
			orders: int(math.Round(num(cell(r, 7)))),
		}
		lower := strings.ToLower(name)
		l.packaging = strings.Contains(lower, "пакет") || strings.Contains(lower, "упаковк")
		if !l.packaging {
			if id, ok := cat.match(name); ok {
				l.extID = id
				matched++
			} else {
				unmatched++
				if len(samples) < 6 {
					samples = append(samples, name)
				}
			}
		}
		lines = append(lines, l)
	}
	if len(lines) == 0 {
		return fmt.Errorf("no ABC lines recognised")
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM real_sku_sales WHERE tenant_code = $1 AND month = $2 AND source_code = $3`, tenant, month, source); err != nil {
		return err
	}
	src := make([][]any, 0, len(lines))
	seen := map[string]bool{}
	for _, l := range lines {
		key := strings.ToLower(l.name)
		if seen[key] {
			continue // the same shade printed twice: keep the first line
		}
		seen[key] = true
		var ext any
		if l.extID != "" {
			ext = l.extID
		}
		var avg any
		if l.avg > 0 {
			avg = l.avg
		}
		src = append(src, []any{tenant, month, source, ext, l.name, l.brand, l.units, l.revenue, avg, l.orders, l.packaging})
	}
	if _, err := tx.CopyFrom(ctx, pgx.Identifier{"real_sku_sales"},
		[]string{"tenant_code", "month", "source_code", "ext_id", "name", "brand", "units", "revenue", "avg_price", "orders", "packaging"},
		pgx.CopyFromRows(src)); err != nil {
		return fmt.Errorf("copy ABC: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}

	var units int
	var revenue float64
	for _, l := range lines {
		units += l.units
		revenue += l.revenue
	}
	fmt.Printf("%s → %s: %d позиций, %d шт, выручка %.0f; сопоставлено с каталогом %d, не найдено %d\n",
		file, month.Format("2006-01"), len(src), units, revenue, matched, unmatched)
	for _, s := range samples {
		fmt.Printf("    не найдено: %s\n", s)
	}
	return nil
}

/* ---- Names ------------------------------------------------------------------- */

type catalogue struct {
	exact  map[string]string   // normalised name → ext_id
	prefix map[string][]string // first 40 runes → ext_ids
}

func loadCatalogue(ctx context.Context, pool *pgxpool.Pool, source string) (*catalogue, error) {
	rows, err := pool.Query(ctx, `
		SELECT p.ext_id, p.name
		  FROM products p
		  JOIN sources s ON s.id = p.source
		 WHERE s.code = $1 AND p.deleted_at IS NULL`, source)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := &catalogue{exact: map[string]string{}, prefix: map[string][]string{}}
	for rows.Next() {
		var ext, name string
		if err := rows.Scan(&ext, &name); err != nil {
			return nil, err
		}
		n := normName(name)
		if _, dup := c.exact[n]; !dup {
			c.exact[n] = ext
		}
		p := prefixOf(n)
		c.prefix[p] = append(c.prefix[p], ext)
	}
	return c, rows.Err()
}

func (c *catalogue) match(reportName string) (string, bool) {
	n := normName(reportName)
	if id, ok := c.exact[n]; ok {
		return id, true
	}
	// The report sometimes carries a shade or a pack size the catalogue
	// folds into one listing; a unique prefix is the same product.
	if ids := c.prefix[prefixOf(n)]; len(ids) == 1 {
		return ids[0], true
	}
	return "", false
}

var (
	spaceRe = regexp.MustCompile(`\s+`)
	sizeRe  = regexp.MustCompile(`(?i)[\s,(]*\d+(?:[.,]\d+)?\s*(?:мл|ml|г|гр|g|кг|kg|л|l|шт|см)\.?\)?\s*$`)
)

// normName lowers, tidies and strips a trailing size: «Cream 50мл» and
// «Cream» are one product.
func normName(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = spaceRe.ReplaceAllString(s, " ")
	for {
		t := strings.TrimSpace(sizeRe.ReplaceAllString(s, ""))
		if t == s || t == "" {
			break
		}
		s = t
	}
	return s
}

func prefixOf(n string) string {
	if utf8.RuneCountInString(n) <= 40 {
		return n
	}
	r := []rune(n)
	return string(r[:40])
}

/* ---- Cells --------------------------------------------------------------------- */

func cell(r []string, i int) string {
	if i < len(r) {
		return r[i]
	}
	return ""
}

func num(s string) float64 {
	s = strings.ReplaceAll(strings.TrimSpace(s), ",", ".")
	s = strings.ReplaceAll(s, " ", "")
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return v
}

// excelTime reads a date cell: a serial number, or a text date as a fallback.
// The sheet's times are the shop's local clock; they are stored as such.
func excelTime(s string) (time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		t, err := excelize.ExcelDateToTime(f, false)
		if err != nil {
			return time.Time{}, false
		}
		return time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), t.Minute(), t.Second(), 0, dushanbe), true
	}
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04", "02.01.2006 15:04", "2006-01-02"} {
		if t, err := time.ParseInLocation(layout, s, dushanbe); err == nil {
			return t, true
		}
	}
	return time.Time{}, false
}

var monthNames = []struct {
	stem string
	m    time.Month
}{
	{"январ", 1}, {"феврал", 2}, {"март", 3}, {"апрел", 4}, {"ма", 5}, {"июн", 6},
	{"июл", 7}, {"август", 8}, {"сентябр", 9}, {"октябр", 10}, {"ноябр", 11}, {"декабр", 12},
}

var yearRe = regexp.MustCompile(`(20\d\d)`)

// monthOf finds «август 2026» in a title or a file name.
func monthOf(s string) (time.Time, bool) {
	l := strings.ToLower(strings.ReplaceAll(s, "_", " "))
	ym := yearRe.FindStringSubmatch(l)
	if ym == nil {
		return time.Time{}, false
	}
	year, _ := strconv.Atoi(ym[1])
	for _, mn := range monthNames {
		// «ма» alone would match «март» and «май» both; the stems are tried
		// in order and «март» comes first.
		if mn.stem == "ма" {
			if strings.Contains(l, "май ") || strings.Contains(l, "мая ") || strings.HasSuffix(l, "май") || strings.Contains(l, " мае") {
				return time.Date(year, 5, 1, 0, 0, 0, 0, time.UTC), true
			}
			continue
		}
		if strings.Contains(l, mn.stem) {
			return time.Date(year, mn.m, 1, 0, 0, 0, 0, time.UTC), true
		}
	}
	return time.Time{}, false
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
