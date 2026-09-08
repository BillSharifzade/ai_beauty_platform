package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/source"
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
)

// sourceRefreshInterval is how long an admin change to a source takes to reach
// the request path. Short enough that flipping a shop to live feels immediate,
// long enough that the query is noise.
const sourceRefreshInterval = 30 * time.Second

func (s *Service) loadSources(ctx context.Context) error {
	rows, err := s.store.ListSources(ctx)
	if err != nil {
		return fmt.Errorf("list sources: %w", err)
	}

	sources := make([]source.Source, 0, len(rows))
	for _, r := range rows {
		sources = append(sources, source.Source{
			ID:          r.ID,
			Code:        r.Code,
			Name:        r.Name,
			Category:    r.Category,
			Description: r.Description,
			Disclaimer:  r.Disclaimer,
			ExcludeRx:   r.ExcludeRx,
			Status:      source.Status(r.Status),
		})
	}

	s.sources.Replace(sources)
	return nil
}

func (s *Service) refreshSources(ctx context.Context) {
	ticker := time.NewTicker(sourceRefreshInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.loadSources(ctx); err != nil {
				s.log.Warn("failed to refresh sources", zap.Error(err))
			}
		}
	}
}

// resolveSource turns a source code from a request or a plan into a source a
// buyer is allowed to search. Draft and disabled sources are rejected here,
// which is the single place that decision is made.
func (s *Service) resolveSource(code dto.Source) (source.Source, error) {
	if code == "" {
		return source.Source{}, apperr.BadRequest("source is required")
	}

	found, ok := s.sources.ByCode(string(code))
	if !ok {
		return source.Source{}, apperr.BadRequest(fmt.Sprintf("unknown source: %s", code))
	}
	if !found.IsLive() {
		return source.Source{}, apperr.BadRequest(fmt.Sprintf("source is not available: %s", code))
	}

	return found, nil
}

// Sources exposes the registry to the planner without handing it the store.
func (s *Service) Sources() *source.Registry { return s.sources }
