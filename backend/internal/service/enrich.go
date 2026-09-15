package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/llm"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/pgvector/pgvector-go"
	"go.uber.org/zap"
)

/*
Reading a catalogue once, so every request afterwards is cheap.

A product arrives as a single string: "Порошок стиральный Барака упаковка 5 шт".
Everything the assistant used to decide about it, it decided by matching that
string against another one, and the whole class of wrong answers this system
produced came from there. "Горчичный порошок" and "порошок стиральный" share
their only noun. No comparison of the two strings can tell you that one is a
spice and the other is detergent, because that fact is not in either string —
it is in what the words mean.

So it is read once, when the product arrives, by the only thing that can read
it, and stored: what kind of thing this is, what narrows it, whose brand it
carries, and which shelf of the world it belongs to. Doing that per product
instead of per request is the difference between a one-off cost and a bill that
grows with traffic.

The vocabulary of kinds is closed on purpose. A model asked to name a kind with
no constraints invents a fresh one for every product — that is exactly how the
concept table came to hold three names for a rug and four for rice. Here the
model chooses from what already exists and may only *propose* something new,
which is created once and then offered to every later batch.
*/

// enrichBatch is how many products one extraction call reads. Large enough
// that the instructions are amortised, small enough that a failure loses
// little and that the reply stays inside the response limit.
const enrichBatch = 40

// enrichRounds bounds one pass, so a catalogue that will not converge stops
// costing money.
const enrichRounds = 400

// knownTypesShown caps how much of the vocabulary is put in front of the model.
// Past a few hundred the list stops guiding the choice and starts crowding out
// the products.
const knownTypesShown = 300

const structurePrompt = `Ты разбираешь названия товаров магазина на составные части.

Тебе дают пронумерованный список названий. Для каждого верни разбор.

- product_type — что это за вещь, одним словом в единственном числе и
  именительном падеже: "рис", "порошок", "масло", "стул", "пластырь".
  ВЫБИРАЙ ИЗ ПРЕДЛОЖЕННОГО СПИСКА, если там есть подходящее. Списком уже
  размечена часть каталога, и новое имя для того же самого расколет группу
  надвое.
  Если подходящего нет — оставь product_type пустым и заполни new_type.
- new_type — только когда в списке нет подходящего. То же правило: одно слово,
  единственное число, именительный падеж. Это ВИД вещи, не марка и не модель:
  "матрас", а не "комфорт"; "стул", а не "ольга".
- qualifiers — слова, которые сужают вид до конкретного товара:
  "увлажняющий", "матирующий", "для сухой кожи", "ниацинамид", "spf50",
  "матовый", "нюдовый".
  Это САМОЕ ВАЖНОЕ поле. Именно по нему отличают крем для лица от крема для
  рук, а сыворотку с ретинолом от сыворотки с витамином C. Действующее
  вещество пиши сюда обязательно, если оно есть в названии.
  Марку и фасовку сюда не пиши. Если название ничего не сужает — оставь
  пустым.
- brand — марка или производитель: "Cerapure", "Zenkai", "Sanoro". Если марки
  в названии нет — пустая строка.
- domain — к какой части ассортимента это относится:
  skincare — уход за лицом: очищение, тоники, сыворотки, кремы, маски, SPF;
  bodycare — уход за телом и руками, средства для душа, дезодоранты;
  haircare — шампуни, кондиционеры, маски и масла для волос;
  decorative — тональные средства, помады, тушь, тени, лаки;
  fragrance — парфюмерная и туалетная вода, спреи для тела;
  tools — спонжи, кисти, щётки, ватные диски, аксессуары;
  other — всё остальное.
  Это поле — граница: по нему запрос о креме для лица не получит крем для рук.
  Солнцезащитный крем это skincare, даже если он лежит на полке с телом.

Не выдумывай того, чего нет в названии. Пустое поле лучше, чем угаданное.`

type structureItem struct {
	Index       int      `json:"index"`
	ProductType string   `json:"product_type"`
	NewType     string   `json:"new_type"`
	Qualifiers  []string `json:"qualifiers"`
	Brand       string   `json:"brand"`
	Domain      string   `json:"domain"`
}

