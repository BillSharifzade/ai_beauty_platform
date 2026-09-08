package synth

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json/v2"
	"fmt"
	"math/rand/v2"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Writer puts a simulated world into Postgres.
//
// Everything bulk goes through COPY rather than INSERT. Eighteen months of a
// five-shop chain is on the order of two million receipt lines, and the
// difference between COPY and a prepared INSERT there is minutes against
// hours. A seeder slow enough to be avoided is a seeder that stops being run,
// and the whole argument for making the generator a first-class component was
// that it would be run constantly.
type Writer struct {
	pool *pgxpool.Pool
}

func NewWriter(pool *pgxpool.Pool) *Writer { return &Writer{pool: pool} }

// Result reports what was written, for the command to print and for tests to
// assert on.
type Result struct {
	TenantID     int64
	Products     int
	Shops        int
	Suppliers    int
	Receipts     int
	ReceiptLines int
	Batches      int
	SalesDays    int
	Regulars     int

	BaselineLostUnits    int
	BaselineExpiredUnits int
	BaselineOrders       int
}

// Write is destructive within the tenant it writes.
//
// It drops the tenant and everything cascading from it before rebuilding.
// Re-running the generator against a half-populated database was the fastest
// way to get a world whose receipts referred to products from a previous run,
// and no amount of care in the simulator can survive that.
func (w *Writer) Write(ctx context.Context, rng *rand.Rand, world *World, tenantCode, tenantName string) (*Result, error) {
	tx, err := w.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	res := &Result{
		Products:             len(world.Products),
		Shops:                len(world.Shops),
		BaselineLostUnits:    world.BaselineLostUnits,
		BaselineExpiredUnits: world.BaselineExpiredUnits,
		BaselineOrders:       world.BaselineOrders,
	}

	if err := purgeTenant(ctx, tx, tenantCode); err != nil {
		return nil, err
	}

	if err := tx.QueryRow(ctx,
		`INSERT INTO tenants (code, name, currency, timezone)
		 VALUES ($1, $2, 'TJS', 'Asia/Dushanbe') RETURNING id`,
		tenantCode, tenantName,
	).Scan(&res.TenantID); err != nil {
		return nil, fmt.Errorf("insert tenant: %w", err)
	}

	sourceIDs, err := w.writeShops(ctx, tx, res.TenantID, tenantCode, world.Shops)
	if err != nil {
		return nil, err
	}

	productIDs, err := w.writeProducts(ctx, tx, sourceIDs, world)
	if err != nil {
		return nil, err
	}

	supplierIDs, err := w.writeSuppliers(ctx, tx, rng, res.TenantID, productIDs, world)
	if err != nil {
		return nil, err
	}
	res.Suppliers = len(supplierIDs)

	if err := w.writeBatches(ctx, tx, res.TenantID, productIDs, sourceIDs, world); err != nil {
		return nil, err
	}
	res.Batches = len(world.Batches)

	nR, nL, err := w.writeReceipts(ctx, tx, res.TenantID, productIDs, sourceIDs, world)
	if err != nil {
		return nil, err
	}
	res.Receipts, res.ReceiptLines = nR, nL

	days, err := w.writeSalesDaily(ctx, tx, res.TenantID, productIDs, world)
	if err != nil {
		return nil, err
	}
	res.SalesDays = days

	if err := w.writePolicy(ctx, tx, res.TenantID, world); err != nil {
		return nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}

	return res, nil
}

