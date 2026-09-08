package synth

import (
	"fmt"
	"math"
	"math/rand/v2"
	"time"
)

// Shop is one physical store in the chain.
//
// Shops differ in size and in mix, because a chain where every branch sells
// the same things in the same quantities is a chain with one shop and a
// multiplier — and a forecaster tested on it never has to notice that the
// airport branch sells travel sizes and the city one sells refills.
type Shop struct {
	Code  string
	Name  string
	Scale float64 // relative footfall

	// Multiplier applied to gifting categories. The mall branch does the
	// March trade; the residential one sells shampoo.
	GiftingBias float64

	// Online is the web shop: open all night, and the one channel the shop
	// publishes an order log for, so the calibrated hour curve applies here.
	Online bool
}

var DefaultShops = []Shop{
	{Code: "hb-center", Name: "Hayat Beauty — Центр", Scale: 1.00, GiftingBias: 1.35},
	{Code: "hb-mall", Name: "Hayat Beauty — ТЦ Пойтахт", Scale: 0.85, GiftingBias: 1.55},
	{Code: "hb-sever", Name: "Hayat Beauty — Северный", Scale: 0.62, GiftingBias: 0.80},
	{Code: "hb-khujand", Name: "Hayat Beauty — Худжанд", Scale: 0.70, GiftingBias: 1.00},
	{Code: "hb-online", Name: "Hayat Beauty — Онлайн", Scale: 0.55, GiftingBias: 1.10},
}

// Sale is one unit-line of demand that was actually met.
type Sale struct {
	Day        time.Time
	ShopIndex  int
	ProductIdx int
	Qty        int
	CustomerID string
}

// DayStat is what the shelf looked like, per shop, product and day.
//
// The censoring flag is the important field. A zero here means one of two very
// different things — nobody wanted it, or nobody could buy it — and a
// forecaster that cannot tell them apart systematically under-orders exactly
// the products that keep selling out. Recording which is which is what makes
// it possible to prove the forecaster handles it.
type DayStat struct {
	Day        time.Time
	ShopIndex  int
	ProductIdx int

	TrueDemand int // what people wanted
	Sold       int // what they could buy
	InStock    bool
}

// Receipt groups a customer's units into one basket.
type Receipt struct {
	At         time.Time
	ShopIndex  int
	CustomerID string
	Lines      []ReceiptLine
}

type ReceiptLine struct {
	ProductIdx int
	Qty        int
}

// Batch is one delivery that arrived during the simulated history.
type Batch struct {
	ShopIndex  int
	ProductIdx int

	// Received is what arrived; Qty is what is left of it.
	//
	// Two fields because the simulator consumes Qty as the shop sells, and the
	// writer persists both: a batch of forty that sold thirty-seven is a
	// different fact from a batch of three, and only the pair distinguishes
	// them once the history is in the database.
	Received   int
	Qty        int
	ReceivedOn time.Time
	ExpiresOn  time.Time
	UnitCost   float64
	SupplierIx int
}

// World is a whole simulated chain over a period.
type World struct {
	Products []GeneratedProduct
	Shops    []Shop
	From     time.Time
	To       time.Time

	Sales    []Sale
	Stats    []DayStat
	Receipts []Receipt
	Batches  []*Batch

	// What the naive human buyer achieved, for the autopilot to be measured
	// against. A forecaster that beats nothing is not obviously worth running,
	// and "better than what the shop does today" is the only comparison a shop
	// owner actually cares about.
	BaselineLostUnits    int
	BaselineExpiredUnits int
	BaselineOrders       int
}

