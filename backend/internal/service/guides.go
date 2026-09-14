package service

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"
	"time"

	"regexp"

	"github.com/jackc/pgx/v5/pgxpool"

	"beauty-ai/internal/apperr"
)

// How to use a product, and the files it comes with.
//
// The shop writes a guide once per good: a title, a body, numbered steps,
// photos and a video. It is shown wherever the product is — the chat's
// card, the basket, the tracker's step — and the consultant reads its text
// as fact. Files land on a volume named by id; the table says what they
// are, and a link is only ever handed out from the table.

// GuideStep is one numbered instruction.
type GuideStep struct {
	Title string `json:"title"`
	Text  string `json:"text"`
}

// GuideMedia is one photo or video of the guide.
type GuideMedia struct {
	FileID  string `json:"file_id"`
	Kind    string `json:"kind"` // image | video | pdf
	URL     string `json:"url"`
	Caption string `json:"caption,omitempty"`
}

// ProductGuide is the guide as the app reads it.
type ProductGuide struct {
	ExtID     string       `json:"ext_id"`
	Title     string       `json:"title"`
	Body      string       `json:"body"`
	Steps     []GuideStep  `json:"steps"`
	Media     []GuideMedia `json:"media"`
	UpdatedAt time.Time    `json:"updated_at"`
	// Generic says the guide is the step's general one, not written for
	// this product.
	Generic bool `json:"generic,omitempty"`
}

const (
	maxUploadBytes = 60 << 20
	filesDirEnv    = "BAI_FILES_DIR"
)

var allowedUploads = map[string]string{
	"image/jpeg": "image", "image/png": "image", "image/webp": "image", "image/gif": "image",
	"video/mp4": "video", "video/webm": "video", "video/quicktime": "video",
	"application/pdf": "pdf",
}

func filesDir() string {
	if d := strings.TrimSpace(os.Getenv(filesDirEnv)); d != "" {
		return d
	}
	return "data/files"
}

// SaveUpload writes one uploaded file to the volume and records it.
func (s *Service) SaveUpload(ctx context.Context, ownerID int64, kind string, fh *multipart.FileHeader) (*GuideMedia, error) {
	if fh.Size <= 0 || fh.Size > maxUploadBytes {
		return nil, apperr.BadRequest("файл должен быть до 60 МБ")
	}
	mime := fh.Header.Get("Content-Type")
	mediaKind, ok := allowedUploads[mime]
	if !ok {
		return nil, apperr.BadRequest("можно загрузить фото (jpeg, png, webp), видео (mp4, webm) или pdf")
	}
	src, err := fh.Open()
	if err != nil {
		return nil, apperr.BadRequest("файл не читается")
	}
	defer src.Close()

	// The id is the database's: the row is written first, the file named by
	// it, and a failure between the two removes the row.
	var id string
	if err := s.store.Pool().QueryRow(ctx, `
		INSERT INTO files (owner_id, kind, name, mime, size, path) VALUES ($1, $2, $3, $4, $5, '')
		RETURNING id::text`, ownerID, kind, fh.Filename, mime, fh.Size).Scan(&id); err != nil {
		return nil, apperr.Internal("failed to record the file", err)
	}
	ext := strings.ToLower(filepath.Ext(fh.Filename))
	if ext == "" {
		ext = map[string]string{"image/jpeg": ".jpg", "image/png": ".png", "image/webp": ".webp", "image/gif": ".gif",
			"video/mp4": ".mp4", "video/webm": ".webm", "video/quicktime": ".mov", "application/pdf": ".pdf"}[mime]
	}
	dir := filepath.Join(filesDir(), id[:2])
	if err := os.MkdirAll(dir, 0o755); err != nil {
		_, _ = s.store.Pool().Exec(ctx, `DELETE FROM files WHERE id = $1`, id)
		return nil, apperr.Internal("failed to create the files directory", err)
	}
	path := filepath.Join(dir, id+ext)
	dst, err := os.Create(path)
	if err != nil {
		_, _ = s.store.Pool().Exec(ctx, `DELETE FROM files WHERE id = $1`, id)
		return nil, apperr.Internal("failed to write the file", err)
	}
	n, err := io.Copy(dst, io.LimitReader(src, maxUploadBytes))
	_ = dst.Close()
	if err != nil {
		_ = os.Remove(path)
		_, _ = s.store.Pool().Exec(ctx, `DELETE FROM files WHERE id = $1`, id)
		return nil, apperr.Internal("failed to write the file", err)
	}
	if _, err := s.store.Pool().Exec(ctx, `UPDATE files SET path = $2, size = $3 WHERE id = $1`, id, path, n); err != nil {
		_ = os.Remove(path)
		return nil, apperr.Internal("failed to record the file", err)
	}
	return &GuideMedia{FileID: id, Kind: mediaKind, URL: "/files/" + id}, nil
}

var fileIDRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// FilePath resolves a file id to what to serve.
func (s *Service) FilePath(ctx context.Context, id string) (path, mime string, err error) {
	if !fileIDRe.MatchString(id) {
		return "", "", apperr.NotFound("файла нет")
	}
	if err := s.store.Pool().QueryRow(ctx, `SELECT path, mime FROM files WHERE id = $1 AND NOT private`, id).Scan(&path, &mime); err != nil {
		return "", "", apperr.NotFound("файла нет")
	}
	return path, mime, nil
}

// Guide reads a product's guide by product id, falling back to nothing:
// the tracker's generic step guide is the caller's business.
func (s *Service) Guide(ctx context.Context, productID int64) (*ProductGuide, error) {
	var ext string
	if err := s.store.Pool().QueryRow(ctx, `SELECT ext_id FROM products WHERE id = $1`, productID).Scan(&ext); err != nil {
		return nil, apperr.NotFound("товара нет")
	}
	g, err := loadGuide(ctx, s.store.Pool(), ext)
	if err != nil {
		return nil, apperr.Internal("failed to read the guide", err)
	}
	if g == nil {
		return nil, apperr.NotFound("гайда нет")
	}
	return g, nil
}

// loadGuide reads one guide; nil when none is written.
func loadGuide(ctx context.Context, pool *pgxpool.Pool, ext string) (*ProductGuide, error) {
	g := &ProductGuide{ExtID: ext}
	var steps, media []byte
	err := pool.QueryRow(ctx, `SELECT title, body, steps, media, updated_at FROM product_guides WHERE ext_id = $1`, ext).
		Scan(&g.Title, &g.Body, &steps, &media, &g.UpdatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "no rows") {
			return nil, nil
		}
		return nil, err
	}
	_ = json.Unmarshal(steps, &g.Steps)
	_ = json.Unmarshal(media, &g.Media)
	if g.Steps == nil {
		g.Steps = []GuideStep{}
	}
	if g.Media == nil {
		g.Media = []GuideMedia{}
	}
	return g, nil
}

// SaveGuide writes the shop's guide for a product (every store's row of the
// good shares it).
func (s *Service) SaveGuide(ctx context.Context, userID, productID int64, g ProductGuide) (*ProductGuide, error) {
	var ext string
	if err := s.store.Pool().QueryRow(ctx, `SELECT ext_id FROM products WHERE id = $1`, productID).Scan(&ext); err != nil {
		return nil, apperr.NotFound("товара нет")
	}
	g.Title = strings.TrimSpace(g.Title)
	g.Body = strings.TrimSpace(g.Body)
	if len([]rune(g.Body)) > 8000 {
		return nil, apperr.BadRequest("текст гайда — до 8000 знаков")
	}
	steps := make([]GuideStep, 0, len(g.Steps))
	for _, st := range g.Steps {
		st.Title, st.Text = strings.TrimSpace(st.Title), strings.TrimSpace(st.Text)
		if st.Title == "" && st.Text == "" {
			continue
		}
		steps = append(steps, st)
	}
	media := make([]GuideMedia, 0, len(g.Media))
	for _, m := range g.Media {
		if !fileIDRe.MatchString(m.FileID) {
			continue
		}
		var kind, mime string
		if err := s.store.Pool().QueryRow(ctx, `SELECT kind, mime FROM files WHERE id = $1`, m.FileID).Scan(&kind, &mime); err != nil {
			continue
		}
		m.Kind = allowedUploads[mime]
		m.URL = "/files/" + m.FileID
		media = append(media, m)
	}
	stepsJSON, _ := json.Marshal(steps)
	mediaJSON, _ := json.Marshal(media)
	if _, err := s.store.Pool().Exec(ctx, `
		INSERT INTO product_guides (ext_id, title, body, steps, media, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (ext_id) DO UPDATE SET title = $2, body = $3, steps = $4, media = $5, updated_by = $6, updated_at = now()`,
		ext, g.Title, g.Body, stepsJSON, mediaJSON, userID); err != nil {
		return nil, apperr.Internal("failed to save the guide", err)
	}
	return loadGuide(ctx, s.store.Pool(), ext)
}

// guideLine is the guide as one sentence for the consultant's fact sheet.
func guideLine(g *ProductGuide) string {
	if g == nil {
		return ""
	}
	var parts []string
	if g.Body != "" {
		parts = append(parts, g.Body)
	}
	for i, st := range g.Steps {
		parts = append(parts, fmt.Sprintf("%d) %s %s", i+1, st.Title, st.Text))
	}
	out := strings.Join(parts, " ")
	if r := []rune(out); len(r) > 400 {
		out = string(r[:400]) + "…"
	}
	return out
}

// MarkPrivate keeps a file off the public route; only its owner's own
// endpoints may serve it.
func (s *Service) MarkPrivate(ctx context.Context, id string) error {
	_, err := s.store.Pool().Exec(ctx, `UPDATE files SET private = true WHERE id = $1`, id)
	return err
}
