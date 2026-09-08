package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/db/sqlc"
	"beauty-ai/internal/dto"
	"context"
	"time"

	"go.uber.org/zap"
)

const missWriteTimeout = 3 * time.Second

type missEvent struct {
	source int16
	term   string

	// phrasing is the sentence the shopper typed, and attributes the wishes
	// the planner did resolve out of it. Both are evidence for the demand
	// report and neither is required: a miss recorded without them still
	// counts, which is what every caller outside the chat does.
	phrasing   string
	attributes []string
}

// reportDemand records a thing the shop was asked for and does not have.
//
// The term is normalised here rather than at the call sites, because it is the
// primary key of the row: case and spacing were the only thing separating
// «Мицеллярная вода» from «мицеллярная  вода», and a report that splits one
// shelf gap across three rows has already lost the count it exists to give.
func (s *Service) reportDemand(ev missEvent) {
	ev.term = normaliseTerm(ev.term)
	if ev.term == "" {
		return
	}

	select {
	case s.misses <- ev:
	default:
		s.log.Debug("miss buffer full, dropping term", zap.String("term", ev.term))
	}
}

func (s *Service) recordMisses(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-s.misses:
			s.writeMiss(ev)
		}
	}
}

func (s *Service) writeMiss(ev missEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), missWriteTimeout)
	defer cancel()

	err := s.store.RecordSearchMiss(ctx, sqlc.RecordSearchMissParams{
		Source: ev.source,
		Term:   ev.term,
	})
	if err != nil {
		s.log.Warn("failed to record search miss",
			zap.String("term", ev.term),
			zap.Int16("source", ev.source),
			zap.Error(err),
		)
		return
	}

	// The count is the record; the words are what make it actionable. Written
	// second so a failure here cannot cost the count.
	if ev.phrasing != "" || len(ev.attributes) > 0 {
		s.recordDemandContext(ctx, ev)
	}
}

func (s *Service) TopMisses(ctx context.Context, source dto.Source, limit int32) (*dto.MissesResponse, error) {
	src, err := s.resolveSource(source)
	if err != nil {
		return nil, err
	}

	rows, err := s.store.TopSearchMisses(ctx, sqlc.TopSearchMissesParams{
		Source:   src.ID,
		RowLimit: s.limitFor(limit),
	})
	if err != nil {
		return nil, apperr.Unavailable("failed to read search misses", err)
	}

	misses := make([]dto.Miss, 0, len(rows))
	for _, r := range rows {
		misses = append(misses, dto.Miss{
			Term:        r.Term,
			Hits:        r.Hits,
			FirstSeenAt: r.FirstSeenAt.Time.Format(time.RFC3339),
			LastSeenAt:  r.LastSeenAt.Time.Format(time.RFC3339),
		})
	}

	return &dto.MissesResponse{Source: source, Misses: misses}, nil
}