// SimulateParams controls one run.
type SimulateParams struct {
	From, To time.Time

	// How many pseudonymous regulars the chain has. They are what makes the
	// repeat-purchase question answerable: without recurring identities there
	// is nothing to predict a repeat of.
	Regulars int

	// The largest share of a product's units that may be attributed to
	// regulars rather than to walk-ins.
	//
	// A ceiling rather than a quota, and that is the change the cadence gate
	// forced. A unit now goes to a regular only when one of that shop's
	// regulars is actually due for it, so the realised share is whatever the
	// pool's standing routines consume — Regulars × products each ÷ cycle —
	// and this number only caps it. Setting it to 1 would not make every unit
	// a regular's; setting it to 0 still makes none of them.
	RepeatShare float64

	// The historical buyer's habits, which the autopilot will be compared to.
	// Deliberately mediocre and deliberately plausible: reorder when stock
	// falls below a fixed number of weeks of the trailing average, in round
	// cases, on a weekly ordering day.
	BaselineCoverWeeks float64

	// Shapes read off the shop's own order log (cmd/synth -calibrate). Nil
	// keeps the built-in curves. Weekday is Sunday first; both average one.
	WeekdayWeights *[7]float64
	HourWeights    *[24]float64

	// WalkInJoin is the chance a walk-in unit joins a basket already open in
	// the shop that day; zero keeps the default half. The real log averages
	// 1.6 lines per order, which is a join chance of about 0.375.
	WalkInJoin float64
}

func DefaultSimulateParams(from, to time.Time) SimulateParams {
	return SimulateParams{
		From:               from,
		To:                 to,
		Regulars:           1800,
		RepeatShare:        0.55,
		BaselineCoverWeeks: 4,
	}
}