func structureSchema(knownTypes []string) any {
	// The empty string is always allowed: it is how the model says "none of
	// these fit", which is the only honest answer when the vocabulary is still
	// being built.
	options := append([]string{""}, knownTypes...)

	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"items": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"index":        map[string]any{"type": "integer"},
						"product_type": map[string]any{"type": "string", "enum": options},
						"new_type":     map[string]any{"type": "string"},
						"qualifiers": map[string]any{
							"type": "array", "items": map[string]any{"type": "string"},
						},
						"brand":  map[string]any{"type": "string"},
						"domain": map[string]any{"type": "string", "enum": dto.Domains},
					},
					"required": []string{
						"index", "product_type", "new_type", "qualifiers", "brand", "domain",
					},
					"additionalProperties": false,
				},
			},
		},
		"required":             []string{"items"},
		"additionalProperties": false,
	}
}

// EnrichSource reads whatever in this shop has not been read yet.
//
// It is safe to call at any time and as often as you like: a product is
// considered read when the stored hash matches its current name, so a rerun
// covers only what arrived or changed since. That is what lets the worker call
// it after every sync without thinking about it.
func (s *Service) EnrichSource(
	ctx context.Context,
	userID int64,
	sourceID int16,
) (*dto.EnrichRun, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	return s.enrichSource(ctx, sourceID)
}

func (s *Service) enrichSource(ctx context.Context, sourceID int16) (*dto.EnrichRun, error) {
	if !s.light.Enabled() {
		return nil, apperr.Unavailable("модель недоступна", errNoModel)
	}

	started := time.Now()
	run := &dto.EnrichRun{}

	pending, err := s.store.CountPendingEnrichment(ctx, sourceID)
	if err != nil {
		return nil, apperr.Internal("failed to count pending products", err)
	}
	run.Pending = pending

	for round := 0; round < enrichRounds && run.Read < pending; round++ {
		batch, err := s.store.PendingEnrichment(ctx, sqlc.PendingEnrichmentParams{
			SourceID: sourceID,
			RowLimit: enrichBatch,
		})
		if err != nil {
			return nil, apperr.Internal("failed to read pending products", err)
		}
		if len(batch) == 0 {
			break
		}

		read, err := s.enrichOneBatch(ctx, sourceID, batch)
		if err != nil {
			// A failed round is not a failed pass. Whatever was written stays
			// written, and the next call picks up from the same place, because
			// the queue is defined by the data rather than by a cursor.
			s.log.Warn("enrichment round failed",
				zap.Int16("source_id", sourceID),
				zap.Int("round", round),
				zap.Error(err),
			)
			run.Note = "Разбор остановлен: " + err.Error()
			break
		}

		run.Read += int64(read)
		run.Rounds++

		if read == 0 {
			// Nothing moved. Going round again would ask the same question and
			// get the same silence.
			run.Note = "Модель не смогла разобрать остаток."
			break
		}
	}

	// Vectors for rows that arrived already structured. The structural pass
	// embeds what it reads, and skips what it does not have to read — so a
	// catalogue whose shop says what every product is would never have been
	// embedded at all. See embedPending.
	if embedded, err := s.embedPending(ctx, sourceID); err != nil {
		s.log.Warn("embedding pass failed",
			zap.Int16("source_id", sourceID), zap.Error(err))
	} else if embedded > 0 {
		s.log.Info("embedded structured products",
			zap.Int16("source_id", sourceID), zap.Int("embedded", embedded))
	}

	// The Tajik reading, on the same queue and in the same pass.
	//
	// A separate pass over the same catalogue rather than another field in the
	// structural extraction, and the reason is the hash: structure is read off
	// the name and so is the translation, but the two were introduced years
	// apart in this catalogue's life. Folding the translation into
	// SaveProductStructure would have meant every product already read now
	// counting as read for a language nobody had asked it about — four
	// thousand rows silently marked done in a column that is empty.
	if translated, err := s.translateSource(ctx, sourceID); err != nil {
		s.log.Warn("tajik reading failed",
			zap.Int16("source_id", sourceID), zap.Error(err))
		run.Translated = translated
	} else {
		run.Translated = translated
	}

	if tg, err := s.store.TranslationCoverage(ctx, sourceID); err == nil {
		run.TajikNamed = tg.Named
	}

	coverage, err := s.store.EnrichmentCoverage(ctx, sourceID)
	if err != nil {
		return nil, apperr.Internal("failed to read enrichment coverage", err)
	}

	run.Live = coverage.Live
	run.Enriched = coverage.Enriched
	run.Typed = coverage.Typed
	run.Embedded = coverage.Embedded
	run.Types = coverage.Types
	run.Took = time.Since(started).Round(time.Millisecond).String()

	return run, nil
}

