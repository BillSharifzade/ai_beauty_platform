package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
	"net/http"
	"time"
)

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	var req dto.RegisterRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.Register(r.Context(), req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	h.setTokenCookie(w, resp)
	writeJSON(w, http.StatusCreated, resp)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	var req dto.LoginRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	resp, err := h.service.Login(r.Context(), req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	h.setTokenCookie(w, resp)
	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	user, err := h.service.CurrentUser(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) Logout(w http.ResponseWriter, _ *http.Request) {
	//nolint:gosec // G124: the flag is set from config, see cookieSecure.
	http.SetCookie(w, &http.Cookie{
		Name:     appmiddleware.TokenCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cookieSecure,
	})

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) setTokenCookie(w http.ResponseWriter, resp *dto.AuthResponse) {
	expiresAt, err := time.Parse(time.RFC3339, resp.ExpiresAt)
	if err != nil {
		expiresAt = time.Time{}
	}

	//nolint:gosec // G124: Secure is set from config, see cookieSecure.
	http.SetCookie(w, &http.Cookie{
		Name:     appmiddleware.TokenCookie,
		Value:    resp.Token,
		Path:     "/",
		Expires:  expiresAt,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		Secure:   h.cookieSecure,
	})
}

func WriteAuthError(w http.ResponseWriter, r *http.Request, err error) {
	if appmiddleware.Unauthorized(err) {
		WriteError(w, r, apperr.Unauthorized("требуется вход"))
		return
	}
	WriteError(w, r, err)
}