// Simulate runs the chain day by day.
//
// The order inside a day matters and is not arbitrary: demand is drawn first
// and independently of stock, then served from what is on the shelf. Drawing
// demand from availability would make the history self-confirming — the shop
// would only ever "want" what it happened to have — and every forecast built
// on it would be a forecast of past purchasing decisions rather than of
// demand.
func Simulate(rng *rand.Rand, products []GeneratedProduct, shops []Shop, p SimulateParams) *World {
	w := &World{
		Products: products,
		Shops:    shops,
		From:     p.From,
		To:       p.To,
	}

	nS, nP := len(shops), len(products)

	weekdayShape = weekdayFactor
	if p.WeekdayWeights != nil {
		weekdayShape = *p.WeekdayWeights
	}
	join := p.WalkInJoin
	if join <= 0 {
		join = 0.5
	}

	// on-hand units, and the batches behind them
	onHand := make([]int, nS*nP)
	shelf := make([][]*Batch, nS*nP)

	// trailing demand, for the baseline buyer's naive average
	trailing := make([]float64, nS*nP)

	// deliveries in flight: keyed by arrival day
	inbound := map[string][]*Batch{}

	regulars := newRegularPool(rng, products, shops, p)

	// Opening stock: roughly eight weeks of average demand, so the first weeks
	// of history are not an artefact of starting empty.
	for s := range shops {
		for i := range products {
			idx := s*nP + i

			// A product that arrives later opens with nothing: its first
			// stock is the first order the buyer places once its lost demand
			// has shown up in the trailing average, a couple of weeks after
			// launch — which is how a new listing actually reaches a shelf.
			if l := products[i].LaunchedOn; !l.IsZero() && l.After(p.From) {
				continue
			}

			expected := dailyRate(products[i], shops[s], p.From)
			qty := int(math.Ceil(expected * 56))
			if qty < 2 {
				qty = 2
			}
			b := makeBatch(rng, s, i, qty, p.From, products[i])
			shelf[idx] = append(shelf[idx], b)
			onHand[idx] = qty
			trailing[idx] = expected
			w.Batches = append(w.Batches, b)
		}
	}

	for day := p.From; !day.After(p.To); day = day.AddDate(0, 0, 1) {
		key := day.Format("2006-01-02")

		// 1. Deliveries land before the doors open.
		for _, b := range inbound[key] {
			idx := b.ShopIndex*nP + b.ProductIdx
			shelf[idx] = append(shelf[idx], b)
			onHand[idx] += b.Qty
			w.Batches = append(w.Batches, b)
		}
		delete(inbound, key)

		// 2. Expiry is checked before selling, not after: stock that expired
		//    overnight is not available this morning.
		for idx := range shelf {
			kept := shelf[idx][:0]
			for _, b := range shelf[idx] {
				if b.ExpiresOn.Before(day) {
					onHand[idx] -= b.Qty
					w.BaselineExpiredUnits += b.Qty
					// Zeroed rather than merely dropped from the shelf. The
					// batch is still in w.Batches, which is what the writer
					// persists; one left holding its original quantity would
					// arrive in the database as stock that expired two years
					// ago and is somehow still sellable.
					b.Qty = 0
					continue
				}
				kept = append(kept, b)
			}
			shelf[idx] = kept
		}

		// 3. Demand, drawn from the declared truth and nothing else.
		//
		// The baskets of a day are kept in the order they were opened as well as
		// by customer, because ranging over the map to collect them made the
		// order of w.Receipts a fresh accident on every run. Nothing downstream
		// reads a receipt's position — but the writer numbers them by it, so the
		// same seed produced the same world under different receipt ids, and
		// "-seed 42 rebuilds the same database" quietly stopped being true.
		baskets := map[string]*Receipt{}
		opened := make([]*Receipt, 0, 1024)

		// Walk-in baskets open on this day, per shop.
		//
		// Without this every anonymous unit became its own receipt, and the
		// data said the average customer buys exactly one thing — which is
		// false, and which would make every basket statistic, every
		// cross-sell suggestion and every "чаще всего берут вместе" derived
		// from this world wrong in the same direction.
		openWalkIns := make([][]string, nS)

		for s := range shops {
			for i := range products {
				idx := s*nP + i

				lambda := dailyRate(products[i], shops[s], day)
				want := poisson(rng, lambda)

				inStock := onHand[idx] > 0
				sold := want
				if sold > onHand[idx] {
					sold = onHand[idx]
				}

				if want > 0 || rng.Float64() < 0.02 {
					// Zero-demand days are recorded for a sampled 2% rather
					// than all of them. Every zero is information, but a row
					// per product per shop per day is ninety million rows for
					// eighteen months, and the aggregate in sales_daily
					// reconstructs the zeros anyway.
					w.Stats = append(w.Stats, DayStat{
						Day: day, ShopIndex: s, ProductIdx: i,
						TrueDemand: want, Sold: sold, InStock: inStock,
					})
				}

				if sold == 0 {
					if want > 0 {
						w.BaselineLostUnits += want
					}
					trailing[idx] = 0.9*trailing[idx] + 0.1*float64(want)
					continue
				}

				consumeFEFO(shelf[idx], sold)
				onHand[idx] -= sold
				trailing[idx] = 0.9*trailing[idx] + 0.1*float64(want)

				// Attribute the units to people. A regular where one is due,
				// a fresh walk-in otherwise.
				for u := 0; u < sold; u++ {
					cust := regulars.attribute(rng, s, i, day, p.RepeatShare, join, &openWalkIns[s])
					bk, ok := baskets[cust]
					if !ok {
						bk = &Receipt{
							At:         dayWithHour(rng, day, shops[s].Online, p.HourWeights),
							ShopIndex:  s,
							CustomerID: cust,
						}
						baskets[cust] = bk
						opened = append(opened, bk)
					}
					bk.addUnit(i)
				}

				w.Sales = append(w.Sales, Sale{
					Day: day, ShopIndex: s, ProductIdx: i,
					Qty: sold, CustomerID: "",
				})
			}
		}

		for _, bk := range opened {
			w.Receipts = append(w.Receipts, *bk)
		}

		// 4. The historical buyer orders once a week, on Mondays.
		if day.Weekday() == time.Monday {
			for s := range shops {
				for i := range products {
					idx := s*nP + i
					cover := p.BaselineCoverWeeks * 7 * trailing[idx]
					if float64(onHand[idx]) >= cover || trailing[idx] <= 0 {
						continue
					}

					qty := int(math.Ceil(cover - float64(onHand[idx])))
					if qty <= 0 {
						continue
					}
					// Round to a case of twelve, the way a person does.
					qty = ((qty + 11) / 12) * 12

					lead := 10 + rng.IntN(12)
					arrival := day.AddDate(0, 0, lead)
					if arrival.After(p.To) {
						continue
					}

					b := makeBatch(rng, s, i, qty, arrival, products[i])
					ak := arrival.Format("2006-01-02")
					inbound[ak] = append(inbound[ak], b)
					w.BaselineOrders++
				}
			}
		}
	}

	return w
}