// enrichOneBatch reads one batch and writes what it learned. It returns how
// many products were actually written.
func (s *Service) enrichOneBatch(
	ctx context.Context,
	sourceID int16,
	batch []sqlc.PendingEnrichmentRow,
) (int, error) {
	known, err := s.knownTypeNames(ctx)
	if err != nil {
		return 0, err
	}

	var reply struct {
		Items []structureItem `json:"items"`
	}

	err = s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: structurePrompt},
		{Role: llm.RoleUser, Content: numberedNames(batch, known)},
	}, "product_structure", structureSchema(known), &reply)
	if err != nil {
		return 0, fmt.Errorf("read the batch: %w", err)
	}

	written := 0
	canonicals := make([]string, 0, len(batch))
	ids := make([]int64, 0, len(batch))

	for _, item := range reply.Items {
		if item.Index < 0 || item.Index >= len(batch) {
			continue
		}
		product := batch[item.Index]

		productType, domain := s.resolveType(ctx, item)
		qualifiers := cleanQualifiers(item.Qualifiers)
		canonical := canonicalOf(productType, qualifiers, product.Name)

		err := s.store.SaveProductStructure(ctx, sqlc.SaveProductStructureParams{
			ID:          product.ID,
			ProductType: productType,
			Qualifiers:  qualifiers,
			Brand:       strings.TrimSpace(item.Brand),
			Domain:      domain,
			Canonical:   canonical,
		})
		if err != nil {
			return written, fmt.Errorf("save structure: %w", err)
		}

		written++
		canonicals = append(canonicals, canonical)
		ids = append(ids, product.ID)
	}

	if err := s.embedProducts(ctx, ids, canonicals); err != nil {
		// The structure is the part that gates an answer; the vector only ever
		// reorders one. Losing the vectors for a batch is worth a warning, not
		// a failed pass — and the next run will not retry them, because the
		// hash says the product was read. RebuildEmbeddings exists for that.
		s.log.Warn("failed to embed a batch",
			zap.Int16("source_id", sourceID),
			zap.Int("products", len(ids)),
			zap.Error(err),
		)
	}

	return written, nil
}

/* ---- The catalogue in Tajik -------------------------------------------- */

// tajikPrompt reads a Russian product name into Tajik.
//
// Narrow on purpose. It is not asked what the product is, what it is for
// chemically, or who it suits — all of that is already read by the structural
// pass above and by the beauty vocabulary, and asking a cheap model for it
// twice buys two answers that disagree. It is asked for two strings a Tajik
// speaker would recognise, and told what not to translate.
//
// Brand names in particular. "Cerapure сыворотка" is one word printed on a box
// and one word describing it, and a model left to its own devices renders both
// — which produces a Tajik sentence naming a product nobody can find on the
// shelf, because the shelf says Cerapure.
const tajikPrompt = `Ту номҳои маҳсулоти мағозаро аз русӣ ба тоҷикӣ мегардонӣ.

Ба ту рӯйхати рақамдори номҳо медиҳанд. Барои ҳар яке ду чиз баргардон.

- name_tg — ҳамон ном ба тоҷикӣ. Ному нишони истеҳсолкунанда (бренд), рақамҳо,
  ҳаҷм ва фоизҳо ТАРҶУМА НАМЕШАВАНД — онҳо чӣ хеле ки дар қуттӣ навишта шудаанд,
  ҳамон хел мемонанд: "Cerapure", "SPF 50", "30 мл", "10%".
  Танҳо калимаҳои умумӣ тарҷума мешаванд: "сыворотка" → "зардоба",
  "крем для лица" → "кремӣ рӯй", "гель для умывания" → "гели рӯйшӯӣ".
- purpose_tg — як ибораи кӯтоҳ: ин восита барои чист. "барои тозакунии рӯй",
  "барои намнокии пӯст", "барои муҳофизат аз офтоб".
  Агар аз ном маълум набошад, ки барои чист — сатри холӣ бимон.

Чизеро, ки дар ном нест, аз худ илова накун. Сатри холӣ аз тахмин беҳтар аст.`

type tajikItem struct {
	Index   int    `json:"index"`
	NameTG  string `json:"name_tg"`
	Purpose string `json:"purpose_tg"`
}

var tajikSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"items": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"index":      map[string]any{"type": "integer"},
					"name_tg":    map[string]any{"type": "string"},
					"purpose_tg": map[string]any{"type": "string"},
				},
				"required":             []string{"index", "name_tg", "purpose_tg"},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"items"},
	"additionalProperties": false,
}

