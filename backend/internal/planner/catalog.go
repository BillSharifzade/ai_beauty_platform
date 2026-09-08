package planner

import (
	"beauty-ai/internal/dto"
	"beauty-ai/internal/source"
	"fmt"
	"strings"
)

// Catalog is the planner's read-only view of the shops it may route to. It is
// an interface so the planner never reaches into the database, and so the set
// of shops can change while the process runs.
type Catalog interface {
	Live() []source.Source
	LiveInCategory(category string) []source.Source
	ByCode(code string) (source.Source, bool)
	ByID(id int16) (source.Source, bool)
}

// fallbackSource is used when the model names a shop that does not exist, or
// when nothing narrowed the choice. Preferring a grocery keeps the old
// behaviour: most prompts are shopping lists, not symptoms.
func fallbackSource(catalog Catalog) (source.Source, bool) {
	if groceries := catalog.LiveInCategory(source.CategoryGrocery); len(groceries) > 0 {
		return groceries[0], true
	}
	if live := catalog.Live(); len(live) > 0 {
		return live[0], true
	}
	return source.Source{}, false
}

// resolve turns whatever the model or the caller named into a live source,
// falling back rather than failing: an unknown shop should still produce a
// list, just from somewhere sensible.
func resolve(catalog Catalog, code dto.Source) (source.Source, bool) {
	if code != "" {
		if found, ok := catalog.ByCode(string(code)); ok && found.IsLive() {
			return found, true
		}
	}
	return fallbackSource(catalog)
}

// describe renders the shop list the model chooses from. Only live shops are
// listed, so a draft shop can never end up in a buyer's results.
func describe(sources []source.Source) string {
	var b strings.Builder
	for _, s := range sources {
		description := strings.TrimSpace(s.Description)
		if description == "" {
			description = s.Name
		}
		fmt.Fprintf(&b, "- %s (%s): %s\n", s.Code, s.Name, description)
	}
	return b.String()
}

func codesOf(sources []source.Source) []string {
	codes := make([]string, 0, len(sources))
	for _, s := range sources {
		codes = append(codes, s.Code)
	}
	return codes
}
