package vision

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/retrieve"
)

// Match is what the shop can offer against one recognised item.
type Match struct {
	Item Item `json:"item"`

	// The same product, in stock here.
	Exact []Candidate `json:"exact,omitempty"`

	// Not the same product, but the same chemistry.
	//
	// Separated from Exact and never merged with it. A customer shown one list
	// of "results" cannot tell which entries are the thing they photographed
	// and which are the assistant's suggestion, and the whole value of the
	// feature is that they can.
	Analogues []Candidate `json:"analogues,omitempty"`

	// Why there is nothing, or nothing exact. A closed code plus a sentence.
	Notice     string `json:"notice,omitempty"`
	NoticeCode string `json:"notice_code,omitempty"`
}

// Candidate is a product from our catalogue, with the reason it is here.
type Candidate struct {
	ProductID int64   `json:"product_id"`
	Name      string  `json:"name"`
	Brand     string  `json:"brand"`
	Type      string  `json:"type"`
	Price     float64 `json:"price"`
	VolumeML  float64 `json:"volume_ml"`
	Available int     `json:"available"`

	// How this one answers the request: which actives it shares, at what
	// concentration, and where it differs. Written from the fields, not by a
	// model — an explanation generated after the fact can be fluent and wrong,
	// and this one is the customer's only way to judge a substitution.
	Why string `json:"why"`

	// 0..1, for ordering. Not shown to the customer: a number they cannot
	// interpret invites them to trust the ordering more than the reasons.
	Score float64 `json:"-"`
}

const (
	NoticeNotFound     = "not_found"
	NoticeShadeRefused = "shade_refused"
	NoticeFaceRefused  = "face_refused"
	NoticeUnreadable   = "unreadable"
	NoticeOnlyAnalogue = "only_analogue"

	// NoticeSamePurpose is the honest half of NoticeOnlyAnalogue: the same kind
	// of product for the same job, matched by what it is for rather than by
	// what is in it.
	//
	// It exists because the card said both things at once. Every Why line under
	// a kind-match reads "состав на вашем фото не читается, так что по составу
	// сравнить не могу", and above them the group notice claimed our products
	// carried "тот же действующий состав" — a composition we had just said we
	// could not read, matched against one we had never established. Whichever
	// half the customer believed, we had told them the other.
	NoticeSamePurpose = "same_purpose"
)

// FaceRefusalNotice answers a selfie sent in place of a description.
//
// The same refusal as the shade one, for the same reason: two faces that
// photograph identically can need opposite routines, and nothing in a picture
// says which. An honest refusal that turns into two questions gets a better
// answer than a confident guess about skin type — and the questions are
// answerable, which a photograph is not.
const FaceRefusalNotice = "по фото тип кожи надёжно не определить — освещение и камера меняют " +
	"картинку сильнее, чем сама кожа. Давайте я задам пару вопросов: какая кожа на ощупь " +
	"через пару часов после умывания и что вы сейчас используете?"

// Matcher looks recognised items up in one shop's catalogue.
//
// The label is read by a model and the catalogue was typed by people, so the
// two never agree letter for letter: «VIVIENNE SABÓ» against «Vivienne Sabo»,
// «сыворотка» against «сыворотки». The retriever supplies the brand in the
// shop's own spelling, and kinds are compared by stem rather than by string.
type Matcher struct {
	pool *pgxpool.Pool
	ret  *retrieve.Retriever
}

func NewMatcher(pool *pgxpool.Pool, ret *retrieve.Retriever) *Matcher {
	return &Matcher{pool: pool, ret: ret}
}

// shopBrand is the brand as the catalogue spells it, or what the label said
// when the shop has nothing close.
func (m *Matcher) shopBrand(ctx context.Context, sourceID int16, label string) (string, bool) {
	if strings.TrimSpace(label) == "" {
		return "", false
	}
	if m.ret != nil {
		if hit, err := m.ret.DetectBrand(ctx, sourceID, label); err == nil && hit != nil {
			return hit.Name, true
		}
	}
	return label, false
}

