package synth

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

// Brands are invented.
//
// Real names would make the catalogue read better and the data worse: a
// generated price and a generated stock level attached to a real brand is a
// claim about that brand's business that this file is in no position to make,
// and it would follow the data into every screenshot and demo. Invented names
// are just as useful for exercising search, substitution and forecasting, and
// they carry no such claim.
//
// The tiers are real, though. A catalogue where every product costs the same
// cannot exercise a budget constraint, and one where every brand is premium
// cannot exercise substitution, which is mostly the search for the same
// chemistry at a lower price.
type brand struct {
	name  string
	tier  priceTier
	share float64 // relative weight in the catalogue
}

type priceTier int

const (
	tierBudget priceTier = iota
	tierMass
	tierPharmacy
	tierPremium
)

// multiplier applied to a category's base price.
func (t priceTier) multiplier() float64 {
	switch t {
	case tierBudget:
		return 0.55
	case tierMass:
		return 1.0
	case tierPharmacy:
		return 1.7
	case tierPremium:
		return 3.2
	default:
		return 1.0
	}
}

var brands = []brand{
	{"Sanoro", tierBudget, 1.4},
	{"Loya", tierBudget, 1.2},
	{"Zenkai", tierMass, 1.5},
	{"Mirabel", tierMass, 1.3},
	{"Hanabi", tierMass, 1.2},
	{"Aqualine", tierMass, 1.0},
	{"Dermavia", tierPharmacy, 1.1},
	{"Cerapure", tierPharmacy, 1.0},
	{"Vitalis Lab", tierPharmacy, 0.9},
	{"Orchidée Noire", tierPremium, 0.6},
	{"Solenne", tierPremium, 0.5},
	{"Kyoto Atelier", tierPremium, 0.4},
}

// category is a kind of product, with everything that follows from being that
// kind: how it moves through the year, what it costs, how long it lasts, and
// which axes are meaningful for it.
type category struct {
	productType string
	texture     string
	profile     string

	// Base price in somoni, before the brand tier multiplier.
	basePrice float64

	// Typical pack sizes, in millilitres or grams. Picked per product.
	volumes []float64

	// Months from manufacture to expiry, and months after opening.
	shelfLifeMonths int
	paoMonths       int

	// Actives that plausibly appear in this category, by INCI. Empty for
	// categories where the active is not what the product is chosen on.
	actives []string

	skinTypes []string
	concerns  []string

	decorative bool

	// Relative weight: how many distinct SKUs of this kind the chain carries.
	skuWeight float64

	// Base daily demand for a typical SKU of this kind, before popularity,
	// seasonality and the day of the week.
	baseRate float64

	// How often a customer who uses this comes back for another, in days.
	// Zero means it is not a consumable on a predictable cycle — a lipstick is
	// replaced when it is lost or finished, not on a schedule — and the repeat
	// purchase model must not pretend otherwise.
	repeatCycleDays int
}