// purgeTenant removes a tenant and everything belonging to it.
//
// Not one cascading DELETE, for two reasons the schema makes unavoidable.
// `products.source` is ON DELETE RESTRICT — deliberately, in the inherited
// schema: dropping a shop must not silently take its catalogue and every cart
// referring to it with it. And the partitioned tables carry `tenant_id` as a
// plain column rather than a foreign key, because a foreign key from a
// partitioned table costs an index on every partition to enforce a constraint
// the writer already guarantees.
//
// So the order is explicit, and it is bottom-up: anything referencing a row is
// gone before that row is.
func purgeTenant(ctx context.Context, tx pgx.Tx, code string) error {
	var id int64
	err := tx.QueryRow(ctx, `SELECT id FROM tenants WHERE code = $1`, code).Scan(&id)
	if err != nil {
		if err == pgx.ErrNoRows {
			return nil
		}
		return fmt.Errorf("look up tenant: %w", err)
	}

	stmts := []string{
		`DELETE FROM receipt_lines WHERE tenant_id = $1`,
		`DELETE FROM receipts      WHERE tenant_id = $1`,
		`DELETE FROM decision_log  WHERE tenant_id = $1`,

		// What everything downstream did with the previous catalogue.
		//
		// These are the whole of the schema's RESTRICT edges into a seeded
		// tenant — a product held by a purchase order line or a commerce session
		// item, a shop held by a cart line, a supplier held by an order, an
		// agent held by a session — and they are not collateral damage. Each
		// names a row that is about to stop existing, so keeping it would leave
		// a decision record about a SKU nobody can look up. Without them the
		// seeder refuses to run a second time on any database an autopilot or a
		// buyer has touched — which is every database worth re-seeding — and the
		// refusal arrives as a foreign key violation naming a table the
		// generator never writes.
		`DELETE FROM purchase_order_lines
		       WHERE order_id IN (SELECT id FROM purchase_orders WHERE tenant_id = $1)`,
		`DELETE FROM purchase_orders WHERE tenant_id = $1`,
		`DELETE FROM commerce_session_items
		       WHERE session_id IN (SELECT id FROM commerce_sessions WHERE tenant_id = $1)`,
		`DELETE FROM commerce_sessions WHERE tenant_id = $1`,
		`DELETE FROM cart_items WHERE source_id IN (SELECT id FROM sources WHERE tenant_id = $1)`,

		`DELETE FROM products WHERE source IN (SELECT id FROM sources WHERE tenant_id = $1)`,
		`DELETE FROM tenants WHERE id = $1`,
	}

	for _, s := range stmts {
		if _, err := tx.Exec(ctx, s, id); err != nil {
			return fmt.Errorf("purge tenant (%s): %w", s, err)
		}
	}

	return nil
}

// writeShops creates one source per shop, namespaced by tenant.
//
// `sources.code` is globally unique in the inherited schema, so two tenants
// with a branch called "center" would silently share it: the second seed
// adopts the first's source, and its catalogue collides on (source, ext_id).
// The namespace is a prefix rather than a schema change because the constraint
// is doing useful work — a source code is what an admin types, and two live
// ones with the same name would be a support call, not a feature.
func (w *Writer) writeShops(ctx context.Context, tx pgx.Tx, tenantID int64, tenantCode string, shops []Shop) ([]int16, error) {
	ids := make([]int16, len(shops))
	for i, s := range shops {
		var id int16
		err := tx.QueryRow(ctx,
			`INSERT INTO sources (code, name, category, description, status, tenant_id)
			 VALUES ($1, $2, 'косметика', $3, 'live', $4)
			 ON CONFLICT (code) DO UPDATE
			   SET name = EXCLUDED.name, tenant_id = EXCLUDED.tenant_id, status = 'live'
			 RETURNING id`,
			fmt.Sprintf("%s:%s", tenantCode, s.Code), s.Name,
			fmt.Sprintf("Магазин косметики и ухода, %s", s.Name),
			tenantID,
		).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("insert shop %s: %w", s.Code, err)
		}
		ids[i] = id
	}

	// Shops the tenant had last time and does not have now. A source with no
	// products is still a shop the planner lists and the admin sees, so the
	// ones this world does not name are switched off rather than left live
	// and empty. Disabled rather than deleted: carts and grants still point at
	// them, and the schema restricts the delete for exactly that reason. By
	// code prefix rather than by tenant id, because the tenant row was just
	// recreated and the old shops may no longer point at any tenant at all.
	codes := make([]string, 0, len(shops))
	for _, s := range shops {
		codes = append(codes, fmt.Sprintf("%s:%s", tenantCode, s.Code))
	}
	if _, err := tx.Exec(ctx, `
		UPDATE sources
		   SET status = 'disabled', updated_at = now()
		 WHERE code LIKE $1 || ':%'
		   AND NOT (code = ANY($2::text[]))
		   AND status <> 'disabled'`,
		tenantCode, codes); err != nil {
		return nil, fmt.Errorf("disable stale shops: %w", err)
	}

	return ids, nil
}

