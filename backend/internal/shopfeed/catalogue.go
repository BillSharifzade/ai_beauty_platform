package shopfeed

import (
	"fmt"
	"math"
	"math/rand/v2"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"beauty-ai/internal/synth"
)

// Why the real catalogue goes through the simulator.
//
// The shop publishes its goods and not its trading. Every product, its price,
// its stock in each store, the date it was listed and how many it has ever
// sold — all of that is on the API. Receipts are not, nor is the stock of any
// past day, nor what expired on the shelf. Three of the four things this system
// does — forecasting, procurement, repeat-purchase prediction — read those.
//
// So the goods are real and the history is fitted to them. cmd/synth already
// simulates a chain's trading from a catalogue of GeneratedProduct values; this
// file builds those values out of the pulled items instead of out of a random
// number generator. What it cannot read off the shop it declares, per product,
// from the same kind of evidence a buyer would use: the seasonal profile from
// the category, the repeat cycle from the kind of thing it is, the demand rate
// from the one number the shop does publish — units sold to date, over the
// time it has been listed.
//
// The mapping is deterministic in the data and in the seed. Two runs over the
// same files produce the same world, which is what lets the load be repeated
// after every change to the simulation without the goods drifting under it.

// Active is one recognised ingredient: its INCI name and the Russian name a
// buyer knows it by. Read from beauty_actives by the caller so the shop's
// vocabulary and the consultant's are the same list.
type Active struct {
	INCI string
	RU   string
}

// Options tune the mapping without changing the data.
type Options struct {
	// Actives are matched against each item's composition.
	Actives []Active

	// DemandScale multiplies every base rate. One is the calibration read off
	// number_of_sales; the flag exists because that count is the shop's
	// online sales only, and a chain sells more across three tills than one
	// site does.
	DemandScale float64

	// From is the start of the simulated history. A product listed before it
	// starts trading on day one; one listed after it starts on its own date.
	From time.Time

	// Calibration, when present, replaces the lifetime-count demand rate
	// with the shop's own monthly export. See Calibration.
	Calibration *Calibration
}

// Calibration shapes demand by what the shop's export says each product
// sold online in a month (real_sku_sales, loaded by cmd/realsales).
//
// A listed product gets the base rate that makes its expected online units
// over that month equal the real count, through the same seasonal, weekday
// and trend factors the simulation applies. A product the export does not
// list sold nothing online that month — which is not the same as never
// selling — and keeps a share of its lifetime-based rate.
type Calibration struct {
	Month time.Time
	Units map[string]float64 // ext_id → units sold online in Month
	// UnmatchedShare scales the lifetime-based rate of an unlisted product.
	UnmatchedShare float64
}

func (c *Calibration) rate(p synth.GeneratedProduct, fallback float64, shops []synth.Shop) float64 {
	u, ok := c.Units[p.ExtID]
	if !ok {
		return fallback * c.UnmatchedShare
	}
	for _, s := range shops {
		if !s.Online {
			continue
		}
		if f := synth.ExpectedMonthUnits(p, s, c.Month); f > 0 {
			return u / f
		}
	}
	return fallback * c.UnmatchedShare
}