var categories = []category{
	{
		productType: "солнцезащитный крем", texture: "крем", profile: "sun_care",
		basePrice: 95, volumes: []float64{30, 50, 60},
		shelfLifeMonths: 30, paoMonths: 12,
		actives:   []string{"Zinc Oxide", "Niacinamide"},
		skinTypes: []string{"normal", "oily", "combination", "dry", "sensitive"},
		concerns:  []string{"pigmentation", "aging"},
		skuWeight: 1.0, baseRate: 1.1, repeatCycleDays: 75,
	},
	{
		productType: "сыворотка", texture: "сыворотка", profile: "treatment",
		basePrice: 145, volumes: []float64{15, 30, 50},
		shelfLifeMonths: 24, paoMonths: 6,
		actives:   []string{"Niacinamide", "Ascorbic Acid", "Hyaluronic Acid", "Retinol", "Azelaic Acid", "Centella Asiatica"},
		skinTypes: []string{"normal", "oily", "combination", "dry", "sensitive"},
		concerns:  []string{"pigmentation", "aging", "acne", "dullness", "pores"},
		skuWeight: 2.2, baseRate: 0.9, repeatCycleDays: 60,
	},
	{
		productType: "крем для лица", texture: "крем", profile: "rich_care",
		basePrice: 120, volumes: []float64{30, 50, 75},
		shelfLifeMonths: 30, paoMonths: 12,
		actives:   []string{"Ceramide NP", "Hyaluronic Acid", "Squalane", "Panthenol", "Niacinamide"},
		skinTypes: []string{"dry", "normal", "sensitive", "combination"},
		concerns:  []string{"dehydration", "barrier", "aging", "redness"},
		skuWeight: 2.0, baseRate: 1.3, repeatCycleDays: 70,
	},
	{
		productType: "гель для умывания", texture: "гель", profile: "staple",
		basePrice: 65, volumes: []float64{100, 150, 200},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Salicylic Acid", "Panthenol", "Centella Asiatica"},
		skinTypes: []string{"oily", "combination", "normal"},
		concerns:  []string{"acne", "pores"},
		skuWeight: 1.6, baseRate: 1.8, repeatCycleDays: 55,
	},
	{
		productType: "пенка для умывания", texture: "пенка", profile: "staple",
		basePrice: 70, volumes: []float64{120, 150},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Panthenol", "Centella Asiatica"},
		skinTypes: []string{"dry", "sensitive", "normal"},
		concerns:  []string{"dehydration", "redness"},
		skuWeight: 1.1, baseRate: 1.4, repeatCycleDays: 55,
	},
	{
		productType: "тоник", texture: "тоник", profile: "staple",
		basePrice: 75, volumes: []float64{150, 200, 250},
		shelfLifeMonths: 30, paoMonths: 12,
		actives:   []string{"Niacinamide", "Glycolic Acid", "Centella Asiatica"},
		skinTypes: []string{"oily", "combination", "normal", "dry"},
		concerns:  []string{"pores", "dullness", "acne"},
		skuWeight: 1.2, baseRate: 1.0, repeatCycleDays: 65,
	},
	{
		productType: "маска для лица", texture: "маска", profile: "gifting",
		basePrice: 22, volumes: []float64{20, 25, 30},
		shelfLifeMonths: 24, paoMonths: 0,
		actives:   []string{"Hyaluronic Acid", "Niacinamide", "Centella Asiatica"},
		skinTypes: []string{"normal", "dry", "sensitive", "oily", "combination"},
		concerns:  []string{"dehydration", "dullness", "redness"},
		skuWeight: 2.4, baseRate: 2.6, repeatCycleDays: 0,
	},
	{
		productType: "патчи для глаз", texture: "патчи", profile: "gifting",
		basePrice: 110, volumes: []float64{60, 90},
		shelfLifeMonths: 24, paoMonths: 3,
		actives:   []string{"Hyaluronic Acid", "Panthenol"},
		skinTypes: []string{"normal", "dry", "combination"},
		concerns:  []string{"dehydration", "aging"},
		skuWeight: 0.8, baseRate: 0.9, repeatCycleDays: 45,
	},
	{
		productType: "крем для тела", texture: "крем", profile: "rich_care",
		basePrice: 85, volumes: []float64{200, 250, 400},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Squalane", "Panthenol", "Ceramide NP"},
		skinTypes: []string{"dry", "normal", "sensitive"},
		concerns:  []string{"dehydration", "barrier"},
		skuWeight: 1.3, baseRate: 1.2, repeatCycleDays: 80,
	},
	{
		productType: "крем для рук", texture: "крем", profile: "rich_care",
		basePrice: 38, volumes: []float64{50, 75, 100},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Panthenol", "Squalane"},
		skinTypes: []string{"dry", "normal", "sensitive"},
		concerns:  []string{"dehydration", "barrier"},
		skuWeight: 1.0, baseRate: 2.0, repeatCycleDays: 50,
	},
	{
		productType: "гель для душа", texture: "гель", profile: "staple",
		basePrice: 55, volumes: []float64{250, 400, 500},
		shelfLifeMonths: 36, paoMonths: 12,
		skinTypes: []string{"normal", "dry", "sensitive"},
		skuWeight: 1.2, baseRate: 2.2, repeatCycleDays: 45,
	},
	{
		productType: "шампунь", texture: "гель", profile: "staple",
		basePrice: 78, volumes: []float64{250, 400, 500},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Panthenol", "Niacinamide"},
		skuWeight: 1.8, baseRate: 2.4, repeatCycleDays: 50,
	},
	{
		productType: "кондиционер для волос", texture: "бальзам", profile: "staple",
		basePrice: 82, volumes: []float64{200, 250, 400},
		shelfLifeMonths: 36, paoMonths: 12,
		actives:   []string{"Panthenol", "Squalane"},
		skuWeight: 1.1, baseRate: 1.6, repeatCycleDays: 60,
	},
	{
		productType: "скраб", texture: "скраб", profile: "treatment",
		basePrice: 68, volumes: []float64{100, 150, 200},
		shelfLifeMonths: 30, paoMonths: 12,
		actives:   []string{"Glycolic Acid", "Salicylic Acid"},
		skinTypes: []string{"normal", "oily", "combination"},
		concerns:  []string{"dullness", "pores"},
		skuWeight: 0.7, baseRate: 0.7, repeatCycleDays: 90,
	},
	{
		productType: "масло для лица", texture: "масло", profile: "rich_care",
		basePrice: 155, volumes: []float64{20, 30, 50},
		shelfLifeMonths: 24, paoMonths: 6,
		actives:   []string{"Squalane"},
		skinTypes: []string{"dry", "normal"},
		concerns:  []string{"dehydration", "barrier", "aging"},
		skuWeight: 0.6, baseRate: 0.5, repeatCycleDays: 100,
	},
	{
		productType: "бальзам для губ", texture: "бальзам", profile: "rich_care",
		basePrice: 32, volumes: []float64{4, 5, 10},
		shelfLifeMonths: 30, paoMonths: 12,
		actives:   []string{"Panthenol", "Squalane"},
		skuWeight: 0.9, baseRate: 2.1, repeatCycleDays: 60,
	},
	{
		productType: "дезодорант", texture: "спрей", profile: "staple",
		basePrice: 48, volumes: []float64{50, 150, 200},
		shelfLifeMonths: 36, paoMonths: 12,
		skuWeight: 1.0, baseRate: 2.3, repeatCycleDays: 45,
	},

	// Decorative. Present so the assistant has to face the case it must refuse
	// to guess at, and so the buyer flow is exercised on products where an
	// analogue is not a matter of chemistry.
	{
		productType: "помада", texture: "помада", profile: "gifting",
		basePrice: 92, volumes: []float64{3, 4},
		shelfLifeMonths: 36, paoMonths: 18,
		decorative: true,
		skuWeight:  2.6, baseRate: 0.8, repeatCycleDays: 0,
	},
	{
		productType: "тушь для ресниц", texture: "тушь", profile: "gifting",
		basePrice: 88, volumes: []float64{8, 10, 12},
		shelfLifeMonths: 30, paoMonths: 3,
		decorative: true,
		skuWeight:  0.9, baseRate: 1.1, repeatCycleDays: 120,
	},
	{
		productType: "тональный крем", texture: "крем", profile: "gifting",
		basePrice: 135, volumes: []float64{25, 30, 35},
		shelfLifeMonths: 30, paoMonths: 12,
		decorative: true,
		skuWeight:  2.0, baseRate: 0.6, repeatCycleDays: 0,
	},
	{
		productType: "парфюмерная вода", texture: "спрей", profile: "gifting",
		basePrice: 320, volumes: []float64{30, 50, 100},
		shelfLifeMonths: 60, paoMonths: 36,
		decorative: false,
		skuWeight:  1.4, baseRate: 0.4, repeatCycleDays: 0,
	},
}