// writeProducts writes the catalogue once per shop.
//
// The inherited schema keys a product by (source, ext_id), so the same SKU in
// five shops is five rows. That is not redundancy to be optimised away: price
// and stock genuinely differ per shop, and the search the buyer runs is always
// scoped to one of them.
func (w *Writer) writeProducts(ctx context.Context, tx pgx.Tx, sourceIDs []int16, world *World) ([][]int64, error) {
	if err := ensureProductTypes(ctx, tx, world); err != nil {
		return nil, err
	}

	rows := make([][]any, 0, len(sourceIDs)*len(world.Products))

	for si := range sourceIDs {
		for _, p := range world.Products {
			actives, err := json.Marshal(p.Actives)
			if err != nil {
				return nil, fmt.Errorf("marshal actives: %w", err)
			}

			// A structured product arrives already read: the source said what
			// it is, and the enrichment worker's job is to read names that
			// nobody has. Marking it enriched — hash and canonical together,
			// the way SaveProductStructure writes them — keeps the worker from
			// replacing a shop's own «крем для лица» with its guess at one.
			// The canonical sentence is the same shape the worker builds, so
			// the embedding it will still compute matches everything else's.
			var enrichHash, canonical, enrichedAt any
			if p.Structured {
				enrichHash = md5Of(p.Name)
				canonical = canonicalOf(p.Type, p.Qualifiers, p.Name)
				enrichedAt = time.Now().UTC()
			}

			var listedOn any
			if !p.LaunchedOn.IsZero() {
				listedOn = p.LaunchedOn
			}

			rows = append(rows, []any{
				sourceIDs[si], p.ExtID, p.Name, p.RetailPrice, 0,
				p.Type, strs(p.Qualifiers), p.Brand, p.Domain,
				// NULL rather than 0 for a product with no size: the card
				// prints the column, and «бальзам для губ, 0 мл» is what a
				// zero looks like on it.
				nullFloat(p.VolumeML), p.UnitCount, string(actives),
				strs(p.SkinTypes), strs(p.Concerns), p.Texture,
				nullInt(p.SPF), p.IsDecorative,
				nullStr(p.Shade), nullStr(p.ShadeFamily), nullStr(p.Finish),
				nullStr(p.Fragrance), nullInt(p.PAOMonths),
				nullStr(p.Description), strs(p.Images), nullStr(p.ImageURL),
				nullStr(p.Ingredients), nullStr(p.GoodRef), nullStr(p.ShadeHex),
				nullStr(p.BrandCountry), nullFloat(p.OldPrice), listedOn,
				enrichHash, canonical, enrichedAt,
			})
		}
	}

	_, err := tx.CopyFrom(ctx,
		pgx.Identifier{"products"},
		[]string{
			"source", "ext_id", "name", "price", "stock",
			"product_type", "qualifiers", "brand", "domain",
			"volume_ml", "unit_count", "actives",
			"skin_types", "concerns", "texture",
			"spf", "is_decorative",
			"shade", "shade_family", "finish",
			"fragrance_family", "pao_months",
			"description", "images", "image_url",
			"ingredients", "good_ref", "shade_hex",
			"brand_country", "old_price", "listed_on",
			"enrich_hash", "canonical", "enriched_at",
		},
		pgx.CopyFromRows(rows),
	)
	if err != nil {
		return nil, fmt.Errorf("copy products: %w", err)
	}

	// Read the ids back in one pass. Ordering by ext_id rather than by id
	// because COPY makes no promise about the order rows are assigned.
	ids := make([][]int64, len(sourceIDs))
	for si, src := range sourceIDs {
		ids[si] = make([]int64, len(world.Products))
		index := map[string]int{}
		for i, p := range world.Products {
			index[p.ExtID] = i
		}

		q, err := tx.Query(ctx, `SELECT id, ext_id FROM products WHERE source = $1`, src)
		if err != nil {
			return nil, fmt.Errorf("read product ids: %w", err)
		}
		for q.Next() {
			var id int64
			var ext string
			if err := q.Scan(&id, &ext); err != nil {
				q.Close()
				return nil, err
			}
			if i, ok := index[ext]; ok {
				ids[si][i] = id
			}
		}
		q.Close()
		if err := q.Err(); err != nil {
			return nil, err
		}
	}

	return ids, nil
}

