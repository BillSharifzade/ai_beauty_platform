package handler

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/service"
)

/* ---- Votes, alerts, family, language -------------------------------------
 * The chat's smaller verbs, each one a row. */

// VoteMessage records 👍/👎 on one of the assistant's answers.
func (h *Handler) VoteMessage(w http.ResponseWriter, r *http.Request) {
	sessionID, err := strconv.ParseInt(chi.URLParam(r, "sessionID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad session id"))
		return
	}
	messageID, err := strconv.ParseInt(chi.URLParam(r, "messageID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad message id"))
		return
	}
	var req struct {
		Vote int    `json:"vote"`
		Note string `json:"note"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.VoteMessage(r.Context(), appmiddleware.UserID(r.Context()), sessionID, messageID, req.Vote, req.Note); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func productParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "productID"), 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest("bad product id")
	}
	return id, nil
}

// SetPriceAlert: «сообщить, когда подешевеет».
func (h *Handler) SetPriceAlert(w http.ResponseWriter, r *http.Request) {
	id, err := productParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	a, err := h.service.SetPriceAlert(r.Context(), appmiddleware.UserID(r.Context()), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a)
}

func (h *Handler) DeletePriceAlert(w http.ResponseWriter, r *http.Request) {
	id, err := productParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.DeletePriceAlert(r.Context(), appmiddleware.UserID(r.Context()), id); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) PriceAlerts(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.PriceAlerts(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Family: the people the buyer buys for.
func (h *Handler) Family(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Family(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) SaveFamilyMember(w http.ResponseWriter, r *http.Request) {
	var m service.FamilyMember
	if err := decodeJSON(w, r, &m); err != nil {
		WriteError(w, r, err)
		return
	}
	if raw := chi.URLParam(r, "memberID"); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			WriteError(w, r, apperr.BadRequest("bad member id"))
			return
		}
		m.ID = id
	}
	saved, err := h.service.SaveFamilyMember(r.Context(), appmiddleware.UserID(r.Context()), m)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) DeleteFamilyMember(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "memberID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad member id"))
		return
	}
	if err := h.service.DeleteFamilyMember(r.Context(), appmiddleware.UserID(r.Context()), id); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
