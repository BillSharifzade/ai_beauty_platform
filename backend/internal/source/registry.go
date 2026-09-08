// Package source keeps the catalogue sources the assistant can search.
//
// Sources used to be a two-value constant in Go, repeated in the planner
// prompt and in every migration. They now live in the database so that a shop
// can be connected without a deploy, and this registry is the read-side cache
// the request path uses instead of querying on every search.
package source

import (
	"slices"
	"strings"
	"sync"
)

type Status string

const (
	// StatusDraft means the source syncs but stays invisible to buyers.
	StatusDraft Status = "draft"
	// StatusLive means buyers can search it.
	StatusLive Status = "live"
	// StatusDisabled means neither.
	StatusDisabled Status = "disabled"
)

// Categories the planner reasons about directly. Any other category is still
// valid — it simply gets no special handling.
const (
	CategoryGrocery  = "grocery"
	CategoryPharmacy = "pharmacy"
)

type Source struct {
	ID          int16
	Code        string
	Name        string
	Category    string
	Description string
	Disclaimer  string
	ExcludeRx   bool
	Status      Status
}

func (s Source) IsLive() bool { return s.Status == StatusLive }

// Registry is safe for concurrent use: request handlers read it while the
// background refresh replaces it wholesale.
type Registry struct {
	mu      sync.RWMutex
	byID    map[int16]Source
	byCode  map[string]Source
	ordered []Source
}

func NewRegistry() *Registry {
	return &Registry{
		byID:   map[int16]Source{},
		byCode: map[string]Source{},
	}
}

// Replace swaps the whole set atomically. Callers pass the full list; there is
// no partial update, so a source deleted in the database disappears here too.
func (r *Registry) Replace(sources []Source) {
	byID := make(map[int16]Source, len(sources))
	byCode := make(map[string]Source, len(sources))
	ordered := make([]Source, 0, len(sources))

	for _, s := range sources {
		byID[s.ID] = s
		byCode[s.Code] = s
		ordered = append(ordered, s)
	}

	slices.SortFunc(ordered, func(a, b Source) int { return int(a.ID) - int(b.ID) })

	r.mu.Lock()
	defer r.mu.Unlock()

	r.byID = byID
	r.byCode = byCode
	r.ordered = ordered
}

func (r *Registry) ByID(id int16) (Source, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	s, ok := r.byID[id]
	return s, ok
}

func (r *Registry) ByCode(code string) (Source, bool) {
	code = strings.TrimSpace(strings.ToLower(code))

	r.mu.RLock()
	defer r.mu.RUnlock()

	s, ok := r.byCode[code]
	return s, ok
}

// All returns every source, including draft and disabled ones. Admin screens
// want this; the buyer-facing path wants Live.
func (r *Registry) All() []Source {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return slices.Clone(r.ordered)
}

// Live returns the sources a buyer is allowed to search.
func (r *Registry) Live() []Source {
	r.mu.RLock()
	defer r.mu.RUnlock()

	live := make([]Source, 0, len(r.ordered))
	for _, s := range r.ordered {
		if s.IsLive() {
			live = append(live, s)
		}
	}
	return live
}

// LiveInCategory narrows the candidates before the planner sees them, so the
// prompt carries a handful of descriptions instead of every connected shop.
func (r *Registry) LiveInCategory(category string) []Source {
	category = strings.TrimSpace(strings.ToLower(category))

	r.mu.RLock()
	defer r.mu.RUnlock()

	out := make([]Source, 0, len(r.ordered))
	for _, s := range r.ordered {
		if s.IsLive() && strings.EqualFold(s.Category, category) {
			out = append(out, s)
		}
	}
	return out
}

// Len reports how many sources are known, so callers can tell "not loaded yet"
// from "loaded and empty".
func (r *Registry) Len() int {
	r.mu.RLock()
	defer r.mu.RUnlock()

	return len(r.ordered)
}