// ensureProductTypes adds this catalogue's vocabulary to the closed list.
//
// ON CONFLICT DO NOTHING rather than an upsert: a description written by a
// human reviewing the vocabulary is worth more than one generated here, and
// re-seeding must not overwrite it.
func ensureProductTypes(ctx context.Context, tx pgx.Tx, world *World) error {
	// The generator's vocabulary, and then whatever the catalogue actually
	// carries. A real catalogue names its own kinds — «расчёска для волос»,
	// «тинт для губ» — and products.product_type is a foreign key into this
	// list, so every kind a product is filed under has to be here first, with
	// the domain the product itself was given.
	seen := make(map[string]string, 64)
	for _, t := range ProductTypes() {
		seen[t] = "cosmetics"
	}
	for _, p := range world.Products {
		if p.Type == "" {
			continue
		}
		if _, ok := seen[p.Type]; !ok {
			domain := p.Domain
			if domain == "" {
				domain = "cosmetics"
			}
			seen[p.Type] = domain
		}
	}

	rows := make([][]any, 0, len(seen))
	for t, domain := range seen {
		// Same slug as products.domain, for the same reason: this column is
		// compared against dto.Domains, not shown to anyone.
		rows = append(rows, []any{t, domain, ""})
	}

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE tmp_product_types (name text, domain text, description text)
		ON COMMIT DROP`); err != nil {
		return fmt.Errorf("temp product types: %w", err)
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"tmp_product_types"},
		[]string{"name", "domain", "description"},
		pgx.CopyFromRows(rows),
	); err != nil {
		return fmt.Errorf("copy product types: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO product_types (name, domain, description)
		SELECT name, domain, description FROM tmp_product_types
		ON CONFLICT (name) DO NOTHING`); err != nil {
		return fmt.Errorf("merge product types: %w", err)
	}

	return nil
}

// Suppliers, and who sells what.
//
// Three tiers with genuinely different behaviour, because the point of having
// more than one is that the agent has to choose: the local distributor is
// quick and dear, the importer is cheap and slow, and the wholesaler is in
// between and unreliable. A catalogue where every supplier is interchangeable
// makes supplier selection a formality.
var supplierTemplates = []struct {
	code, name    string
	channel       string
	leadDays      int
	leadStddev    float64
	reliability   float64
	minOrder      float64
	priceModifier float64
	coverage      float64 // share of the catalogue they carry
}{
	{"local-dist", "Душанбе Дистрибьюшн", "email", 5, 1.5, 0.96, 1500, 1.12, 0.75},
	{"import-cn", "Импорт-Азия", "email", 26, 8.0, 0.82, 6000, 0.78, 0.55},
	{"wholesale-tj", "Оптовый склад Сомон", "telegram", 12, 5.0, 0.88, 3000, 0.95, 0.85},
}

