package markdown

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/forecast"
)

// Modes of the markdown half of the envelope.
const (
	// ModeOff is the feature not wanted. Distinct from procurement's 'paused',
	// which is a brake a human pulled and a human has to release.
	ModeOff = "off"

	// ModeShadow decides and records; no price tag moves. The default.
	ModeShadow = "shadow"

	// ModeActive is the only state in which a buyer is ever quoted a lower
	// price.
	ModeActive = "active"
)

// Engine decides what to discount, inside an envelope.
type Engine struct {
	pool *pgxpool.Pool
}

func New(pool *pgxpool.Pool) *Engine { return &Engine{pool: pool} }

// Policy is the markdown envelope, as stored in autopilot_policies.
type Policy struct {
	Mode string

	// The ceiling on one decision. The tier ladder proposes; this caps.
	MaxPct int

	// The month's frame, in revenue given up.
	MonthlyBudget float64

	// Shared with the procurement agent, and shared on purpose. A product the
	// forecaster has barely seen cannot support "it will not sell in time"
	// any better than it can support "buy more of it".
	MinHistoryDays int
}

// tiers is the urgency ladder: how deep a cut each remaining window earns.
//
// Three steps rather than a continuous curve, because the number ends up on a
// shelf label that a person writes by hand and a buyer reads at a glance. The
// shape matters more than the exact figures: the discount rises as the date
// approaches, so a batch that does not move at ten percent is offered twenty a
// month later rather than being written off at full price on the last day.
//
// Read in order; the first window that contains the batch wins.
var tiers = []struct {
	WithinDays int
	Pct        int
}{
	{WithinDays: 30, Pct: 30},
	{WithinDays: 60, Pct: 20},
	{WithinDays: 90, Pct: 10},
}

// tierFor is the ladder applied to one batch. Zero means "not urgent yet":
// beyond the last window there is still time for the shelf to sell it at full
// price, and discounting there is giving away margin on stock that was never
// going to be a loss.
func tierFor(daysToExpiry int) int {
	for _, t := range tiers {
		if daysToExpiry <= t.WithinDays {
			return t.Pct
		}
	}
	return 0
}

// Decision is one batch the agent chose to discount.
type Decision struct {
	Risk Risk

	// The tier before the policy's ceiling was applied, kept so the passport
	// can say the cap bit rather than silently reporting a smaller number.
	TierPct     int
	DiscountPct int

	// Revenue given up: what the whole batch would fetch at full price, times
	// the percentage. On-hand rather than surplus, and that is conservative on
	// purpose — the discount is on the shelf for everyone, not only for the
	// units that would otherwise have been thrown away, so the frame reserves
	// against the worst case.
	DiscountValue float64

	Passport map[string]any
}

// Held is a batch the envelope stopped.
type Held struct {
	BatchID   int64
	ProductID int64
	Product   string
	Rule      string
	Detail    string
}

// RunResult is one pass.
type RunResult struct {
	TenantID int64
	Mode     string
	AsOf     time.Time

	// Batches with a date inside the horizon that the predicate flagged.
	AtRisk int

	// Distinct products behind them, which is what a person counts.
	Positions int

	// Units and money the shop loses if nothing is done.
	SurplusUnits int
	ValueAtRisk  float64

	Decided  int
	Expired  int
	Held     []Held
	Braked   bool
	Sentence string

	DiscountValue   float64
	BudgetTotal     float64
	BudgetCommitted float64
	BudgetRemaining float64

	Elapsed time.Duration
}