// Catalogue builds the simulator's products out of a pulled catalogue.
//
// Shops are needed for the stock: each product remembers its real on-hand per
// shop, in the order the shops are given, so the simulation can be settled to
// the shelf as it actually stands today.
func Catalogue(rng *rand.Rand, d *Dump, shops []synth.Shop, opt Options) []synth.GeneratedProduct {
	if opt.DemandScale <= 0 {
		opt.DemandScale = 1
	}

	// How many variants share a name, so a shade is appended only when there
	// is something to tell apart. Keyed by the name rather than by good_id,
	// because this shop gives every shade its own good: eleven thousand items
	// and eleven thousand goods, and the id groups nothing. Thirty rows all
	// called «ESTRADE adele superstay стойкий тинт для губ» differ only in
	// their swatch, and a card that shows thirty identical names is a card
	// nobody can choose from.
	variants := make(map[string]int, len(d.Items))
	for _, it := range d.Items {
		variants[strings.ToLower(cleanName(it.Name))]++
	}

	// Site launch, for products with no listing date: the earliest date any
	// item carries. Reading it off the data rather than guessing a year.
	launch := time.Time{}
	for _, it := range d.Items {
		if t := it.Added(); !t.IsZero() && (launch.IsZero() || t.Before(launch)) {
			launch = t
		}
	}
	if launch.IsZero() {
		launch = opt.From
	}

	scaleSum := 0.0
	for _, s := range shops {
		scaleSum += s.Scale
	}
	if scaleSum <= 0 {
		scaleSum = 1
	}

	// The kinds, counted first. The shop's product_type is typed by hand and
	// it shows: «каранаш», «конислер», «сыоротка», a brand's country filed as
	// a type. Nine hundred and forty-five kinds came out of it, six hundred
	// of them naming one or two products, and a vocabulary is not a list of
	// typos. A kind fewer than three products share is replaced by the
	// product's leaf category — «Тональный крем», «Сыворотки для лица» — which
	// is the shop's curated tree and has none of these.
	kinds := make(map[string]int, 1024)
	for _, it := range d.Items {
		kinds[deriveType(it.ProductType, it.Appointment, leafOf(it))]++
	}
	const rareKind = 3

	out := make([]synth.GeneratedProduct, 0, len(d.Items))
	for _, it := range d.Items {
		name := cleanName(it.Name)
		if name == "" {
			continue
		}

		root := it.Categories.Root()
		rootName := ""
		if root != nil {
			rootName = root.Name
		}
		leaf := leafOf(it)

		kind := deriveType(it.ProductType, it.Appointment, leaf)
		if kinds[kind] < rareKind && leaf != "" {
			kind = strings.ToLower(cleanName(leaf))
		}
		decorative := isDecorative(it.Categories)

		p := synth.GeneratedProduct{
			ExtID:        strconv.FormatInt(it.ID, 10),
			GoodRef:      strconv.FormatInt(it.GoodID, 10),
			Type:         kind,
			Domain:       domainOf(rootName),
			Texture:      strings.ToLower(strings.TrimSpace(it.Texture)),
			UnitCount:    1,
			IsDecorative: decorative,
			Description:  strings.TrimSpace(it.Description),
			Images:       it.Images,
			Structured:   true,
		}
		if len(it.Images) > 0 {
			p.ImageURL = it.Images[0]
		}
		if it.Brand != nil {
			p.Brand = strings.TrimSpace(it.Brand.Name)
			p.BrandCountry = strings.TrimSpace(it.Brand.Country)
		}

		// A shade is a shade only on something chosen by shade. On everything
		// else the same field holds the size.
		if decorative && it.Color != nil && !looksLikeSize(it.Color.Name) {
			p.Shade = strings.TrimSpace(it.Color.Name)
			p.ShadeHex = strings.ToLower(strings.TrimSpace(it.Color.Hex))
			p.ShadeFamily = shadeFamily(p.ShadeHex, leaf)
			if variants[strings.ToLower(name)] > 1 && p.Shade != "" &&
				!strings.Contains(strings.ToLower(name), strings.ToLower(p.Shade)) {
				name += ", " + p.Shade
			}
		}
		p.VolumeML = volumeOf(it)

		// A size is what tells apart the rest of the repeated names: «NIVEA
		// creme крем универсальный» is three goods at 30, 75 and 250 ml, and
		// three identical lines at three prices read as a shop that cannot
		// make up its mind. Appended only when the name repeats and does not
		// already say the size, the way the shade is.
		if !decorative && variants[strings.ToLower(name)] > 1 && p.VolumeML > 0 &&
			!mentionsVolume(name, p.VolumeML) {
			name += ", " + strconv.FormatFloat(p.VolumeML, 'f', -1, 64) + " мл"
		}
		p.Name = name

		p.UnitCount = unitCountOf(it)

		if it.Finish != nil {
			p.Finish = strings.ToLower(strings.TrimSpace(*it.Finish))
		}
		p.SPF = spfOf(it)
		p.SkinTypes = skinTypesOf(it.Skin)
		p.Concerns = concernsOf(it)
		p.Actives, p.Ingredients = activesOf(it.Composition, opt.Actives)

		if isPerfume(rootName, kind) {
			p.Fragrance = fragranceOf(name + " " + it.Description)
		}

		p.Qualifiers = qualifiersOf(p)

		p.RetailPrice = money(it.Price)
		if old := money(it.OldPrice); old > p.RetailPrice {
			p.OldPrice = old
		}
		if p.RetailPrice <= 0 {
			continue // unpriced is unsellable, and the simulator divides by it
		}
		p.PurchasePrice = purchasePrice(rng, p.RetailPrice, rootName)

		// The declared truth, per product. See the file comment.
		p.Profile = profileOf(rootName, kind, leaf, p)
		p.PAOMonths, p.ShelfLifeMonths = lifeOf(rootName, kind, p.Profile)
		p.RepeatCycleDays = repeatCycleOf(rootName, kind)

		listed := it.Added()
		if listed.IsZero() {
			listed = launch
		}
		p.LaunchedOn = listed.UTC().Truncate(24 * time.Hour)

		p.BaseRate = baseRate(it, listed, scaleSum) * opt.DemandScale
		p.Popularity = 1 // the real count already carries the tail
		if opt.Calibration != nil {
			p.BaseRate = opt.Calibration.rate(p, p.BaseRate, shops)
		}

		// Stock as the shop reports it, per store, in shop order. The online
		// shop sells out of all three, so it sees the total.
		p.RealStock = realStock(it, shops)

		out = append(out, p)
	}

	// Deterministic order: the id the shop assigned, so the same files produce
	// the same product index — which the simulation's regulars and the
	// writer's ids are both keyed on.
	sort.SliceStable(out, func(a, b int) bool {
		ia, _ := strconv.ParseInt(out[a].ExtID, 10, 64)
		ib, _ := strconv.ParseInt(out[b].ExtID, 10, 64)
		return ia < ib
	})
	return out
}

