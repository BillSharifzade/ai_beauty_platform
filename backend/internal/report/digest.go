// Package report turns a day of the agent's decisions into something a person
// reads over coffee.
//
// The division of labour here is the one this whole system rests on: the facts
// are computed, the prose is generated, and the prose is generated *from* the
// facts rather than from the underlying data. A model handed the raw tables
// and asked to write a report will write a plausible one, and a plausible
// report about money is worse than no report — the founder cannot tell which
// sentences were counted and which were composed.
//
// So Facts is assembled by SQL, stored, and only then narrated. If the model
// is unavailable the digest still sends, with the numbers and without the
// prose. If the model hallucinates, the numbers beside it contradict it.
package report

import (
	"beauty-ai/internal/insight"
	"context"
	"encoding/json/v2"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/llm"
	"beauty-ai/internal/markdown"
)

// Facts is one day, counted.
type Facts struct {
	Date     string `json:"date"`
	Mode     string `json:"mode"`
	Currency string `json:"currency"`

	Orders struct {
		Count          int            `json:"count"`
		Lines          int            `json:"lines"`
		Total          float64        `json:"total"`
		ExpectedProfit float64        `json:"expected_profit"`
		BySupplier     []SupplierLine `json:"by_supplier"`
	} `json:"orders"`

	Held []HeldGroup `json:"held"`

	Budget struct {
		Month     string  `json:"month"`
		Total     float64 `json:"total"`
		Committed float64 `json:"committed"`
		Remaining float64 `json:"remaining"`
		PctUsed   float64 `json:"pct_used"`
	} `json:"budget"`

	// Stock that will expire before it can plausibly sell. The one number in
	// this report that is a loss already taken rather than a decision made.
	Expiring []ExpiringLine `json:"expiring"`

	// Kinds that jumped or fell against the same weekday of the last four
	// weeks: the morning's «что случилось», with the numbers it is judged by.
	Anomalies []insight.Anomaly `json:"anomalies,omitempty"`

	// What the markdown agent decided about that stock. Held beside the losses
	// rather than inside them: the first is what the shelf is doing, the second
	// is what was done about it, and a reader has to be able to see whether the
	// two match.
	Markdown MarkdownFacts `json:"markdown"`

	Stockouts struct {
		Products  int `json:"products"`
		UnitsLost int `json:"units_lost"`
	} `json:"stockouts"`

	TopSellers []SellerLine `json:"top_sellers"`

	// Things the agent noticed and wants a human to decide about. Held apart
	// from facts because they are proposals, and a reader must be able to tell
	// an observation from a suggestion at a glance.
	Ideas []Idea `json:"ideas"`
}

type SupplierLine struct {
	Name   string  `json:"name"`
	Lines  int     `json:"lines"`
	Total  float64 `json:"total"`
	Status string  `json:"status"`
	Reason string  `json:"reason,omitempty"`
}

type HeldGroup struct {
	Rule    string   `json:"rule"`
	Count   int      `json:"count"`
	Human   string   `json:"human"`
	Samples []string `json:"samples,omitempty"`
}

type ExpiringLine struct {
	Product string `json:"product"`

	// What is on the shelf, and how much of it the forecast says will still be
	// there on the last day. Both, because they are different arguments: the
	// first is what a person will see when they walk to the shelf, the second
	// is the part of it that is money.
	Qty     int `json:"qty"`
	Surplus int `json:"surplus"`

	Days int `json:"days"`

	// The surplus at what it cost to buy. Not the whole batch — the units that
	// will sell were never a loss — and not at retail, because retail was
	// never money the shop had.
	Value float64 `json:"value"`
}

// MarkdownFacts is the discount agent's day.
type MarkdownFacts struct {
	// 'off', 'shadow' or 'active'. The report says which in words, because
	// «уценил» and «предложил уценить» are different claims and only one of
	// them is true on any given day.
	Mode string `json:"mode"`

	Positions int `json:"positions"`
	Units     int `json:"units"`

	// Revenue given up, and the write-off it was given up to avoid. Both,
	// because the argument for the whole feature is the ratio between them.
	DiscountValue float64 `json:"discount_value"`
	ValueSaved    float64 `json:"value_saved"`

	BudgetTotal     float64 `json:"budget_total"`
	BudgetCommitted float64 `json:"budget_committed"`

	// True when the agent hit the month's frame and stopped. The one markdown
	// fact that is about the shop rather than about the shelf.
	Braked bool `json:"braked"`
}

