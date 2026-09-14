package handler

import (
	"context"
	"net/http"
	"strconv"
	"time"

	json "encoding/json/v2"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
	appmiddleware "beauty-ai/internal/http/middleware"
	"beauty-ai/internal/insight"
	"beauty-ai/internal/push"
)

/* ---- The admin's second sight: boards and queues from the roadmap ------- */

func (a *Analytics) DeadStock(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := a.insight.DeadStock(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("dead stock", err))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Analytics) Gaps(w http.ResponseWriter, r *http.Request) {
	out, err := a.insight.Gaps(r.Context())
	if err != nil {
		WriteError(w, r, apperr.Internal("gaps", err))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Analytics) Supply(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	lead, err := a.insight.LeadTimes(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("lead times", err))
		return
	}
	el, err := a.insight.Elasticity(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("elasticity", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lead_times": lead, "elasticity": el})
}

func (a *Analytics) ApplyLeadTimes(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	n, err := a.insight.ApplyLeadTimes(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("apply lead times", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"updated": n})
}

func (a *Analytics) Dialogues(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	out, err := a.insight.Dialogues(r.Context(), r.URL.Query().Get("kind"), days)
	if err != nil {
		WriteError(w, r, apperr.Internal("dialogues", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *Analytics) CardQueue(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := a.insight.CardQueue(r.Context(), limit)
	if err != nil {
		WriteError(w, r, apperr.Internal("card queue", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *Analytics) SaveCard(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Step       string   `json:"step"`
		Kind       string   `json:"kind"`
		SkinTypes  []string `json:"skin_types"`
		Decorative bool     `json:"is_decorative"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	if err := a.insight.SaveCard(r.Context(), chi.URLParam(r, "extID"), req.Step, req.Kind, req.SkinTypes, req.Decorative); err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (a *Analytics) Variants(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	out, err := a.insight.Variants(r.Context(), r.URL.Query().Get("q"), limit)
	if err != nil {
		WriteError(w, r, apperr.Internal("variants", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *Analytics) Brands(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := a.insight.Brands(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("brands", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *Analytics) Brand(w http.ResponseWriter, r *http.Request) {
	out, err := a.insight.Brand(r.Context(), chi.URLParam(r, "brand"))
	if err != nil {
		WriteError(w, r, apperr.Internal("brand", err))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Analytics) Promotions(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := a.insight.Promotions(r.Context(), tenantID)
	if err != nil {
		WriteError(w, r, apperr.Internal("promotions", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *Analytics) SavePromotion(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var p insight.Promotion
	if err := decodeJSON(w, r, &p); err != nil {
		WriteError(w, r, err)
		return
	}
	if raw := chi.URLParam(r, "promoID"); raw != "" {
		p.ID, _ = strconv.ParseInt(raw, 10, 64)
	}
	saved, err := a.insight.SavePromotion(r.Context(), tenantID, appmiddleware.UserID(r.Context()), p)
	if err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (a *Analytics) SendPromotion(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "promoID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad promotion id"))
		return
	}
	sender := push.NewSenderFromEnv()
	var send func(ctx context.Context, userID int64, title, body, url string)
	if sender != nil && sender.Enabled() {
		rem := push.NewReminders(a.pool, nil, sender)
		send = func(ctx context.Context, userID int64, title, body, url string) {
			payload, _ := json.Marshal(push.Payload{Title: title, Body: body, URL: url, Tag: "promo"})
			_, _ = rem.SendToUser(ctx, userID, payload)
		}
	}
	n, err := a.insight.SendPromotion(r.Context(), tenantID, id, send)
	if err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sent": n})
}

func (a *Analytics) TillReceipt(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "receiptID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad receipt id"))
		return
	}
	out, err := a.insight.Receipt(r.Context(), tenantID, id)
	if err != nil {
		WriteError(w, r, apperr.NotFound(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Analytics) TillLink(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	var req struct {
		ReceiptID int64  `json:"receipt_id"`
		Phone     string `json:"phone"`
	}
	if err := decodeJSON(w, r, &req); err != nil {
		WriteError(w, r, err)
		return
	}
	out, err := a.insight.Link(r.Context(), tenantID, req.ReceiptID, req.Phone)
	if err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *Analytics) Anomalies(w http.ResponseWriter, r *http.Request) {
	tenantID, err := a.tenant(r.Context(), r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	day := time.Now().UTC().AddDate(0, 0, -1)
	if raw := r.URL.Query().Get("day"); raw != "" {
		if d, err := time.Parse(time.DateOnly, raw); err == nil {
			day = d
		}
	}
	out, err := a.insight.Anomalies(r.Context(), tenantID, day)
	if err != nil {
		WriteError(w, r, apperr.Internal("anomalies", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"day": day.Format(time.DateOnly), "items": out})
}

func (a *Analytics) Vitals(w http.ResponseWriter, r *http.Request) {
	out, err := a.insight.Vitals(r.Context())
	if err != nil {
		WriteError(w, r, apperr.Internal("vitals", err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}