// Shade vocabularies for decorative products.
//
// Deliberately shallow. The generator can invent a shade name and the
// catalogue can store it, but neither knows what it looks like — and that is
// exactly the limit the assistant has to respect when a buyer asks for an
// analogue of one.
var (
	shadeFamilies = []string{"нюд", "розовый", "красный", "коричневый", "ягодный", "коралловый"}
	shadeSuffix   = []string{"01", "02", "03", "04", "05", "06", "07", "08"}
	finishes      = []string{"матовый", "сатиновый", "глянцевый"}

	fragranceFamilies = []string{"цитрусовые", "древесные", "цветочные", "восточные", "свежие", "фужерные"}
)

// ProductTypes is the closed vocabulary this catalogue draws from.
//
// Returned from the category table rather than written out a second time in
// SQL, because a vocabulary that exists in two places is a vocabulary that will
// disagree with itself the first time someone adds a category — and a
// product_type that is not in the table is a foreign key violation at COPY
// time, thousands of rows deep, with nothing in the message saying which one.
func ProductTypes() []string {
	out := make([]string, 0, len(categories))
	for _, c := range categories {
		out = append(out, c.productType)
	}
	return dedupe(out)
}

// GeneratedProduct is one SKU before it reaches the database.
type GeneratedProduct struct {
	ExtID  string
	Name   string
	Brand  string
	Type   string
	Domain string

	Qualifiers []string
	Texture    string
	VolumeML   float64
	UnitCount  int

	Actives   []GeneratedActive
	SkinTypes []string
	Concerns  []string

	SPF          int
	IsDecorative bool
	Shade        string
	ShadeFamily  string
	Finish       string
	Fragrance    string

	PAOMonths       int
	ShelfLifeMonths int

	RetailPrice   float64
	PurchasePrice float64

	// What a real catalogue says beyond what the generator invents. All empty
	// for a generated product; see internal/shopfeed and migration 043.
	Description  string
	Images       []string
	ImageURL     string
	Ingredients  string // the INCI list as printed
	GoodRef      string // the shop's own product id, grouping variants
	ShadeHex     string
	BrandCountry string
	OldPrice     float64 // before the shop's own discount; 0 when none

	// LaunchedOn is the first day the product exists. Zero means it has always
	// been on the shelf, which is what every generated product is; a real one
	// listed a month ago has a month of history and no more, and the simulator
	// starts its series there rather than filling two years with zeros.
	LaunchedOn time.Time

	// Structured says the structural fields — type, brand, qualifiers, domain
	// — came from the source rather than being left for the enrichment worker
	// to read off the name. The writer marks such rows as already enriched, so
	// the worker does not overwrite a shop's own product type with its guess.
	Structured bool

	// RealStock is the on-hand the source reports per shop, in shop order, or
	// nil when the source reports none. The simulation is settled to it at the
	// end so today's shelf is the real shelf; see World.SettleStock.
	RealStock []int

	// Hidden truth, used by the demand simulator and by the backtest. Never
	// written to products: the forecaster has to infer these, not read them.
	Profile         string
	BaseRate        float64
	Popularity      float64
	RepeatCycleDays int
}

