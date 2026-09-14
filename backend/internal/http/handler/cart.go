package handler

import (
	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
	"net/http"
)

func (h *Handler) GetCart(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.GetCart(r.Context(), appmiddleware.UserID(r.Context()), sessionID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (h *Handler) SelectProduct(w http.ResponseWriter, r *http.Request) {
	itemID, err := pathID(r, "itemID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.SelectProductRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.SelectProduct(r.Context(), appmiddleware.UserID(r.Context()), itemID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (h *Handler) DeleteCartItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := pathID(r, "itemID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.DeleteCartItem(r.Context(), appmiddleware.UserID(r.Context()), itemID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (h *Handler) ClearCart(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.ClearCart(r.Context(), appmiddleware.UserID(r.Context()), sessionID)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (h *Handler) ConfirmCart(w http.ResponseWriter, r *http.Request) {
	sessionID, err := pathID(r, "sessionID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	// The body is optional: the button that confirms a list has sent none
	// since the day it existed, and points are the one thing it may add.
	var req dto.ConfirmCartRequest
	if r.Body != nil && r.ContentLength != 0 {
		if err := decodeJSON(w, r, &req); err != nil {
			WriteError(w, r, err)
			return
		}
	}

	// The gift and the pickup slot go on the draft first, so the confirmed
	// cart carries them and a bad slot is refused before anything is spent.
	if err := h.service.SetCartOptions(r.Context(), appmiddleware.UserID(r.Context()), sessionID, req); err != nil {
		WriteError(w, r, err)
		return
	}
	resp, err := h.service.ConfirmCart(r.Context(), appmiddleware.UserID(r.Context()), sessionID, req.RedeemPoints)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) ExcludeCartItem(w http.ResponseWriter, r *http.Request) {
	itemID, err := pathID(r, "itemID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.ExcludeItemRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.SetItemExcluded(r.Context(), appmiddleware.UserID(r.Context()), itemID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}

func (h *Handler) AddAlternative(w http.ResponseWriter, r *http.Request) {
	itemID, err := pathID(r, "itemID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.AddAlternativeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	cart, err := h.service.AddAlternative(r.Context(), appmiddleware.UserID(r.Context()), itemID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	writeJSON(w, http.StatusOK, cart)
}