// translateSource reads whatever in this shop has no Tajik name yet.
//
// Same shape as the structural pass and the same guarantees: safe to call at
// any time, picks up where it left off, and a round that fails leaves what it
// wrote written. It returns how many distinct names it read.
func (s *Service) translateSource(ctx context.Context, sourceID int16) (int64, error) {
	if !s.light.Enabled() {
		return 0, nil
	}

	pending, err := s.store.CountPendingTranslation(ctx, sourceID)
	if err != nil {
		return 0, fmt.Errorf("count pending translation: %w", err)
	}
	if pending == 0 {
		return 0, nil
	}

	var read int64
	for round := 0; round < enrichRounds && read < pending; round++ {
		names, err := s.store.PendingTranslation(ctx, sqlc.PendingTranslationParams{
			SourceID: sourceID,
			RowLimit: enrichBatch,
		})
		if err != nil {
			return read, fmt.Errorf("read pending translation: %w", err)
		}
		if len(names) == 0 {
			break
		}

		wrote, err := s.translateOneBatch(ctx, names)
		if err != nil {
			return read, err
		}
		read += int64(wrote)

		if wrote == 0 {
			// Nothing moved, and going round again asks the same question. The
			// queue is unchanged, so the next tick will try once more rather
			// than spinning here.
			break
		}
	}
	return read, nil
}

func (s *Service) translateOneBatch(ctx context.Context, names []string) (int, error) {
	var b strings.Builder
	b.WriteString("Номҳо:\n")
	for i, name := range names {
		fmt.Fprintf(&b, "%d. %s\n", i, name)
	}

	var reply struct {
		Items []tajikItem `json:"items"`
	}
	if err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: tajikPrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, "product_tajik", tajikSchema, &reply); err != nil {
		return 0, fmt.Errorf("read the batch in tajik: %w", err)
	}

	written := 0
	for _, item := range reply.Items {
		if item.Index < 0 || item.Index >= len(names) {
			continue
		}

		name := names[item.Index]
		tg := strings.TrimSpace(item.NameTG)

		// A "translation" identical to the input is not one. It happens on
		// names that are all brand and numbers, and storing it would claim a
		// Tajik reading that never took place — while the empty column reads
		// correctly as "fall back to the price tag".
		if tg == name {
			tg = ""
		}

		if _, err := s.store.SaveProductTajik(ctx, sqlc.SaveProductTajikParams{
			Name:      name,
			NameTg:    tg,
			PurposeTg: strings.TrimSpace(item.Purpose),
		}); err != nil {
			return written, fmt.Errorf("save tajik name: %w", err)
		}
		written++
	}
	return written, nil
}

// resolveType turns the model's answer into a name from the closed vocabulary,
// creating the entry when it genuinely proposed something new.
func (s *Service) resolveType(ctx context.Context, item structureItem) (string, string) {
	domain := dto.NormaliseDomain(strings.ToLower(strings.TrimSpace(item.Domain)))

	if chosen := normaliseTypeName(item.ProductType); chosen != "" {
		return chosen, domain
	}

	proposed := normaliseTypeName(item.NewType)
	if proposed == "" {
		return "", domain
	}

	created, err := s.store.AddProductType(ctx, sqlc.AddProductTypeParams{
		Name:        proposed,
		Domain:      domain,
		Description: "",
	})
	if err != nil {
		s.log.Warn("failed to store a proposed product type",
			zap.String("type", proposed),
			zap.Error(err),
		)
		return "", domain
	}

	if created > 0 {
		s.log.Info("vocabulary grew",
			zap.String("type", proposed),
			zap.String("domain", domain),
		)
	}
	return proposed, domain
}

func (s *Service) knownTypeNames(ctx context.Context) ([]string, error) {
	rows, err := s.store.ListProductTypes(ctx)
	if err != nil {
		return nil, apperr.Internal("failed to read the type vocabulary", err)
	}

	names := make([]string, 0, len(rows))
	for _, r := range rows {
		names = append(names, r.Name)
		if len(names) == knownTypesShown {
			break
		}
	}
	return names, nil
}

// embedProducts turns canonical sentences into vectors and stores them.
func (s *Service) embedProducts(ctx context.Context, ids []int64, canonicals []string) error {
	if len(ids) == 0 || !s.light.Enabled() {
		return nil
	}

	vectors, err := s.llm.Embed(ctx, canonicals)
	if err != nil {
		return err
	}

	for i, vector := range vectors {
		stored := pgvector.NewVector(vector)
		err := s.store.SaveProductEmbedding(ctx, sqlc.SaveProductEmbeddingParams{
			ID:        ids[i],
			Embedding: &stored,
		})
		if err != nil {
			return fmt.Errorf("save embedding: %w", err)
		}
	}
	return nil
}

