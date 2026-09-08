package markdown

import (
	"context"
	"fmt"
	"math"
	"time"

	"beauty-ai/internal/forecast"
)

// Scoring the agent against history.
//
// The demo question is not "does the predicate run" but "how much of what the
// shop actually threw away would it have caught, and early enough to do
// something about it". That number cannot be read off the database directly:
// inventory_batches records what a batch received and what is left of it today,
// and the units that went off unsold were zeroed on the way in. Nothing joins a
// receipt line to the batch it came out of, so the history of any one batch is
// simply not stored.
//
// It is reconstructable, though, and exactly: FEFO consumption is
// deterministic. Given every batch's arrival, size and date, and every day's
// sales per product, replaying the eighteen months forward reproduces which
// units were sold and which sat there until their date. The replay is checked
// against the one fact the database does keep — today's stock — and the
// agreement is printed beside the score, because a reconstruction nobody can
// check is a number nobody should quote.

// ScoreLeadDays is how far ahead a catch has to be to count.
//
// Thirty days, because that is the shallowest rung of the discount ladder and
// therefore the last moment a markdown can plausibly clear a batch. Spotting a
// write-off on its final week is not a save, it is an obituary.
const ScoreLeadDays = 30

// Score is the replay's verdict.
type Score struct {
	From, To time.Time
	LeadDays int

	Batches int

	// What actually went off unsold, by the replay.
	ExpiredBatches int
	ExpiredUnits   int
	ExpiredValue   float64

	// Of those, what the predicate would have flagged LeadDays before the date,
	// on the evidence available at that moment.
	CaughtBatches int
	CaughtUnits   int
	CaughtValue   float64

	// How well the replay reproduces the stock the database actually holds
	// today. Printed because it is the only check on the whole reconstruction.
	FidelityReplayed int
	FidelityActual   int

	Elapsed time.Duration
}

// UnitsPct is the share of expired units the agent would have caught in time.
func (s *Score) UnitsPct() float64 {
	if s.ExpiredUnits == 0 {
		return 0
	}
	return float64(s.CaughtUnits) / float64(s.ExpiredUnits) * 100
}

// ValuePct is the same share measured in money, which is the one a founder
// cares about: catching a hundred units of the cheapest thing in the shop is
// not the same result as catching ten of the most expensive.
func (s *Score) ValuePct() float64 {
	if s.ExpiredValue == 0 {
		return 0
	}
	return s.CaughtValue / s.ExpiredValue * 100
}

// Line is the sentence for a slide.
func (s *Score) Line(currency string) string {
	return fmt.Sprintf(
		"За %s истёк срок у %d шт непроданного товара на %.0f %s. "+
			"Автопилот уценки увидел бы %.0f%% этих денег минимум за %d дней до срока — "+
			"%d шт на %.0f %s ещё можно было продать со скидкой.",
		humanSpan(s.From, s.To), s.ExpiredUnits, s.ExpiredValue, currency,
		s.ValuePct(), s.LeadDays, s.CaughtUnits, s.CaughtValue, currency)
}

// scoreBatch is one delivery, as the replay sees it. Day numbers rather than
// dates: the whole simulation is an index into a per-product array of daily
// sales, and converting inside the loop is the difference between a second and
// a minute.
type scoreBatch struct {
	received int
	expiry   int
	qty      int
	unitCost float64

	// Stock left when the checkpoint passed, or -1 if the batch never reached
	// it — a delivery that arrived twenty days before its own date was never a
	// markdown candidate and must not be counted as one missed.
	atCheck int

	expired int
}

type scoreProduct struct {
	productType string
	batches     []*scoreBatch

	// Daily units sold, indexed the same way as the batch days.
	sales []float32
}

