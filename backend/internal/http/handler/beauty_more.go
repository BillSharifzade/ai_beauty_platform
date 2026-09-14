package handler

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"

	"github.com/go-chi/chi/v5"

	"beauty-ai/internal/apperr"
)

/* ---- Insights over the diary and the shelf ------------------------------ */

func (b *Beauty) Correlations(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := b.skin.Correlations(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (b *Beauty) Cost(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	sourceID, err := b.sourceParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	cost, err := b.skin.Cost(r.Context(), sourceID, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, cost)
}

func (b *Beauty) Glossary(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := b.skin.Glossary(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (b *Beauty) Timeline(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := b.skin.Timeline(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

/* ---- Challenges ---------------------------------------------------------- */

func (b *Beauty) Challenges(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	tenantID, err := b.tenantOf(r, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := b.skin.Challenges(r.Context(), tenantID, userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (b *Beauty) JoinChallenge(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "challengeID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad challenge id"))
		return
	}
	if err := b.skin.JoinChallenge(r.Context(), userID, id); err != nil {
		WriteError(w, r, apperr.Internal("failed to join", err))
		return
	}
	b.Challenges(w, r)
}

/* ---- The diary's days and photos ---------------------------------------- */

func (b *Beauty) DeleteEntry(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := b.skin.DeleteEntry(r.Context(), userID, chi.URLParam(r, "date")); err != nil {
		WriteError(w, r, apperr.BadRequest(err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (b *Beauty) Photos(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	items, err := b.skin.Photos(r.Context(), userID)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// AddPhoto takes a multipart form: file, taken_on, label (checkin | before |
// after), note. The file goes to the store marked private, the row to the
// diary; only the owner's own route serves it back.
func (b *Beauty) AddPhoto(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if b.Upload == nil || b.MarkPrivate == nil {
		WriteError(w, r, apperr.Internal("files store is not wired", nil))
		return
	}
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		WriteError(w, r, apperr.BadRequest("файл не прочитался: "+err.Error()))
		return
	}
	_, fh, err := r.FormFile("file")
	if err != nil {
		WriteError(w, r, apperr.BadRequest("нужно поле file"))
		return
	}
	if ct := fh.Header.Get("Content-Type"); ct != "image/jpeg" && ct != "image/png" && ct != "image/webp" {
		WriteError(w, r, apperr.BadRequest("фото: jpeg, png или webp"))
		return
	}
	media, err := b.Upload(r.Context(), userID, "photo", fh)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	if err := b.MarkPrivate(r.Context(), media.FileID); err != nil {
		WriteError(w, r, apperr.Internal("failed to mark the photo private", err))
		return
	}
	photo, err := b.skin.AddPhoto(r.Context(), userID, r.FormValue("taken_on"), r.FormValue("label"), media.FileID, r.FormValue("note"))
	if err != nil {
		WriteError(w, r, apperr.Internal("failed to save the photo", err))
		return
	}
	b.event(r.Context(), userID, "photo", map[string]any{"label": photo.Label, "taken_on": photo.TakenOn})
	writeJSON(w, http.StatusOK, photo)
}

// PhotoFile serves one of the person's own photos. No public route exists.
func (b *Beauty) PhotoFile(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "photoID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad photo id"))
		return
	}
	path, mime, err := b.skin.PhotoFile(r.Context(), userID, id)
	if err != nil {
		WriteError(w, r, apperr.NotFound("фото нет"))
		return
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		WriteError(w, r, apperr.NotFound("фото нет"))
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		WriteError(w, r, apperr.NotFound("фото нет"))
		return
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func (b *Beauty) DeletePhoto(w http.ResponseWriter, r *http.Request) {
	userID, err := userParam(r)
	if err != nil {
		WriteError(w, r, err)
		return
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "photoID"), 10, 64)
	if err != nil {
		WriteError(w, r, apperr.BadRequest("bad photo id"))
		return
	}
	fileID, err := b.skin.DeletePhoto(r.Context(), userID, id)
	if err != nil {
		WriteError(w, r, apperr.NotFound("фото нет"))
		return
	}
	// The row is gone; the file follows, best effort.
	var path string
	if err := b.pool.QueryRow(r.Context(), `DELETE FROM files WHERE id = $1 RETURNING path`, fileID).Scan(&path); err == nil && path != "" {
		_ = os.Remove(path)
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