// MatchAll resolves every recognised item against a shop.
func (m *Matcher) MatchAll(ctx context.Context, sourceID int16, items []Item) ([]Match, error) {
	out := make([]Match, 0, len(items))
	for _, it := range items {
		res, err := m.match(ctx, sourceID, it)
		if err != nil {
			return nil, err
		}
		out = append(out, *res)
	}
	return out, nil
}

func (m *Matcher) match(ctx context.Context, sourceID int16, it Item) (*Match, error) {
	it.Shade = cleanShade(it.Shade)
	res := &Match{Item: it}

	if it.ProductType == "" && it.Brand == "" {
		res.NoticeCode = NoticeUnreadable
		res.Notice = "не удалось разобрать, что на фото"
		if it.Uncertainty != "" {
			res.Notice += ": " + it.Uncertainty
		}
		return res, nil
	}

	exact, err := m.findExact(ctx, sourceID, it)
	if err != nil {
		return nil, err
	}
	res.Exact = exact

	// Decorative products get an honest refusal rather than a suggestion.
	//
	// This is the one place the feature is most tempting to over-deliver. A
	// customer photographs a lipstick, we have four lipsticks of that brand,
	// and offering them reads as helpful — right up until one arrives and is
	// the wrong undertone. Two lipsticks with identical text descriptions can
	// be a whole undertone apart, and nothing in a text catalogue can say
	// which. So: exact shade or nothing, and say plainly which.
	if it.Shade != "" && len(exact) == 0 {
		res.NoticeCode = NoticeShadeRefused
		res.Notice = fmt.Sprintf(
			"такого оттенка (%s) у нас нет. Подбирать оттенок по описанию не берусь — "+
				"два похожих по названию тона могут по-разному лечь. Могу показать всю линейку %s, "+
				"чтобы вы выбрали сами", it.Shade, orDefault(it.Brand, "этого типа"))
		return res, nil
	}

	// byActive says what the candidates below were matched on, and it is the
	// only thing that entitles us to the words "тот же действующий состав". A
	// photograph that showed no readable active gives us nothing to match a
	// composition against, so the notice has to claim the weaker, true thing.
	analogues, byActive, err := m.findAnalogues(ctx, sourceID, it, exact)
	if err != nil {
		return nil, err
	}
	res.Analogues = analogues

	switch {
	case len(exact) > 0:
		// Nothing to explain; the thing they photographed is on the shelf.
	case len(analogues) > 0 && byActive:
		res.NoticeCode = NoticeOnlyAnalogue
		res.Notice = "именно этого средства у нас нет, но есть с тем же действующим составом"
	case len(analogues) > 0:
		res.NoticeCode = NoticeSamePurpose
		res.Notice = "именно этого средства у нас нет, но есть похожие по назначению — " +
			"состав вашего средства по фото не читается, поэтому по составу не сравниваю"
	case readsActives(it):
		res.NoticeCode = NoticeNotFound
		res.Notice = "ничего похожего по составу не нашлось"
	default:
		res.NoticeCode = NoticeNotFound
		res.Notice = "ничего похожего по назначению не нашлось"
	}

	return res, nil
}

// readsActives reports whether the photograph gave us an active to match on.
//
// The whole difference between the two composition notices, and the reason it
// is a function rather than a len() at the call site: an Actives slice full of
// blank names is the same as no actives at all, and the matcher's own query
// drops those before it looks anything up.
func readsActives(it Item) bool {
	for _, a := range it.Actives {
		if strings.TrimSpace(a.Name) != "" {
			return true
		}
	}
	return false
}