// SettleStock makes today's simulated shelf agree with a real one.
//
// A simulation ends with whatever stock its own trading left, and a real
// catalogue says what is actually on hand in each store today. The two never
// match, and the consultant is supposed to answer «по реальным остаткам» —
// so the last thing done to the world is to move each product's on-hand to
// the reported figure. Short, and a batch lands with today's date; long, and
// the surplus is consumed off the shelf the way a sale would take it, nearest
// expiry first.
//
// target reports the real on-hand for a shop and a product, or false when
// the source said nothing about that pair, in which case the simulation's
// own figure stands.
func (w *World) SettleStock(rng *rand.Rand, target func(shop, product int) (int, bool)) (added, removed int) {
	nP := len(w.Products)
	shelf := make([][]*Batch, len(w.Shops)*nP)
	onHand := make([]int, len(w.Shops)*nP)

	for _, b := range w.Batches {
		if b.Qty <= 0 || b.ExpiresOn.Before(w.To) {
			continue
		}
		idx := b.ShopIndex*nP + b.ProductIdx
		shelf[idx] = append(shelf[idx], b)
		onHand[idx] += b.Qty
	}

	for s := range w.Shops {
		for i := range w.Products {
			want, ok := target(s, i)
			if !ok {
				continue
			}
			idx := s*nP + i
			switch {
			case want > onHand[idx]:
				// Received in the last few weeks rather than today: a shelf
				// where every top-up batch shares one date is a shelf that
				// was clearly fixed up by a script.
				arrival := w.To.AddDate(0, 0, -rng.IntN(21))
				b := makeBatch(rng, s, i, want-onHand[idx], arrival, w.Products[i])
				w.Batches = append(w.Batches, b)
				added += b.Qty
			case want < onHand[idx]:
				consumeFEFO(shelf[idx], onHand[idx]-want)
				removed += onHand[idx] - want
			}
		}
	}
	return added, removed
}

// dailyRate is the expected number of units of one product, in one shop, on
// one day — the ground truth the forecaster is scored against.
func dailyRate(p GeneratedProduct, s Shop, day time.Time) float64 {
	// Not on the shelf yet. A real catalogue lists when each product arrived,
	// and demand before that day is not zero demand — it is no product, and
	// the series has to start where the product does.
	if !p.LaunchedOn.IsZero() && day.Before(p.LaunchedOn) {
		return 0
	}

	prof, ok := SeasonalProfiles[p.Profile]
	if !ok {
		prof = profileStaple
	}

	rate := p.BaseRate * p.Popularity * s.Scale
	rate *= prof.Factor(day)
	rate *= weekdayShape[int(day.Weekday())]
	rate *= eventFactor(day, p.Profile == "gifting")

	if p.Profile == "gifting" {
		rate *= s.GiftingBias
	}

	// A gentle upward trend: the chain is growing. Present so the forecaster
	// has to cope with level drift as well as season, which is the pair that
	// breaks naive seasonal indices.
	years := day.Sub(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)).Hours() / (24 * 365)
	rate *= 1 + 0.12*years

	return rate
}

func (r *Receipt) addUnit(productIdx int) {
	for i := range r.Lines {
		if r.Lines[i].ProductIdx == productIdx {
			r.Lines[i].Qty++
			return
		}
	}
	r.Lines = append(r.Lines, ReceiptLine{ProductIdx: productIdx, Qty: 1})
}

func consumeFEFO(batches []*Batch, n int) {
	// Batches arrive appended, and deliveries with a nearer expiry than stock
	// already on the shelf do happen, so the shelf is walked by date rather
	// than by arrival order.
	for n > 0 {
		var pick *Batch
		for _, b := range batches {
			if b.Qty <= 0 {
				continue
			}
			if pick == nil || b.ExpiresOn.Before(pick.ExpiresOn) {
				pick = b
			}
		}
		if pick == nil {
			return
		}
		take := n
		if take > pick.Qty {
			take = pick.Qty
		}
		pick.Qty -= take
		n -= take
	}
}

