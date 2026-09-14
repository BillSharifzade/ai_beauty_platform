package profile

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"
	"go.uber.org/zap"

	"beauty-ai/internal/llm"
)

// Reading the shop's rows into cards.
//
// Same shape as the structural pass in service/enrich.go and the same
// guarantees: safe to call at any time, reads only what has no card or whose
// source text changed, and a batch that fails leaves what was written.
// Different in what it reads — the description and the INCI list, not the
// name alone — and in what it produces: a card with a closed vocabulary.

// Batch is how many goods one model call reads. Descriptions run to five
// hundred characters, so this is a quarter of the structural pass's forty.
const Batch = 10

// Version is the vocabulary the cards are written in. It is stored beside
// the model's name, and a card of another version is pending: a card
// written before the hair and body steps existed says «none» about a
// shampoo, and the shelf would answer «шампунь» from nothing.
const Version = "v2"

const prompt = `Ты составляешь карточки товаров магазина косметики для ассистента-консультанта.
Тебе дают пронумерованный список товаров: название, бренд, вид по каталогу магазина, описание и состав (если есть).
Для каждого верни карточку по правилам ниже. В index — номер товара из списка (нумерация с 1), в name — его название ДОСЛОВНО, как в списке: по названию карточка привязывается к товару, и карточка с чужим названием будет отброшена.

ГЛАВНОЕ ПРАВИЛО: ничего не выдумывай. Что не следует из названия, описания или состава — оставь пустым или значением по умолчанию. Пустое поле лучше угаданного: по этим карточкам консультант будет советовать людям, что нанести на кожу.

domain — часть ассортимента: skincare (уход за лицом), bodycare (тело, руки, ноги), haircare (волосы), makeup (декоративная), fragrance (парфюм), hygiene (гигиена: зубные пасты, прокладки, дезодоранты), kids (детское), home (для дома), tools (кисти, спонжи, расчёски, инструменты), other.

area — куда наносят: face, eyes, lips, neck, body, hands, feet, hair, scalp, nails, oral, intimate, home, any.

kind — что это за вещь, по-русски, в единственном числе и именительном падеже, без марки и БЕЗ области («для лица» — это area, не kind). Примеры: «гель для умывания», «пенка для умывания», «мусс для умывания», «гидрофильное масло», «мицеллярная вода», «тоник», «тонер», «лосьон», «мист», «эссенция», «сыворотка», «ампула», «эмульсия», «концентрат», «крем», «гель-крем», «флюид», «масло», «бальзам», «маска», «тканевая маска», «пилинг», «скраб», «пады», «патчи», «солнцезащитный крем», «солнцезащитный стик», «тональный крем», «bb-крем», «cc-крем», «консилер», «пудра», «румяна», «помада», «блеск», «тинт», «тушь», «тени», «карандаш», «шампунь», «кондиционер», «маска для волос», «сыворотка для волос», «гель для душа», «лосьон», «дезодорант», «парфюмерная вода», «туалетная вода», «духи», «зубная паста», «кисть», «спонж», «набор». Список — подсказка: если вещь другая, назови её так же коротко и обычным словом.

step — роль в уходе, ровно одно из:
  лицо:
  cleanse — умывание и очищение: гели, пенки, муссы, гидрофильные масла и бальзамы, мицеллярная вода;
  tone — тоники, тонеры, лосьоны, мисты для лица;
  exfoliate — пилинги, скрабы для лица, кислотные пады, энзимные пудры;
  treat — сыворотки, эссенции, ампулы, эмульсии, концентраты для лица;
  moisturise — кремы, гель-кремы, флюиды, масла для лица;
  eyes — кремы и патчи для глаз, сыворотки и масла для ресниц и бровей;
  lips — бальзамы, масла, скрабы для губ;
  mask — маски для лица, включая тканевые и ночные;
  protect — средства с SPF для лица без декоративного тона;
  волосы:
  hair_wash — шампуни, в том числе сухие;
  hair_condition — кондиционеры, бальзамы, ополаскиватели для волос;
  hair_mask — маски для волос;
  hair_treat — несмываемый уход: сыворотки, масла, флюиды, кремы, спреи для волос, термозащита;
  hair_style — укладка: лаки, гели, воски, муссы, пасты;
  тело:
  body_wash — гели для душа, мыло, пенки для душа;
  body_care — кремы, лосьоны, молочко, масла, баттеры, скрабы, мисты для тела;
  hands — кремы и мыло для рук;
  feet — кремы и скрабы для ног и стоп;
  макияж (is_decorative = true):
  makeup_base — праймеры и базы под макияж;
  makeup_face — тональные кремы, консилеры, корректоры, пудры, BB/CC-кремы, кушоны;
  makeup_cheeks — румяна, бронзеры, хайлайтеры, скульпторы;
  makeup_brows — карандаши, гели, тени, помады для бровей;
  makeup_eyes — тени, подводки, карандаши для глаз, тушь;
  makeup_lips — помады, блески, тинты, карандаши для губ;
  makeup_fix — фиксаторы макияжа;
  none — всё остальное: парфюм, гигиена (дезодоранты, зубные пасты, прокладки), краски для волос и окислители, инструменты, для дома. Тональный крем с SPF — это makeup_face.

skin_types — ТОЛЬКО если средство адресовано именно этим типам кожи: «для жирной и комбинированной», «для сухой и чувствительной». Значения: oily, dry, combination, normal, sensitive. «Для всех типов кожи» или не сказано — пустой список. НЕ перечисляй все пять. Для волос и тела — пустой список.

concerns — что средство решает, по описанию, из списка. Лицо: pores (поры), blackheads (чёрные точки), acne (высыпания), oiliness (жирный блеск, матирование), dehydration (обезвоженность), dryness (сухость, шелушение), redness (покраснения, раздражение), sensitivity (чувствительность, реактивность), aging (морщины, упругость), pigmentation (пигментация, выравнивание тона), dullness (тусклость, сияние), barrier (нарушенный барьер, восстановление), dark_circles, puffiness. Волосы: dandruff (перхоть), hair_loss (выпадение), damaged_hair (повреждённые, ломкие), frizz (пушистость), oily_scalp (жирные корни, быстро пачкаются), dry_hair (сухие волосы), colored_hair (окрашенные), volume (объём). Тело: dryness, cellulite, rough_skin (огрубевшая кожа), sensitivity. Только то, что сказано; до пяти.

actives — ключевые действующие компоненты, названные в описании или в составе: inci — стандартное INCI-название по-английски (Niacinamide, Salicylic Acid, Glycolic Acid, Lactic Acid, Retinol, Hyaluronic Acid, Centella Asiatica, Panthenol, Ceramide NP, Ascorbic Acid, Azelaic Acid, Squalane, Zinc Oxide, Tea Tree Oil, Aloe Vera, Peptides, Collagen, Snail Secretion Filtrate, Green Tea, Allantoin, Urea, Glycerin — если он заявлен как ключевой), ru — русское имя. Не более шести. Составная вода и отдушка — не активы.

texture — gel, foam, cream, lotion, milk, oil, balm, water, mist, serum, powder, stick, sheet, other.
spf — число, 0 если нет.
usage_time — evening для ретинола и заметных кислот, morning для SPF, иначе any.
strong — true, если содержит ретинол/ретиноиды, AHA/BHA/PHA-кислоты в рабочей концентрации или бензоила пероксид: то, с чем начинают не каждый день.
is_decorative — true для декоративной косметики: тональные, пудры, помады, тени, тушь, консилеры, тонирующие BB/CC-кремы.
for_whom — any, women, men, kids, baby.

claims — до пяти коротких обещаний из описания, по-русски, глаголом или коротким словосочетанием: «матирует», «сужает поры», «успокаивает покраснения», «не сушит», «без отдушек». Без маркетинга и превосходных степеней.

summary — одна-две фразы по-русски, до 220 знаков, как сказал бы консультант: что это, для какой кожи и задачи, ключевые компоненты, чем хорошо. Без «идеально», «невероятно», «уникальный». Марку и объём не повторяй. Если описания нет — одна фраза по названию.

confidence — от 0 до 1: насколько исходный текст позволил заполнить карточку. 0.3 — только по названию, 0.6 — короткое описание, 0.9 — подробное описание с составом.`

