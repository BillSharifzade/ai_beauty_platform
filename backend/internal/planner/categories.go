package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"
)

// categoryWords are the words that name a shelf rather than a thing on it.
//
// The prompt forbids them and the model writes them anyway — "снеки", "фрукты",
// "средства гигиены" — roughly one request in three. A category reaches the
// catalogue as a text search and comes back with whichever product happens to
// rank first, so "сладости" becomes one arbitrary chocolate bar and the list
// claims the task is covered. The rule is ours to enforce, so it is enforced
// here rather than requested politely, exactly as the head-count question is.
//
// A word only counts as a shelf when the shop has no concept for it: a shop
// that deliberately tagged "сыворотки" answers that properly, and that
// vocabulary is the shop's to define.
//
// The beauty list is longer than a grocery one would be, because this domain
// invents shelf names constantly — "базовый уход", "антивозрастная линия",
// "корейский уход" are all things a person says and no shop can price.
var categoryWords = map[string]struct{}{
	// Shelves of the shop itself.
	"косметика": {}, "косметику": {}, "уход": {}, "гигиена": {},
	"парфюмерия": {}, "парфюм": {}, "декоративка": {}, "декоративная": {},
	"средства": {}, "средство": {}, "принадлежности": {}, "принадлежность": {},
	"продукция": {}, "линейка": {}, "линия": {}, "серия": {},

	// Routines and programmes, which are lists rather than products.
	"рутина": {}, "уходовая": {}, "программа": {}, "комплекс": {}, "набор": {},
	"базовый": {}, "минимум": {}, "косметичка": {},

	// Body parts as a stand-in for a product.
	"лицо": {}, "тело": {}, "волосы": {}, "кожа": {}, "руки": {}, "ноги": {},

	// The catch-alls every model reaches for.
	"товары": {}, "покупки": {}, "необходимое": {}, "всё": {}, "разное": {},
	"что-нибудь": {}, "чтонибудь": {},
}

// notGoods are the things no shop can put a price on. The prompt already
// forbids them and the model writes them anyway — "документы" and "билеты"
// turn up on every packing list — where they can only ever be answered with
// "не нашлось", which reads as the shop being out of stock.
var notGoods = map[string]struct{}{
	"документы": {}, "документ": {}, "деньги": {}, "валюта": {},
	"страховка": {}, "услуги": {}, "услуга": {},

	// The beauty-specific ones. A model asked for a skincare plan will happily
	// put "консультация косметолога" and "чистка лица" on a shopping list, and
	// a shop can only answer those with "не нашлось" — which reads as being
	// out of stock rather than as not selling services at all.
	"консультация": {}, "процедура": {}, "процедуры": {}, "чистка": {},
	"косметолог": {}, "дерматолог": {}, "приём": {}, "прием": {},
	"анализы": {}, "анализ": {}, "диагностика": {}, "курс": {},
}

// categoryPrefixes catch the phrases a category hides inside: "средства
// гигиены", "товары для дома", "всё для поездки". The head word is already in
// the list above, but the model writes the whole phrase, and a phrase that
// begins with a shelf name is a shelf name.
var categoryPrefixes = []string{
	"средства ", "средство ", "товары ", "товар ", "принадлежности ",
	"всё для ", "все для ", "набор для ", "предметы ", "уход за ",
	"косметика для ", "продукты для ", "линейка ", "серия ",
}

// isCategory reports whether a query names a group of products rather than one.
func isCategory(query string) bool {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return false
	}

	if _, listed := categoryWords[q]; listed {
		return true
	}
	if _, listed := notGoods[q]; listed {
		return true
	}
	for _, prefix := range categoryPrefixes {
		if strings.HasPrefix(q, prefix) {
			return true
		}
	}

	// A shelf name survives being dressed up on either side: "средства личной
	// гигиены" leads with one, "жаропонижающее средство" ends with one.
	if fields := strings.Fields(q); len(fields) > 1 {
		if _, listed := categoryWords[fields[0]]; listed {
			return true
		}
		if _, listed := categoryWords[fields[len(fields)-1]]; listed {
			return true
		}
	}
	return false
}