func (w *Writer) writeSuppliers(
	ctx context.Context, tx pgx.Tx, rng *rand.Rand,
	tenantID int64, productIDs [][]int64, world *World,
) ([]int64, error) {
	ids := make([]int64, 0, len(supplierTemplates))

	for _, t := range supplierTemplates {
		var id int64
		err := tx.QueryRow(ctx,
			`INSERT INTO suppliers
			   (tenant_id, code, name, channel, channel_ref,
			    lead_time_days, lead_time_stddev_days, reliability, min_order_amount)
			 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9) RETURNING id`,
			tenantID, t.code, t.name, t.channel,
			fmt.Sprintf("%s@example.tj", t.code),
			t.leadDays, t.leadStddev, t.reliability, t.minOrder,
		).Scan(&id)
		if err != nil {
			return nil, fmt.Errorf("insert supplier %s: %w", t.code, err)
		}
		ids = append(ids, id)
	}

	// Offers are written against the first shop's product rows only.
	//
	// Purchasing is a chain-level decision: the buyer orders for the network
	// and splits the delivery, so one offer per SKU per supplier is the honest
	// shape. Writing an offer per shop would let the agent "choose" between
	// five identical prices and make every explanation say something it did
	// not mean.
	if len(productIDs) == 0 {
		return ids, nil
	}

	rows := make([][]any, 0, len(world.Products)*2)
	for i, p := range world.Products {
		for ti, t := range supplierTemplates {
			if rng.Float64() > t.coverage {
				continue
			}
			price := roundTo(p.PurchasePrice*t.priceModifier*(0.96+rng.Float64()*0.08), 2)

			moq, pack := 1, 1
			switch {
			case t.code == "import-cn":
				moq, pack = 24, 12
			case t.code == "wholesale-tj":
				moq, pack = 12, 6
			case p.RetailPrice < 50:
				moq, pack = 10, 10
			}

			rows = append(rows, []any{
				ids[ti], productIDs[0][i], price, moq, pack, true,
			})
		}
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"supplier_offers"},
		[]string{"supplier_id", "product_id", "purchase_price", "moq", "pack_size", "is_available"},
		pgx.CopyFromRows(rows),
	); err != nil {
		return nil, fmt.Errorf("copy supplier offers: %w", err)
	}

	return ids, nil
}

