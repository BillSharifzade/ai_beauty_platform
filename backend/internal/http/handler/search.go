package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	"net/http"
	"strconv"
)

func (h *Handler) Search(w http.ResponseWriter, r *http.Request) {
	var req dto.SearchRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.Search(r.Context(), req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) Misses(w http.ResponseWriter, r *http.Request) {
	source := dto.Source(r.URL.Query().Get("source"))
	if source == "" {
		WriteError(w, r, apperr.BadRequest("source is required"))
		return
	}

	var limit int32
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			WriteError(w, r, apperr.BadRequest("limit must be an integer"))
			return
		}
		limit = int32(parsed)
	}

	resp, err := h.service.TopMisses(r.Context(), source, limit)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}