// Score replays the tenant's history and reports what the predicate would have
// caught.
//
// Everything is loaded once and simulated in memory. The alternative — asking
// the database for a batch's state on a date — does not exist as a query,
// because that state was never written down.
func (e *Engine) Score(ctx context.Context, tenantID int64, asOf time.Time, leadDays int) (*Score, error) {
	started := time.Now()

	if leadDays <= 0 {
		leadDays = ScoreLeadDays
	}
	asOf = asOf.Truncate(24 * time.Hour)

	var from time.Time
	if err := e.pool.QueryRow(ctx, `
		SELECT COALESCE(MIN(received_at), CURRENT_DATE)
		  FROM inventory_batches WHERE tenant_id = $1`, tenantID).Scan(&from); err != nil {
		return nil, fmt.Errorf("history start: %w", err)
	}
	from = from.Truncate(24 * time.Hour)

	days := int(asOf.Sub(from).Hours()/24) + 1
	if days < 2 {
		return &Score{From: from, To: asOf, LeadDays: leadDays}, nil
	}

	products, err := e.loadReplay(ctx, tenantID, from, days)
	if err != nil {
		return nil, err
	}

	seasonal, err := LoadSeasonal(ctx, e.pool, tenantID)
	if err != nil {
		return nil, err
	}

	score := &Score{From: from, To: asOf, LeadDays: leadDays}
	today := days - 1

	for _, p := range products {
		replay(p, today, leadDays)

		idx, ok := seasonal[p.productType]
		if !ok {
			idx = forecast.FlatIndex(p.productType)
		}

		for _, b := range p.batches {
			score.Batches++

			if b.expiry > today {
				score.FidelityReplayed += b.qty
				continue
			}
			if b.expired == 0 {
				continue
			}

			score.ExpiredBatches++
			score.ExpiredUnits += b.expired
			score.ExpiredValue += float64(b.expired) * b.unitCost

			if b.atCheck < 0 {
				// Arrived with less shelf life than the lead time. Nothing
				// could have been decided a month out, so it is not a miss.
				continue
			}

			check := b.expiry - leadDays
			if !flagged(p, idx, from, check, b.expiry, b.atCheck) {
				continue
			}

			score.CaughtBatches++
			score.CaughtUnits += b.expired
			score.CaughtValue += float64(b.expired) * b.unitCost
		}
	}

	if err := e.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(qty_on_hand), 0)::int
		  FROM inventory_batches WHERE tenant_id = $1`, tenantID,
	).Scan(&score.FidelityActual); err != nil {
		return nil, err
	}

	score.ExpiredValue = round2(score.ExpiredValue)
	score.CaughtValue = round2(score.CaughtValue)
	score.Elapsed = time.Since(started)
	return score, nil
}

// flagged asks the shared predicate what it would have said at the checkpoint.
//
// The demand rate is the product's own trailing average over the eight weeks
// before that day, deseasonalised with the same curve it is about to be
// re-seasoned by. Not the stored forecast: demand_forecasts holds today's
// opinion, and using it to judge a decision that would have been made in
// February is exactly the leakage the forecaster's own backtest is built to
// avoid.
func flagged(p *scoreProduct, idx forecast.SeasonalIndex, from time.Time, check, expiry, onHand int) bool {
	const window = 56

	lo := max(check-window, 0)
	if check <= lo {
		return false
	}

	var sold float64
	for d := lo; d < check; d++ {
		sold += float64(p.sales[d])
	}

	checkDate := from.AddDate(0, 0, check)
	expiryDate := from.AddDate(0, 0, expiry)

	// The season the trailing window sat in, divided out before the season the
	// window ahead sits in is applied.
	past := idx.FactorOver(from.AddDate(0, 0, lo), checkDate.AddDate(0, 0, -1))
	if past <= 0.05 {
		past = 1
	}
	rate := sold / float64(check-lo) / past

	return Assess(onHand, rate, idx, checkDate, expiryDate).Surplus >= DefaultOptions().MinSurplus
}

// replay consumes each product's batches FEFO against its own daily sales.
//
// First expired, first out, which is both what the picking index in migration
// 027 is built for and what the shop actually does. It matters here: LIFO would
// spread the write-offs across every batch instead of concentrating them in the
// ones that were genuinely too old to move, and the score would be measuring a
// shop nobody runs.
func replay(p *scoreProduct, today, leadDays int) {
	for _, b := range p.batches {
		b.atCheck = -1
	}

	for d := 0; d <= today; d++ {
		want := int(p.sales[d])

		for _, b := range p.batches {
			if b.expiry-leadDays == d && b.received <= d {
				b.atCheck = b.qty
			}
			if b.expiry < d && b.qty > 0 {
				b.expired = b.qty
				b.qty = 0
			}
		}

		for want > 0 {
			// The live batch with the nearest date. Chosen by scanning rather
			// than by a heap: a product has a few dozen deliveries in eighteen
			// months, and a heap would cost more in bookkeeping than the scan
			// costs in comparisons.
			var pick *scoreBatch
			for _, b := range p.batches {
				if b.qty <= 0 || b.received > d || b.expiry < d {
					continue
				}
				if pick == nil || b.expiry < pick.expiry {
					pick = b
				}
			}
			if pick == nil {
				// Sold more than the shelf held. The synthetic history is
				// consistent, but a real chain's is not, and the honest
				// reading of a sale with no stock behind it is that the
				// arrival was recorded late — not that the shop is in debt.
				break
			}

			take := min(want, pick.qty)
			pick.qty -= take
			want -= take
		}
	}

	// Anything still live on the last day whose date has passed went off.
	for _, b := range p.batches {
		if b.expiry <= today && b.qty > 0 {
			b.expired += b.qty
			b.qty = 0
		}
	}
}

// loadReplay reads every batch and every day of sales, once.
func (e *Engine) loadReplay(
	ctx context.Context, tenantID int64, from time.Time, days int,
) (map[int64]*scoreProduct, error) {
	out := map[int64]*scoreProduct{}

	dayOf := func(t time.Time) int {
		return int(t.Truncate(24*time.Hour).Sub(from).Hours() / 24)
	}

	rows, err := e.pool.Query(ctx, `
		SELECT b.product_id, COALESCE(p.product_type, ''),
		       b.qty_received, COALESCE(b.unit_cost, 0),
		       b.received_at, b.expiry_date
		  FROM inventory_batches b
		  JOIN products p ON p.id = b.product_id
		 WHERE b.tenant_id = $1 AND b.expiry_date IS NOT NULL
		 ORDER BY b.product_id, b.received_at`, tenantID)
	if err != nil {
		return nil, fmt.Errorf("load batches: %w", err)
	}

	for rows.Next() {
		var (
			pid              int64
			ptype            string
			qty              int
			cost             float64
			received, expiry time.Time
		)
		if err := rows.Scan(&pid, &ptype, &qty, &cost, &received, &expiry); err != nil {
			rows.Close()
			return nil, err
		}

		p, ok := out[pid]
		if !ok {
			p = &scoreProduct{productType: ptype, sales: make([]float32, days)}
			out[pid] = p
		}

		r, x := dayOf(received), dayOf(expiry)
		if r < 0 {
			r = 0
		}
		p.batches = append(p.batches, &scoreBatch{
			received: r, expiry: x, qty: qty, unitCost: cost,
		})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	srows, err := e.pool.Query(ctx, `
		SELECT product_id, day, qty
		  FROM sales_daily
		 WHERE tenant_id = $1 AND day >= $2::date AND qty > 0`, tenantID, from)
	if err != nil {
		return nil, fmt.Errorf("load sales: %w", err)
	}
	defer srows.Close()

	for srows.Next() {
		var (
			pid int64
			d   time.Time
			qty int32
		)
		if err := srows.Scan(&pid, &d, &qty); err != nil {
			return nil, err
		}
		p, ok := out[pid]
		if !ok {
			continue
		}
		i := dayOf(d)
		if i < 0 || i >= days {
			continue
		}
		p.sales[i] += float32(qty)
	}

	return out, srows.Err()
}

// humanSpan writes a date range the way a slide would.
func humanSpan(from, to time.Time) string {
	months := int(math.Round(to.Sub(from).Hours() / 24 / 30.44))
	return fmt.Sprintf("%d мес. (%s — %s)", months,
		from.Format("01.2006"), to.Format("01.2006"))
}