func makeBatch(rng *rand.Rand, shop, product, qty int, arrival time.Time, p GeneratedProduct) *Batch {
	shelfLife := p.ShelfLifeMonths
	if shelfLife <= 0 {
		shelfLife = 24
	}

	// Stock does not arrive freshly made. A third of its life is typically
	// gone by the time it reaches the shop, and occasionally much more — which
	// is where "что горит по сроку" comes from.
	consumed := 0.25 + rng.Float64()*0.35
	if rng.Float64() < 0.08 {
		consumed = 0.65 + rng.Float64()*0.25
	}
	remaining := float64(shelfLife) * (1 - consumed)

	return &Batch{
		ShopIndex:  shop,
		ProductIdx: product,
		Received:   qty,
		Qty:        qty,
		ReceivedOn: arrival,
		ExpiresOn:  arrival.AddDate(0, 0, int(remaining*30.4)),
		UnitCost:   p.PurchasePrice,
		SupplierIx: -1,
	}
}

func dayWithHour(rng *rand.Rand, day time.Time, online bool, hours *[24]float64) time.Time {
	// The web shop takes orders round the clock, on the curve its own log
	// shows when one was read; the tills open at 09:00 and close at 21:00,
	// and the evening is busier.
	var h int
	if online && hours != nil {
		total := 0.0
		for _, w := range hours {
			total += w
		}
		r := rng.Float64() * total
		for i, w := range hours {
			r -= w
			if r <= 0 {
				h = i
				break
			}
		}
	} else {
		h = 9 + int(math.Floor(12*math.Pow(rng.Float64(), 0.75)))
		if h > 20 {
			h = 20
		}
	}
	return time.Date(day.Year(), day.Month(), day.Day(), h, rng.IntN(60), 0, 0, time.UTC)
}

// weekdayShape is the within-week curve in force for the current run: the
// built-in one, or the shop's own when the run is calibrated.
var weekdayShape = weekdayFactor

// ExpectedMonthUnits is how many units a product with unit base rate and
// unit popularity would sell in a shop over a month, through the same
// seasonal, weekday, event and trend factors the simulation applies. The
// calibration divides a real monthly count by it to recover the base rate.
func ExpectedMonthUnits(p GeneratedProduct, s Shop, month time.Time) float64 {
	q := p
	q.BaseRate = 1
	q.Popularity = 1
	first := time.Date(month.Year(), month.Month(), 1, 0, 0, 0, 0, time.UTC)
	next := first.AddDate(0, 1, 0)
	total := 0.0
	for day := first; day.Before(next); day = day.AddDate(0, 0, 1) {
		total += dailyRate(q, s, day)
	}
	return total
}

// How many products one regular keeps on a standing schedule.
//
// A person's routine is not two things. Shampoo, conditioner, shower gel,
// deodorant, hand cream, a cleanser, a face cream and a sunscreen is eight
// before anyone has bought a serum, and a customer_ref here is a household's
// card rather than one pair of hands. The old two-to-five mattered little when
// attribution was a coin flip; with purchases gated on a cadence it is the
// pool's routines, not RepeatShare, that decide how much of the till roll is
// attributable — see RepeatShare.
const (
	minRoutineProducts = 6
	maxRoutineProducts = 14
)

// How far either side of the nominal cycle a regular actually turns up, as a
// fraction of it. People are not metronomes; a model that only works on one is
// not worth shipping.
const dueJitter = 0.20

// regularPool holds the chain's recurring, pseudonymous customers.
//
// A regular is defined by the products they come back for and by when they are
// next due. That "due" date is the thing the repeat-purchase model has to
// learn, and it exists here as a fact rather than as an emergent accident, so
// the model's accuracy can be measured rather than admired — which means it has
// to be read. It used to be written and never read, and the intervals in the
// resulting database were near-memoryless: the same shopper took one product
// two hundred and seventy-five times at three-to-ten day gaps, because the only
// thing deciding who bought a unit was a weighted coin.
type regularPool struct {
	refs []string

	// slots[shop*nProducts+product] are the regulars who buy that product at
	// that shop, each carrying the day they are next due for it.
	//
	// A (customer, product) pair lives in exactly one shop's list. Not because
	// nobody shops at two branches — some of the pool does, below — but because
	// the catalogue is written once per shop, so the same SKU is a different
	// product_id in each: one cadence split across two branches reaches the
	// till roll as two half-speed series with no learnable cycle in either. A
	// regular's second branch therefore gets its own products, not a share of
	// the same ones.
	slots [][]regularSlot

	// Cycle per product, copied out of the catalogue for the hot path.
	cycles []int

	nProducts int
}

