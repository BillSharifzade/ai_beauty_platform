package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/service"
)

// Guides and the files behind them.

// ServeFile hands out one uploaded file by id. Public: the id is
// unguessable, the files are guides' photos and videos, and an <img> tag
// carries no bearer token.
func (h *Handler) ServeFile(w http.ResponseWriter, r *http.Request) {
	id := strings.ToLower(chi.URLParam(r, "fileID"))
	path, mime, err := h.service.FilePath(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		WriteError(w, r, apperr.NotFound("файла нет"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		WriteError(w, r, apperr.NotFound("файла нет"))
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "public, max-age=86400, immutable")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

// UploadFile stores one file from a multipart form field «file».
func (h *Handler) UploadFile(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		WriteError(w, r, apperr.BadRequest("файл не прочитался: "+err.Error()))
		return
	}
	_, fh, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, apperr.BadRequest("нужно поле file"))
		return
	}
	kind := r.FormValue("kind")
	if kind == "" {
		kind = "guide"
	}
	media, err := h.service.SaveUpload(r.Context(), appmiddleware.UserID(r.Context()), kind, fh)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, media)
}

// ProductGuide reads a product's guide.
func (h *Handler) ProductGuide(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "productID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("productID must be an integer"))
		return
	}
	g, err := h.service.Guide(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}

// SaveProductGuide writes a product's guide.
func (h *Handler) SaveProductGuide(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "productID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("productID must be an integer"))
		return
	}
	var req service.ProductGuide
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	g, err := h.service.SaveGuide(r.Context(), appmiddleware.UserID(r.Context()), id, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, g)
}
