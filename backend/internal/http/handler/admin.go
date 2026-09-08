package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/service"
	"io"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
)

// maxUploadBytes bounds a CSV import. A catalogue larger than this is a sign
// the shop should be connected over its database rather than by file.
const maxUploadBytes = 64 << 20

func (h *Handler) ListSources(w http.ResponseWriter, r *http.Request) {
	sources, err := h.service.ListSources(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sources": sources})
}

func (h *Handler) CreateSource(w http.ResponseWriter, r *http.Request) {
	var req dto.CreateSourceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	source, err := h.service.CreateSource(r.Context(), appmiddleware.UserID(r.Context()), req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, source)
}

func (h *Handler) UpdateSource(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.UpdateSourceRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	source, err := h.service.UpdateSource(r.Context(), appmiddleware.UserID(r.Context()), sourceID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, source)
}

func (h *Handler) SaveConnection(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.SaveConnectionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	source, err := h.service.SaveConnection(r.Context(), appmiddleware.UserID(r.Context()), sourceID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, source)
}

func (h *Handler) InspectSource(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.InspectRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	shape, err := h.service.Inspect(r.Context(), appmiddleware.UserID(r.Context()), sourceID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, shape)
}

func (h *Handler) ListSourceTables(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req struct {
		Secret string `json:"secret,omitempty"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	tables, err := h.service.ListSourceTables(
		r.Context(), appmiddleware.UserID(r.Context()), sourceID, req.Secret,
	)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"tables": tables})
}

func (h *Handler) SyncSource(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	run, err := h.service.SyncNow(r.Context(), appmiddleware.UserID(r.Context()), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) UploadCSV(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxUploadBytes)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	run, err := h.service.UploadCSV(r.Context(), appmiddleware.UserID(r.Context()), sourceID, body)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) SyncHistory(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	runs, err := h.service.SyncHistory(r.Context(), appmiddleware.UserID(r.Context()), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

func (h *Handler) SuggestConcepts(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	suggestions, err := h.service.SuggestConcepts(r.Context(), appmiddleware.UserID(r.Context()), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, suggestions)
}

// EnrichSource reads whatever in this shop the worker has not read yet.
//
// The worker does this on a timer without being asked; the endpoint exists so
// an admin who has just uploaded a catalogue does not have to wait for the
// next tick to see it take effect.
func (h *Handler) EnrichSource(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	run, err := h.service.EnrichSource(r.Context(), appmiddleware.UserID(r.Context()), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}

func (h *Handler) ApplyConcepts(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.ApplyConceptsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	result, err := h.service.ApplyConcepts(r.Context(), appmiddleware.UserID(r.Context()), sourceID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *Handler) Catalogue(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()

	var sourceID int16
	if raw := query.Get("source_id"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 16)
		if err != nil {
			WriteError(w, r, apperr.BadRequest("source_id должен быть числом"))
			return
		}
		sourceID = int16(parsed)
	}

	limit := intParam(query.Get("limit"), 50)
	offset := intParam(query.Get("offset"), 0)

	catalogue, err := h.service.Catalogue(
		r.Context(),
		appmiddleware.UserID(r.Context()),
		service.CatalogueQuery{
			SourceID:           sourceID,
			Term:               query.Get("q"),
			IncludeDeleted:     query.Get("include_deleted") == "true",
			MissingIngredients: query.Get("missing_ingredients") == "true",
			Limit:              limit,
			Offset:             offset,
		},
	)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, catalogue)
}

// SetIngredients writes one product's label, as read off the box.
//
// PATCH rather than PUT: the body carries one field of a product, and every
// other field belongs to the importer. A PUT here would say the caller is
// replacing the product, which is the opposite of what this screen does — the
// catalogue itself stays read-only, and this is the one column a person owns
// rather than a sync.
func (h *Handler) SetIngredients(w http.ResponseWriter, r *http.Request) {
	productID, err := pathID(r, "productID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.SetIngredientsRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	product, err := h.service.SetIngredients(
		r.Context(), appmiddleware.UserID(r.Context()), productID, req,
	)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, product)
}

func (h *Handler) ListAdminUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.service.ListAdminUsers(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (h *Handler) SetUserRole(w http.ResponseWriter, r *http.Request) {
	targetID, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.SetRoleRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	user, err := h.service.SetUserRole(r.Context(), appmiddleware.UserID(r.Context()), targetID, req)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (h *Handler) GrantAccess(w http.ResponseWriter, r *http.Request) {
	targetID, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}

	var req dto.GrantRequest
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}

	if err := h.service.GrantAccess(r.Context(), appmiddleware.UserID(r.Context()), targetID, req); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (h *Handler) RevokeAccess(w http.ResponseWriter, r *http.Request) {
	targetID, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	err = h.service.RevokeAccess(r.Context(), appmiddleware.UserID(r.Context()), targetID, sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func sourcePathID(r *http.Request) (int16, error) {
	raw := chi.URLParam(r, "sourceID")
	parsed, err := strconv.ParseInt(raw, 10, 16)
	if err != nil || parsed <= 0 {
		return 0, apperr.BadRequest("некорректный идентификатор источника")
	}
	return int16(parsed), nil
}

func intParam(raw string, fallback int32) int32 {
	if raw == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return fallback
	}
	return int32(parsed)
}

func (h *Handler) TagCatalogue(w http.ResponseWriter, r *http.Request) {
	sourceID, err := sourcePathID(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}

	run, err := h.service.TagCatalogue(r.Context(), appmiddleware.UserID(r.Context()), sourceID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, run)
}
