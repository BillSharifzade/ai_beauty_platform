package handler

import "net/http"

func (h *Handler) SetupStatus(w http.ResponseWriter, r *http.Request) {
	status, err := h.service.SetupStatus(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, status)
}