type GeneratedActive struct {
	INCI    string  `json:"inci"`
	RU      string  `json:"ru"`
	Percent float64 `json:"percent,omitempty"`
}

var activeRU = map[string]string{
	"Niacinamide":       "ниацинамид",
	"Ascorbic Acid":     "витамин C",
	"Retinol":           "ретинол",
	"Salicylic Acid":    "салициловая кислота",
	"Glycolic Acid":     "гликолевая кислота",
	"Hyaluronic Acid":   "гиалуроновая кислота",
	"Centella Asiatica": "центелла",
	"Panthenol":         "пантенол",
	"Ceramide NP":       "керамиды",
	"Azelaic Acid":      "азелаиновая кислота",
	"Zinc Oxide":        "оксид цинка",
	"Squalane":          "сквалан",
}

// activeRange is the labelled concentration range, mirroring beauty_actives.
// Kept here as well so the generator never writes a percentage the database's
// own sanity check would reject.
var activeRange = map[string][2]float64{
	"Niacinamide":     {2, 12},
	"Ascorbic Acid":   {5, 20},
	"Retinol":         {0.1, 1},
	"Salicylic Acid":  {0.5, 2},
	"Glycolic Acid":   {3, 10},
	"Hyaluronic Acid": {0.1, 2},
	"Panthenol":       {1, 5},
	"Azelaic Acid":    {5, 20},
	"Zinc Oxide":      {5, 25},
}

