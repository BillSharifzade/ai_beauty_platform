package planner

import (
	"context"
	"errors"
	"testing"

	"beauty-ai/internal/dto"
	"go.uber.org/zap"
)

type failingPlanner struct{ err error }

func (f failingPlanner) Plan(context.Context, []dto.Message, dto.Source) (*Plan, error) {
	return nil, f.err
}

// A model that cannot be reached is reported, not replaced by a basket of
// words: the keyword fallback is gone from this path.
func TestFallbackReportsModelDown(t *testing.T) {
	cause := errors.New("dial tcp: lookup api.openai.com: server misbehaving")
	missed := ""
	f := NewFallback(failingPlanner{err: cause}, zap.NewNop(), func(_ context.Context, prompt string) { missed = prompt })

	plan, err := f.Plan(context.Background(), []dto.Message{{Role: dto.RoleUser, Content: "подберите уход, жирная кожа"}}, "")
	if plan != nil {
		t.Fatalf("expected no plan, got %+v", plan)
	}
	var down *ErrModelDown
	if !errors.As(err, &down) || !errors.Is(err, cause) {
		t.Fatalf("expected ErrModelDown wrapping the cause, got %v", err)
	}
	if missed != "подберите уход, жирная кожа" {
		t.Fatalf("the miss was not recorded: %q", missed)
	}
}