type modelCard struct {
	Index        int      `json:"index"`
	Name         string   `json:"name"`
	Domain       string   `json:"domain"`
	Area         string   `json:"area"`
	Kind         string   `json:"kind"`
	Step         string   `json:"step"`
	SkinTypes    []string `json:"skin_types"`
	Concerns     []string `json:"concerns"`
	Actives      []Active `json:"actives"`
	Texture      string   `json:"texture"`
	SPF          int      `json:"spf"`
	UsageTime    string   `json:"usage_time"`
	Strong       bool     `json:"strong"`
	IsDecorative bool     `json:"is_decorative"`
	ForWhom      string   `json:"for_whom"`
	Claims       []string `json:"claims"`
	Summary      string   `json:"summary"`
	Confidence   float64  `json:"confidence"`
}

func schema() any {
	enum := func(values []string) map[string]any {
		return map[string]any{"type": "string", "enum": values}
	}
	list := func(values []string) map[string]any {
		return map[string]any{"type": "array", "items": enum(values)}
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"items": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":      map[string]any{"type": "integer"},
						"name":       map[string]any{"type": "string"},
						"domain":     enum(Domains),
						"area":       enum(Areas),
						"kind":       map[string]any{"type": "string"},
						"step":       enum(Steps),
						"skin_types": list(SkinTypes),
						"concerns":   list(Concerns),
						"actives": map[string]any{
							"type": "array",
							"items": map[string]any{
								"type": "object",
								"properties": map[string]any{
									"inci": map[string]any{"type": "string"},
									"ru":   map[string]any{"type": "string"},
								},
								"required":             []string{"inci", "ru"},
								"additionalProperties": false,
							},
						},
						"texture":       enum(Textures),
						"spf":           map[string]any{"type": "integer"},
						"usage_time":    enum(UsageTimes),
						"strong":        map[string]any{"type": "boolean"},
						"is_decorative": map[string]any{"type": "boolean"},
						"for_whom":      enum(ForWhom),
						"claims":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
						"summary":       map[string]any{"type": "string"},
						"confidence":    map[string]any{"type": "number"},
					},
					"required": []string{
						"index", "name", "domain", "area", "kind", "step", "skin_types", "concerns",
						"actives", "texture", "spf", "usage_time", "strong", "is_decorative",
						"for_whom", "claims", "summary", "confidence",
					},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"items"},
		"additionalProperties": false,
	}
}

