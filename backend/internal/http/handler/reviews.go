package handler

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/service"
)

// Buyer reviews: read them on a product, write your own after buying,
// attach photos, see what you bought and have not rated yet.

func productIDParam(r *http.Request) (int64, error) {
	id, err := strconv.ParseInt(chi.URLParam(r, "productID"), 10, 64)
	if err != nil {
		return 0, apperr.BadRequest("productID must be an integer")
	}
	return id, nil
}

// ProductReviews reads a product's reviews page.
func (h *Handler) ProductReviews(w http.ResponseWriter, r *http.Request) {
	id, err := productIDParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := h.service.ProductReviews(r.Context(), appmiddleware.UserID(r.Context()), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// SaveReview writes the buyer's review of a product.
func (h *Handler) SaveReview(w http.ResponseWriter, r *http.Request) {
	id, err := productIDParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var in service.ReviewInput
	if err := decodeJSON(w, r, &in); err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := h.service.SaveReview(r.Context(), appmiddleware.UserID(r.Context()), id, in)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// DeleteMyReview removes the buyer's own review.
func (h *Handler) DeleteMyReview(w http.ResponseWriter, r *http.Request) {
	id, err := productIDParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.DeleteMyReview(r.Context(), appmiddleware.UserID(r.Context()), id); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ReviewSummaries reads the rating of several products: ?ids=1,2,3.
func (h *Handler) ReviewSummaries(w http.ResponseWriter, r *http.Request) {
	var ids []int64
	for _, raw := range strings.Split(r.URL.Query().Get("ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	items, err := h.service.ReviewSummaries(r.Context(), ids)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Purchases lists what the buyer has bought and whether each is reviewed.
func (h *Handler) Purchases(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Purchases(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// UploadReviewPhoto stores one image for a review from the form field «file».
func (h *Handler) UploadReviewPhoto(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(16 << 20); err != nil {
		WriteError(w, r, apperr.BadRequest("файл не прочитался: "+err.Error()))
		return
	}
	_, fh, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, apperr.BadRequest("нужно поле file"))
		return
	}
	media, err := h.service.SaveReviewPhoto(r.Context(), appmiddleware.UserID(r.Context()), fh)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, media)
}