// BuildCatalogue draws a catalogue of roughly n products.
//
// "Roughly" because SKU counts are apportioned by category weight and rounded,
// and forcing an exact total would mean truncating whichever category came
// last — which would make the smallest categories disappear at small n, and
// those are the intermittent ones the forecaster most needs to be tested on.
func BuildCatalogue(rng *rand.Rand, n int) []GeneratedProduct {
	var totalWeight float64
	for _, c := range categories {
		totalWeight += c.skuWeight
	}

	var out []GeneratedProduct
	for _, c := range categories {
		count := int(float64(n) * c.skuWeight / totalWeight)
		if count < 2 {
			count = 2
		}
		for i := 0; i < count; i++ {
			out = append(out, buildProduct(rng, c, len(out)))
		}
	}
	return out
}

func buildProduct(rng *rand.Rand, c category, seq int) GeneratedProduct {
	b := pickBrand(rng)
	volume := c.volumes[rng.IntN(len(c.volumes))]

	p := GeneratedProduct{
		ExtID: fmt.Sprintf("SKU-%05d", seq+1),
		Brand: b.name,
		Type:  c.productType,
		// The canonical slug, not the Russian word. products.domain is a machine
		// key validated by dto.NormaliseDomain, which knows only the slugs — a
		// Russian value passes ingest and then normalises to "", which means
		// "search every domain": the boundary silently stops existing.
		Domain:          "cosmetics",
		Texture:         c.texture,
		VolumeML:        volume,
		UnitCount:       1,
		SkinTypes:       c.skinTypes,
		PAOMonths:       c.paoMonths,
		ShelfLifeMonths: c.shelfLifeMonths,
		IsDecorative:    c.decorative,
		Profile:         c.profile,
		BaseRate:        c.baseRate,
		RepeatCycleDays: c.repeatCycleDays,
	}

	// Popularity is heavy-tailed: a handful of SKUs carry the chain and a long
	// tail sells a few units a month. This is what makes the catalogue a real
	// test of the forecaster — a uniform catalogue would let a single method
	// look good everywhere, and the tail is precisely where the usual ones
	// fall over.
	p.Popularity = heavyTail(rng)

	// A sheet mask is bought in fives; nobody buys one bottle of shampoo in a
	// five-pack.
	if c.productType == "маска для лица" && rng.Float64() < 0.35 {
		p.UnitCount = 5
	}

	var qualifiers []string

	switch {
	case c.decorative:
		family := shadeFamilies[rng.IntN(len(shadeFamilies))]
		p.ShadeFamily = family
		p.Shade = fmt.Sprintf("%s %s", family, shadeSuffix[rng.IntN(len(shadeSuffix))])
		p.Finish = finishes[rng.IntN(len(finishes))]
		qualifiers = append(qualifiers, family, p.Finish)

	case c.productType == "парфюмерная вода":
		p.Fragrance = fragranceFamilies[rng.IntN(len(fragranceFamilies))]
		qualifiers = append(qualifiers, p.Fragrance)

	default:
		// One or two actives, with a labelled percentage about half the time.
		// The other half is not laziness: most boxes do not state one, and a
		// system that has only ever seen labelled concentrations will answer
		// confidently about products whose labels say nothing.
		if len(c.actives) > 0 {
			k := 1
			if len(c.actives) > 2 && rng.Float64() < 0.45 {
				k = 2
			}
			perm := rng.Perm(len(c.actives))
			for i := 0; i < k; i++ {
				inci := c.actives[perm[i]]
				a := GeneratedActive{INCI: inci, RU: activeRU[inci]}
				if r, ok := activeRange[inci]; ok && rng.Float64() < 0.5 {
					a.Percent = roundTo(r[0]+rng.Float64()*(r[1]-r[0]), 1)
				}
				p.Actives = append(p.Actives, a)
				qualifiers = append(qualifiers, a.RU)
			}
		}
		p.Concerns = pickSome(rng, c.concerns, 1, 2)
		qualifiers = append(qualifiers, p.Concerns...)
	}

	if c.profile == "sun_care" {
		p.SPF = []int{30, 50}[rng.IntN(2)]
		qualifiers = append(qualifiers, fmt.Sprintf("spf%d", p.SPF))
	}

	p.Qualifiers = dedupe(qualifiers)
	p.Name = composeName(p, c, b)

	// Retail price scales with the brand tier and, weakly, with volume: a
	// 400 ml body cream is not eight times the price of a 50 ml one.
	sizeFactor := 0.6 + 0.4*(volume/c.volumes[len(c.volumes)-1])
	p.RetailPrice = roundTo(c.basePrice*b.tier.multiplier()*sizeFactor*(0.9+rng.Float64()*0.2), 0)

	// Margin varies by tier: budget lines are thin, premium ones are not.
	margin := map[priceTier]float64{
		tierBudget: 0.22, tierMass: 0.32, tierPharmacy: 0.38, tierPremium: 0.48,
	}[b.tier]
	margin += (rng.Float64() - 0.5) * 0.08
	p.PurchasePrice = roundTo(p.RetailPrice*(1-margin), 2)

	return p
}