// dropCategories removes the positions that name a shelf instead of a product,
// unless the shop has a concept for that word.
//
// Dropping is deliberate. Keeping a category and letting the catalogue answer
// it fills the basket with an arbitrary product presented as the right one,
// and the buyer has no way to tell. A shorter list is honest about what was
// understood.
//
// It used to be silent, on the grounds that the buyer never asked for the shelf
// by name. They did not — but the model's own note did, and the two were
// printed side by side: "собрал базовый уход" over a list with no базовый уход
// in it. So the removal is now said out loud, and the sentence carries the way
// out of it, because "убрал" on its own is not a consultation.
func dropCategories(
	ctx context.Context,
	vocab Vocabulary,
	log *zap.Logger,
	items []dto.SearchItem,
	tajik bool,
) ([]dto.SearchItem, string) {
	suspect := make([]string, 0, len(items))
	for _, item := range items {
		if isCategory(item.Query) {
			suspect = append(suspect, strings.ToLower(strings.TrimSpace(item.Query)))
		}
	}
	if len(suspect) == 0 {
		return items, ""
	}

	allowed := make(map[string]struct{}, len(suspect))
	if vocab != nil {
		known, err := vocab.KnownAliases(ctx, suspect)
		if err != nil {
			// Without the shop's vocabulary there is no way to tell a
			// supported group from an invented one. Keeping every position is
			// the lesser harm: a category costs one wrong pick, dropping a
			// concept the shop does support costs a real answer.
			log.Warn("could not check categories against the shop's concepts",
				zap.Error(err),
			)
			return items, ""
		}
		for _, alias := range known {
			allowed[alias] = struct{}{}
		}

		// And the shop's own kinds. The list above says «парфюм» is a shelf,
		// which it is in a shop that files perfume as «парфюмерная вода» —
		// and a product in one that files a hundred and sixty bottles under
		// exactly that word. A word the shelf uses as a kind, with stock
		// behind it, has a price tag by definition, whatever this file thinks
		// of it: the vocabulary is the shop's to define, and it was read for
		// precisely this question.
		kinds, err := vocab.ProductTypes(ctx)
		if err != nil {
			log.Warn("could not check categories against the shop's kinds",
				zap.Error(err))
		}
		for _, kind := range kinds {
			allowed[strings.ToLower(strings.TrimSpace(kind))] = struct{}{}
		}
	}

	kept := make([]dto.SearchItem, 0, len(items))
	dropped := make([]string, 0, len(suspect))
	for _, item := range items {
		query := strings.ToLower(strings.TrimSpace(item.Query))
		if _, supported := allowed[query]; !supported && isCategory(item.Query) {
			log.Info("dropped a category from the plan", zap.String("query", item.Query))
			dropped = append(dropped, item.Query)
			continue
		}
		kept = append(kept, item)
	}

	if len(dropped) == 0 {
		return kept, ""
	}
	if tajik {
		return kept, fmt.Sprintf(categoryNoteTG, quoteAll(dropped))
	}
	return kept, fmt.Sprintf(categoryNoteRU, quoteAll(dropped))
}

// What the buyer is told when a shelf name was removed. It names the way out —
// saying which product is meant — because a removal with no next step reads as
// the shop refusing the request.
const categoryNoteRU = "Из предложения убрал %s: это название полки, а не " +
	"товара — такого ценника не бывает, и вместо него в список попал бы " +
	"случайный предмет. Напишите, что именно из этого нужно, и я добавлю " +
	"конкретные позиции."

const categoryNoteTG = "Аз пешниҳод %s гирифтам: ин номи раф аст, на номи мол " +
	"— бо чунин ном нархнома нест. Нависед, ки маҳз чӣ лозим аст, ва ман " +
	"позицияҳои мушаххас илова мекунам."