type regularSlot struct {
	cust int32

	// due is the first day this regular will buy this product again.
	//
	// Drawn as the category's cycle jittered by up to a fifth either way, and
	// the window is in the draw rather than opening early around a fixed date.
	// That is forced by the direction attribution can move: a regular can only
	// ever be handed a unit late — the shelf has to offer one first — so a
	// window that only opened early would pull every observed interval below
	// the declared cycle, and the ground truth would stop being the truth.
	due time.Time
}

func newRegularPool(rng *rand.Rand, products []GeneratedProduct, shops []Shop, p SimulateParams) *regularPool {
	nP := len(products)

	pool := &regularPool{
		refs:      make([]string, p.Regulars),
		slots:     make([][]regularSlot, len(shops)*nP),
		cycles:    make([]int, nP),
		nProducts: nP,
	}
	for i := range products {
		pool.cycles[i] = products[i].RepeatCycleDays
	}
	for c := range pool.refs {
		pool.refs[c] = fmt.Sprintf("cust-%05d", c+1)
	}

	// Sized on the middle of the period, so the pool matches the chain's
	// average trade rather than its first week.
	mid := p.From.Add(p.To.Sub(p.From) / 2)

	// capacity is how many regulars one shop can keep supplied with one
	// product: the units it moves over a cycle, times the largest share of
	// them allowed to belong to regulars.
	//
	// The cap is what keeps the cadence real. Only consumables with a cycle can
	// create a regular relationship at all — a lipstick is replaced when it is
	// lost, not on a schedule — and even among those, putting twenty regulars
	// on a product one branch sells once a month does not produce twenty
	// cadences. It produces a queue, and a queue's intervals are set by the
	// shelf rather than by the shopper: precisely the memoryless number this
	// gate exists to remove.
	capacity := make([]int, len(shops)*nP)

	// Cumulative selection weight per shop, so a regular's routine lands on
	// products that shop actually moves.
	cum := make([][]float64, len(shops))
	shopWeight := make([]float64, len(shops))

	for s := range shops {
		cum[s] = make([]float64, nP)
		var run float64
		for i := range products {
			if c := products[i].RepeatCycleDays; c > 0 {
				w := dailyRate(products[i], shops[s], mid) * float64(c)
				if n := int(p.RepeatShare * w); n > 0 {
					capacity[s*nP+i] = n
					run += w
				}
			}
			cum[s][i] = run
		}
		shopWeight[s] = run
	}

	var total float64
	for _, w := range shopWeight {
		total += w
	}
	if total <= 0 {
		return pool
	}

	for c := 0; c < p.Regulars; c++ {
		// A home shop, weighted by how much that branch sells: a chain does not
		// hand its smallest branch as many regulars as its busiest.
		home := pickWeighted(rng, shopWeight, total)
		second := -1
		if len(shops) > 1 && rng.Float64() < 0.18 {
			if o := pickWeighted(rng, shopWeight, total); o != home {
				second = o
			}
		}

		k := minRoutineProducts + rng.IntN(maxRoutineProducts-minRoutineProducts+1)
		used := make(map[int]bool, k)

		for tries := 0; len(used) < k && tries < 4*k; tries++ {
			s := home
			if second >= 0 && rng.Float64() < 0.25 {
				s = second
			}

			i := pickCumulative(rng, cum[s])
			if i < 0 || used[i] {
				continue
			}
			key := s*nP + i
			if len(pool.slots[key]) >= capacity[key] {
				continue
			}
			used[i] = true

			// The first purchase is spread over one cycle. Starting everyone
			// due on day one would put the whole pool at the till on the same
			// morning and leave a spike in the history that no season explains.
			pool.slots[key] = append(pool.slots[key], regularSlot{
				cust: int32(c),
				due:  p.From.AddDate(0, 0, rng.IntN(products[i].RepeatCycleDays)),
			})
		}
	}

	return pool
}