// Raw is one good as the shop describes it.
type Raw struct {
	ExtID       string
	Name        string
	Brand       string
	ProductType string
	Description string
	Ingredients string
	VolumeML    float64
	Hash        string
}

// Filter narrows a pass.
type Filter struct {
	// Source restricts to goods listed in this shop; 0 is every shop.
	Source int16
	// InStock restricts to goods with stock in the chosen shop(s).
	InStock bool
	// Types are ILIKE patterns over the shop's product_type; empty is all.
	Types []string
	// ExtIDs restricts to these goods exactly.
	ExtIDs []string
	// Force re-reads goods that already have a current card.
	Force bool
	Limit int
}

// FaceTypes are the shop kinds a face routine is built from — the filter a
// first pass uses, so the chat can be tested before the whole catalogue is
// read.
var FaceTypes = []string{
	"%умыван%", "%лица%", "%лицо%", "тонер%", "тоник%", "сыворот%", "эссенц%",
	"ампул%", "эмульс%", "крем", "крем-гель%", "гель-крем%", "флюид%", "гель",
	"пенк%", "мусс%", "мицелл%", "гидрофиль%", "spf%", "солнцезащит%", "санскрин%",
	"пилинг%", "скраб%", "маск%", "тканев%", "патч%", "бальзам для губ%",
	"масло для губ%", "скраб для губ%", "уход за кожей%", "мист%", "лосьон для лица%",
	"эмульсия%", "bb%", "бб%", "cc%", "сс%", "тональн%", "консилер%",
}