type SellerLine struct {
	Product string  `json:"product"`
	Qty     int     `json:"qty"`
	Revenue float64 `json:"revenue"`
}

type Idea struct {
	Kind   string  `json:"kind"`
	Title  string  `json:"title"`
	Detail string  `json:"detail"`
	Impact float64 `json:"impact,omitempty"`
}

// humanRule translates an envelope rule into the sentence a shop owner would
// use. Kept as a table rather than generated, because these appear in every
// report and must read identically every time — a reader learns to skim
// familiar phrasing and stumbles over a synonym.
var humanRule = map[string]string{
	"monthly_budget":   "упёрлись в месячный бюджет",
	"max_order_amount": "заявка больше потолка на один заказ",
	"min_margin":       "маржа ниже порога — заказывать невыгодно",
	"max_cover":        "запаса и так хватает надолго",
	"min_history":      "мало истории продаж, прогнозу пока нельзя доверять",
	"min_shelf_life":   "остаточный срок годности слишком мал",
	"no_supplier":      "нет поставщика с закупочной ценой",
	"stoplist_type":    "категория в стоп-листе",
	"stoplist_brand":   "бренд в стоп-листе",
	"not_needed":       "запаса достаточно",

	"shadow_mode":        "теневой режим — заявки готовились, но не уходили",
	"supplier_min_order": "не набрали минимальный заказ поставщика",

	// The bare kind, for rows written before the rule was recorded. Says what
	// is actually known rather than printing the word "hold" at a reader.
	"hold": "удержано, причина не записана",
}

// Builder assembles a day's facts.
type Builder struct {
	pool *pgxpool.Pool
	llm  *llm.Client
}

func New(pool *pgxpool.Pool, client *llm.Client) *Builder {
	return &Builder{pool: pool, llm: client}
}

// Build counts everything for one day.
func (b *Builder) Build(ctx context.Context, tenantID int64, day time.Time) (*Facts, error) {
	f := &Facts{Date: day.Format("2006-01-02")}

	if err := b.pool.QueryRow(ctx,
		`SELECT t.currency, COALESCE(ap.mode::text, 'paused')
		   FROM tenants t
		   LEFT JOIN autopilot_policies ap ON ap.tenant_id = t.id
		  WHERE t.id = $1`, tenantID,
	).Scan(&f.Currency, &f.Mode); err != nil {
		return nil, fmt.Errorf("tenant: %w", err)
	}

	from := day.Truncate(24 * time.Hour)
	to := from.AddDate(0, 0, 1)

	if err := b.orders(ctx, tenantID, from, to, f); err != nil {
		return nil, err
	}
	if err := b.held(ctx, tenantID, from, to, f); err != nil {
		return nil, err
	}
	if err := b.budget(ctx, tenantID, day, f); err != nil {
		return nil, err
	}
	if err := b.expiring(ctx, tenantID, day, f); err != nil {
		return nil, err
	}
	if err := b.markdowns(ctx, tenantID, day, f); err != nil {
		return nil, err
	}
	if err := b.sellers(ctx, tenantID, from, f); err != nil {
		return nil, err
	}

	f.Anomalies, _ = insight.New(b.pool).Anomalies(ctx, tenantID, day)
	f.Ideas = b.ideas(f)

	return f, nil
}

