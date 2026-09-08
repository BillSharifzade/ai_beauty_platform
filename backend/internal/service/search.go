package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/source"
	"context"
	"fmt"
	"strings"
	"sync"

	"go.uber.org/zap"
)

func (s *Service) Search(ctx context.Context, req dto.SearchRequest) (*dto.SearchResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	if len(req.Items) > s.cfg.Search.MaxTerms {
		return nil, apperr.BadRequest(
			fmt.Sprintf("too many terms: %d, limit is %d", len(req.Items), s.cfg.Search.MaxTerms),
		)
	}

	src, err := s.resolveSource(req.Source)
	if err != nil {
		return nil, err
	}

	// The source decides whether prescription-only products are hidden; a
	// caller may ask for more filtering but never for less.
	excludeRx := req.ExcludeRx || src.ExcludeRx

	limit := s.limitFor(req.Limit)
	groups := make([]dto.SearchGroup, len(req.Items))

	var (
		wg       sync.WaitGroup
		sem      = make(chan struct{}, maxConcurrentTerms)
		errOnce  sync.Once
		firstErr error
	)

	for i, item := range req.Items {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			group, err := s.searchTerm(ctx, src, item, limit, excludeRx)
			if err != nil {
				errOnce.Do(func() { firstErr = err })
				return
			}
			groups[i] = group
		})
	}
	wg.Wait()

	if firstErr != nil {
		return nil, firstErr
	}

	return &dto.SearchResponse{
		Source:  dto.Source(src.Code),
		Results: groups,
	}, nil
}

// searchTerm answers one position of a list.
//
// The request itself decides what counts as found; synonyms only ever offer
// something near it. Searching the request and its synonyms together is what
// produced the worst answers this service gave: the terms were OR-ed, so one
// loose synonym outvoted the phrase that carried the meaning. Asked for
// "горчичный порошок" with the synonym "порошок", the query became
// 'горчичн' & 'порошок' | 'порошок' and came back with sixteen packets of
// washing powder — presented as found, for a shop that stocks no mustard at
// all. The tag layer had the same hole one level up, matching alias = ANY
// (terms), so the synonym "масло" pulled in the whole oil concept and the word
// "кунжутное" was never considered.
//
// Both layers are now asked about the request alone. What a synonym finds is
// kept, but as a substitute, and the position still reads not_found — because
// it is.
func (s *Service) searchTerm(
	ctx context.Context,
	src source.Source,
	item dto.SearchItem,
	limit int32,
	excludeRx bool,
) (dto.SearchGroup, error) {
	group := dto.SearchGroup{
		Query:   item.Query,
		Qty:     item.Qty,
		Unit:    item.Unit,
		Status:  dto.StatusNotFound,
		Matches: []dto.Product{},
	}

	term := strings.TrimSpace(item.Query)
	if term == "" {
		return group, nil
	}

	domain := dto.NormaliseDomain(item.Domain)

	// The request under its own word and under the words the shop may file
	// the same kind under — «духи» is «парфюм» to a shelf. See dto.KindAliases.
	terms := append([]string{term}, dto.KindAliases(term)...)

	found, matchedBy, err := s.lookup(ctx, src, terms, domain, limit, excludeRx)
	if err != nil {
		return group, err
	}
	if len(found) > 0 {
		group.Status = dto.StatusFound
		group.MatchedBy = matchedBy
		group.Matches = found
		return group, nil
	}

	// Nothing on the shelf answers the request. A synonym may still name
	// something close enough to be worth showing, so it is looked up — but it
	// is offered as an alternative the buyer can see is an alternative.
	if synonyms := otherNames(item.Synonyms, term); len(synonyms) > 0 {
		near, _, err := s.lookup(ctx, src, synonyms, domain, limit, excludeRx)
		if err != nil {
			return group, err
		}
		group.Substitutes = near
	}

	// The miss is unmet demand, and this is the only place that knows all
	// three parts of it at once: what was asked for, in whose words, and with
	// which of the buyer's conditions attached.
	s.reportDemand(missEvent{
		source:     src.ID,
		term:       term,
		phrasing:   shopperWords(ctx),
		attributes: itemAttributes(item),
	})
	s.log.Debug("search miss",
		zap.String("term", term),
		zap.String("source", src.Code),
		zap.Int("substitutes", len(group.Substitutes)),
	)

	return group, nil
}

// lookup asks the catalogue about a set of terms, tags first and full text
// second. It reports which layer answered so the caller can say how sure it is.
//
// There is no third, fuzzy layer any more. Trigram similarity over a whole
// product name cannot tell a near-miss from a coincidence — it is what put
// "Ирис" in front of a buyer asking for rice — and on this catalogue it never
// once produced a row that the other two layers had not already found.
func (s *Service) lookup(
	ctx context.Context,
	src source.Source,
	terms []string,
	domain string,
	limit int32,
	excludeRx bool,
) ([]dto.Product, dto.MatchedBy, error) {
	tagRows, err := s.store.SearchProductsByTag(ctx, sqlc.SearchProductsByTagParams{
		Source:    src.ID,
		Terms:     terms,
		Domain:    domain,
		ExcludeRx: excludeRx,
		RowLimit:  limit,
	})
	if err != nil {
		return nil, "", apperr.Unavailable("search failed", err)
	}
	if len(tagRows) > 0 {
		products := make([]dto.Product, 0, len(tagRows))
		for _, r := range tagRows {
			products = append(products, dto.Product{
				Source: dto.Source(src.Code),
				ID:     r.ExtID,
				Name:   r.Name,
				Price:  r.Price,
				Stock:  r.Stock,
				IsRx:   r.IsRx,
			})
		}
		return products, dto.MatchedByTag, nil
	}

	ftsRows, err := s.store.SearchProductsFTS(ctx, sqlc.SearchProductsFTSParams{
		Terms:     terms,
		Source:    src.ID,
		Domain:    domain,
		ExcludeRx: excludeRx,
		RowLimit:  limit,
	})
	if err != nil {
		return nil, "", apperr.Unavailable("search failed", err)
	}
	if len(ftsRows) > 0 {
		products := make([]dto.Product, 0, len(ftsRows))
		for _, r := range ftsRows {
			products = append(products, dto.Product{
				Source: dto.Source(src.Code),
				ID:     r.ExtID,
				Name:   r.Name,
				Price:  r.Price,
				Stock:  r.Stock,
				IsRx:   r.IsRx,
			})
		}
		return products, dto.MatchedByFTS, nil
	}

	return nil, "", nil
}

// otherNames keeps the synonyms that are worth a second look: non-empty, not
// the request repeated back, and not duplicated among themselves.
func otherNames(synonyms []string, term string) []string {
	seen := make(map[string]struct{}, len(synonyms))
	out := make([]string, 0, len(synonyms))

	for _, syn := range synonyms {
		syn = strings.TrimSpace(syn)
		if syn == "" || strings.EqualFold(syn, term) {
			continue
		}
		key := strings.ToLower(syn)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, syn)
	}
	return out
}