type Profiler struct {
	pool  *pgxpool.Pool
	light *llm.Client
	log   *zap.Logger

	// Workers is how many batches are read at once.
	Workers int

	// siblings maps a source hash to every ext_id that shares it, for the
	// pass in progress: one read, a card for each.
	siblings map[string][]string
}

func New(pool *pgxpool.Pool, light *llm.Client, log *zap.Logger) *Profiler {
	if log == nil {
		log = zap.NewNop()
	}
	return &Profiler{pool: pool, light: light, log: log, Workers: 4}
}

// Pending lists the goods a pass would read.
func (p *Profiler) Pending(ctx context.Context, f Filter) ([]Raw, error) {
	limit := f.Limit
	if limit <= 0 {
		limit = 1_000_000
	}
	types := f.Types
	if types == nil {
		types = []string{}
	}
	ext := f.ExtIDs
	if ext == nil {
		ext = []string{}
	}
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT ON (p.ext_id)
		       p.ext_id, p.name, coalesce(p.brand, ''), coalesce(p.product_type, ''),
		       coalesce(p.description, ''), coalesce(p.ingredients, ''),
		       coalesce(p.volume_ml, 0)::float8,
		       md5(p.name || '|' || coalesce(p.product_type, '') || '|' ||
		           coalesce(p.description, '') || '|' || coalesce(p.ingredients, ''))
		  FROM products p
		  LEFT JOIN product_profiles f ON f.ext_id = p.ext_id
		 WHERE p.deleted_at IS NULL
		   AND ($1::smallint = 0 OR p.source = $1)
		   AND (NOT $2::bool OR p.stock > 0)
		   AND (cardinality($3::text[]) = 0
		        OR EXISTS (SELECT 1 FROM unnest($3::text[]) k WHERE p.product_type ILIKE k))
		   AND (cardinality($4::text[]) = 0 OR p.ext_id = ANY($4::text[]))
		   AND ($5::bool OR f.ext_id IS NULL
		        OR f.model NOT LIKE '%/' || $7
		        OR f.source_hash <> md5(p.name || '|' || coalesce(p.product_type, '') || '|' ||
		                                coalesce(p.description, '') || '|' || coalesce(p.ingredients, '')))
		 ORDER BY p.ext_id, p.stock DESC
		 LIMIT $6`, f.Source, f.InStock, types, ext, f.Force, limit, Version)
	if err != nil {
		return nil, fmt.Errorf("pending profiles: %w", err)
	}
	defer rows.Close()
	var out []Raw
	for rows.Next() {
		var r Raw
		if err := rows.Scan(&r.ExtID, &r.Name, &r.Brand, &r.ProductType, &r.Description,
			&r.Ingredients, &r.VolumeML, &r.Hash); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Stats is what a pass did.
type Stats struct {
	Read     int
	Written  int
	Embedded int
	Failed   int
	Took     time.Duration
}

// Run reads every pending good and writes its card. Progress is called after
// each batch with the running totals; it may be nil.
func (p *Profiler) Run(ctx context.Context, f Filter, progress func(Stats)) (Stats, error) {
	start := time.Now()
	var stats Stats
	if !p.light.Enabled() {
		return stats, fmt.Errorf("light model is not configured")
	}

	pending, err := p.Pending(ctx, f)
	if err != nil {
		return stats, err
	}
	stats.Read = len(pending)

	// The same text is read once. A good the shop listed twice — the same
	// name, kind, description and composition under two ext_ids — gets one
	// model call and two cards; the second row is the first row's card
	// with its own key.
	siblings := make(map[string][]string, len(pending))
	unique := pending[:0]
	for _, r := range pending {
		if _, seen := siblings[r.Hash]; !seen {
			unique = append(unique, r)
		}
		siblings[r.Hash] = append(siblings[r.Hash], r.ExtID)
	}
	pending = unique
	p.siblings = siblings

	batches := make(chan []Raw)
	var mu sync.Mutex
	var wg sync.WaitGroup
	workers := p.Workers
	if workers <= 0 {
		workers = 1
	}
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for batch := range batches {
				written, embedded, err := p.readBatch(ctx, batch)
				mu.Lock()
				stats.Written += written
				stats.Embedded += embedded
				if err != nil {
					stats.Failed += len(batch)
					p.log.Warn("profile batch failed", zap.Int("size", len(batch)), zap.Error(err))
				}
				stats.Took = time.Since(start)
				snapshot := stats
				mu.Unlock()
				if progress != nil {
					progress(snapshot)
				}
			}
		}()
	}

	for i := 0; i < len(pending); i += Batch {
		end := min(i+Batch, len(pending))
		select {
		case batches <- pending[i:end]:
		case <-ctx.Done():
			close(batches)
			wg.Wait()
			return stats, ctx.Err()
		}
	}
	close(batches)
	wg.Wait()
	stats.Took = time.Since(start)
	return stats, nil
}

func (p *Profiler) readBatch(ctx context.Context, batch []Raw) (int, int, error) {
	var reply struct {
		Items []modelCard `json:"items"`
	}
	err := p.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: prompt},
		{Role: llm.RoleUser, Content: describe(batch)},
	}, "product_cards", schema(), &reply)
	if err != nil {
		return 0, 0, fmt.Errorf("read the batch: %w", err)
	}

	cards := make([]Card, 0, len(reply.Items))
	raws := make([]Raw, 0, len(reply.Items))
	for _, it := range reply.Items {
		// The card is tied to its product by the name the model echoed, and
		// only by that. Tied by the index alone, a batch the model numbered
		// from one instead of zero handed every product its neighbour's card:
		// a cleansing oil read as a powder, a lip balm as a sculptor. A card
		// whose name matches nothing in the batch is dropped, whatever its
		// index says; the good is read again on the next pass.
		at := matchByName(batch, it.Name, it.Index)
		if at < 0 {
			p.log.Warn("card names no product of its batch",
				zap.String("name", it.Name), zap.Int("index", it.Index))
			continue
		}
		raw := batch[at]
		card := Card{
			ExtID: raw.ExtID, Domain: it.Domain, Area: it.Area, Kind: it.Kind, Step: it.Step,
			SkinTypes: it.SkinTypes, Concerns: it.Concerns, Actives: it.Actives,
			Texture: it.Texture, SPF: it.SPF, UsageTime: it.UsageTime, Strong: it.Strong,
			IsDecorative: it.IsDecorative, ForWhom: it.ForWhom, Claims: it.Claims,
			Summary: it.Summary, Confidence: it.Confidence,
		}
		card.Clean()
		Reconcile(&card, raw.Name, raw.ProductType)
		Ground(&card, raw)
		cards = append(cards, card)
		raws = append(raws, raw)
	}

	// A second opinion on the cards that contradict themselves, asked as a
	// narrow question. See verify.
	verified := map[int]bool{}
	for _, i := range p.verify(ctx, cards, raws) {
		verified[i] = true
	}

	// The vector first, so a card is written with it or without it in one
	// statement rather than in two writes that can be interrupted between.
	texts := make([]string, len(cards))
	for i, c := range cards {
		texts[i] = c.Text()
	}
	vectors, embErr := p.light.Embed(ctx, texts)
	if embErr != nil {
		p.log.Warn("failed to embed a batch of cards", zap.Error(embErr))
		vectors = nil
	}

	written, embedded := 0, 0
	for i, c := range cards {
		var vec any
		if vectors != nil && i < len(vectors) {
			v := pgvector.NewVector(vectors[i])
			vec = v
		}
		keys := p.siblings[raws[i].Hash]
		if len(keys) == 0 {
			keys = []string{c.ExtID}
		}
		for _, key := range keys {
			c.ExtID = key
			if err := p.write(ctx, c, texts[i], raws[i].Hash, vec, verified[i]); err != nil {
				return written, embedded, err
			}
			written++
			if vec != nil {
				embedded++
			}
		}
	}
	return written, embedded, nil
}

func (p *Profiler) write(ctx context.Context, c Card, text, hash string, vec any, verified bool) error {
	actives, err := json.Marshal(c.Actives)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO product_profiles
		    (ext_id, domain, area, kind, step, skin_types, concerns, actives, texture, spf,
		     usage_time, strong, is_decorative, for_whom, claims, summary, card_text,
		     embedding, confidence, source_hash, model, profiled_at, verified)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17,
		        $18, $19, $20, $21, now(), $22)
		ON CONFLICT (ext_id) DO UPDATE SET
		    domain = EXCLUDED.domain, area = EXCLUDED.area, kind = EXCLUDED.kind,
		    step = EXCLUDED.step, skin_types = EXCLUDED.skin_types, concerns = EXCLUDED.concerns,
		    actives = EXCLUDED.actives, texture = EXCLUDED.texture, spf = EXCLUDED.spf,
		    usage_time = EXCLUDED.usage_time, strong = EXCLUDED.strong,
		    is_decorative = EXCLUDED.is_decorative, for_whom = EXCLUDED.for_whom,
		    claims = EXCLUDED.claims, summary = EXCLUDED.summary, card_text = EXCLUDED.card_text,
		    embedding = COALESCE(EXCLUDED.embedding, product_profiles.embedding),
		    confidence = EXCLUDED.confidence, source_hash = EXCLUDED.source_hash,
		    model = EXCLUDED.model, profiled_at = now(), verified = EXCLUDED.verified`,
		c.ExtID, c.Domain, c.Area, c.Kind, c.Step, nonNil(c.SkinTypes), nonNil(c.Concerns),
		actives, c.Texture, c.SPF, c.UsageTime, c.Strong, c.IsDecorative, c.ForWhom,
		nonNil(c.Claims), c.Summary, text, vec, c.Confidence, hash, p.light.Model()+"/"+Version,
		verified)
	if err != nil {
		return fmt.Errorf("write card %s: %w", c.ExtID, err)
	}
	return nil
}

