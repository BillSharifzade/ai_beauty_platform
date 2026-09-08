package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/ingest"
	"beauty-ai/internal/llm"
	"context"
	json "encoding/json/v2"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"
)

// conceptSampleSize is how many product names the model reads before proposing
// concepts. Enough to see the shape of a catalogue, small enough to stay cheap.
const conceptSampleSize int32 = 300

const mappingPrompt = `Ты помогаешь подключить каталог магазина.

Тебе дают список колонок чужой таблицы и несколько строк примеров. Определи,
какие колонки соответствуют нашим полям:

- ext_id — постоянный идентификатор товара в их системе (id, артикул, код).
  Обязательное поле. Не бери сюда название.
- name — название товара, по нему будут искать. Обязательное поле.
- price — цена числом.
- stock — остаток на складе числом.
- is_rx — признак товара, который отпускается только по рецепту (в косметике
  такого почти не бывает), логический.

Если подходящей колонки нет, верни пустую строку: лучше пусто, чем не то.
Возвращай ровно те названия колонок, что тебе дали, без изменений.`

const conceptsPrompt = `Ты размечаешь каталог магазина, чтобы по нему можно было
искать не только по точному названию.

Тебе дают выборку названий товаров. Предложи концепты — группы товаров, которые
человек назовёт одним словом, когда будет просить их купить.

Правила:
- name — короткое имя концепта латиницей или кириллицей в нижнем регистре,
  через подчёркивание: "krovat", "matras", "cement". Это ключ, а не текст.
- description — одна строка, зачем этот концепт нужен.
- aliases — слова, которыми человек попросит эту группу: "кровать", "кровати",
  "спальное место". Именно то, что человек напишет в чате.
- patterns — куски названий товаров, по которым этот концепт можно узнать в
  каталоге, в нижнем регистре: "кроват", "матрас". Это подстроки для поиска по
  названию, не регулярные выражения.
- Не придумывай концепты, которых нет в выборке.
- Не делай слишком общих концептов вроде "товар" или "мебель_вообще": по ним
  подберётся случайное.
- patterns описывают ВИД товара, а не марку и не модель. "комфорт", "люкс",
  "модерн", "ольга" — это названия моделей: по ним матрас попадёт в стулья.
  Бери только слова, обозначающие сам предмет: "матрас", "стул", "кроват".
- Это группы, а не ярлыки. Концептов должно быть заметно меньше, чем товаров:
  "кровать двуспальная" и "кровать односпальная" — один концепт "krovat", а не
  два. Если на 20 названий получилось 20 концептов, ты не сгруппировал ничего.
- От 5 до 20 концептов.`

func mappingSchema(columns []string) any {
	// The model must pick from the columns that actually exist, so a
	// hallucinated name can never reach the import.
	options := append([]string{""}, columns...)

	field := func() any {
		return map[string]any{"type": "string", "enum": options}
	}

	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"ext_id": field(),
			"name":   field(),
			"price":  field(),
			"stock":  field(),
			"is_rx":  field(),
			"note":   map[string]any{"type": "string"},
		},
		"required":             []string{"ext_id", "name", "price", "stock", "is_rx", "note"},
		"additionalProperties": false,
	}
}

func conceptsSchema() any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"concepts": map[string]any{
				"type": "array",
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"name":        map[string]any{"type": "string"},
						"description": map[string]any{"type": "string"},
						"aliases": map[string]any{
							"type": "array", "items": map[string]any{"type": "string"},
						},
						"patterns": map[string]any{
							"type": "array", "items": map[string]any{"type": "string"},
						},
					},
					"required":             []string{"name", "description", "aliases", "patterns"},
					"additionalProperties": false,
				},
			},
			"note": map[string]any{"type": "string"},
		},
		"required":             []string{"concepts", "note"},
		"additionalProperties": false,
	}
}

