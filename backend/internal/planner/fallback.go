package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

type Fallback struct {
	primary   Planner
	secondary Planner
	log       *zap.Logger
	onFail    func(ctx context.Context, prompt string)
}

func NewFallback(primary, secondary Planner, log *zap.Logger, onFail func(context.Context, string)) *Fallback {
	return &Fallback{primary: primary, secondary: secondary, log: log, onFail: onFail}
}

// Plan degrades to keywords only when the model could not answer at all.
//
// An empty plan is an answer, not a failure: the model read the request and
// had nothing to put on the list. Splitting the phrase into words in that case
// is what turned "собираюсь в сша, что мне купить?" into a list of "собираюсь"
// and "сша" — two words no shop stocks, presented as a task half done.
func (f *Fallback) Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error) {
	prompt := lastUserMessage(messages)

	plan, err := f.primary.Plan(ctx, messages, source)
	if err == nil {
		if len(plan.Items) == 0 && plan.Refinement == nil {
			// Worth recording even though nothing broke: a prompt the model
			// declines to turn into a list is exactly what the shop should
			// see in the misses report.
			f.log.Info("planner returned an empty plan",
				zap.String("prompt", prompt),
			)
			f.miss(ctx, prompt)
		}
		return plan, nil
	}

	f.log.Warn("planner failed, falling back to keywords",
		zap.String("prompt", prompt),
		zap.Error(err),
	)
	f.miss(ctx, prompt)

	return f.secondary.Plan(ctx, messages, source)
}

func (f *Fallback) miss(ctx context.Context, prompt string) {
	if f.onFail != nil {
		f.onFail(ctx, prompt)
	}
}

var _ Planner = (*Fallback)(nil)

type RateLimited struct {
	inner   Planner
	perMin  int
	log     *zap.Logger
	mu      sync.Mutex
	window  time.Time
	counter int
}

func NewRateLimited(inner Planner, perMinute int, log *zap.Logger) *RateLimited {
	return &RateLimited{inner: inner, perMin: perMinute, log: log}
}

type ErrRateLimited struct{ Limit int }

func (e *ErrRateLimited) Error() string {
	return "planner rate limit reached"
}

func (r *RateLimited) Plan(ctx context.Context, messages []dto.Message, source dto.Source) (*Plan, error) {
	if r.perMin > 0 && !r.allow() {
		r.log.Warn("model call budget for this minute is spent",
			zap.Int("limit_per_minute", r.perMin),
		)
		return nil, &ErrRateLimited{Limit: r.perMin}
	}

	return r.inner.Plan(ctx, messages, source)
}

func (r *RateLimited) allow() bool {
	r.mu.Lock()
	defer r.mu.Unlock()

	now := time.Now()
	if now.Sub(r.window) >= time.Minute {
		r.window = now
		r.counter = 0
	}

	if r.counter >= r.perMin {
		return false
	}

	r.counter++
	return true
}

var _ Planner = (*RateLimited)(nil)