func (w *Writer) writeBatches(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, productIDs [][]int64, sourceIDs []int16, world *World,
) error {
	// The trigger from 027 refreshes products.stock on every batch row. That
	// is right for the handful of rows a goods receipt writes and wrong for
	// the hundred thousand a seed writes, so it is disabled for the load and
	// the sums are recomputed once at the end.
	if _, err := tx.Exec(ctx, `ALTER TABLE inventory_batches DISABLE TRIGGER trg_batches_refresh_stock`); err != nil {
		return fmt.Errorf("disable stock trigger: %w", err)
	}

	rows := make([][]any, 0, len(world.Batches))
	for _, b := range world.Batches {
		if b.ShopIndex >= len(productIDs) {
			continue
		}
		pid := productIDs[b.ShopIndex][b.ProductIdx]
		rows = append(rows, []any{
			tenantID, pid, b.Received, b.Qty, b.UnitCost, b.ReceivedOn, b.ExpiresOn,
		})
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"inventory_batches"},
		[]string{"tenant_id", "product_id", "qty_received", "qty_on_hand", "unit_cost", "received_at", "expiry_date"},
		pgx.CopyFromRows(rows),
	); err != nil {
		return fmt.Errorf("copy batches: %w", err)
	}

	// Batches that expired during the simulated history are zeroed: they are
	// history, not stock.
	//
	// This runs while the trigger is still disabled, and the ordering is not
	// cosmetic. With the trigger live, each of the ~180 000 rows this touches
	// fires a per-row aggregate over the whole of inventory_batches — the
	// statement went from a second to over ten minutes and looked, from the
	// outside, exactly like a slow database. Bulk work first, invariants
	// restored once, at the end.
	if _, err := tx.Exec(ctx,
		`UPDATE inventory_batches SET qty_on_hand = 0 WHERE expiry_date < CURRENT_DATE`); err != nil {
		return fmt.Errorf("expire old batches: %w", err)
	}

	if _, err := tx.Exec(ctx, `ALTER TABLE inventory_batches ENABLE TRIGGER trg_batches_refresh_stock`); err != nil {
		return fmt.Errorf("enable stock trigger: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE products p
		   SET stock = COALESCE(b.total, 0)
		  FROM (
		      SELECT product_id, SUM(qty_on_hand) AS total
		        FROM inventory_batches
		       GROUP BY product_id
		  ) b
		 WHERE p.id = b.product_id`); err != nil {
		return fmt.Errorf("recompute stock: %w", err)
	}

	_ = sourceIDs
	return nil
}

func (w *Writer) writeReceipts(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, productIDs [][]int64, sourceIDs []int16, world *World,
) (int, int, error) {
	if _, err := tx.Exec(ctx, `SELECT ensure_sales_partitions($1::date, $2::date)`,
		world.From, world.To); err != nil {
		return 0, 0, fmt.Errorf("create partitions: %w", err)
	}

	// Receipt ids are generated by the table, and the lines need them before
	// the lines can be copied. Rather than round-tripping per receipt, the ids
	// are claimed in one block from the sequence and written explicitly.
	//
	// The partitioned table uses GENERATED ALWAYS, so the value cannot simply
	// be supplied; the column is switched to BY DEFAULT for the load and back
	// afterwards. Ugly, and much less ugly than two million round trips.
	if _, err := tx.Exec(ctx,
		`ALTER TABLE receipts ALTER COLUMN id SET GENERATED BY DEFAULT`); err != nil {
		return 0, 0, fmt.Errorf("relax receipt id: %w", err)
	}

	var nextID int64
	if err := tx.QueryRow(ctx,
		`SELECT setval(pg_get_serial_sequence('receipts','id'), $1, false)`,
		int64(len(world.Receipts))+1,
	).Scan(&nextID); err != nil {
		return 0, 0, fmt.Errorf("advance receipt sequence: %w", err)
	}

	head := make([][]any, 0, len(world.Receipts))
	lines := make([][]any, 0, len(world.Receipts)*2)

	for i := range world.Receipts {
		r := &world.Receipts[i]
		id := int64(i + 1)

		var total float64
		for _, l := range r.Lines {
			total += world.Products[l.ProductIdx].RetailPrice * float64(l.Qty)
		}

		head = append(head, []any{
			id, tenantID, sourceIDs[r.ShopIndex], r.CustomerID, r.At, roundTo(total, 2),
		})

		for _, l := range r.Lines {
			p := world.Products[l.ProductIdx]
			lines = append(lines, []any{
				id, r.At, tenantID,
				productIDs[r.ShopIndex][l.ProductIdx],
				l.Qty, p.RetailPrice, p.PurchasePrice,
			})
		}
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"receipts"},
		[]string{"id", "tenant_id", "source", "customer_ref", "sold_at", "total"},
		pgx.CopyFromRows(head),
	); err != nil {
		return 0, 0, fmt.Errorf("copy receipts: %w", err)
	}

	if _, err := tx.CopyFrom(ctx,
		pgx.Identifier{"receipt_lines"},
		[]string{"receipt_id", "sold_at", "tenant_id", "product_id", "qty", "unit_price", "unit_cost"},
		pgx.CopyFromRows(lines),
	); err != nil {
		return 0, 0, fmt.Errorf("copy receipt lines: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`ALTER TABLE receipts ALTER COLUMN id SET GENERATED ALWAYS`); err != nil {
		return 0, 0, fmt.Errorf("restore receipt id: %w", err)
	}

	return len(head), len(lines), nil
}

// writeSalesDaily aggregates the receipts into the series the forecaster reads.
//
// Done in SQL rather than in Go because the aggregate has to match what a real
// shop's data would produce when it arrives — and the only way to be sure of
// that is for the same query to produce it in both cases.
//
// The generate_series is not decoration. Days with no sale must be present as
// zeros, or an intermittent series silently becomes a dense one and every
// average computed from it is wrong by the fraction of days omitted.
func (w *Writer) writeSalesDaily(
	ctx context.Context, tx pgx.Tx,
	tenantID int64, productIDs [][]int64, world *World,
) (int, error) {
	tag, err := tx.Exec(ctx, `
		WITH sold AS (
		    SELECT l.product_id,
		           (l.sold_at AT TIME ZONE 'UTC')::date AS day,
		           SUM(l.qty)                            AS qty,
		           SUM(l.qty * l.unit_price)             AS revenue,
		           SUM(l.qty * COALESCE(l.unit_cost, 0)) AS cost
		      FROM receipt_lines l
		     WHERE l.tenant_id = $1
		     GROUP BY l.product_id, day
		),
		span AS (
		    SELECT p.id AS product_id, d::date AS day
		      FROM products p
		      JOIN sources s ON s.id = p.source
		      -- A product's series starts when the product does. A real
		      -- catalogue says when each item was listed, and days before that
		      -- are not zero sales — there was nothing to sell — so they are
		      -- not rows. The generated catalogue has no listing dates and
		      -- starts everything on day one, as it always did.
		      CROSS JOIN LATERAL generate_series(
		          GREATEST($2::date, COALESCE(p.listed_on, $2::date)),
		          $3::date, interval '1 day') d
		     WHERE s.tenant_id = $1
		)
		INSERT INTO sales_daily (tenant_id, product_id, day, qty, revenue, cost, was_in_stock)
		SELECT $1, span.product_id, span.day,
		       COALESCE(sold.qty, 0),
		       COALESCE(sold.revenue, 0),
		       COALESCE(sold.cost, 0),
		       true
		  FROM span
		  LEFT JOIN sold ON sold.product_id = span.product_id AND sold.day = span.day
		ON CONFLICT (product_id, day) DO UPDATE
		   SET qty = EXCLUDED.qty, revenue = EXCLUDED.revenue, cost = EXCLUDED.cost`,
		tenantID, world.From, world.To)
	if err != nil {
		return 0, fmt.Errorf("aggregate sales_daily: %w", err)
	}

	// Mark the days the shelf was empty, from the simulator's own record.
	// This is the one fact the aggregate cannot recover from receipts: a
	// missing sale looks identical to an unwanted one in the till roll.
	stockouts := make([][]any, 0, len(world.Stats))
	for _, s := range world.Stats {
		if s.InStock || s.ShopIndex >= len(productIDs) {
			continue
		}
		stockouts = append(stockouts, []any{
			productIDs[s.ShopIndex][s.ProductIdx],
			s.Day.Format("2006-01-02"),
		})
	}

	if len(stockouts) > 0 {
		if _, err := tx.Exec(ctx, `CREATE TEMP TABLE tmp_stockouts (product_id bigint, day date) ON COMMIT DROP`); err != nil {
			return 0, fmt.Errorf("temp stockouts: %w", err)
		}
		if _, err := tx.CopyFrom(ctx,
			pgx.Identifier{"tmp_stockouts"},
			[]string{"product_id", "day"},
			pgx.CopyFromRows(stockouts),
		); err != nil {
			return 0, fmt.Errorf("copy stockouts: %w", err)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE sales_daily sd
			   SET was_in_stock = false
			  FROM tmp_stockouts t
			 WHERE sd.product_id = t.product_id AND sd.day = t.day`); err != nil {
			return 0, fmt.Errorf("mark stockouts: %w", err)
		}
	}

	return int(tag.RowsAffected()), nil
}