// Inspect looks at whatever the shop offered — a table, an endpoint or a
// pasted CSV — and proposes a column mapping for the admin to confirm.
//
// The proposal is never applied on its own: a wrong guess here would silently
// import prices as stock counts.
func (s *Service) Inspect(
	ctx context.Context,
	userID int64,
	sourceID int16,
	req dto.InspectRequest,
) (*dto.InspectResponse, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	shape, err := s.shapeOf(ctx, sourceID, req)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	if len(shape.Columns) == 0 {
		return nil, apperr.BadRequest("не удалось прочитать ни одной колонки")
	}

	resp := &dto.InspectResponse{
		Columns: shape.Columns,
		Sample:  toSampleRows(shape.Sample),
		Mapping: guessMapping(shape.Columns),
		Note:    "Сопоставление предложено по названиям колонок: модель недоступна.",
	}

	if !s.light.Enabled() {
		return resp, nil
	}

	var proposal struct {
		ExtID string `json:"ext_id"`
		Name  string `json:"name"`
		Price string `json:"price"`
		Stock string `json:"stock"`
		IsRx  string `json:"is_rx"`
		Note  string `json:"note"`
	}

	err = s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: mappingPrompt},
		{Role: llm.RoleUser, Content: describeShape(shape)},
	}, "column_mapping", mappingSchema(shape.Columns), &proposal)
	if err != nil {
		s.log.Warn("column mapping fell back to names", zap.Error(err))
		return resp, nil
	}

	resp.Mapping = dto.ColumnMapping{
		ExtID: proposal.ExtID,
		Name:  proposal.Name,
		Price: proposal.Price,
		Stock: proposal.Stock,
		IsRx:  proposal.IsRx,
	}
	resp.Note = strings.TrimSpace(proposal.Note)
	return resp, nil
}

func (s *Service) shapeOf(
	ctx context.Context,
	sourceID int16,
	req dto.InspectRequest,
) (ingest.Shape, error) {
	// An edit that does not retype the credential reuses the stored one.
	credential := strings.TrimSpace(req.Secret)
	if credential == "" {
		if conn, err := s.store.GetSourceConnection(ctx, sourceID); err == nil {
			if plain, err := s.secrets.Open(conn.Secret); err == nil {
				credential = plain
			}
		}
	}

	switch req.Kind {
	case dto.ConnectionPostgres:
		return ingest.InspectPostgres(ctx, credential, req.Table)
	case dto.ConnectionAPI:
		return ingest.InspectAPI(ctx, credential, req.URL, "")
	case dto.ConnectionCSV:
		if strings.TrimSpace(req.Sample) == "" {
			return ingest.Shape{}, fmt.Errorf("вставьте несколько строк файла")
		}
		return ingest.InspectCSV(req.Sample)
	default:
		return ingest.Shape{}, fmt.Errorf("неизвестный тип подключения")
	}
}

// ListSourceTables lets the admin pick a table instead of typing its name.
func (s *Service) ListSourceTables(
	ctx context.Context,
	userID int64,
	sourceID int16,
	dsn string,
) ([]string, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}

	if strings.TrimSpace(dsn) == "" {
		conn, err := s.store.GetSourceConnection(ctx, sourceID)
		if err != nil {
			return nil, apperr.BadRequest("сначала укажите доступ к базе")
		}
		plain, err := s.secrets.Open(conn.Secret)
		if err != nil {
			return nil, apperr.BadRequest("сохранённый доступ не читается")
		}
		dsn = plain
	}

	tables, err := ingest.ListTables(ctx, dsn)
	if err != nil {
		return nil, apperr.BadRequest(err.Error())
	}
	return tables, nil
}

// SuggestConcepts reads a sample of the shop's product names and proposes the
// tagging vocabulary for it. Without this a new shop only matches on exact
// names, which is precisely where the assistant stops being useful.
func (s *Service) SuggestConcepts(
	ctx context.Context,
	userID int64,
	sourceID int16,
) (*dto.SuggestConceptsResponse, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if !s.light.Enabled() {
		return nil, apperr.Unavailable("модель недоступна", errNoModel)
	}

	// Sampled from what is still untagged, so pressing the button twice covers
	// new ground instead of re-reading the same head of the catalogue.
	names, err := s.store.SampleUntaggedNames(ctx, sqlc.SampleUntaggedNamesParams{
		SourceID: sourceID,
		RowLimit: conceptSampleSize,
	})
	if err != nil {
		return nil, apperr.Internal("failed to sample the catalogue", err)
	}
	if len(names) == 0 {
		names, err = s.store.SampleProductNames(ctx, sqlc.SampleProductNamesParams{
			SourceID: sourceID,
			RowLimit: conceptSampleSize,
		})
		if err != nil {
			return nil, apperr.Internal("failed to sample the catalogue", err)
		}
	}
	if len(names) == 0 {
		return nil, apperr.BadRequest("сначала загрузите товары: размечать нечего")
	}

	concepts, err := s.proposeConcepts(ctx, names)
	if err != nil {
		return nil, apperr.Unavailable("не удалось предложить концепты", err)
	}

	return &dto.SuggestConceptsResponse{Concepts: concepts}, nil
}

