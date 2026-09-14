package handler

import (
	"beauty-ai/internal/apperr"
	"beauty-ai/internal/dto"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/lifecycle"
	"beauty-ai/internal/service"
	"github.com/go-chi/chi/v5"
	"net/http"
	"strconv"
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

// Suggestions are the chips under an empty chat: what people ask, and what
// this person's own data suggests.
func (h *Handler) Suggestions(w http.ResponseWriter, r *http.Request) {
	items := h.service.Suggestions(r.Context(), appmiddleware.UserID(r.Context()))
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// TopPrompts is the admin's view of what people ask the assistant.
func (h *Handler) TopPrompts(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.TopPrompts(r.Context(), 40)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// Lifecycle lists the products this person should be asked about.
func (h *Handler) Lifecycle(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Lifecycle(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// AnswerLifecycle records «закончился / ещё есть / больше не нужно».
func (h *Handler) AnswerLifecycle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "lifecycleID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		Answer string `json:"answer"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := h.service.AnswerLifecycle(r.Context(), appmiddleware.UserID(r.Context()), id, req.Answer)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) Notifications(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.Notifications(r.Context(), appmiddleware.UserID(r.Context()), 30)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) MarkNotification(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "notificationID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.MarkNotification(r.Context(), appmiddleware.UserID(r.Context()), id, req.Action); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) LifecycleDefaults(w http.ResponseWriter, r *http.Request) {
	items, err := h.service.LifecycleDefaults(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *Handler) SetLifecycleDefault(w http.ResponseWriter, r *http.Request) {
	var req lifecycle.Default
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	req.Step = chi.URLParam(r, "step")
	if err := h.service.SetLifecycleDefault(r.Context(), req); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) SetProductLifecycle(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "productID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		UsageDays     int `json:"usage_days"`
		ShelfLifeDays int `json:"shelf_life_days"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.SetProductLifecycle(r.Context(), id, req.UsageDays, req.ShelfLifeDays); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) RebuildLifecycles(w http.ResponseWriter, r *http.Request) {
	n, err := h.service.RebuildLifecycles(r.Context())
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rows": n})
}

// Profile360 is everything the app holds about the signed-in person.
func (h *Handler) Profile360(w http.ResponseWriter, r *http.Request) {
	out, err := h.service.Profile360(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// AdminProfile360 is the same for one user, for the admin.
func (h *Handler) AdminProfile360(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := h.service.Profile360(r.Context(), id)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (h *Handler) DeleteNote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "noteID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.DeleteNote(r.Context(), appmiddleware.UserID(r.Context()), id); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (h *Handler) AddNote(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Note string `json:"note"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.service.AddNote(r.Context(), appmiddleware.UserID(r.Context()), req.Note, "self")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (h *Handler) AdminAddNote(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r, "userID")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		Note string `json:"note"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := h.service.AddNote(r.Context(), id, req.Note, "admin")
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (h *Handler) SetMemory(w http.ResponseWriter, r *http.Request) {
	var req struct {
		MemoryEnabled *bool  `json:"memory_enabled"`
		Lang          string `json:"lang"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if req.MemoryEnabled != nil {
		if err := h.service.SetMemory(r.Context(), appmiddleware.UserID(r.Context()), *req.MemoryEnabled); err != nil {
			WriteError(w, r, err)
			return
		}
	}
	if req.Lang != "" {
		if err := h.service.SetLang(r.Context(), appmiddleware.UserID(r.Context()), req.Lang); err != nil {
			WriteError(w, r, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// RecordEvent stores one line of app activity (opened, which screen).
func (h *Handler) RecordEvent(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind    string         `json:"kind"`
		Payload map[string]any `json:"payload"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := h.service.RecordEvent(r.Context(), appmiddleware.UserID(r.Context()), req.Kind, req.Payload); err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// Recommendations is what to offer this person given what they buy.
func (h *Handler) Recommendations(w http.ResponseWriter, r *http.Request) {
	items := h.service.Recommendations(r.Context(), appmiddleware.UserID(r.Context()))
	if items == nil {
		items = []service.Recommendation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// ProgressNarrative is the month in words, over the numbers.
func (h *Handler) ProgressNarrative(w http.ResponseWriter, r *http.Request) {
	text, progress, err := h.service.ProgressNarrative(r.Context(), appmiddleware.UserID(r.Context()))
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text, "progress": progress})
}