// pickWeighted returns an index of weights, drawn in proportion to them.
func pickWeighted(rng *rand.Rand, weights []float64, total float64) int {
	r := rng.Float64() * total
	for i, w := range weights {
		r -= w
		if r <= 0 {
			return i
		}
	}
	return len(weights) - 1
}

// pickCumulative draws an index from a running total, by binary search.
//
// An index whose own weight was zero is never returned: its cumulative value
// equals its predecessor's, and the search returns the first index strictly
// above the draw.
func pickCumulative(rng *rand.Rand, cum []float64) int {
	total := cum[len(cum)-1]
	if total <= 0 {
		return -1
	}

	r := rng.Float64() * total
	lo, hi := 0, len(cum)-1
	for lo < hi {
		m := int(uint(lo+hi) >> 1)
		if cum[m] <= r {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return lo
}

// attribute picks who bought a unit.
//
// The bias is deliberate and one-directional: a unit is given to a regular of
// that shop who uses that product *and is due for it*, when there is one.
// Handing units to random regulars would manufacture a repeat-purchase signal
// out of noise, and a model trained to find it would find nothing in real data
// — which is the same reason the due date gates this and does not merely
// record it.
func (p *regularPool) attribute(
	rng *rand.Rand, shop, product int, day time.Time,
	repeatShare, join float64, openWalkIns *[]string,
) string {
	if rng.Float64() < repeatShare {
		if ref, ok := p.serveDue(rng, shop, product, day); ok {
			return ref
		}
	}

	// A walk-in. Pseudonymous and one-off: most cosmetics purchases in a
	// physical shop are, and a dataset where everyone is identifiable would
	// make retention look far better than it is.
	//
	// But one-off is not the same as single-item. Roughly half of these units
	// join a basket that is already open in this shop today, which produces
	// the two-to-three line receipts a till roll actually contains.
	if n := len(*openWalkIns); n > 0 && rng.Float64() < join {
		return (*openWalkIns)[rng.IntN(n)]
	}

	ref := fmt.Sprintf("walk-%d-%s-%d", shop, day.Format("0102"), rng.IntN(1_000_000))

	// The pool is capped so a busy day at a big shop does not make every
	// basket join a thousand-way lottery and end up with one line again.
	if len(*openWalkIns) < 40 {
		*openWalkIns = append(*openWalkIns, ref)
	} else {
		(*openWalkIns)[rng.IntN(40)] = ref
	}

	return ref
}

// serveDue hands the unit to a regular whose cadence says they need it now,
// and moves that regular on to their next one.
//
// The next date is measured from the day the unit was actually handed over
// rather than from the date they were due, so a shopper the shelf kept waiting
// does not spend the rest of the history catching up on a drifting schedule.
func (p *regularPool) serveDue(rng *rand.Rand, shop, product int, day time.Time) (string, bool) {
	cycle := p.cycles[product]
	if cycle <= 0 {
		return "", false
	}

	list := p.slots[shop*p.nProducts+product]

	// Reservoir sampling: uniform among however many are due, in one pass and
	// without allocating a candidate slice on a path that runs once per unit
	// sold — some millions of times per seed. Two regulars due for the same
	// product on the same day is the ordinary case for a bestseller, and taking
	// the first in the list would always serve the same person.
	n, pick := 0, -1
	for j := range list {
		if day.Before(list[j].due) {
			continue
		}
		n++
		if n == 1 || rng.IntN(n) == 0 {
			pick = j
		}
	}
	if pick < 0 {
		return "", false
	}

	jitter := 1 + (rng.Float64()*2-1)*dueJitter
	list[pick].due = day.AddDate(0, 0, int(math.Round(float64(cycle)*jitter)))

	return p.refs[list[pick].cust], true
}
