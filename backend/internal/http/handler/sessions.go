package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/service"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

func (h *Handler) CreateSession(w http.ResponseWriter, r *http.Request) {
	session, err := h.service.CreateSession(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, session)
}

func (h *Handler) ListSessions(w http.ResponseWriter, r *http.Request) {
	sessions, err := h.service.ListSessions(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{"sessions": sessions})
}

func (h *Handler) GetSession(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	detail, err := h.service.GetSession(r.Context(), appmiddleware.UserID(r.Context()), sessionID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	if err := h.service.DeleteSession(r.Context(), appmiddleware.UserID(r.Context()), sessionID); err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}

func (h *Handler) SendMessage(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.SendMessageRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	// The sentence travels alongside the turn for the demand report only.
	//
	// Set here because this is the last place that holds the buyer's own
	// words: the turn below reduces them to a plan, and by the time a position
	// comes back unanswered there is nothing left to quote to the purchaser
	// who has to decide what to order.
	ctx := service.WithShopperWords(r.Context(), req.Content)

	resp, err := h.service.SendMessage(ctx, appmiddleware.UserID(ctx), sessionID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// ApprovePlan is the buyer agreeing to a list of positions.
//
// It is a separate call rather than a message because agreement had to be
// unambiguous. Read out of a chat message it never can be: "да, только без
// моркови" is a yes and a correction at once, and "ладно" is either agreement
// or the end of somebody's patience. A button is the one signal that means
// only what it says.
func (h *Handler) ApprovePlan(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.ApproveRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.ApprovePlan(r.Context(), appmiddleware.UserID(r.Context()), sessionID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// SkipQuestions ends the questions early and shows the list.
func (h *Handler) SkipQuestions(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.SkipQuestions(r.Context(), appmiddleware.UserID(r.Context()), sessionID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

// Spinoff starts a new chat from what a closed basket could not buy.
func (h *Handler) Spinoff(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.Spinoff(r.Context(), appmiddleware.UserID(r.Context()), sessionID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusCreated, resp)
}

func pathID(r *http.Request, name string) (int64, error) {
	raw := chi.URLParam(r, name)

	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, apperr.BadRequest("некорректный идентификатор в адресе")
	}
	return id, nil
}
