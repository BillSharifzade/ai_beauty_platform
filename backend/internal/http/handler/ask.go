package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"net/http"
	"strconv"
)

func (h *Handler) Ask(w http.ResponseWriter, r *http.Request) {
	var req dto.AskRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.Ask(r.Context(), req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) PromptMisses(w http.ResponseWriter, r *http.Request) {
	var limit int32
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			WriteError(w, r, apperr.BadRequest("limit must be an integer"))
			return
		}
		limit = int32(parsed)
	}

	resp, err := h.service.TopPromptMisses(r.Context(), limit)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}