// matchByName finds the product a card is about: by its name exactly, then
// loosely, then — only when the name is the batch's own and the index agrees
// — by the index. Returns -1 for a card about nothing in the batch.
func matchByName(batch []Raw, name string, index int) int {
	want := normName(name)
	if want == "" {
		return -1
	}
	for i, r := range batch {
		if normName(r.Name) == want {
			return i
		}
	}
	// Loose: the model trimmed a volume or a trailing word.
	for i, r := range batch {
		have := normName(r.Name)
		if len(want) >= 12 && (strings.HasPrefix(have, want) || strings.HasPrefix(want, have)) {
			return i
		}
	}
	// Looser: most of the words, and no other row as close. The model
	// reorders a brand and a name or drops a stray character now and then;
	// thirty goods of eleven thousand stayed unread for that.
	best, second, at := 0.0, 0.0, -1
	for i, r := range batch {
		s := wordOverlap(want, normName(r.Name))
		if s > best {
			best, second, at = s, best, i
		} else if s > second {
			second = s
		}
	}
	if best >= 0.6 && best > second {
		return at
	}
	return -1
}

// wordOverlap is the share of the shorter name's words found in the other.
func wordOverlap(a, b string) float64 {
	wa, wb := strings.Fields(a), strings.Fields(b)
	if len(wa) == 0 || len(wb) == 0 {
		return 0
	}
	if len(wa) > len(wb) {
		wa, wb = wb, wa
	}
	set := make(map[string]bool, len(wb))
	for _, w := range wb {
		set[w] = true
	}
	hit := 0
	for _, w := range wa {
		if set[w] {
			hit++
		}
	}
	return float64(hit) / float64(len(wa))
}