// ApplyConcepts stores the vocabulary the admin confirmed and retags the shop.
func (s *Service) ApplyConcepts(
	ctx context.Context,
	userID int64,
	sourceID int16,
	req dto.ApplyConceptsRequest,
) (*dto.SetupResult, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	if err := s.storeConcepts(ctx, sourceID, req.Concepts); err != nil {
		return nil, err
	}

	tagged, err := s.store.ApplyRules(ctx, sourceID)
	if err != nil {
		return nil, apperr.Internal("failed to apply rules", err)
	}

	return &dto.SetupResult{
		Message: fmt.Sprintf("Размечено %d товаров", tagged),
	}, nil
}

// guessMapping is the offline fallback: match our field names against theirs
// by the words shops actually use.
func guessMapping(columns []string) dto.ColumnMapping {
	candidates := map[string][]string{
		"ext_id": {"ext_id", "id", "code", "article", "artikul", "sku", "kod"},
		"name":   {"name", "title", "naimenovanie", "nazvanie", "product"},
		"price":  {"price", "cena", "cost", "amount", "summa"},
		"stock":  {"stock", "ostatok", "quantity", "qty", "kolichestvo", "balance"},
		"is_rx":  {"is_rx", "rx", "recept", "prescription"},
	}

	pick := func(field string) string {
		for _, want := range candidates[field] {
			for _, column := range columns {
				if strings.EqualFold(column, want) {
					return column
				}
			}
		}
		for _, want := range candidates[field] {
			for _, column := range columns {
				if strings.Contains(strings.ToLower(column), want) {
					return column
				}
			}
		}
		return ""
	}

	return dto.ColumnMapping{
		ExtID: pick("ext_id"),
		Name:  pick("name"),
		Price: pick("price"),
		Stock: pick("stock"),
		IsRx:  pick("is_rx"),
	}
}

func describeShape(shape ingest.Shape) string {
	var b strings.Builder

	b.WriteString("Колонки: ")
	b.WriteString(strings.Join(shape.Columns, ", "))
	b.WriteString("\n\nПримеры строк:\n")

	for _, row := range shape.Sample {
		encoded, err := json.Marshal(row)
		if err != nil {
			continue
		}
		b.Write(encoded)
		b.WriteString("\n")
	}
	return b.String()
}

func toSampleRows(sample []map[string]string) []dto.SampleRow {
	out := make([]dto.SampleRow, 0, len(sample))
	for _, row := range sample {
		out = append(out, row)
	}
	return out
}

func normaliseConceptName(name string) string {
	name = strings.ToLower(strings.TrimSpace(name))
	name = strings.ReplaceAll(name, " ", "_")
	if len(name) > 64 {
		name = name[:64]
	}
	return name
}

func cleanList(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))

	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		key := strings.ToLower(v)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, v)
	}
	return out
}

// tagRounds bounds a full pass. Each round is one model call, so a catalogue
// that will not converge stops costing money after a dozen tries.
const tagRounds = 12

// tagBatch is how many still-untagged names one round looks at.
const tagBatch int32 = 200