// writePolicy seeds the envelope.
//
// Shadow mode, always. A generated world is not a reason to trust an agent
// with a real budget, and a seeder that started one in 'live' would make the
// safe default depend on remembering to change it back.
func (w *Writer) writePolicy(ctx context.Context, tx pgx.Tx, tenantID int64, world *World) error {
	// A month's budget sized from what the simulated chain actually spent, so
	// the envelope is neither instantly breached nor irrelevant.
	var monthlyCOGS float64
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(SUM(l.qty * COALESCE(l.unit_cost, 0)), 0)
		     / GREATEST(1, EXTRACT(MONTH FROM age($2::timestamptz, $1::timestamptz))
		                 + 12 * EXTRACT(YEAR FROM age($2::timestamptz, $1::timestamptz)))
		  FROM receipt_lines l
		 WHERE l.tenant_id = $3`,
		world.From, world.To, tenantID,
	).Scan(&monthlyCOGS); err != nil {
		return fmt.Errorf("size budget: %w", err)
	}

	budget := roundTo(monthlyCOGS*1.15, 0)

	// The markdown frame is a slice of the purchasing one, measured in forgone
	// revenue rather than in money spent. Three percent is not a calibrated
	// figure and is not meant to be: the point of the frame is that there is an
	// edge the agent stops at and reports, and a shop that cares about the
	// exact number now has a field to type it into.
	_, err := tx.Exec(ctx, `
		INSERT INTO autopilot_policies
		    (tenant_id, mode, monthly_budget, max_order_amount, max_supplier_share,
		     min_margin_pct, max_cover_days, min_shelf_life_days, min_history_days,
		     markdown_mode, max_markdown_pct, markdown_monthly_budget)
		VALUES ($1, 'shadow', $2, $3, 0.5, 15, 90, 180, 60, 'shadow', 30, $4)
		ON CONFLICT (tenant_id) DO UPDATE
		   SET monthly_budget = EXCLUDED.monthly_budget,
		       max_order_amount = EXCLUDED.max_order_amount,
		       markdown_monthly_budget = EXCLUDED.markdown_monthly_budget`,
		tenantID, budget, roundTo(budget*0.25, 0), roundTo(budget*0.03, 0))
	if err != nil {
		return fmt.Errorf("insert policy: %w", err)
	}

	period := time.Date(world.To.Year(), world.To.Month(), 1, 0, 0, 0, 0, time.UTC)
	_, err = tx.Exec(ctx, `
		INSERT INTO autopilot_budget_periods (tenant_id, period, budget, markdown_budget)
		VALUES ($1, $2, $3, $4)
		ON CONFLICT (tenant_id, period) DO UPDATE
		   SET budget = EXCLUDED.budget,
		       markdown_budget = EXCLUDED.markdown_budget`,
		tenantID, period, budget, roundTo(budget*0.03, 0))
	if err != nil {
		return fmt.Errorf("insert budget period: %w", err)
	}

	return nil
}

// strs guarantees a non-nil slice.
//
// A nil []string reaches Postgres as NULL, and every array column in this
// schema is NOT NULL DEFAULT '{}' — which the COPY path bypasses, because a
// supplied NULL is a value and not an absent one. A shower gel with no actives
// and no concerns is the ordinary case, not an edge one, so this is guarded at
// the single point every row passes through rather than at each producer.
func strs(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

func nullInt(v int) any {
	if v == 0 {
		return nil
	}
	return v
}

func nullStr(v string) any {
	if v == "" {
		return nil
	}
	return v
}

func nullFloat(v float64) any {
	if v <= 0 {
		return nil
	}
	return v
}

// md5Of is what PendingEnrichment compares enrich_hash against: md5(name), as
// Postgres computes it. Written here so a structured row is skipped by the
// worker for the same reason a row it wrote itself is.
func md5Of(s string) string {
	sum := md5.Sum([]byte(s))
	return hex.EncodeToString(sum[:])
}

// canonicalOf is the sentence the embedding is built from — the type and the
// qualifiers, never the name — in the shape the enrichment worker builds it.
// Duplicated from the service rather than imported, because the simulator is
// below the service and a catalogue writer that imported its consumer would
// be the dependency graph pointing the wrong way.
func canonicalOf(productType string, qualifiers []string, fallback string) string {
	parts := make([]string, 0, len(qualifiers)+1)
	if productType != "" {
		parts = append(parts, productType)
	}
	parts = append(parts, qualifiers...)
	if len(parts) == 0 {
		return strings.TrimSpace(fallback)
	}
	return strings.Join(parts, " ")
}
