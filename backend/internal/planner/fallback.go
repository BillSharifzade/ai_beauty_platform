package planner

import (
	"beauty-ai/internal/dto"
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

type Fallback struct {
	primary Planner
	log     *zap.Logger
	onFail  func(ctx context.Context, prompt string)
}

func NewFallback(primary Planner, log *zap.Logger, onFail func(context.Context, string)) *Fallback {
	return &Fallback{primary: primary, log: log, onFail: onFail}
}

// ErrModelDown is the planner saying it could not ask the model at all — a
// failed lookup, a refused connection, a spent rate limit. The service turns
// it into a sentence for the buyer; nothing turns it into a list.
type ErrModelDown struct{ Cause error }

func (e *ErrModelDown) Error() string { return "model unavailable: " + e.Cause.Error() }
func (e *ErrModelDown) Unwrap() error { return e.Cause }

// Plan records what the model could not answer and refuses to answer for it.
//
// An empty plan is an answer, not a failure: the model read the request and
// had nothing to put on the list. A failure is different, and this used to
// degrade to the keyword planner: the sentence split into words, the words
// that happen to appear in product names kept, and a basket built from them.
// «Подберите уход из 5 ступеней, у меня жирная кожа…» became the positions
// «уход» and «кожа», a hair mask and a toner, on a day the resolver could not
// find api.openai.com. A list built out of words is not a degraded answer, it
// is a wrong one wearing the right clothes; the honest answer is that the
// model is down, and the buyer should try again in a minute.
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

	f.log.Warn("planner failed; the buyer is told the model is down",
		zap.String("prompt", prompt),
		zap.Error(err),
	)
	f.miss(ctx, prompt)

	return nil, &ErrModelDown{Cause: err}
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