// TagCatalogue walks the untagged remainder until it stops shrinking.
//
// One round of suggestions only ever covers the products it was shown, so a
// large catalogue keeps a long tail that no rule matches — the coverage counter
// creeps up a few products at a time and never arrives. This repeats the round
// against what is still missing.
//
// Unlike the propose-and-confirm flow, the rules here are applied without
// review: the admin asked for the whole catalogue in one action. Every concept
// it created is visible and editable afterwards.
func (s *Service) TagCatalogue(
	ctx context.Context,
	userID int64,
	sourceID int16,
) (*dto.TagRun, error) {
	if _, err := s.requireSource(ctx, userID, sourceID); err != nil {
		return nil, err
	}
	if !s.light.Enabled() {
		return nil, apperr.Unavailable("модель недоступна", errNoModel)
	}

	started := time.Now()
	run := &dto.TagRun{}

	counts, err := s.store.CountSourceProducts(ctx, sourceID)
	if err != nil {
		return nil, apperr.Internal("failed to count the catalogue", err)
	}
	run.Total = counts.Live
	if run.Total == 0 {
		return nil, apperr.BadRequest("сначала загрузите товары: размечать нечего")
	}

	previous := int64(-1)

	for round := 0; round < tagRounds; round++ {
		untagged, err := s.store.CountUntagged(ctx, sourceID)
		if err != nil {
			return nil, apperr.Internal("failed to count untagged products", err)
		}

		run.Untagged = untagged
		if untagged == 0 {
			run.Note = "Размечен весь каталог."
			break
		}

		// No movement means the model has nothing further to offer for this
		// remainder; going round again would just repeat the same call.
		if untagged == previous {
			run.Note = fmt.Sprintf(
				"Осталось %d товаров, которые не удалось сгруппировать: их найдут по названию.",
				untagged,
			)
			break
		}
		previous = untagged

		names, err := s.store.SampleUntaggedNames(ctx, sqlc.SampleUntaggedNamesParams{
			SourceID: sourceID,
			RowLimit: tagBatch,
		})
		if err != nil {
			return nil, apperr.Internal("failed to sample untagged products", err)
		}
		if len(names) == 0 {
			break
		}

		concepts, err := s.proposeConcepts(ctx, names)
		if err != nil {
			s.log.Warn("tagging round failed",
				zap.Int16("source_id", sourceID),
				zap.Int("round", round),
				zap.Error(err),
			)
			run.Note = "Разметка остановлена: модель не ответила."
			break
		}
		if len(concepts) == 0 {
			run.Note = "Модель не нашла, чем сгруппировать остаток."
			break
		}

		if err := s.storeConcepts(ctx, sourceID, concepts); err != nil {
			return nil, err
		}

		if _, err := s.store.ApplyRules(ctx, sourceID); err != nil {
			return nil, apperr.Internal("failed to apply rules", err)
		}

		run.Rounds++
		run.Concepts += len(concepts)
	}

	final, err := s.store.CountSourceProducts(ctx, sourceID)
	if err != nil {
		return nil, apperr.Internal("failed to count the catalogue", err)
	}
	run.Tagged = final.Tagged

	if untagged, err := s.store.CountUntagged(ctx, sourceID); err == nil {
		run.Untagged = untagged
	}

	run.Took = time.Since(started).Round(time.Millisecond).String()
	return run, nil
}

// proposeConcepts is the single model call shared by the interactive
// suggestion and the full pass.
func (s *Service) proposeConcepts(
	ctx context.Context,
	names []string,
) ([]dto.ConceptSuggestion, error) {
	var proposal struct {
		Concepts []struct {
			Name        string   `json:"name"`
			Description string   `json:"description"`
			Aliases     []string `json:"aliases"`
			Patterns    []string `json:"patterns"`
		} `json:"concepts"`
		Note string `json:"note"`
	}

	err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: conceptsPrompt},
		{Role: llm.RoleUser, Content: strings.Join(names, "\n")},
	}, "concept_suggestions", conceptsSchema(), &proposal)
	if err != nil {
		return nil, err
	}

	out := make([]dto.ConceptSuggestion, 0, len(proposal.Concepts))
	for _, c := range proposal.Concepts {
		name := normaliseConceptName(c.Name)
		if name == "" || len(c.Patterns) == 0 {
			continue
		}
		out = append(out, dto.ConceptSuggestion{
			Name:        name,
			Description: strings.TrimSpace(c.Description),
			Aliases:     cleanList(c.Aliases),
			Patterns:    cleanList(c.Patterns),
		})
	}
	return out, nil
}

// ambiguousAliasConcepts is how many different groups a single word may name
// before it stops being a name and starts being a shelf.
//
// Two is already generous: "изюм" names one group, "порошок" named the washing
// powders and the medicines both, and accepting it answered a request for
// mustard powder with laundry detergent.
const ambiguousAliasConcepts = 2

