package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/apperr"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/refresh"
)

// Refresh is the take-back programme over HTTP: the buyer's three routes behind the
// ordinary sign-in, the counter's three behind the admin role.
type Refresh struct {
	pool *pgxpool.Pool
	svc  *refresh.Service
}

func NewRefresh(pool *pgxpool.Pool) *Refresh {
	return &Refresh{pool: pool, svc: refresh.New(pool)}
}

// Routes is the buyer's side.
func (h *Refresh) Routes(r chi.Router) {
	r.Get("/refresh", h.Summary)
	r.Post("/refresh/returns", h.Declare)
	r.Delete("/refresh/returns/{returnID}", h.Cancel)
}

// AdminRoutes is the counter's side.
func (h *Refresh) AdminRoutes(r chi.Router) {
	r.Get("/analytics/refresh", h.Stats)
	r.Get("/analytics/refresh/returns", h.List)
	r.Post("/analytics/refresh/returns/{returnID}/decide", h.Decide)
}

func (h *Refresh) Summary(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tenantID, err := h.svc.Tenant(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	sum, err := h.svc.Summary(r.Context(), tenantID, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, sum)
}

type declareRequest struct {
	Items []refresh.ItemInput `json:"items"`
	Note  string              `json:"note"`
}

func (h *Refresh) Declare(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tenantID, err := h.svc.Tenant(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req declareRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	ret, err := h.svc.Declare(r.Context(), tenantID, userID, req.Items, req.Note)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, ret)
}

func (h *Refresh) Cancel(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := pathID(r, "returnID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.svc.Cancel(r.Context(), userID, id); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "cancelled"})
}

func (h *Refresh) Stats(w http.ResponseWriter, r *http.Request) {
	tenantID, err := h.tenant(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	st, err := h.svc.Stats(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (h *Refresh) List(w http.ResponseWriter, r *http.Request) {
	tenantID, err := h.tenant(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	status := q.Get("status")
	if status == "" {
		status = "pending"
	}
	list, err := h.svc.List(r.Context(), tenantID, status, q.Get("code"), limit)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"returns": list})
}

func (h *Refresh) Decide(w http.ResponseWriter, r *http.Request) {
	tenantID, err := h.tenant(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := pathID(r, "returnID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var d refresh.Decision
	if err := decodeJSON(w, r, &d); err != nil {
		WriteError(w, r, err)
		return
	}
	staffID := appmiddleware.UserID(r.Context())
	if staffID == 0 {
		WriteError(w, r, apperr.Unauthorized("нужна авторизация"))
		return
	}
	ret, err := h.svc.Decide(r.Context(), tenantID, staffID, id, d)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, ret)
}

// tenant is the chain the admin is looking at: an explicit ?tenant= or the
// first one, the same rule the analytics use.
func (h *Refresh) tenant(r *http.Request) (int64, error) {
	if raw := r.URL.Query().Get("tenant"); raw != "" {
		return strconv.ParseInt(raw, 10, 64)
	}
	return h.svc.Tenant(r.Context())
}
