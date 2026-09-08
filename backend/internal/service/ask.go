package service

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/planner"
	"context"
	"time"

	"go.uber.org/zap"
)

func (s *Service) Chat(ctx context.Context, req dto.ChatRequest) (*dto.ChatResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	// Same reason as the session handler: what a position was asked for in is
	// only knowable here, before the planner turns it into queries.
	ctx = WithShopperWords(ctx, lastUserMessage(req.Messages))

	plan, err := s.planner.Plan(ctx, req.Messages, req.Source)
	if err != nil {
		return nil, apperr.Unavailable("failed to plan the request", err)
	}

	if plan.Refinement != nil && plan.Refinement.Rescales {
		return &dto.ChatResponse{
			Type: dto.ChatTypeQuestion,
			Refinement: &dto.Refinement{
				Question: plan.Refinement.Question,
				Options:  plan.Refinement.Options,
			},
			Origin: string(plan.Origin),
			Source: plan.Source,
		}, nil
	}

	resp := &dto.ChatResponse{
		Type:    dto.ChatTypeResult,
		Goal:    plan.Goal,
		Origin:  string(plan.Origin),
		Source:  plan.Source,
		Results: []dto.SearchGroup{},
	}
	if plan.Refinement != nil {
		resp.Refinement = &dto.Refinement{
			Question: plan.Refinement.Question,
			Options:  plan.Refinement.Options,
		}
	}

	if src, ok := s.sources.ByCode(string(plan.Source)); ok {
		resp.Disclaimer = src.Disclaimer
	}

	// The planner read the request and had nothing to put on a list. Saying
	// so is the answer; an empty results block leaves the caller to invent a
	// reason for it.
	if len(plan.Items) == 0 {
		resp.Type = dto.ChatTypeNothing
		resp.Reply = emptyPlanReply(plan.Origin)
		return resp, nil
	}

	found, err := s.Search(ctx, dto.SearchRequest{
		Source: plan.Source,
		Limit:  req.Limit,
		Items:  plan.Items,
	})
	if err != nil {
		return nil, err
	}

	// The last look before a person sees it. The judge can only narrow what
	// the deterministic pass already accepted, and a failure here leaves that
	// answer exactly as it was.
	resp.Results = s.judge(ctx, plan.Goal, found.Results)

	return resp, nil
}

func (s *Service) Ask(ctx context.Context, req dto.AskRequest) (*dto.AskResponse, error) {
	if err := s.validate.Struct(req); err != nil {
		return nil, apperr.FromValidator(err)
	}

	chat, err := s.Chat(ctx, dto.ChatRequest{
		Messages: []dto.Message{{Role: dto.RoleUser, Content: req.Prompt}},
		Source:   req.Source,
		Limit:    req.Limit,
	})
	if err != nil {
		return nil, err
	}

	resp := &dto.AskResponse{
		Prompt:     req.Prompt,
		Goal:       chat.Goal,
		Reply:      chat.Reply,
		Origin:     chat.Origin,
		Source:     chat.Source,
		Results:    chat.Results,
		Refinement: chat.Refinement,
		Disclaimer: chat.Disclaimer,
	}
	if resp.Results == nil {
		resp.Results = []dto.SearchGroup{}
	}

	return resp, nil
}

func (s *Service) TopPromptMisses(ctx context.Context, limit int32) (*dto.PromptMissesResponse, error) {
	rows, err := s.store.TopPromptMisses(ctx, s.limitFor(limit))
	if err != nil {
		return nil, apperr.Unavailable("failed to read prompt misses", err)
	}

	misses := make([]dto.PromptMiss, 0, len(rows))
	for _, r := range rows {
		misses = append(misses, dto.PromptMiss{
			Prompt:      r.Prompt,
			Hits:        r.Hits,
			FirstSeenAt: r.FirstSeenAt.Time.Format(time.RFC3339),
			LastSeenAt:  r.LastSeenAt.Time.Format(time.RFC3339),
		})
	}

	return &dto.PromptMissesResponse{Misses: misses}, nil
}

func (s *Service) recordPromptMiss(ctx context.Context, prompt string) {
	if err := s.store.RecordPromptMiss(ctx, prompt); err != nil {
		s.log.Warn("failed to record prompt miss",
			zap.String("prompt", prompt),
			zap.Error(err),
		)
	}
}

func buildPlanner(s *Service) planner.Planner {
	keywords := planner.NewKeywords(s.sources, s.store, s.log)

	if !s.cfg.OpenAI.Enabled() {
		s.log.Warn("OPENAI_API_KEY is not set: prompts will be split into words instead of understood")
		return keywords
	}

	model := planner.NewOpenAI(s.llm, s.sources, s.store, s.log)

	limited := planner.NewRateLimited(model, s.cfg.OpenAI.RateLimitPerMinute, s.log)
	cached := planner.NewCached(s.store, limited, s.sources, s.cfg.OpenAI.Model, s.log)

	return planner.NewFallback(cached, keywords, s.log, s.recordPromptMiss)
}