// storeConcepts writes a batch of confirmed concepts and their rules.
//
// Nothing here trusts the proposal as given. The vocabulary this shop already
// has was written by a model over twelve unattended rounds, and it shows: three
// concepts for a rug, four for rice by variety, one called "muка" with two
// alphabets in its name, and the bare word "масло" naming the olive oil. Every
// one of those was a proposal that nothing checked.
func (s *Service) storeConcepts(
	ctx context.Context,
	sourceID int16,
	concepts []dto.ConceptSuggestion,
) error {
	for _, concept := range concepts {
		name := normaliseConceptName(concept.Name)
		if name == "" || mixedAlphabets(name) {
			s.log.Info("skipped a concept with an unusable name",
				zap.String("name", concept.Name))
			continue
		}

		aliases := cleanList(concept.Aliases)

		// A proposal whose words already belong somewhere is another name for
		// a group the shop has. Merging into the owner keeps one concept for
		// one thing; adding it beside them is what produced kover, kovr and
		// kovyr.
		owners, err := s.aliasOwners(ctx, aliases)
		if err != nil {
			return err
		}
		if owner, ok := dominantOwner(owners, len(aliases)); ok && owner != name {
			s.log.Info("merged a concept into the one that already owns its words",
				zap.String("proposed", name),
				zap.String("existing", owner),
			)
			name = owner
		}

		if err := s.store.AddConcept(ctx, sqlc.AddConceptParams{
			Name:        name,
			Description: strings.TrimSpace(concept.Description),
		}); err != nil {
			return apperr.Internal("failed to store a concept", err)
		}

		for _, alias := range aliases {
			alias = strings.ToLower(alias)

			if existing, taken := owners[alias]; taken && existing != name {
				// The alias is spoken for. AddConceptAlias would leave it
				// alone anyway; saying so out loud is what lets an admin see
				// two groups competing for one word.
				s.log.Info("alias already belongs to another concept",
					zap.String("alias", alias),
					zap.String("owner", existing),
					zap.String("proposed", name),
				)
				continue
			}

			ambiguous, err := s.aliasIsAmbiguous(ctx, sourceID, alias)
			if err != nil {
				return err
			}
			if ambiguous {
				s.log.Info("skipped an alias that names several groups at once",
					zap.String("alias", alias),
					zap.String("concept", name),
				)
				continue
			}

			if err := s.store.AddConceptAlias(ctx, sqlc.AddConceptAliasParams{
				Alias:   alias,
				Concept: name,
			}); err != nil {
				return apperr.Internal("failed to store an alias", err)
			}
		}

		for _, pattern := range cleanList(concept.Patterns) {
			if err := s.store.AddConceptRule(ctx, sqlc.AddConceptRuleParams{
				Concept:  name,
				SourceID: sourceID,
				Pattern:  strings.ToLower(pattern),
			}); err != nil {
				return apperr.Internal("failed to store a rule", err)
			}
		}
	}
	return nil
}

func (s *Service) aliasOwners(ctx context.Context, aliases []string) (map[string]string, error) {
	lowered := make([]string, 0, len(aliases))
	for _, alias := range aliases {
		lowered = append(lowered, strings.ToLower(alias))
	}

	owners := make(map[string]string, len(lowered))
	if len(lowered) == 0 {
		return owners, nil
	}

	rows, err := s.store.ConceptsForAliases(ctx, lowered)
	if err != nil {
		return nil, apperr.Internal("failed to read existing aliases", err)
	}
	for _, r := range rows {
		owners[r.Alias] = r.Concept
	}
	return owners, nil
}

// dominantOwner reports the existing concept that already owns most of a
// proposal's words. One shared word is a coincidence; most of them means the
// two proposals are the same group under different names.
func dominantOwner(owners map[string]string, proposed int) (string, bool) {
	if proposed == 0 || len(owners) == 0 {
		return "", false
	}

	counts := make(map[string]int, len(owners))
	for _, concept := range owners {
		counts[concept]++
	}

	best, bestCount := "", 0
	for concept, count := range counts {
		if count > bestCount {
			best, bestCount = concept, count
		}
	}

	if bestCount*2 > proposed {
		return best, true
	}
	return "", false
}

func (s *Service) aliasIsAmbiguous(ctx context.Context, sourceID int16, alias string) (bool, error) {
	// A phrase is specific by construction; only a single word can be a shelf.
	if strings.ContainsAny(alias, " \t") {
		return false, nil
	}

	spread, err := s.store.CountProductsForAlias(ctx, sqlc.CountProductsForAliasParams{
		SourceID: sourceID,
		Alias:    alias,
	})
	if err != nil {
		return false, apperr.Internal("failed to measure an alias", err)
	}
	return spread.Concepts >= ambiguousAliasConcepts, nil
}

// mixedAlphabets spots a name written in two scripts at once. The catalogue has
// one — "muка", Latin m-u followed by Cyrillic к-а — which no search will ever
// match and no person would ever type.
func mixedAlphabets(name string) bool {
	var latin, cyrillic bool
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z':
			latin = true
		case r >= 'а' && r <= 'я', r == 'ё':
			cyrillic = true
		}
	}
	return latin && cyrillic
}