func composeName(p GeneratedProduct, c category, b brand) string {
	var sb strings.Builder
	sb.WriteString(b.name)
	sb.WriteString(" ")
	sb.WriteString(c.productType)

	switch {
	case p.IsDecorative:
		sb.WriteString(" ")
		sb.WriteString(p.Shade)
		sb.WriteString(", ")
		sb.WriteString(p.Finish)

	case p.Fragrance != "":
		sb.WriteString(" ")
		sb.WriteString(p.Fragrance)

	default:
		for _, a := range p.Actives {
			sb.WriteString(" ")
			sb.WriteString(a.RU)
			if a.Percent > 0 {
				fmt.Fprintf(&sb, " %g%%", a.Percent)
			}
		}
		if p.SPF > 0 {
			fmt.Fprintf(&sb, " SPF %d", p.SPF)
		}
	}

	if p.UnitCount > 1 {
		fmt.Fprintf(&sb, ", %d шт", p.UnitCount)
	} else {
		fmt.Fprintf(&sb, ", %g мл", p.VolumeML)
	}

	return sb.String()
}

func pickBrand(rng *rand.Rand) brand {
	var total float64
	for _, b := range brands {
		total += b.share
	}
	r := rng.Float64() * total
	for _, b := range brands {
		r -= b.share
		if r <= 0 {
			return b
		}
	}
	return brands[len(brands)-1]
}

// heavyTail returns a popularity multiplier: mostly small, occasionally large.
//
// A log-normal draw rather than a uniform one, because catalogue demand really
// does look like this — and because a uniform catalogue would hide the case
// the forecaster is worst at.
func heavyTail(rng *rand.Rand) float64 {
	v := rng.NormFloat64()*0.9 - 0.4
	return clamp(expApprox(v), 0.05, 12)
}

func pickSome(rng *rand.Rand, from []string, minN, maxN int) []string {
	if len(from) == 0 {
		return nil
	}
	n := minN
	if maxN > minN {
		n += rng.IntN(maxN - minN + 1)
	}
	if n > len(from) {
		n = len(from)
	}
	perm := rng.Perm(len(from))
	out := make([]string, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, from[perm[i]])
	}
	return out
}

func dedupe(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := in[:0]
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