// findExact looks for the same product: same brand, same kind, and the same
// line when the label named one.
//
// "Comparable" rather than "equal" throughout. A 30 ml and a 50 ml of the
// same serum are the same product to a customer holding a photograph; so
// are «сыворотка» and «сыворотки», and so are «VIVIENNE SABÓ» and «Vivienne
// Sabo». Refusing any of those on spelling would be pedantry, and the
// pedantry was live: the shop's own retinol serum was answered with
// «ничего похожего не нашлось». The difference in volume is stated in Why.
//
// The brand's rows of the right kind are read and then scored here rather
// than in SQL, because the score is made of things SQL is bad at: which of
// the label's actives the row carries, by INCI or by the Russian word in
// its name, and how many of the label's distinctive words the name shares
// in either script.
func (m *Matcher) findExact(ctx context.Context, sourceID int16, it Item) ([]Candidate, error) {
	if it.Brand == "" {
		return nil, nil
	}
	brand, known := m.shopBrand(ctx, sourceID, it.Brand)
	if !known {
		return nil, nil
	}

	wanted, err := m.wantedActives(ctx, it)
	if err != nil {
		return nil, err
	}
	label := labelWords(it, brand)

	rows, err := m.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       p.price, COALESCE(p.volume_ml, 0), p.stock::int,
		       COALESCE(p.shade, ''), COALESCE(p.actives::text, '[]')
		  FROM products p
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND lower(COALESCE(p.brand,'')) = lower($2)
		   AND ($3 = '' OR left(lower(split_part(COALESCE(p.product_type,''), ' ', 1)), 5) = $3
		                 OR position($3 in lower(p.name)) > 0)
		   AND ($4 = '' OR lower(COALESCE(p.shade,'')) = lower($4))
		 ORDER BY p.stock > 0 DESC, abs(COALESCE(p.volume_ml,0) - $5)
		 LIMIT 80`,
		sourceID, brand, kindStem(it.ProductType), it.Shade, it.VolumeML)
	if err != nil {
		return nil, fmt.Errorf("find exact: %w", err)
	}
	defer rows.Close()

	type scored struct {
		c     Candidate
		score float64
	}
	var all []scored
	for rows.Next() {
		var c Candidate
		var shade, actives string
		if err := rows.Scan(&c.ProductID, &c.Name, &c.Brand, &c.Type,
			&c.Price, &c.VolumeML, &c.Available, &shade, &actives); err != nil {
			return nil, err
		}
		shared := sharedActives(wanted, actives, c.Name)
		line, distinctive := lineScore(label, c.Name)

		// The same brand and kind is the same product only when nothing on
		// the label distinguishes the line. When the label named actives or
		// a line, the rows that carry neither are the brand's other
		// products: they belong under «похожее», not under «это оно».
		switch {
		case len(wanted) > 0 && shared == 0 && line < 0.5:
			continue
		case len(wanted) == 0 && distinctive && line < 0.34:
			continue
		}
		switch {
		case c.Available == 0:
			c.Why = "это оно, но сейчас нет в наличии"
		case it.VolumeML > 0 && c.VolumeML > 0 && !closeEnough(c.VolumeML, it.VolumeML):
			c.Why = fmt.Sprintf("то же средство, но объём %g мл вместо %g", c.VolumeML, it.VolumeML)
		default:
			c.Why = "это оно, есть в наличии"
		}
		c.Score = float64(shared) + line
		all = append(all, scored{c: c, score: c.Score})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, nil
	}

	// Only the rows as good as the best one: the retinol serum, not the
	// retinol serum and the brand's four other serums.
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].score != all[j].score {
			return all[i].score > all[j].score
		}
		return all[i].c.Available > all[j].c.Available
	})
	best := all[0].score
	var out []Candidate
	for _, s := range all {
		if s.score < best-0.35 || len(out) == 5 {
			break
		}
		out = append(out, s.c)
	}
	return out, nil
}

// wantedActive is one active the label named, with every name the shop
// knows it by.
type wantedActive struct {
	asRead string
	inci   string
	ru     string
	names  []string
}

func (m *Matcher) wantedActives(ctx context.Context, it Item) ([]wantedActive, error) {
	var out []wantedActive
	for _, a := range it.Actives {
		n := strings.TrimSpace(strings.ToLower(a.Name))
		if n == "" {
			continue
		}
		w := wantedActive{asRead: n, names: []string{n}}
		var aliases []string
		err := m.pool.QueryRow(ctx, `
			SELECT inci, lower(name_ru), COALESCE(aliases, '{}')
			  FROM beauty_actives
			 WHERE lower(name_ru) = $1 OR lower(inci) = $1
			    OR $1 = ANY (SELECT lower(x) FROM unnest(aliases) x)
			 LIMIT 1`, n).Scan(&w.inci, &w.ru, &aliases)
		if err == nil {
			w.names = append(w.names, strings.ToLower(w.inci), w.ru)
			for _, al := range aliases {
				w.names = append(w.names, strings.ToLower(al))
			}
		}
		out = append(out, w)
	}
	return out, nil
}

// sharedActives counts the label's actives this row carries: by INCI or
// Russian name in its actives, or by the Russian word written into its name
// («с ниацинамидом и цинком» carries both, enriched or not).
func sharedActives(wanted []wantedActive, activesJSON, name string) int {
	type entry struct {
		Ru   string `json:"ru"`
		Inci string `json:"inci"`
	}
	var entries []entry
	_ = json.Unmarshal([]byte(activesJSON), &entries)
	lname := strings.ToLower(name)

	n := 0
	for _, w := range wanted {
		found := false
		for _, e := range entries {
			if (w.inci != "" && strings.EqualFold(e.Inci, w.inci)) ||
				(w.ru != "" && strings.EqualFold(e.Ru, w.ru)) {
				found = true
				break
			}
		}
		if !found {
			for _, alias := range w.names {
				// The stem of the Russian word: «ниацинамид» inside
				// «ниацинамидом», «цинк» inside «цинком».
				if r := []rune(alias); len(r) >= 4 && strings.Contains(lname, string(r[:max(4, len(r)-2)])) {
					found = true
					break
				}
			}
		}
		if found {
			n++
		}
	}
	return n
}

// labelWords is what on the label distinguishes the line: the words of four
// letters or more that are neither the brand nor the words every label has.
func labelWords(it Item, brand string) []string {
	skip := map[string]bool{}
	for _, w := range strings.Fields(retrieve.Normalize(brand)) {
		skip[w] = true
	}
	for _, w := range strings.Fields(retrieve.Normalize(it.Brand)) {
		skip[w] = true
	}
	for _, w := range strings.Fields(retrieve.Normalize(it.ProductType)) {
		skip[w] = true
	}
	for _, w := range []string{
		"paris", "treatment", "serum", "cream", "gel", "lotion", "face", "skin", "care",
		"сыворотка", "крем", "гель", "лосьон", "лица", "кожи", "уход", "для", "with", "and",
	} {
		skip[w] = true
	}
	var out []string
	for _, w := range strings.Fields(retrieve.Normalize(it.RawLabel)) {
		w = strings.Trim(w, ".-',")
		if len([]rune(w)) < 4 || skip[w] {
			continue
		}
		out = append(out, w)
	}
	return out
}

// lineScore is the share of the label's distinctive words the name carries,
// compared in both scripts. The second value says whether there were any
// distinctive words to compare.
func lineScore(label []string, name string) (float64, bool) {
	if len(label) == 0 {
		return 0, false
	}
	var words []string
	for _, w := range strings.Fields(retrieve.Normalize(name)) {
		w = strings.Trim(w, ".-',")
		if len([]rune(w)) < 3 {
			continue
		}
		words = append(words, w, retrieve.Translit(w))
	}
	hit := 0
	for _, lw := range label {
		forms := []string{lw, retrieve.Translit(lw)}
		found := false
		for _, f := range forms {
			for _, nw := range words {
				if wordAlike(f, nw) {
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if found {
			hit++
		}
	}
	return float64(hit) / float64(len(label)), true
}

// wordAlike is a loose equality for one word: equal, one a prefix of the
// other past four letters (a case ending), or within two edits.
func wordAlike(a, b string) bool {
	if a == b {
		return true
	}
	ra, rb := []rune(a), []rune(b)
	if len(ra) >= 4 && len(rb) >= 4 {
		n := min(len(ra), len(rb))
		if n >= 5 && string(ra[:n-1]) == string(rb[:n-1]) {
			return true
		}
	}
	if len(ra) < 5 || len(rb) < 5 {
		return false
	}
	return editDistance(ra, rb) <= 2
}

func editDistance(a, b []rune) int {
	prev := make([]int, len(b)+1)
	cur := make([]int, len(b)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(a); i++ {
		cur[0] = i
		for j := 1; j <= len(b); j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(b)]
}

// findAnalogues looks for the same chemistry under a different name.
//
// This is the query the whole beauty schema was built for. An analogue is not
// "something in the same category" — that would put a rich night cream against
// a gel moisturiser and call it a substitute. It is the same *kind* of product
// carrying the same *active* at a comparable concentration, which is a claim
// the label supports and the customer can check.
//
// Ranking puts overlap first and price second: cheaper is good, but a cheaper
// product missing the active they came for is not an analogue at all.
//
// The second return says which of the two happened: true when every candidate
// shares a named active with the photograph, false when the fallback matched
// them by kind alone. The caller needs it to word the notice honestly, and it
// cannot be recovered from the rows — a kind-match and an active-match look the
// same by the time they are Candidates.
func (m *Matcher) findAnalogues(ctx context.Context, sourceID int16, it Item, exclude []Candidate) ([]Candidate, bool, error) {
	if it.ProductType == "" {
		return nil, false, nil
	}

	wanted := make([]string, 0, len(it.Actives))
	for _, a := range it.Actives {
		if n := strings.TrimSpace(strings.ToLower(a.Name)); n != "" {
			wanted = append(wanted, n)
		}
	}

	excluded := make([]int64, 0, len(exclude))
	for _, c := range exclude {
		excluded = append(excluded, c.ProductID)
	}

	// Matching on the Russian alias and the INCI name at once: the model reads
	// whichever the box printed, and the catalogue stores both.
	rows, err := m.pool.Query(ctx, `
		WITH wanted AS (
		    SELECT DISTINCT a.inci, lower(a.name_ru) AS ru
		      FROM beauty_actives a
		     WHERE EXISTS (
		         SELECT 1 FROM unnest($3::text[]) w
		          WHERE lower(a.name_ru) = w
		             OR lower(a.inci) = w
		             OR w = ANY (SELECT lower(x) FROM unnest(a.aliases) x)
		     )
		)
		SELECT p.id, p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       p.price, COALESCE(p.volume_ml, 0), p.stock::int,
		       COALESCE(
		           (SELECT array_agg(DISTINCT el->>'ru')
		              FROM jsonb_array_elements(p.actives) el
		              JOIN wanted w ON w.inci = el->>'inci' OR w.ru = lower(el->>'ru')),
		           ARRAY(SELECT w.ru FROM wanted w WHERE w.ru <> '' AND position(w.ru in lower(p.name)) > 0)
		       ) AS shared
		  FROM products p
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND left(lower(split_part(COALESCE(p.product_type,''), ' ', 1)), 5) = $2
		   AND p.is_decorative = false
		   AND NOT (p.id = ANY($4::bigint[]))
		   AND p.stock > 0
		   AND (
		       EXISTS (
		           SELECT 1
		             FROM jsonb_array_elements(p.actives) el
		             JOIN wanted w ON w.inci = el->>'inci' OR w.ru = lower(el->>'ru')
		       )
		       -- The active written into the name by the shop, when the
		       -- enrichment has not read the product yet.
		       OR EXISTS (
		           SELECT 1 FROM wanted w
		            WHERE w.ru <> '' AND position(w.ru in lower(p.name)) > 0
		       )
		   )
		 ORDER BY
		   -- The whole kind before the stem alone: «крем для лица» for a
		   -- face cream, and only then the brand's hand creams.
		   lower(COALESCE(p.product_type, '')) = lower($5) DESC,
		   (SELECT count(*) FROM jsonb_array_elements(p.actives) el
		      JOIN wanted w ON w.inci = el->>'inci' OR w.ru = lower(el->>'ru')) DESC,
		   p.price
		 LIMIT 6`,
		sourceID, kindStem(it.ProductType), wanted, excluded, strings.TrimSpace(it.ProductType))
	if err != nil {
		return nil, false, fmt.Errorf("find analogues: %w", err)
	}
	defer rows.Close()

	var out []Candidate
	for rows.Next() {
		var c Candidate
		var shared []string
		if err := rows.Scan(&c.ProductID, &c.Name, &c.Brand, &c.Type,
			&c.Price, &c.VolumeML, &c.Available, &shared); err != nil {
			return nil, false, err
		}

		c.Why = explainAnalogue(shared, c, it)
		out = append(out, c)
	}

	if err := rows.Err(); err != nil {
		return nil, false, err
	}

	// No actives on the label is common and is not a dead end: a cleanser is
	// still a cleanser. Fall back to the same kind at a similar size, and say
	// plainly that the match is by kind rather than by composition.
	if len(out) == 0 && len(wanted) == 0 {
		byKind, err := m.findByKind(ctx, sourceID, it, excluded)
		return byKind, false, err
	}

	return out, true, nil
}

func (m *Matcher) findByKind(ctx context.Context, sourceID int16, it Item, excluded []int64) ([]Candidate, error) {
	rows, err := m.pool.Query(ctx, `
		SELECT p.id, p.name, COALESCE(p.brand,''), COALESCE(p.product_type,''),
		       p.price, COALESCE(p.volume_ml, 0), p.stock::int
		  FROM products p
		 WHERE p.source = $1
		   AND p.deleted_at IS NULL
		   AND left(lower(split_part(COALESCE(p.product_type,''), ' ', 1)), 5) = $2
		   AND p.is_decorative = false
		   AND NOT (p.id = ANY($3::bigint[]))
		   AND p.stock > 0
		 ORDER BY abs(COALESCE(p.volume_ml,0) - $4), p.price
		 LIMIT 4`,
		sourceID, kindStem(it.ProductType), excluded, it.VolumeML)
	if err != nil {
		return nil, fmt.Errorf("find by kind: %w", err)
	}
	defer rows.Close()

	var out []Candidate
	for rows.Next() {
		var c Candidate
		if err := rows.Scan(&c.ProductID, &c.Name, &c.Brand, &c.Type,
			&c.Price, &c.VolumeML, &c.Available); err != nil {
			return nil, err
		}
		c.Why = "то же назначение; состав на вашем фото не читается, так что по составу сравнить не могу"
		out = append(out, c)
	}
	return out, rows.Err()
}

func explainAnalogue(shared []string, c Candidate, it Item) string {
	var b strings.Builder

	if len(shared) > 0 {
		b.WriteString("тот же активный состав: ")
		b.WriteString(strings.Join(shared, ", "))
	} else {
		b.WriteString("то же назначение")
	}

	if it.VolumeML > 0 && c.VolumeML > 0 && !closeEnough(c.VolumeML, it.VolumeML) {
		fmt.Fprintf(&b, "; объём %g мл вместо %g", c.VolumeML, it.VolumeML)
	}

	// The concentration caveat, stated whenever the photograph did not show
	// one. Silence here would let a customer assume the analogue matches a
	// strength that was never established.
	hadPercent := false
	for _, a := range it.Actives {
		if a.Percent > 0 {
			hadPercent = true
			break
		}
	}
	if !hadPercent && len(shared) > 0 {
		b.WriteString("; на вашем фото концентрация не указана, поэтому сравниваю только по составу")
	}

	return b.String()
}

// cleanShade drops the values a model writes when there is no shade: a
// zero, a dash, a «нет». Left in, «0» filtered every row of the brand out
// and turned a serum into a refused lipstick.
func cleanShade(shade string) string {
	s := strings.ToLower(strings.TrimSpace(shade))
	switch s {
	case "", "0", "-", "—", "none", "null", "n/a", "нет", "не указан", "не указано", "без оттенка":
		return ""
	}
	return strings.TrimSpace(shade)
}

// kindStem is the first five letters of the first word of a kind: what
// survives Russian number and case endings. «сыворотка», «сыворотки» and
// «сыворотка для лица» all stem to «сывор».
func kindStem(kind string) string {
	w := strings.Fields(retrieve.Normalize(kind))
	if len(w) == 0 {
		return ""
	}
	r := []rune(w[0])
	if len(r) > 5 {
		r = r[:5]
	}
	return string(r)
}

func closeEnough(a, b float64) bool {
	if a <= 0 || b <= 0 {
		return true
	}
	r := a / b
	return r > 0.8 && r < 1.25
}

func orDefault(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