func normName(s string) string {
	s = strings.ToLower(strings.Join(strings.Fields(s), " "))
	return strings.Trim(s, " .-–—")
}

// describe renders a batch for the model: everything the shop says, nothing
// it does not. Numbered from one: it is how people number lists, and a
// model asked to count from zero counted from one in some batches anyway.
func describe(batch []Raw) string {
	var b strings.Builder
	for i, r := range batch {
		fmt.Fprintf(&b, "%d. %s", i+1, r.Name)
		if r.Brand != "" {
			fmt.Fprintf(&b, "\n   Бренд: %s", r.Brand)
		}
		if r.ProductType != "" {
			fmt.Fprintf(&b, "\n   Вид по каталогу: %s", r.ProductType)
		}
		if r.VolumeML > 0 {
			fmt.Fprintf(&b, "\n   Объём: %.0f мл", r.VolumeML)
		}
		if d := strings.TrimSpace(r.Description); d != "" {
			fmt.Fprintf(&b, "\n   Описание: %s", clip(d, 1200))
		}
		if ing := strings.TrimSpace(r.Ingredients); ing != "" {
			fmt.Fprintf(&b, "\n   Состав: %s", clip(ing, 700))
		}
		b.WriteString("\n\n")
	}
	return b.String()
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func nonNil(v []string) []string {
	if v == nil {
		return []string{}
	}
	return v
}

/* ---- Reading cards back ------------------------------------------------ */

// Load reads the cards for these goods, keyed by ext_id. Goods without a
// card are simply absent.
func Load(ctx context.Context, q interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, extIDs []string) (map[string]Card, error) {
	if len(extIDs) == 0 {
		return map[string]Card{}, nil
	}
	rows, err := q.Query(ctx, `
		SELECT ext_id, domain, area, kind, step, skin_types, concerns, actives, texture, spf,
		       usage_time, strong, is_decorative, for_whom, claims, summary, confidence
		  FROM product_profiles
		 WHERE ext_id = ANY($1::text[])`, extIDs)
	if err != nil {
		return nil, fmt.Errorf("load cards: %w", err)
	}
	defer rows.Close()
	out := make(map[string]Card, len(extIDs))
	for rows.Next() {
		var c Card
		var actives []byte
		var spf int16
		var conf float32
		if err := rows.Scan(&c.ExtID, &c.Domain, &c.Area, &c.Kind, &c.Step, &c.SkinTypes,
			&c.Concerns, &actives, &c.Texture, &spf, &c.UsageTime, &c.Strong,
			&c.IsDecorative, &c.ForWhom, &c.Claims, &c.Summary, &conf); err != nil {
			return nil, err
		}
		c.SPF = int(spf)
		c.Confidence = float64(conf)
		_ = json.Unmarshal(actives, &c.Actives)
		out[c.ExtID] = c
	}
	return out, rows.Err()
}

// Describe is the card as a consultant reads it aloud: kind, skin, concerns,
// actives, summary. For fact sheets and chooser prompts.
func (c Card) Describe() string {
	var parts []string
	if c.Kind != "" {
		k := c.Kind
		if area := AreaRU[c.Area]; area != "" && c.Area != "face" {
			k += " для " + genitive(area)
		}
		parts = append(parts, k)
	}
	if len(c.SkinTypes) > 0 {
		parts = append(parts, "для "+joinRU(c.SkinTypes, SkinTypeRU)+" кожи")
	}
	if len(c.Concerns) > 0 {
		parts = append(parts, "задачи: "+joinRU(c.Concerns, ConcernRU))
	}
	if len(c.Actives) > 0 {
		names := make([]string, 0, len(c.Actives))
		for _, a := range c.Actives {
			if a.RU != "" {
				names = append(names, a.RU)
			} else {
				names = append(names, a.INCI)
			}
		}
		parts = append(parts, "активы: "+strings.Join(names, ", "))
	}
	if c.SPF > 0 {
		parts = append(parts, fmt.Sprintf("SPF %d", c.SPF))
	}
	if c.Strong {
		parts = append(parts, "сильный актив, не на каждый день")
	}
	out := strings.Join(parts, "; ")
	if c.Summary != "" {
		if out != "" {
			out += ". "
		}
		out += c.Summary
	}
	return out
}

/* ---- Reconciling written cards ---------------------------------------- */

// ReconcilePass re-reads every written card against the name on the box and
// the shop's kind, and rewrites the ones the rules change — text and vector
// included. No model call: this is what the rules alone can fix, run after
// the rules changed.
func (p *Profiler) ReconcilePass(ctx context.Context) (int, int, error) {
	// Verified cards are left alone: the narrow question was asked about
	// them and answered, and the rules are what it was asked over.
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT ON (f.ext_id) f.ext_id, p.name, coalesce(p.product_type, ''),
		       coalesce(p.description, ''), coalesce(p.ingredients, '')
		  FROM product_profiles f
		  JOIN products p ON p.ext_id = f.ext_id AND p.deleted_at IS NULL
		 WHERE NOT f.verified
		 ORDER BY f.ext_id, p.stock DESC`)
	if err != nil {
		return 0, 0, fmt.Errorf("cards to reconcile: %w", err)
	}
	var all []Raw
	for rows.Next() {
		var n Raw
		if err := rows.Scan(&n.ExtID, &n.Name, &n.ProductType, &n.Description, &n.Ingredients); err != nil {
			rows.Close()
			return 0, 0, err
		}
		all = append(all, n)
	}
	rows.Close()

	changed := 0
	for i := 0; i < len(all); i += 200 {
		end := min(i+200, len(all))
		ids := make([]string, 0, end-i)
		for _, n := range all[i:end] {
			ids = append(ids, n.ExtID)
		}
		cards, err := Load(ctx, p.pool, ids)
		if err != nil {
			return len(all), changed, err
		}
		var fixed []Card
		for _, n := range all[i:end] {
			c, ok := cards[n.ExtID]
			if !ok {
				continue
			}
			reconciled := Reconcile(&c, n.Name, n.ProductType)
			grounded := Ground(&c, n)
			if reconciled || grounded {
				fixed = append(fixed, c)
			}
		}
		if len(fixed) == 0 {
			continue
		}
		texts := make([]string, len(fixed))
		for k, c := range fixed {
			texts[k] = c.Text()
		}
		var vectors [][]float32
		if p.light.Enabled() {
			if vectors, err = p.light.Embed(ctx, texts); err != nil {
				p.log.Warn("failed to re-embed reconciled cards", zap.Error(err))
				vectors = nil
			}
		}
		for k, c := range fixed {
			var vec any
			if vectors != nil && k < len(vectors) {
				vec = pgvector.NewVector(vectors[k])
			}
			actives, err := json.Marshal(c.Actives)
			if err != nil {
				return len(all), changed, err
			}
			if _, err := p.pool.Exec(ctx, `
				UPDATE product_profiles
				   SET step = $2, area = $3, is_decorative = $4, domain = $5, card_text = $6,
				       embedding = COALESCE($7, embedding), actives = $8, confidence = $9
				 WHERE ext_id = $1`,
				c.ExtID, c.Step, c.Area, c.IsDecorative, c.Domain, texts[k], vec, actives, c.Confidence); err != nil {
				return len(all), changed, fmt.Errorf("rewrite card %s: %w", c.ExtID, err)
			}
			changed++
		}
	}
	return len(all), changed, nil
}
