package handler

import (
	"net/http"

	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
)

// DueRepeat answers what the assistant would say, without saying it.
func (h *Handler) DueRepeat(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.DueRepeat(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, dto.NudgeResponse{Delivered: false, Items: items})
}

// MyRepeat lists what this buyer buys on a rhythm, for the tracker's shelf.
func (h *Handler) MyRepeat(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.RepeatForUser(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

// SendRepeatNudge lets the assistant open the conversation.
//
// A POST, and not because of taste: it writes a message into somebody's chat.
// The client calls it when the chat mounts, which means it is called on every
// reload — the once-a-day and once-a-cycle rules live in the service, where a
// retry or a double-click cannot get past them.
func (h *Handler) SendRepeatNudge(w http.ResponseWriter, r *http.Request) {
	res, err := h.service.SendRepeatNudge(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// SetCustomerRef binds an account to the shopper id in the sales history.
func (h *Handler) SetCustomerRef(w http.ResponseWriter, r *http.Request) {
	targetID, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.CustomerRefRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	user, err := h.service.SetCustomerRef(
		r.Context(), appmiddleware.UserID(r.Context()), targetID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}