func (b *Builder) orders(ctx context.Context, tenantID int64, from, to time.Time, f *Facts) error {
	rows, err := b.pool.Query(ctx, `
		SELECT s.name, o.status::text, COALESCE(o.held_reason,''),
		       count(l.id)::int, COALESCE(o.total, 0),
		       COALESCE(SUM((p.price - l.unit_cost) * l.qty), 0)
		  FROM purchase_orders o
		  JOIN suppliers s ON s.id = o.supplier_id
		  LEFT JOIN purchase_order_lines l ON l.order_id = o.id
		  LEFT JOIN products p ON p.id = l.product_id
		 WHERE o.tenant_id = $1 AND o.created_at >= $2 AND o.created_at < $3
		 GROUP BY o.id, s.name, o.status, o.held_reason, o.total
		 ORDER BY o.total DESC`, tenantID, from, to)
	if err != nil {
		return fmt.Errorf("orders: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var sl SupplierLine
		var profit float64
		if err := rows.Scan(&sl.Name, &sl.Status, &sl.Reason, &sl.Lines, &sl.Total, &profit); err != nil {
			return err
		}
		f.Orders.BySupplier = append(f.Orders.BySupplier, sl)
		f.Orders.Count++
		f.Orders.Lines += sl.Lines
		f.Orders.Total += sl.Total
		f.Orders.ExpectedProfit += profit
	}
	return rows.Err()
}

func (b *Builder) held(ctx context.Context, tenantID int64, from, to time.Time, f *Facts) error {
	rows, err := b.pool.Query(ctx, `
		SELECT COALESCE(rule, kind), count(*)::int,
		       (array_agg(summary ORDER BY occurred_at DESC))[1:3]
		  FROM decision_log
		 WHERE tenant_id = $1 AND occurred_at >= $2 AND occurred_at < $3
		   AND kind = 'hold'
		 GROUP BY 1 ORDER BY 2 DESC`, tenantID, from, to)
	if err != nil {
		return fmt.Errorf("held: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var g HeldGroup
		if err := rows.Scan(&g.Rule, &g.Count, &g.Samples); err != nil {
			return err
		}
		g.Human = humanRule[g.Rule]
		if g.Human == "" {
			g.Human = g.Rule
		}
		f.Held = append(f.Held, g)
	}
	return rows.Err()
}

func (b *Builder) budget(ctx context.Context, tenantID int64, day time.Time, f *Facts) error {
	period := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)
	f.Budget.Month = period.Format("2006-01")

	err := b.pool.QueryRow(ctx, `
		SELECT budget, committed FROM autopilot_budget_periods
		 WHERE tenant_id = $1 AND period = $2`, tenantID, period,
	).Scan(&f.Budget.Total, &f.Budget.Committed)
	if err != nil {
		// No row means no spending this month, which is a fact rather than an
		// error: reporting zero is right, failing the digest is not.
		return nil
	}

	f.Budget.Remaining = f.Budget.Total - f.Budget.Committed
	if f.Budget.Total > 0 {
		f.Budget.PctUsed = f.Budget.Committed / f.Budget.Total * 100
	}
	return nil
}

// expiringLimit is how many lines the morning report carries. Ten is what fits
// under a heading somebody reads standing up; the rest are on the screen.
const expiringLimit = 10

// expiring finds stock that will not sell before its date.
//
// Not simply "expires soon" — that would list every fast-moving line with a
// short-dated batch, which is normal and uninteresting. The test is against the
// forecast, and it lives in internal/markdown: this used to be a copy of the
// predicate written in SQL, and the analytics handler had a second copy that
// had already begun to differ from it.
func (b *Builder) expiring(ctx context.Context, tenantID int64, day time.Time, f *Facts) error {
	seasonal, err := markdown.LoadSeasonal(ctx, b.pool, tenantID)
	if err != nil {
		return fmt.Errorf("seasonal: %w", err)
	}

	risks, err := markdown.AtRisk(ctx, b.pool, tenantID, day, markdown.DefaultOptions(), seasonal)
	if err != nil {
		return fmt.Errorf("expiring: %w", err)
	}

	// Batches roll up to products, because a shelf is walked by product: two
	// deliveries of the same cream going off in the same fortnight are one
	// thing to do something about.
	byProduct := map[int64]*ExpiringLine{}
	order := make([]int64, 0, len(risks))

	for i := range risks {
		r := risks[i]
		line, ok := byProduct[r.ProductID]
		if !ok {
			line = &ExpiringLine{Product: r.Product, Days: r.DaysToExpiry}
			byProduct[r.ProductID] = line
			order = append(order, r.ProductID)
		}
		line.Qty += r.OnHand
		line.Surplus += r.Surplus
		line.Value += r.ValueAtRisk
		// The nearest date is the one that matters: it is when the first of
		// this product has to be gone by.
		if r.DaysToExpiry < line.Days {
			line.Days = r.DaysToExpiry
		}
	}

	lines := make([]ExpiringLine, 0, len(order))
	for _, id := range order {
		lines = append(lines, *byProduct[id])
	}
	sort.Slice(lines, func(a, b int) bool { return lines[a].Value > lines[b].Value })

	if len(lines) > expiringLimit {
		lines = lines[:expiringLimit]
	}
	f.Expiring = lines

	return nil
}

// markdowns counts what the discount agent is currently holding open.
//
// The live decisions, not the ones taken on the report's day. A markdown is a
// standing state rather than an event — the same batch is re-decided every
// morning — so "что уценено" means what is on the shelf now, and counting only
// today's writes would report nothing on any day the agent changed its mind
// about nothing.
//
// The saved figure is the surplus at cost: what the shop would have thrown
// away had the discount not been there. It is an estimate of an avoided loss
// and it is labelled as one — nothing here claims the units actually sold.
func (b *Builder) markdowns(ctx context.Context, tenantID int64, day time.Time, f *Facts) error {
	period := time.Date(day.Year(), day.Month(), 1, 0, 0, 0, 0, time.UTC)

	err := b.pool.QueryRow(ctx, `
		SELECT COALESCE(pol.markdown_mode, 'off'),
		       count(m.id)::int,
		       COALESCE(SUM(bt.qty_on_hand), 0)::int,
		       COALESCE(SUM(p.price * bt.qty_on_hand * m.discount_pct / 100.0), 0),
		       COALESCE(SUM((m.reason->>'value_at_risk')::numeric), 0),
		       COALESCE(bp.markdown_budget, 0),
		       COALESCE(bp.markdown_committed, 0)
		  FROM tenants t
		  LEFT JOIN autopilot_policies pol ON pol.tenant_id = t.id
		  LEFT JOIN autopilot_budget_periods bp
		         ON bp.tenant_id = t.id AND bp.period = $2::date
		  LEFT JOIN markdowns m
		         ON m.tenant_id = t.id
		        AND m.status IN ('shadow', 'active')
		        AND m.ends_on >= $3::date
		  LEFT JOIN products p          ON p.id = m.product_id
		  LEFT JOIN inventory_batches bt ON bt.id = m.batch_id
		 WHERE t.id = $1
		 GROUP BY pol.markdown_mode, bp.markdown_budget, bp.markdown_committed`,
		tenantID, period, day,
	).Scan(&f.Markdown.Mode, &f.Markdown.Positions, &f.Markdown.Units,
		&f.Markdown.DiscountValue, &f.Markdown.ValueSaved,
		&f.Markdown.BudgetTotal, &f.Markdown.BudgetCommitted)
	if err != nil {
		// No agent, no policy, no rows: a fact rather than a failure. The
		// digest is worth sending without this section.
		f.Markdown.Mode = "off"
		return nil
	}

	return b.pool.QueryRow(ctx, `
		SELECT EXISTS(
		    SELECT 1 FROM decision_log
		     WHERE tenant_id = $1 AND kind = 'brake' AND rule = 'markdown_budget'
		       AND occurred_at >= $2::date)`,
		tenantID, day).Scan(&f.Markdown.Braked)
}

func (b *Builder) sellers(ctx context.Context, tenantID int64, day time.Time, f *Facts) error {
	rows, err := b.pool.Query(ctx, `
		SELECT p.name, sd.qty, sd.revenue
		  FROM sales_daily sd
		  JOIN products p ON p.id = sd.product_id
		 WHERE sd.tenant_id = $1 AND sd.day = $2 AND sd.qty > 0
		 ORDER BY sd.revenue DESC LIMIT 5`, tenantID, day.Format("2006-01-02"))
	if err != nil {
		return fmt.Errorf("sellers: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var s SellerLine
		if err := rows.Scan(&s.Product, &s.Qty, &s.Revenue); err != nil {
			return err
		}
		f.TopSellers = append(f.TopSellers, s)
	}

	if err := rows.Err(); err != nil {
		return err
	}

	if err := b.pool.QueryRow(ctx, `
		SELECT count(DISTINCT product_id)::int, 0
		  FROM sales_daily
		 WHERE tenant_id = $1 AND day = $2 AND NOT was_in_stock`,
		tenantID, day.Format("2006-01-02"),
	).Scan(&f.Stockouts.Products, &f.Stockouts.UnitsLost); err != nil {
		return nil
	}
	return nil
}

// ideas proposes, from the facts, things a person might want to do.
//
// Rules rather than a model, and each one has a threshold that had to be
// argued for. A suggestion engine that fires on everything trains its reader
// to ignore it within a week, which costs more than never having built it.
func (b *Builder) ideas(f *Facts) []Idea {
	var out []Idea

	// The markdown idea used to be a guess — "скидка 20–30%" — printed
	// whenever anything was going off. There is an agent behind it now, so the
	// idea reports what it actually decided. A suggestion the reader can act on
	// and a decision already taken are different things to say, and saying the
	// first about the second would be the report inventing work.
	switch {
	case f.Markdown.Braked:
		out = append(out, Idea{
			Kind:  "markdown",
			Title: "Рамка уценки исчерпана",
			Detail: fmt.Sprintf(
				"автопилот уценил на %.0f из %.0f и остановился. Остальное по срокам горит без решения — поднимите рамку или уцените вручную: списание не вернёт ничего.",
				f.Markdown.BudgetCommitted, f.Markdown.BudgetTotal),
			Impact: expiringValue(f) - f.Markdown.ValueSaved,
		})

	case f.Markdown.Mode == "shadow" && f.Markdown.Positions > 0:
		out = append(out, Idea{
			Kind:  "markdown",
			Title: "Автопилот предлагает уценить",
			Detail: fmt.Sprintf(
				"%d позиций, %d шт: по прогнозу они не разойдутся до конца срока. Скидка обойдётся в %.0f и удержит от списания %.0f. Сейчас теневой режим — ценники не тронуты.",
				f.Markdown.Positions, f.Markdown.Units,
				f.Markdown.DiscountValue, f.Markdown.ValueSaved),
			Impact: f.Markdown.ValueSaved - f.Markdown.DiscountValue,
		})

	case f.Markdown.Mode == "active" && f.Markdown.Positions > 0:
		out = append(out, Idea{
			Kind:  "markdown",
			Title: "Уценено по срокам",
			Detail: fmt.Sprintf(
				"автопилот уценил %d позиций (%d шт). Отдали скидкой %.0f, чтобы не списать %.0f.",
				f.Markdown.Positions, f.Markdown.Units,
				f.Markdown.DiscountValue, f.Markdown.ValueSaved),
			Impact: f.Markdown.ValueSaved - f.Markdown.DiscountValue,
		})

	case f.Markdown.Mode == "off" && expiringValue(f) > 500:
		// The one case where a proposal is still the right shape: nothing is
		// deciding, and something should be.
		out = append(out, Idea{
			Kind:  "markdown",
			Title: "Уценить то, что не успеет продаться",
			Detail: fmt.Sprintf(
				"%d позиций на %.0f по прогнозу не разойдутся до конца срока, а автопилот уценки выключен. Списание не вернёт ничего.",
				len(f.Expiring), expiringValue(f)),
			Impact: expiringValue(f) * 0.7,
		})
	}

	if f.Budget.PctUsed > 85 {
		out = append(out, Idea{
			Kind:   "budget",
			Title:  "Бюджет месяца почти выбран",
			Detail: fmt.Sprintf("использовано %.0f%%, осталось %.0f. Дальше заявки будут копиться в очереди, а не уходить.", f.Budget.PctUsed, f.Budget.Remaining),
		})
	}

	if f.Stockouts.Products > 0 {
		out = append(out, Idea{
			Kind:   "stockout",
			Title:  "Пустые полки",
			Detail: fmt.Sprintf("%d позиций сегодня нельзя было купить. Каждая такая позиция — это ещё и испорченный прогноз: спрос в этот день не виден и модель считает его нулевым.", f.Stockouts.Products),
		})
	}

	for _, h := range f.Held {
		if h.Rule == "no_supplier" && h.Count >= 5 {
			out = append(out, Idea{
				Kind:   "supplier_gap",
				Title:  "Товары без поставщика",
				Detail: fmt.Sprintf("%d позиций нельзя заказать: не заведена закупочная цена. Это не решение автопилота, это дыра в справочнике — пока она есть, эти товары просто кончатся.", h.Count),
			})
		}
	}

	return out
}

// expiringValue is the whole write-off the report is looking at, at cost.
func expiringValue(f *Facts) float64 {
	var total float64
	for _, e := range f.Expiring {
		total += e.Value
	}
	return total
}

const narratorPrompt = `Ты пишешь короткий утренний отчёт владельцу сети магазинов косметики.

Тебе дают ПОСЧИТАННЫЕ факты за день в JSON. Твоя работа — пересказать их человеческим языком.

Жёсткие правила:
- Не выдумывай ни одного числа. Все цифры берутся только из JSON.
- Если чего-то в JSON нет — этого не было. Не додумывай.
- Не давай советов, которых нет в поле ideas.
- Пиши по-русски, деловым разговорным тоном, без канцелярита и без восторгов.
- 4–8 предложений. Владелец читает это за завтраком, а не изучает.
- Начни с главного: что заказали и на сколько. Потом — что удержала рамка и почему. Потом — что горит.
- Если режим shadow — обязательно скажи, что заявки НЕ отправлены, это решения
  «на бумаге». Само слово пиши по-русски: «теневой режим», не «shadow». Так же
  с остальными служебными словами — читатель не программист.
- Про уценку (поле markdown) отвечай по его полю mode, и это разные утверждения:
  «active» — уценили, покупатель видит новую цену; «shadow» — только предложили,
  ценники не тронуты; «off» — автопилот уценки выключен. Не пиши «уценили», если
  режим теневой.
- Числа переписывай как есть, но разделяй разряды пробелом по-русски:
  11 902 556, не 11,902,556. Валюту пиши как «сомони» или TJS, не «TJS.» в
  середине фразы.
- Не начинай каждый отчёт одинаково. «За вчерашний день…» два дня подряд
  читается как шаблон, и человек перестаёт читать дальше первой строки.`

// Narrate asks the model to retell the facts.
//
// Failure is not fatal and must not be: the digest's value is the numbers, and
// a morning where the API is down is a morning the founder still needs to know
// what was ordered. The prose is a convenience layered on top.
func (b *Builder) Narrate(ctx context.Context, f *Facts) (string, error) {
	if b.llm == nil || !b.llm.Enabled() {
		return "", nil
	}

	payload, err := json.Marshal(f)
	if err != nil {
		return "", err
	}

	var out struct {
		Text string `json:"text"`
	}

	schema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"text": map[string]any{"type": "string"},
		},
		"required":             []string{"text"},
		"additionalProperties": false,
	}

	err = b.llm.Complete(ctx,
		[]llm.Message{
			{Role: llm.RoleSystem, Content: narratorPrompt},
			{Role: llm.RoleUser, Content: string(payload)},
		},
		"daily_digest", schema, &out)
	if err != nil {
		return "", err
	}

	return strings.TrimSpace(out.Text), nil
}

// Save stores the digest so the bot can answer questions about it later.
func (b *Builder) Save(ctx context.Context, tenantID int64, f *Facts, narrative string) error {
	facts, err := json.Marshal(f)
	if err != nil {
		return err
	}
	ideas, err := json.Marshal(f.Ideas)
	if err != nil {
		return err
	}

	day, err := time.Parse("2006-01-02", f.Date)
	if err != nil {
		return err
	}

	_, err = b.pool.Exec(ctx, `
		INSERT INTO digests (tenant_id, period_date, facts, narrative, ideas)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, period_date) DO UPDATE
		   SET facts = EXCLUDED.facts,
		       narrative = EXCLUDED.narrative,
		       ideas = EXCLUDED.ideas`,
		tenantID, day, string(facts), narrative, string(ideas))
	return err
}