// Run scans the shelf for stock that will outlive its own demand and decides.
//
// One transaction holding the month's budget row, for the same reason the
// procurement pass does: two overlapping passes both read the same remaining
// frame, both find room, and the month ends over. The lock is held for well
// under a second against a worker that touches this every six hours.
//
// `seasonal` may be nil, in which case the stored curves are read. The worker
// passes the ones the forecaster just estimated, which saves re-reading
// eighteen months of sales it has this second finished with.
func (e *Engine) Run(
	ctx context.Context, tenantID int64, asOf time.Time,
	seasonal map[string]forecast.SeasonalIndex,
) (*RunResult, error) {
	started := time.Now()

	tx, err := e.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	policy, err := loadPolicy(ctx, tx, tenantID)
	if err != nil {
		return nil, err
	}

	res := &RunResult{TenantID: tenantID, Mode: policy.Mode, AsOf: asOf}

	if policy.Mode == ModeOff {
		// Recorded rather than skipped silently. A day with no markdowns
		// because the agent is off must not look like a day with no markdowns
		// because nothing was going off.
		if err := logDecision(ctx, tx, tenantID, "brake", "markdown_off", "", 0,
			"уценка выключена — решения не принимались", nil); err != nil {
			return nil, err
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, err
		}
		res.Elapsed = time.Since(started)
		return res, nil
	}

	expired, err := expireStale(ctx, tx, tenantID, asOf)
	if err != nil {
		return nil, err
	}
	res.Expired = expired

	if seasonal == nil {
		if seasonal, err = LoadSeasonal(ctx, tx, tenantID); err != nil {
			return nil, err
		}
	}

	risks, err := AtRisk(ctx, tx, tenantID, asOf, DefaultOptions(), seasonal)
	if err != nil {
		return nil, err
	}

	res.AtRisk = len(risks)
	products := map[int64]struct{}{}
	for i := range risks {
		products[risks[i].ProductID] = struct{}{}
		res.SurplusUnits += risks[i].Surplus
		res.ValueAtRisk += risks[i].ValueAtRisk
	}
	res.Positions = len(products)
	res.ValueAtRisk = round2(res.ValueAtRisk)

	period := time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC)
	budget, _, err := lockBudget(ctx, tx, tenantID, period, policy.MonthlyBudget)
	if err != nil {
		return nil, err
	}
	res.BudgetTotal = budget

	// Decide the expensive losses first.
	//
	// The frame runs out partway down the list, and which batches it runs out
	// on is itself a decision. Made by value at risk, it is defensible: the
	// money the shop is about to lose is the whole reason the feature exists.
	sort.SliceStable(risks, func(a, b int) bool {
		return risks[a].ValueAtRisk > risks[b].ValueAtRisk
	})

	deciding := make([]int64, 0, len(risks))
	for i := range risks {
		deciding = append(deciding, risks[i].BatchID)
	}

	spent, err := carriedValue(ctx, tx, tenantID, period, deciding)
	if err != nil {
		return nil, err
	}

	status := ModeShadow
	if policy.Mode == ModeActive {
		status = ModeActive
	}

	for i := range risks {
		r := risks[i]

		d, held := decide(&r, policy)
		if held != nil {
			res.Held = append(res.Held, *held)
			continue
		}

		if spent+d.DiscountValue > budget {
			// The edge of the frame. Stop — do not shave the percentage down
			// to fit, because a discount chosen to fit a budget rather than to
			// clear a batch is a number with no argument behind it.
			res.Braked = true
			res.Held = append(res.Held, Held{
				BatchID:   r.BatchID,
				ProductID: r.ProductID,
				Product:   r.Product,
				Rule:      "markdown_budget",
				Detail: fmt.Sprintf(
					"месячная рамка уценки исчерпана: свободно %.0f, нужно %.0f",
					math.Max(budget-spent, 0), d.DiscountValue),
			})
			continue
		}

		id, err := writeDecision(ctx, tx, tenantID, *d, status, asOf)
		if err != nil {
			return nil, err
		}

		spent += d.DiscountValue
		res.Decided++
		res.DiscountValue += d.DiscountValue

		verb := "уценил"
		if status == ModeShadow {
			verb = "предлагает уценить"
		}
		summary := fmt.Sprintf("%s «%s» на %d%%: %d шт до %s, по прогнозу не разойдётся %d шт",
			verb, trunc(r.Product, 60), d.DiscountPct, r.OnHand,
			r.ExpiryDate.Format("02.01.2006"), r.Surplus)

		if err := logDecision(ctx, tx, tenantID, "markdown", tierRule(d.TierPct),
			"markdown", id, summary, d.Passport); err != nil {
			return nil, err
		}
	}

	committed, err := commitBudget(ctx, tx, tenantID, period)
	if err != nil {
		return nil, err
	}
	res.BudgetCommitted = round2(committed)
	res.BudgetRemaining = round2(budget - committed)
	res.DiscountValue = round2(res.DiscountValue)

	if res.Braked {
		stopped := 0
		var lost float64
		for _, h := range res.Held {
			if h.Rule != "markdown_budget" {
				continue
			}
			stopped++
		}
		for i := range risks {
			lost += risks[i].ValueAtRisk
		}

		body := fmt.Sprintf(
			"Автопилот уценки упёрся в месячную рамку.\n\n"+
				"Рамка %.0f, использовано %.0f. Осталось без решения %d позиций — "+
				"по прогнозу они не успеют продаться до конца срока.\n\n"+
				"Поднимите рамку в настройках или уцените вручную: списание вернёт ноль.",
			budget, committed, stopped)

		if err := queueAlert(ctx, tx, tenantID, asOf,
			"Уценка: рамка месяца исчерпана", body); err != nil {
			return nil, err
		}
		if err := logDecision(ctx, tx, tenantID, "brake", "markdown_budget", "", 0,
			fmt.Sprintf("рамка уценки исчерпана: %d позиций осталось без решения", stopped),
			map[string]any{
				"budget":         round2(budget),
				"committed":      round2(committed),
				"held_positions": stopped,
				"value_at_risk":  round2(lost),
			}); err != nil {
			return nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}

	res.Sentence = Sentence(res)
	res.Elapsed = time.Since(started)
	return res, nil
}

