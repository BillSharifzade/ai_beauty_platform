package main

import (
	"beauty-ai/internal/commerce"
	"beauty-ai/internal/config"
	"beauty-ai/internal/db"
	"beauty-ai/internal/dto"
	"beauty-ai/internal/http/handler"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/llm"
	"beauty-ai/internal/logger"
	"beauty-ai/internal/service"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/go-chi/chi/v5"
	chimiddleware "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"go.uber.org/zap"
)

const (
	readHeaderTimeout = 5 * time.Second
	readTimeout       = 15 * time.Second
	writeTimeout = 5 * time.Minute // a free hosted planner can take a minute or two
	idleTimeout       = 60 * time.Second
	shutdownTimeout   = 10 * time.Second
)

func main() {
	os.Exit(run())
}

func run() int {
	cfg, err := config.Load()
	if err != nil {
		println("failed to load config:", err.Error())
		return 1
	}

	log := logger.Init(logger.Config{
		Level:     cfg.App.LogLevel,
		Service:   cfg.App.Name,
		Env:       cfg.App.Env,
		AddSource: false,
	})
	defer func() {
		_ = log.Sync()
	}()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.NewPool(ctx, cfg.Database.URL())
	if err != nil {
		log.Error("failed to create database pool", zap.Error(err))
		return 1
	}
	defer pool.Close()

	if err := db.Migrate(ctx, pool, cfg.Database.URL(), log); err != nil {
		log.Error("migration failed", zap.Error(err))
		return 1
	}

	store := db.NewStore(pool)

	svc := service.New(ctx, cfg, store, log)
	h := handler.New(svc, cfg.Auth.CookieSecure)

	// The beauty-specific routes carry their own dependencies rather than
	// being folded into the inherited Service, which already knows about
	// carts, sessions, sync and the planner.
	beauty := handler.NewBeauty(pool, llm.New(llm.Config{
		APIKey:      cfg.OpenAI.APIKey,
		Model:       cfg.OpenAI.Model,
		Endpoint:    cfg.OpenAI.Endpoint,
		Temperature: cfg.OpenAI.Temperature,
		// Longer than the planner's: reading a label off a photograph and
		// transcribing thirty seconds of speech both take appreciably more
		// than answering a text prompt, and a buyer who has just recorded a
		// voice note is willing to wait for it.
		Timeout: 90 * time.Second,
	}))

	r := chi.NewRouter()
	r.Use(chimiddleware.RequestID)
	r.Use(chimiddleware.Recoverer)
	r.Use(appmiddleware.Logger(log))
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins: []string{"*"},
		AllowedMethods: []string{
			http.MethodGet, http.MethodPost, http.MethodPut,
			http.MethodDelete, http.MethodOptions,
		},
		AllowedHeaders: []string{"Accept", "Content-Type"},
		MaxAge:         300,
	}))

	r.Get("/health", h.Health)

	r.Post("/auth/register", h.Register)
	r.Post("/auth/login", h.Login)
	r.Post("/auth/logout", h.Logout)

	r.Group(func(private chi.Router) {
		private.Use(appmiddleware.Auth(svc, handler.WriteAuthError))

		private.Get("/auth/me", h.Me)

		// Photographs, voice and the skin diary. Behind auth because all three
		// are about one person: a diary is personal, and a recognition request
		// carries a photograph of someone's bathroom shelf.
		// The diary's photos use the chat service's files store, marked private.
		beauty.Upload = svc.SaveUpload
		beauty.MarkPrivate = svc.MarkPrivate
		beauty.Routes(private)

		// Hayat Refresh: the buyer's side of the take-back programme. The
		// counter's side is mounted under the admin role below.
		refreshH := handler.NewRefresh(pool)
		refreshH.Routes(private)

		private.Get("/chat/suggestions", h.Suggestions)

		// What runs out and what to do about it, and the notification centre.
		private.Get("/me/lifecycle", h.Lifecycle)
		private.Post("/me/lifecycle/{lifecycleID}/answer", h.AnswerLifecycle)
		private.Get("/me/notifications", h.Notifications)
		private.Get("/me/profile", h.Profile360)
		private.Get("/products/{productID}/guide", h.ProductGuide)

		// What buyers say. Reading is open to any signed-in person; writing
		// is checked against their purchases inside the service.
		private.Get("/products/{productID}/reviews", h.ProductReviews)
		private.Post("/products/{productID}/reviews", h.SaveReview)
		private.Delete("/products/{productID}/reviews/mine", h.DeleteMyReview)
		private.Get("/reviews/summary", h.ReviewSummaries)
		private.Get("/me/purchases", h.Purchases)
		private.Post("/me/files", h.UploadReviewPhoto)
		private.Get("/me/progress/narrative", h.ProgressNarrative)
		private.Get("/me/recommendations", h.Recommendations)
		private.Post("/me/notes", h.AddNote)
		private.Delete("/me/notes/{noteID}", h.DeleteNote)
		private.Put("/me/settings", h.SetMemory)
		private.Post("/me/events", h.RecordEvent)
		private.Get("/me/alerts", h.PriceAlerts)
		private.Post("/products/{productID}/alert", h.SetPriceAlert)
		private.Delete("/products/{productID}/alert", h.DeletePriceAlert)
		private.Get("/me/family", h.Family)
		private.Post("/me/family", h.SaveFamilyMember)
		private.Put("/me/family/{memberID}", h.SaveFamilyMember)
		private.Delete("/me/family/{memberID}", h.DeleteFamilyMember)
		private.Post("/sessions/{sessionID}/messages/{messageID}/vote", h.VoteMessage)
		private.Post("/me/notifications/{notificationID}", h.MarkNotification)
		private.Post("/sessions", h.CreateSession)
		private.Get("/sessions", h.ListSessions)
		private.Get("/sessions/{sessionID}", h.GetSession)
		private.Delete("/sessions/{sessionID}", h.DeleteSession)
		private.Post("/sessions/{sessionID}/messages", h.SendMessage)

		// The two ways out of the questions, and the one way into a basket.
		private.Post("/sessions/{sessionID}/approve", h.ApprovePlan)
		private.Post("/sessions/{sessionID}/skip-questions", h.SkipQuestions)

		// The way out of a chat that has been closed for good.
		private.Post("/sessions/{sessionID}/spinoff", h.Spinoff)

		private.Get("/sessions/{sessionID}/cart", h.GetCart)
		private.Delete("/sessions/{sessionID}/cart", h.ClearCart)
		private.Post("/cart/items/{itemID}/select", h.SelectProduct)
		private.Post("/cart/items/{itemID}/exclude", h.ExcludeCartItem)
		private.Post("/cart/items/{itemID}/alternative", h.AddAlternative)
		private.Delete("/cart/items/{itemID}", h.DeleteCartItem)
		private.Post("/sessions/{sessionID}/cart/confirm", h.ConfirmCart)

		// The one place the assistant speaks first. GET reports what it would
		// say and writes nothing; POST is what actually puts a message in the
		// buyer's chat, and the client calls it when the chat opens.
		private.Get("/repeat/nudge", h.DueRepeat)
		private.Get("/repeat/mine", h.MyRepeat)
		private.Post("/repeat/nudge", h.SendRepeatNudge)

		// The admin panel. A local admin reaches it for the shops they own or
		// were granted; what they may see is decided per request inside the
		// service, not by the route.
		private.Group(func(admin chi.Router) {
			admin.Use(appmiddleware.RequireRole(
				svc, handler.WriteError, dto.RoleAdmin, dto.RoleSuperadmin,
			))

			admin.Get("/admin/sources", h.ListSources)
			admin.Post("/admin/sources", h.CreateSource)
			admin.Put("/admin/sources/{sourceID}", h.UpdateSource)

			admin.Put("/admin/sources/{sourceID}/connection", h.SaveConnection)
			admin.Post("/admin/sources/{sourceID}/inspect", h.InspectSource)
			admin.Post("/admin/sources/{sourceID}/tables", h.ListSourceTables)

			admin.Post("/admin/sources/{sourceID}/sync", h.SyncSource)
			admin.Post("/admin/sources/{sourceID}/upload", h.UploadCSV)
			admin.Get("/admin/sources/{sourceID}/runs", h.SyncHistory)

			admin.Post("/admin/sources/{sourceID}/concepts/suggest", h.SuggestConcepts)
			admin.Post("/admin/sources/{sourceID}/concepts", h.ApplyConcepts)
			admin.Post("/admin/sources/{sourceID}/concepts/all", h.TagCatalogue)

			admin.Post("/admin/sources/{sourceID}/enrich", h.EnrichSource)

			admin.Get("/admin/catalogue", h.Catalogue)

			// The one column of a product a person owns rather than a sync.
			// Everything else in the catalogue arrives from the shop's own
			// system and is read-only here; the label on the box is not in
			// that system, and until somebody types it the assistant has to
			// tell every buyer who asks that it does not know.
			admin.Patch("/admin/products/{productID}/ingredients", h.SetIngredients)

			// What the autopilot did, and why. Behind the same role gate as
			// the catalogue: this is the shop's own operating data.
			handler.NewAnalytics(pool, llm.New(llm.Config{
				APIKey:      cfg.OpenAI.APIKey,
				Model:       cfg.OpenAI.Model,
				Endpoint:    cfg.OpenAI.Endpoint,
				Temperature: cfg.OpenAI.Temperature,
				Timeout:     90 * time.Second,
			})).Routes(admin)

			refreshH.AdminRoutes(admin)

			admin.Get("/misses", h.Misses)
			admin.Get("/prompt-misses", h.PromptMisses)
			admin.Get("/admin/prompts", h.TopPrompts)
			admin.Get("/admin/lifecycle/defaults", h.LifecycleDefaults)
			admin.Put("/admin/lifecycle/defaults/{step}", h.SetLifecycleDefault)
			admin.Patch("/admin/products/{productID}/lifecycle", h.SetProductLifecycle)
			admin.Post("/admin/lifecycle/rebuild", h.RebuildLifecycles)
			admin.Post("/admin/files", h.UploadFile)
			admin.Put("/admin/products/{productID}/guide", h.SaveProductGuide)
		})

		// Everything that changes who may do what, plus the demo catalogue
		// loader, stays with the superadmin.
		private.Group(func(owner chi.Router) {
			owner.Use(appmiddleware.RequireRole(svc, handler.WriteError, dto.RoleSuperadmin))

			owner.Get("/admin/users", h.ListAdminUsers)
			owner.Get("/admin/users/{userID}/profile", h.AdminProfile360)
			owner.Post("/admin/users/{userID}/notes", h.AdminAddNote)
			owner.Put("/admin/users/{userID}/role", h.SetUserRole)

			// Binding an account to a shopper id in the sales history hands
			// that account somebody's purchase record, so it sits with the
			// role changes rather than with the shop admin's screens.
			owner.Post("/admin/users/{userID}/customer-ref", h.SetCustomerRef)
			owner.Post("/admin/users/{userID}/grants", h.GrantAccess)
			owner.Delete("/admin/users/{userID}/grants/{sourceID}", h.RevokeAccess)

			owner.Get("/setup/status", h.SetupStatus)
		})
	})

	// The machine-facing storefront. Outside the browser session middleware
	// and authenticated by an API key instead: an agent is software holding a
	// credential, not a person holding a cookie, and letting either stand in
	// for the other would mean a stolen cookie could drive the protocol.
	handler.NewCommerce(commerce.NewService(pool)).Routes(r)

	// Uploaded files — guide photos and videos — by unguessable id.
	r.Get("/files/{fileID}", h.ServeFile)

	r.Post("/chat", h.Chat)
	r.Post("/ask", h.Ask)
	r.Post("/search", h.Search)

	srv := &http.Server{
		Addr:              net.JoinHostPort(cfg.App.Host, cfg.App.Port),
		Handler:           r,
		ReadHeaderTimeout: readHeaderTimeout,
		ReadTimeout:       readTimeout,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       idleTimeout,
	}

	serverErr := make(chan error, 1)
	go func() {
		log.Info("http server started",
			zap.String("addr", srv.Addr),
			zap.String("version", cfg.App.Version),
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	select {
	case err := <-serverErr:
		log.Error("http server failed", zap.Error(err))
		return 1
	case <-ctx.Done():
		log.Info("shutdown signal received")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Error("graceful shutdown failed", zap.Error(err))
		return 1
	}

	log.Info("shutdown complete")
	return 0
}