// countPendingEmbedding is how many structured rows still have no vector.
func (s *Service) countPendingEmbedding(ctx context.Context, sourceID int16) (int64, error) {
	var n int64
	err := s.store.Pool().QueryRow(ctx, `
		SELECT count(*)
		  FROM products
		 WHERE source = $1
		   AND deleted_at IS NULL
		   AND enrich_hash IS NOT NULL
		   AND embedding IS NULL`, sourceID).Scan(&n)
	return n, err
}

// embedPending gives structured rows the vector the structural pass would
// have given them.
//
// Rows qualify when they carry a structure and no embedding: a catalogue that
// declared its own types (internal/shopfeed marks those rows as read), or a row
// whose embedding failed to save on the day it was read. The sentence embedded
// is the stored canonical form — the same one the structural pass builds and
// the same shape a buyer's request is embedded in — with the name as the
// fallback for a row that has none.
//
// Bounded per call the way the other two passes are, so one tick of the
// timer reads a few thousand rows and the next tick reads the next few
// thousand, rather than one HTTP request holding forty-four thousand vectors.
func (s *Service) embedPending(ctx context.Context, sourceID int16) (int, error) {
	if !s.light.Enabled() {
		return 0, nil
	}

	done := 0
	for round := 0; round < enrichRounds; round++ {
		rows, err := s.store.Pool().Query(ctx, `
			SELECT id, COALESCE(NULLIF(canonical, ''), name)
			  FROM products
			 WHERE source = $1
			   AND deleted_at IS NULL
			   AND enrich_hash IS NOT NULL
			   AND embedding IS NULL
			 ORDER BY id
			 LIMIT $2`, sourceID, enrichBatch)
		if err != nil {
			return done, fmt.Errorf("pending embeddings: %w", err)
		}

		ids := make([]int64, 0, enrichBatch)
		sentences := make([]string, 0, enrichBatch)
		for rows.Next() {
			var id int64
			var sentence string
			if err := rows.Scan(&id, &sentence); err != nil {
				rows.Close()
				return done, err
			}
			ids = append(ids, id)
			sentences = append(sentences, sentence)
		}
		rows.Close()
		if len(ids) == 0 {
			break
		}

		if err := s.embedProducts(ctx, ids, sentences); err != nil {
			return done, err
		}
		done += len(ids)
	}
	return done, nil
}

// numberedNames renders the batch, and reminds the model what vocabulary it is
// choosing from. The list is in the prompt as well as in the schema enum
// because an enum constrains the answer without explaining it.
func numberedNames(batch []sqlc.PendingEnrichmentRow, known []string) string {
	var b strings.Builder

	if len(known) > 0 {
		b.WriteString("Уже известные виды товаров (выбирай из них):\n")
		b.WriteString(strings.Join(known, ", "))
		b.WriteString("\n\n")
	} else {
		b.WriteString("Известных видов пока нет — заполняй new_type.\n\n")
	}

	b.WriteString("Названия:\n")
	for i, row := range batch {
		fmt.Fprintf(&b, "%d. %s\n", i, row.Name)
	}
	return b.String()
}

// canonicalOf builds the sentence that gets embedded.
//
// It is a plain noun phrase — "порошок стиральный", "рис круглозёрный" — and
// deliberately not the product name. A name carries a brand and a pack size,
// which are noise in a vector: "Порошок стиральный Барака упаковка 5 шт" is two
// words of signal and four of nothing, and the nothing pulls every detergent in
// the shop towards every other five-pack.
//
// It is also the shape a buyer types, which matters more than it looks: a
// vector only means something against vectors built the same way, and embedding
// requests in one shape and products in another is how semantic search quietly
// stops working.
func canonicalOf(productType string, qualifiers []string, fallback string) string {
	parts := make([]string, 0, len(qualifiers)+1)
	if productType != "" {
		parts = append(parts, productType)
	}
	parts = append(parts, qualifiers...)

	if len(parts) == 0 {
		// Nothing was understood. The name is a poor canonical form, but an
		// empty one would embed as nothing at all and match everything.
		return strings.TrimSpace(fallback)
	}
	return strings.Join(parts, " ")
}

func cleanQualifiers(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))

	for _, v := range values {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		// A number is a pack size wearing a qualifier's clothes.
		if _, err := strconv.ParseFloat(strings.ReplaceAll(v, ",", "."), 64); err == nil {
			continue
		}
		if _, dup := seen[v]; dup {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

func normaliseTypeName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.Join(strings.Fields(name), " ")
	if len([]rune(name)) > 48 {
		return ""
	}
	return name
}