// cleanName tidies what the shop typed: trailing spaces, doubled spaces, the
// odd newline inside a name.
func cleanName(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// leafOf is the category the item sits in, from the detail's chain when it
// carries one and from the list's flat name otherwise.
func leafOf(it Item) string {
	if it.Categories != nil && it.Categories.Name != "" {
		return it.Categories.Name
	}
	return it.CategoryName
}

// deriveType turns the shop's coarse type and its target into the kind of
// thing this system files products under.
//
// The shop says «Крем» and separately «Лицо»; our vocabulary says «крем для
// лица», the way a price tag does, and the planner matches queries against
// exactly that. A type that is already specific — «тональный крем»,
// «шампунь» — is kept as it is; only the generic heads get the target
// appended, and only when the target is a part of the body.
func deriveType(productType, appointment, leaf string) string {
	kind := strings.ToLower(cleanName(productType))
	if kind == "" {
		kind = strings.ToLower(cleanName(leaf))
	}
	if kind == "" {
		return ""
	}

	target := targetGenitive[strings.ToLower(cleanName(appointment))]
	if target == "" || !genericHeads[kind] || strings.Contains(kind, " для ") {
		return kind
	}
	return kind + " для " + target
}

// genericHeads are the types that mean nothing without knowing what for.
var genericHeads = map[string]bool{
	"крем": true, "гель": true, "маска": true, "масло": true, "скраб": true,
	"бальзам": true, "тоник": true, "пенка": true, "мыло": true, "спрей": true,
	"лосьон": true, "молочко": true, "сыворотка": true, "эмульсия": true,
	"пилинг": true, "патчи": true, "мист": true, "флюид": true, "эссенция": true,
	"пудра": true, "карандаш": true, "тинт": true, "блеск": true, "лак": true,
	"салфетки": true, "щётка": true, "щетка": true, "расчёска": true, "расческа": true,
}

// targetGenitive is the shop's «назначение» in the case the type needs it.
var targetGenitive = map[string]string{
	"лицо": "лица", "тело": "тела", "руки": "рук", "ноги": "ног", "волосы": "волос",
	"губы": "губ", "глаза": "глаз", "брови": "бровей", "ногти": "ногтей",
	"кожа": "", "полость рта": "полости рта", "зубы": "зубов", "ресницы": "ресниц",
	"шея": "шеи", "кожа головы": "кожи головы", "интимная гигиена": "интимной гигиены",
}

// domainOf maps the shop's top-level department to the slug products.domain
// holds. Everything a cosmetics shop sells is cosmetics to the planner except
// the two departments it also happens to stock.
func domainOf(root string) string {
	switch strings.ToLower(root) {
	case "товары для дома":
		return "household"
	case "техника":
		return "other"
	default:
		return "cosmetics"
	}
}

// isDecorative is whether this is chosen by matching it to a face — the whole
// «Макияж» department, minus the tools in it.
func isDecorative(c *Category) bool {
	if c == nil {
		return false
	}
	root := c.Root()
	if root == nil || root.Name != "Макияж" {
		return false
	}
	for n := c; n != nil; n = n.Parents {
		if n.Name == "Кисти и спонжи" {
			return false
		}
	}
	return true
}

var sizeRe = regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(мл|ml|л|l|г|гр|g|кг|kg)\b`)

// mentionsVolume reports whether the name already prints this size, in any
// of the ways the shop writes one: «250 мл», «250мл», «250ml».
func mentionsVolume(name string, ml float64) bool {
	n := strings.ToLower(name)
	v := strconv.FormatFloat(ml, 'f', -1, 64)
	for _, suffix := range []string{" мл", "мл", " ml", "ml", " г", "г", " g", "g"} {
		if strings.Contains(n, v+suffix) {
			return true
		}
	}
	return false
}

// looksLikeSize is whether a variant name is a pack size rather than a shade.
func looksLikeSize(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" {
		return true
	}
	return sizeRe.MatchString(s) && len(sizeRe.ReplaceAllString(s, "")) < 4
}

// volumeOf reads the size: the declared field when it is set, otherwise the
// variant name, otherwise the product name. Millilitres and grams share the
// column, as they do in the synthetic catalogue — a lipstick is 4 g and a
// shampoo 400 ml, and nobody converts between them.
func volumeOf(it Item) float64 {
	if it.Volume > 0 {
		return it.Volume
	}
	for _, text := range []string{colorName(it), it.Quantity, it.Name} {
		m := sizeRe.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		v, err := strconv.ParseFloat(strings.ReplaceAll(m[1], ",", "."), 64)
		if err != nil || v <= 0 {
			continue
		}
		switch strings.ToLower(m[2]) {
		case "л", "l", "кг", "kg":
			v *= 1000
		}
		return v
	}
	return 0
}

func colorName(it Item) string {
	if it.Color == nil {
		return ""
	}
	return it.Color.Name
}

var packRe = regexp.MustCompile(`(?i)(\d{1,3})\s*(шт|pcs|pc|штук)\b`)

func unitCountOf(it Item) int {
	for _, text := range []string{it.Quantity, colorName(it), it.Name} {
		if m := packRe.FindStringSubmatch(text); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 1 && n <= 200 {
				return n
			}
		}
	}
	return 1
}

var (
	spfRe         = regexp.MustCompile(`(?i)spf\s*[-:]?\s*(\d{1,3})`)
	leadingNumber = regexp.MustCompile(`(?i)^\s*(?:spf)?\s*(\d{1,3})\s*\+?\s*$`)
)

// spfOf reads the factor the way the shop writes it — «50+», «Spf 20+»,
// «15» — and falls back to the name, where «SPF 30» is often the only place it
// is stated.
func spfOf(it Item) int {
	if m := leadingNumber.FindStringSubmatch(it.SPF); m != nil {
		if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 100 {
			return n
		}
	}
	for _, text := range []string{it.SPF, it.Name} {
		if m := spfRe.FindStringSubmatch(text); m != nil {
			if n, err := strconv.Atoi(m[1]); err == nil && n > 0 && n <= 100 {
				return n
			}
		}
	}
	return 0
}

// skinTypesOf reads «Для сухой и чувствительной» into the codes
// products.skin_types holds. «Для всех типов» is every code, because the
// candidate ranking prefers a product tagged for the buyer's type, and one
// made for everyone should rank as made for them.
func skinTypesOf(skin *string) []string {
	if skin == nil {
		return nil
	}
	s := strings.ToLower(*skin)
	if strings.Contains(s, "всех") || strings.Contains(s, "любо") {
		return []string{"dry", "oily", "combination", "normal", "sensitive"}
	}
	var out []string
	add := func(code string) {
		for _, have := range out {
			if have == code {
				return
			}
		}
		out = append(out, code)
	}
	if strings.Contains(s, "сух") {
		add("dry")
	}
	if strings.Contains(s, "жирн") || strings.Contains(s, "проблемн") {
		add("oily")
	}
	if strings.Contains(s, "комбин") || strings.Contains(s, "смешан") {
		add("combination")
	}
	if strings.Contains(s, "норм") {
		add("normal")
	}
	if strings.Contains(s, "чувств") {
		add("sensitive")
	}
	return out
}

// concernWords are the shop's own words for what a product is for, mapped to
// the codes in skin_concerns. Matched against the declared effect first and
// the description second, and capped, because a paragraph that mentions
// everything is a product for nothing in particular.
var concernWords = []struct {
	code  string
	words []string
}{
	{"acne", []string{"акне", "прыщ", "высыпан", "воспален", "проблемн"}},
	{"pigmentation", []string{"пигмент", "пятн", "постакне", "выравнива", "неровн"}},
	{"aging", []string{"морщин", "возраст", "anti-age", "антивозраст", "лифтинг", "упруг", "коллаген", "ретинол"}},
	{"dehydration", []string{"обезвож", "увлажн", "стянут", "шелуш", "гиалурон"}},
	{"redness", []string{"покрасн", "раздраж", "купероз", "успока", "чувствит"}},
	{"pores", []string{"поры", "пор ", "чёрн", "черн", "себу", "матир"}},
	{"dullness", []string{"сиян", "тускл", "тон лица", "витамин c", "витамин с"}},
	{"barrier", []string{"барьер", "восстан", "керамид", "пантенол"}},
}

func concernsOf(it Item) []string {
	haystacks := []string{
		strings.ToLower(it.Effect),
		strings.ToLower(firstRunes(it.Description, 400)),
	}
	var out []string
	for _, h := range haystacks {
		for _, c := range concernWords {
			if len(out) >= 3 {
				return out
			}
			if containsAny(h, c.words) && !contains(out, c.code) {
				out = append(out, c.code)
			}
		}
	}
	return out
}

// activesOf reads the recognised actives out of an INCI list, and hands the
// list back trimmed for products.ingredients.
//
// Percentages are never invented: the box rarely states one and the field
// prints as a fact. An active is recognised when its INCI name appears as a
// whole entry of the list, so «Sodium Hyaluronate» does not become
// «Hyaluronic Acid» by containing half of it.
func activesOf(composition string, known []Active) ([]synth.GeneratedActive, string) {
	inci := strings.TrimSpace(composition)
	if inci == "" {
		return nil, ""
	}

	entries := map[string]bool{}
	for _, part := range strings.FieldsFunc(inci, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		part = strings.ToLower(strings.TrimSpace(part))
		// «Aqua (Water)» — both spellings are the entry.
		part = strings.NewReplacer("(", " ", ")", " ", "*", "").Replace(part)
		for _, w := range strings.Split(part, "  ") {
			if w = strings.TrimSpace(w); w != "" {
				entries[w] = true
			}
		}
		entries[part] = true
	}

	var out []synth.GeneratedActive
	for _, a := range known {
		key := strings.ToLower(strings.TrimSpace(a.INCI))
		if key == "" {
			continue
		}
		if entries[key] {
			out = append(out, synth.GeneratedActive{INCI: a.INCI, RU: a.RU})
		}
	}
	return out, inci
}

func isPerfume(root, kind string) bool {
	if strings.EqualFold(root, "Парфюмерия") {
		return true
	}
	return containsAny(kind, []string{"парфюм", "духи", "туалетная вода", "одеколон"})
}

// fragranceOf guesses a family from the words a perfume is described with. A
// guess only where a word says so; nothing is assigned to a bottle that just
// says «аромат».
func fragranceOf(text string) string {
	t := strings.ToLower(text)
	switch {
	case containsAny(t, []string{"цитрус", "лимон", "бергамот", "грейпфрут", "апельсин", "мандарин"}):
		return "цитрусовые"
	case containsAny(t, []string{"свеж", "аква", "морск", "водян", "озон", "прохлад"}):
		return "свежие"
	case containsAny(t, []string{"древес", "сандал", "уд ", "ветивер", "кедр", "пачул"}):
		return "древесные"
	case containsAny(t, []string{"восточ", "ориент", "амбр", "ваниль", "пряны", "мускус", "сладк"}):
		return "восточные"
	case containsAny(t, []string{"цветоч", "роза", "жасмин", "пион", "ирис", "фиалк", "пудров"}):
		return "цветочные"
	case containsAny(t, []string{"фужер", "лаванд", "папоротник", "зелён", "зелен"}):
		return "фужерные"
	}
	return ""
}

// qualifiersOf are the words that separate this product from its neighbours
// of the same type, for the canonical sentence the embedding is built from.
func qualifiersOf(p synth.GeneratedProduct) []string {
	var q []string
	add := func(s string) {
		s = strings.ToLower(strings.TrimSpace(s))
		if s != "" && !contains(q, s) {
			q = append(q, s)
		}
	}
	add(p.Finish)
	add(p.Texture)
	add(p.ShadeFamily)
	add(p.Fragrance)
	for _, a := range p.Actives {
		add(a.RU)
	}
	for _, c := range p.Concerns {
		add(concernRU[c])
	}
	if p.SPF > 0 {
		add(fmt.Sprintf("spf%d", p.SPF))
	}
	return q
}

var concernRU = map[string]string{
	"acne": "высыпания", "pigmentation": "пигментация", "aging": "возрастные изменения",
	"dehydration": "обезвоженность", "redness": "покраснения", "pores": "расширенные поры",
	"dullness": "тусклость", "barrier": "нарушенный барьер",
}

// shadeFamily names the colour of a swatch the way a shelf label does.
//
// Foundations are sorted by depth and everything else by hue, because that is
// how the two are chosen: a foundation is matched to the skin's lightness and
// a lipstick to the outfit.
func shadeFamily(hex, leaf string) string {
	r, g, b, ok := parseHex(hex)
	if !ok {
		return ""
	}
	h, s, l := hsl(r, g, b)

	if containsAny(strings.ToLower(leaf), []string{"тональ", "консилер", "корректор", "пудр", "bb", "cc", "основа"}) {
		switch {
		case l > 0.72:
			return "светлый"
		case l > 0.5:
			return "средний"
		default:
			return "тёмный"
		}
	}

	switch {
	case s < 0.12 && l > 0.85:
		return "белый"
	case s < 0.12 && l < 0.18:
		return "чёрный"
	case s < 0.18:
		return "нюд"
	case h < 12 || h >= 345:
		return "красный"
	case h < 40:
		if l < 0.45 {
			return "коричневый"
		}
		return "коралловый"
	case h < 70:
		return "золотой"
	case h < 170:
		return "зелёный"
	case h < 260:
		return "синий"
	case h < 300:
		return "фиолетовый"
	case h < 330:
		return "ягодный"
	default:
		return "розовый"
	}
}

func parseHex(hex string) (r, g, b float64, ok bool) {
	hex = strings.TrimPrefix(strings.TrimSpace(hex), "#")
	if len(hex) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(hex, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return float64(v>>16&0xff) / 255, float64(v>>8&0xff) / 255, float64(v&0xff) / 255, true
}

func hsl(r, g, b float64) (h, s, l float64) {
	max := math.Max(r, math.Max(g, b))
	min := math.Min(r, math.Min(g, b))
	l = (max + min) / 2
	if max == min {
		return 0, 0, l
	}
	d := max - min
	if l > 0.5 {
		s = d / (2 - max - min)
	} else {
		s = d / (max + min)
	}
	switch max {
	case r:
		h = (g - b) / d
		if g < b {
			h += 6
		}
	case g:
		h = (b-r)/d + 2
	default:
		h = (r-g)/d + 4
	}
	return h * 60, s, l
}

func money(s string) float64 {
	v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
	if err != nil || v < 0 {
		return 0
	}
	return v
}

// purchasePrice is what the shop paid, which the shop does not publish.
// Declared by department at the margins a cosmetics retailer in the region
// actually runs, with a little noise so no two products sit on the same
// percentage.
func purchasePrice(rng *rand.Rand, retail float64, root string) float64 {
	margin := 0.36
	switch strings.ToLower(root) {
	case "парфюмерия":
		margin = 0.42
	case "макияж":
		margin = 0.44
	case "уход":
		margin = 0.38
	case "волосы":
		margin = 0.34
	case "аксессуары":
		margin = 0.45
	case "для детей":
		margin = 0.28
	case "товары для дома":
		margin = 0.24
	case "техника":
		margin = 0.20
	}
	margin += (rng.Float64() - 0.5) * 0.08
	return math.Round(retail*(1-margin)*100) / 100
}

// profileOf is the seasonal curve a product follows. Declared from the same
// evidence a buyer would use — what it is and what department it sits in —
// and named with the profiles the forecaster is scored against.
func profileOf(root, kind, leaf string, p synth.GeneratedProduct) string {
	k := strings.ToLower(kind + " " + leaf)
	switch {
	case p.SPF > 0 || containsAny(k, []string{"солнцезащ", "после загара", "автозагар"}):
		return "sun_care"
	case contains(p.Concerns, "acne") || containsAny(k, []string{"акне", "проблемн"}):
		return "acne_care"
	case containsAny(k, []string{"сыворотк", "пилинг", "кислот", "ретинол", "ампул", "эссенц", "скраб", "патчи"}):
		return "treatment"
	case containsAny(k, []string{"крем для тела", "крем для рук", "крем для ног", "бальзам для губ", "масло для тела", "баттер", "крем для лица"}):
		return "rich_care"
	}
	switch strings.ToLower(root) {
	case "парфюмерия", "макияж", "техника":
		return "gifting"
	}
	if p.IsDecorative {
		return "gifting"
	}
	return "staple"
}

// lifeOf is the period after opening and the shelf life, in months, by what
// the thing is. The synthetic catalogue declared these per category; here they
// are declared per kind, at the values printed on the boxes of those kinds.
func lifeOf(root, kind, profile string) (pao, shelf int) {
	k := strings.ToLower(kind)
	switch {
	case containsAny(k, []string{"парфюм", "духи", "туалетная вода", "одеколон"}):
		return 36, 60
	case containsAny(k, []string{"тушь", "подводк"}):
		return 6, 24
	case containsAny(k, []string{"маска", "патчи"}):
		return 0, 24
	case containsAny(k, []string{"сыворотк", "ампул", "витамин"}):
		return 6, 24
	case containsAny(k, []string{"солнцезащ"}):
		return 12, 30
	}
	switch strings.ToLower(root) {
	case "макияж":
		return 12, 30
	case "техника", "аксессуары":
		return 0, 120
	case "товары для дома":
		return 0, 36
	}
	return 12, 30
}

// repeatCycleOf is how often somebody who uses this comes back for it, in
// days, or zero for the things nobody re-buys on a cycle.
func repeatCycleOf(root, kind string) int {
	k := strings.ToLower(kind)
	switch {
	case containsAny(k, []string{"шампунь", "гель для душа", "дезодорант", "зубная паста", "мыло", "кондиционер", "бальзам для волос"}):
		return 45
	case containsAny(k, []string{"гель для умывания", "пенка", "мицелляр", "тоник", "ватн", "салфетк"}):
		return 55
	case containsAny(k, []string{"крем для лица", "сыворотк", "эмульс", "флюид", "эссенц"}):
		return 60
	case containsAny(k, []string{"крем для тела", "крем для рук", "крем для ног", "масло для тела", "лосьон", "молочко"}):
		return 75
	case containsAny(k, []string{"подгузник", "трусики", "пелён"}):
		return 30
	case containsAny(k, []string{"солнцезащ"}):
		return 90
	}
	switch strings.ToLower(root) {
	case "товары для дома":
		return 40
	case "для детей":
		return 45
	case "макияж", "парфюмерия", "техника", "аксессуары":
		return 0
	}
	return 70
}

// baseRate is the expected units a day in a shop of scale one, before the
// seasonal profile — read off the only demand figure the shop publishes.
//
// number_of_sales is lifetime units, so it is spread over the days the item
// has been listed; a product listed last month with ten sales is selling
// faster than one listed two years ago with fifty. Then divided across the
// shops by their scale, because the count is the chain's and the rate is one
// store's. A product with no sales at all still gets a floor: a series that
// is never anything but zero teaches the forecaster nothing, and a shelf that
// carries the item is presumably selling the odd one.
func baseRate(it Item, listed time.Time, scaleSum float64) float64 {
	days := math.Max(time.Since(listed).Hours()/24, 45)
	units := float64(it.NumberOfSales)
	if units < 0.5 {
		units = 0.5
	}
	perDay := units / days

	// The count is web sales. A chain's tills together sell several times
	// what its site does; four is the ratio for a shop that opened its site
	// last and still does most of its trade in person.
	perDay *= 4

	return perDay / scaleSum
}

// realStock is the shop's on-hand per store, in the order the shops are
// listed. The online shop is served from all three, so it sees the total.
func realStock(it Item, shops []synth.Shop) []int {
	out := make([]int, len(shops))
	for i, s := range shops {
		switch s.Code {
		case CodeShop1:
			out[i] = max(it.Shop1, 0)
		case CodeShop2:
			out[i] = max(it.Shop2, 0)
		case CodeShop3:
			out[i] = max(it.Shop3, 0)
		case CodeOnline:
			out[i] = max(it.Amount, 0)
		}
	}
	return out
}

func firstRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

func contains(list []string, s string) bool {
	for _, have := range list {
		if have == s {
			return true
		}
	}
	return false
}
