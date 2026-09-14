package service

import (
	"beauty-ai/internal/auth"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/planner"
	"beauty-ai/internal/retrieve"
	"beauty-ai/internal/secret"
	"beauty-ai/internal/source"
	"context"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/go-playground/validator/v10"
	"go.uber.org/zap"
)

const maxConcurrentTerms = 8

// assistTimeout bounds one admin-side model call.
const assistTimeout = 90 * time.Second

type Service struct {
	cfg      *config.Config
	store    *db.Store
	validate *validator.Validate
	planner  planner.Planner
	issuer   *auth.Issuer
	sources  *source.Registry
	secrets  *secret.Box
	llm      *llm.Client
	assist   *llm.Client
	light    *llm.Client
	log      *zap.Logger

	// How the catalogue is searched by what a buyer typed: brands in the
	// buyer's spelling, names by similarity, words by stem, meaning by
	// embedding. Shared by the consultation and the planner's candidates.
	retriever *retrieve.Retriever

	// Query vectors by their text, for the card ranking. See queryVector.
	embedMu    sync.Mutex
	embedCache map[string][]float32

	misses chan missEvent
}

func New(ctx context.Context, cfg *config.Config, store *db.Store, log *zap.Logger) *Service {
	box, err := secret.NewBox(cfg.Auth.EncryptionKey)
	if err != nil {
		// A malformed key is a configuration mistake, not a runtime condition:
		// carry on with an unconfigured box so the failure surfaces the moment
		// someone tries to store a credential, with a message that says why.
		log.Error("encryption key is unusable", zap.Error(err))
		box = &secret.Box{}
	}
	if !box.Configured() {
		log.Warn("ENCRYPTION_KEY is not set: connecting a shop database will be refused")
	}

	svc := &Service{
		cfg:      cfg,
		store:    store,
		validate: newValidator(),
		issuer:   auth.NewIssuer(cfg.Auth.JWTSecret),
		sources:  source.NewRegistry(),
		secrets:  box,
		// The planner's timeout is short because a buyer is watching a spinner.
		llm: llm.New(llm.Config{
			APIKey:      cfg.OpenAI.APIKey,
			Model:       cfg.OpenAI.Model,
			Endpoint:    cfg.OpenAI.Endpoint,
			Temperature: cfg.OpenAI.Temperature,
			Timeout:     time.Duration(cfg.OpenAI.TimeoutSeconds) * time.Second,
		}),
		// The consultation. It answers the buyer in words they read, so it runs
		// on the dialogue model like the planner — but it sends the whole fact
		// sheet and may be asked for a comparison of several products, which is
		// a long answer rather than a chat bubble. Hence the longer deadline.
		assist: llm.New(llm.Config{
			APIKey:      cfg.OpenAI.APIKey,
			Model:       cfg.OpenAI.Model,
			Endpoint:    cfg.OpenAI.Endpoint,
			Temperature: cfg.OpenAI.Temperature,
			Timeout:     assistTimeout,
		}),
		// Admin work — reading a table, grouping a whole catalogue, judging a
		// finished list — sends far more text and nobody is waiting on a chat
		// bubble, so it gets room to finish instead of failing at ten seconds.
		//
		// And it runs on the cheap model. What comes back here is a column
		// name, a product type or a yes/no verdict, repeated over an entire
		// catalogue; the buyer never sees the sentence, only its effect. The
		// two clients are otherwise identical, which is why the difference is
		// worth stating out loud rather than leaving to be noticed.
		light: llm.New(llm.Config{
			APIKey:      cfg.OpenAI.APIKey,
			Model:       cfg.OpenAI.LightModel(),
			Endpoint:    cfg.OpenAI.LightEndpoint(),
			Temperature: cfg.OpenAI.Temperature,
			Timeout:     assistTimeout,
		}),
		log:    log,
		misses: make(chan missEvent, cfg.Search.MissBuffer),
	}

	// Sources must be in memory before the first request: the planner prompt
	// and every search resolve through the registry.
	if err := svc.loadSources(ctx); err != nil {
		log.Error("failed to load sources", zap.Error(err))
	}

	svc.retriever = retrieve.New(store.Pool(), func(ctx context.Context, text string) ([]float32, error) {
		vecs, err := svc.llm.Embed(ctx, []string{text})
		if err != nil || len(vecs) == 0 {
			return nil, err
		}
		return vecs[0], nil
	})

	svc.planner = buildPlanner(svc)

	go svc.recordMisses(ctx)
	go svc.refreshSources(ctx)
	go svc.runSyncLoop(ctx)
	go svc.ensureBrandAliases(ctx)

	return svc
}

func (s *Service) limitFor(requested int32) int32 {
	if requested <= 0 {
		return s.cfg.Search.DefaultLimit
	}
	if requested > s.cfg.Search.MaxLimit {
		return s.cfg.Search.MaxLimit
	}
	return requested
}

func (s *Service) Ping(ctx context.Context) error {
	return s.store.Ping(ctx)
}

func newValidator() *validator.Validate {
	v := validator.New(validator.WithRequiredStructEnabled())
	v.RegisterTagNameFunc(func(fld reflect.StructField) string {
		name, _, _ := strings.Cut(fld.Tag.Get("json"), ",")
		if name == "-" {
			return ""
		}
		return name
	})
	return v
}
