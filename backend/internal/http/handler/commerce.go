package handler

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/commerce"
)

// Commerce exposes the machine-facing storefront.
//
// Mounted outside the browser session middleware and authenticated by an API
// key instead. That separation is the point: an agent is not a logged-in
// person, it holds a credential issued to software, and mixing the two would
// mean a stolen cookie could drive the protocol or a leaked agent key could
// read someone's diary.
type Commerce struct {
	svc *commerce.Service
}

func NewCommerce(svc *commerce.Service) *Commerce { return &Commerce{svc: svc} }

func (c *Commerce) Routes(r chi.Router) {
	r.Route("/commerce", func(m chi.Router) {
		m.Use(c.authenticate)

		m.Get("/manifest", c.Manifest)
		m.Post("/search", c.Search)

		m.Post("/sessions", c.CreateSession)
		m.Get("/sessions/{token}", c.GetSession)
		m.Post("/sessions/{token}/items", c.AddItem)
		m.Post("/sessions/{token}/complete", c.Complete)
		m.Post("/sessions/{token}/cancel", c.Cancel)
	})
}

type agentKey struct{}

func (c *Commerce) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		key = strings.TrimSpace(key)

		agent, err := c.svc.Authenticate(r.Context(), key)
		if err != nil {
			// Deliberately uninformative. A caller with a bad key learns that
			// it is bad, not whether it is close, not which shop it would
			// have reached.
			WriteError(w, r, apperr.Unauthorized("ключ не распознан"))
			return
		}

		ctx := contextWithAgent(r.Context(), agent)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (c *Commerce) Manifest(w http.ResponseWriter, r *http.Request) {
	agent := agentFrom(r)
	sourceID, err := requireSource(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	m, err := c.svc.Manifest(r.Context(), agent, sourceID)
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, m)
}

func (c *Commerce) Search(w http.ResponseWriter, r *http.Request) {
	agent := agentFrom(r)
	sourceID, err := requireSource(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var q commerce.Query
	if err := decodeJSON(w, r, &q); err != nil {
		WriteError(w, r, err)
		return
	}

	res, err := c.svc.Search(r.Context(), agent, sourceID, q)
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (c *Commerce) CreateSession(w http.ResponseWriter, r *http.Request) {
	agent := agentFrom(r)
	sourceID, err := requireSource(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var body struct {
		MandateID *int64 `json:"mandate_id,omitempty"`
	}
	// A body is optional here: a session with no mandate is legitimate for an
	// agent that only ever prices baskets a person then pays for themselves.
	_ = decodeJSON(w, r, &body)

	session, err := c.svc.CreateSession(r.Context(), agent, sourceID, body.MandateID,
		r.Header.Get("Idempotency-Key"))
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusCreated, session)
}

func (c *Commerce) GetSession(w http.ResponseWriter, r *http.Request) {
	session, err := c.svc.GetSession(r.Context(), agentFrom(r), chi.URLParam(r, "token"))
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (c *Commerce) AddItem(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ProductID int64 `json:"product_id"`
		Qty       int   `json:"qty"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		WriteError(w, r, err)
		return
	}

	session, err := c.svc.AddItem(r.Context(), agentFrom(r),
		chi.URLParam(r, "token"), body.ProductID, body.Qty)
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (c *Commerce) Complete(w http.ResponseWriter, r *http.Request) {
	session, err := c.svc.Complete(r.Context(), agentFrom(r), chi.URLParam(r, "token"))
	if err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, session)
}

func (c *Commerce) Cancel(w http.ResponseWriter, r *http.Request) {
	if err := c.svc.Cancel(r.Context(), agentFrom(r), chi.URLParam(r, "token")); err != nil {
		WriteError(w, r, translate(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

// translate maps the service's sentinel errors onto HTTP.
//
// Anything unrecognised becomes a 400 with its own message rather than a 500:
// every remaining error in this package is a statement about the caller's
// request — an empty basket, an expired quote, a mandate that does not stretch
// — and reporting those as server faults would send agents into a retry loop
// against a request that will never succeed.
func translate(err error) error {
	switch {
	case errors.Is(err, commerce.ErrUnauthorised):
		return apperr.Unauthorized("ключ не распознан")
	case errors.Is(err, commerce.ErrForbidden):
		return apperr.Forbidden("этому агенту такое действие не разрешено")
	case errors.Is(err, commerce.ErrNotFound):
		return apperr.NotFound("не найдено")
	case errors.Is(err, commerce.ErrExpired):
		return apperr.Conflict(err.Error())
	default:
		return apperr.BadRequest(err.Error())
	}
}

// requireSource is the strict form, for the machine-facing protocol.
//
// An agent must name the shop it is buying from. The lenient fallback the
// browser gets — "whichever shop is live" — would mean a caller could place an
// order against a branch it never named, and find out which one from the
// delivery. A person's chat can be answered by the shop's own default; a
// purchase cannot.
func requireSource(r *http.Request) (int16, error) {
	raw := r.URL.Query().Get("source")
	if raw == "" {
		return 0, apperr.Validation("укажите магазин в параметре source", nil)
	}
	v, err := strconv.ParseInt(raw, 10, 16)
	if err != nil {
		return 0, apperr.Validation("source должен быть числовым идентификатором магазина", nil)
	}
	return int16(v), nil
}

func agentIDParam(r *http.Request) (int64, error) {
	raw := chi.URLParam(r, "agentID")
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil {
		return 0, apperr.Validation("некорректный идентификатор агента", nil)
	}
	return v, nil
}

/* ---- Agent in the request context --------------------------------------
 *
 * A private key type so nothing outside this package can set or read it. The
 * agent is established once, by the middleware, and every handler below takes
 * it from there rather than re-reading the header — which is what stops a
 * handler being written that trusts a header the middleware never checked.
 */

func contextWithAgent(ctx context.Context, a *commerce.Agent) context.Context {
	return context.WithValue(ctx, agentKey{}, a)
}

func agentFrom(r *http.Request) *commerce.Agent {
	a, _ := r.Context().Value(agentKey{}).(*commerce.Agent)
	return a
}