// decide applies the envelope to one batch.
//
// Every refusal is named rather than returned as a boolean, so the screen can
// say which rule bit. "Не уценено" is not actionable; "истории 41 дн., нужно
// 60 — прогнозу пока нельзя доверять" is.
func decide(r *Risk, p Policy) (*Decision, *Held) {
	held := func(rule, detail string) *Held {
		return &Held{
			BatchID: r.BatchID, ProductID: r.ProductID,
			Product: r.Product, Rule: rule, Detail: detail,
		}
	}

	// Cold start. Discounting on the strength of a model that has barely seen
	// the product is the same coin toss as ordering on it, with the loss taken
	// immediately instead of eventually.
	if r.HistoryDays < p.MinHistoryDays {
		return nil, held("min_history", fmt.Sprintf(
			"истории %d дн., нужно %d — прогнозу пока нельзя доверять",
			r.HistoryDays, p.MinHistoryDays))
	}

	tier := tierFor(r.DaysToExpiry)
	if tier == 0 {
		return nil, held("not_urgent", fmt.Sprintf(
			"до срока %d дн. — ещё есть время продать по полной цене", r.DaysToExpiry))
	}

	pct := min(tier, p.MaxPct)
	if pct <= 0 {
		return nil, held("max_markdown_pct", "потолок скидки в рамке равен нулю")
	}

	if r.Price <= 0 {
		// No retail price means no discount can be expressed, and no way to
		// charge the frame for one either.
		return nil, held("no_price", "у товара нет розничной цены")
	}

	value := round2(r.Price * float64(r.OnHand) * float64(pct) / 100)

	d := &Decision{
		Risk:          *r,
		TierPct:       tier,
		DiscountPct:   pct,
		DiscountValue: value,
		Passport: map[string]any{
			"on_hand":           r.OnHand,
			"days_to_expiry":    r.DaysToExpiry,
			"expiry_date":       r.ExpiryDate.Format("2006-01-02"),
			"daily_rate":        round3(r.DailyRate),
			"seasonal_factor":   round3(r.SeasonalFactor),
			"expected_sales":    round2(r.ExpectedSales),
			"surplus_units":     r.Surplus,
			"unit_cost":         round2(r.UnitCost),
			"retail_price":      round2(r.Price),
			"value_at_risk":     round2(r.ValueAtRisk),
			"tier_pct":          tier,
			"discount_pct":      pct,
			"max_markdown_pct":  p.MaxPct,
			"discount_value":    value,
			"forecast_mean":     round2(r.Mean),
			"forecast_method":   r.Method,
			"history_days":      r.HistoryDays,
			"shop":              r.Shop,
			"reason_for_buyer":  ReasonLine(pct, r.ExpiryDate),
			"predicate_version": 1,
		},
	}

	return d, nil
}

// ReasonLine is the sentence a buyer is shown beside the lower price.
//
// The cause is named every time, and that is the whole honesty rule of this
// feature: a markdown here is never a promotion, a loyalty reward or a "special
// offer". It is stock with a date on it, the shop would rather sell it than
// bin it, and saying so is both true and the more persuasive of the two
// framings — a shopper who understands why something is cheaper does not spend
// the walk home wondering what is wrong with it.
func ReasonLine(pct int, until time.Time) string {
	return fmt.Sprintf("срок годности до %s — скидка %d%%", until.Format("02.01"), pct)
}

// Sentence is the one line the digest, the screen and the terminal all print.
func Sentence(r *RunResult) string {
	if r.Mode == ModeOff {
		return "автопилот уценки выключен"
	}
	if r.Decided == 0 {
		return fmt.Sprintf(
			"по срокам горит %d позиций на %.0f, уценивать пока нечего",
			r.Positions, r.ValueAtRisk)
	}

	verb := "предлагает уценить"
	tail := " — теневой режим, ценники не тронуты"
	if r.Mode == ModeActive {
		verb, tail = "уценил", ""
	}

	return fmt.Sprintf("автопилот %s %d позиций: под списанием было %.0f, скидка стоит %.0f%s",
		verb, r.Decided, r.ValueAtRisk, r.DiscountValue, tail)
}

// tierRule names which rung of the ladder produced a decision, so the audit
// trail can be grouped by urgency rather than only counted.
func tierRule(tier int) string {
	return fmt.Sprintf("tier_%d", tier)
}

func round2(v float64) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return math.Round(v*100) / 100
}

func round3(v float64) float64 {
	if math.IsInf(v, 0) || math.IsNaN(v) {
		return 0
	}
	return math.Round(v*1000) / 1000
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
