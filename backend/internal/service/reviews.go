package service

import (
	"context"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"

	"beauty-ai/internal/apperr"
	"beauty-ai/internal/llm"
)

// Buyer reviews.
//
// A person who bought a product may rate it and write a few lines, with
// photos. Everyone sees the reviews on the product before buying; the
// assistant reads them too — not the reviews themselves, but a digest kept
// per product: count, average, the star histogram and one summary sentence
// the light model writes over the latest reviews. The digest is recomputed
// when a review is written, so a prompt costs one short line per product
// however many reviews it has.

// ReviewPhoto is one picture attached to a review.
type ReviewPhoto struct {
	FileID string `json:"file_id"`
	URL    string `json:"url"`
}

// Review is one buyer's review as the app reads it.
type Review struct {
	ID        int64         `json:"id"`
	ProductID int64         `json:"product_id"`
	Author    string        `json:"author"`
	Rating    int           `json:"rating"`
	Body      string        `json:"text"`
	Photos    []ReviewPhoto `json:"photos"`
	CreatedAt time.Time     `json:"created_at"`
	Mine      bool          `json:"mine"`
}

// ReviewInput is what the buyer sends.
type ReviewInput struct {
	Rating int      `json:"rating"`
	Body   string   `json:"text"`
	Photos []string `json:"photos"`
}

// ReviewedProduct is the product a review page is about.
type ReviewedProduct struct {
	ID       int64   `json:"id"`
	ExtID    string  `json:"ext_id"`
	Name     string  `json:"name"`
	Brand    string  `json:"brand,omitempty"`
	Price    float64 `json:"price"`
	ImageURL string  `json:"image_url,omitempty"`
}

// ProductReviews is the product's review page.
type ProductReviews struct {
	Product   ReviewedProduct `json:"product"`
	Count     int             `json:"count"`
	Avg       float64         `json:"avg"`
	Stars     []int           `json:"stars"` // 1..5
	CanReview bool            `json:"can_review"`
	Reason    string          `json:"reason,omitempty"`
	Mine      *Review         `json:"mine"`
	Items     []Review        `json:"items"`
}

// ReviewSummary is the rating on a card: a count and an average.
type ReviewSummary struct {
	ProductID int64   `json:"product_id"`
	Count     int     `json:"count"`
	Avg       float64 `json:"avg"`
}

// Purchase is one product a person has bought, with whether they reviewed it.
type Purchase struct {
	ProductID int64     `json:"product_id"`
	ExtID     string    `json:"ext_id"`
	Name      string    `json:"name"`
	Brand     string    `json:"brand,omitempty"`
	Price     float64   `json:"price"`
	ImageURL  string    `json:"image_url,omitempty"`
	BoughtAt  time.Time `json:"bought_at"`
	Reviewed  bool      `json:"reviewed"`
	MyRating  int       `json:"my_rating"`
	Count     int       `json:"count"`
	Avg       float64   `json:"avg"`
}

const (
	maxReviewRunes  = 2000
	maxReviewPhotos = 6
	maxReviewUpload = 12 << 20
	reviewNotBought = "Отзыв можно оставить после покупки: подтверждённый список или чек магазина."
)

// Products a person has bought: the chosen option of every line of their
// confirmed lists, and the till's receipts bound to their account. Both
// halves return ext_ids, because a review is about the good, not about one
// store's row of it.
const boughtSQL = `
	SELECT o->>'ext_id' AS ext_id, c.confirmed_at AS bought_at
	  FROM carts c
	  JOIN cart_items ci ON ci.cart_id = c.id
	  CROSS JOIN LATERAL (
	      SELECT COALESCE(
	          (SELECT x FROM jsonb_array_elements(ci.options) x WHERE (x->>'chosen')::boolean LIMIT 1),
	          ci.options->0) AS o
	  ) t
	 WHERE c.user_id = $1 AND c.status = 'confirmed' AND NOT ci.excluded AND o->>'ext_id' IS NOT NULL
	UNION ALL
	SELECT p.ext_id, r.sold_at
	  FROM users u
	  JOIN receipts r ON r.customer_ref = u.customer_ref
	  JOIN receipt_lines l ON l.receipt_id = r.id AND l.sold_at = r.sold_at
	  JOIN products p ON p.id = l.product_id
	 WHERE u.id = $1 AND u.customer_ref IS NOT NULL`

// bought says whether the person has bought this good.
func (s *Service) bought(ctx context.Context, userID int64, ext string) (bool, error) {
	var ok bool
	err := s.store.Pool().QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM (`+boughtSQL+`) b WHERE b.ext_id = $2)`, userID, ext).Scan(&ok)
	return ok, err
}

func (s *Service) reviewedProduct(ctx context.Context, productID int64) (*ReviewedProduct, error) {
	p := &ReviewedProduct{}
	var brand, image *string
	if err := s.store.Pool().QueryRow(ctx, `
		SELECT id, ext_id, name, brand, price::float8, image_url FROM products WHERE id = $1`, productID).
		Scan(&p.ID, &p.ExtID, &p.Name, &brand, &p.Price, &image); err != nil {
		return nil, apperr.NotFound("товара нет")
	}
	if brand != nil {
		p.Brand = *brand
	}
	if image != nil {
		p.ImageURL = *image
	}
	return p, nil
}

// ProductReviews reads a product's reviews and whether this person may add one.
func (s *Service) ProductReviews(ctx context.Context, userID, productID int64) (*ProductReviews, error) {
	p, err := s.reviewedProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	out := &ProductReviews{Product: *p, Stars: []int{0, 0, 0, 0, 0}, Items: []Review{}}

	rows, err := s.store.Pool().Query(ctx, `
		SELECT r.id, r.user_id, COALESCE(u.name, ''), r.rating, r.body, r.photos, r.created_at
		  FROM product_reviews r JOIN users u ON u.id = r.user_id
		 WHERE r.ext_id = $1
		 ORDER BY (r.user_id = $2) DESC, r.created_at DESC
		 LIMIT 200`, p.ExtID, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read the reviews", err)
	}
	defer rows.Close()
	sum := 0
	for rows.Next() {
		var (
			r      Review
			author string
			owner  int64
			photos []byte
		)
		if err := rows.Scan(&r.ID, &owner, &author, &r.Rating, &r.Body, &photos, &r.CreatedAt); err != nil {
			return nil, apperr.Internal("failed to read a review", err)
		}
		r.ProductID = productID
		r.Author = reviewAuthor(author)
		r.Mine = owner == userID
		r.Photos = decodePhotos(photos)
		if r.Rating >= 1 && r.Rating <= 5 {
			out.Stars[r.Rating-1]++
		}
		sum += r.Rating
		out.Count++
		if r.Mine {
			mine := r
			out.Mine = &mine
		}
		out.Items = append(out.Items, r)
	}
	if out.Count > 0 {
		out.Avg = round1(float64(sum) / float64(out.Count))
	}

	ok, err := s.bought(ctx, userID, p.ExtID)
	if err != nil {
		s.log.Warn("reviews: purchase check", zap.Error(err))
	}
	out.CanReview = ok
	if !ok {
		out.Reason = reviewNotBought
	}
	return out, nil
}

// SaveReview writes or rewrites the person's review of a product.
func (s *Service) SaveReview(ctx context.Context, userID, productID int64, in ReviewInput) (*Review, error) {
	p, err := s.reviewedProduct(ctx, productID)
	if err != nil {
		return nil, err
	}
	if in.Rating < 1 || in.Rating > 5 {
		return nil, apperr.Validation("проверьте оценку", map[string]string{"rating": "оценка — от 1 до 5 звёзд"})
	}
	in.Body = strings.TrimSpace(in.Body)
	if len([]rune(in.Body)) > maxReviewRunes {
		return nil, apperr.Validation("слишком длинный отзыв", map[string]string{"text": fmt.Sprintf("до %d знаков", maxReviewRunes)})
	}
	if len(in.Photos) > maxReviewPhotos {
		return nil, apperr.Validation("слишком много фото", map[string]string{"photos": fmt.Sprintf("до %d фотографий", maxReviewPhotos)})
	}
	ok, err := s.bought(ctx, userID, p.ExtID)
	if err != nil {
		return nil, apperr.Internal("failed to check the purchase", err)
	}
	if !ok {
		return nil, apperr.Forbidden(reviewNotBought)
	}

	// Only this person's own image uploads may be attached: a file id is
	// unguessable, but a review is not the place to re-publish somebody
	// else's diary photo.
	photos := make([]ReviewPhoto, 0, len(in.Photos))
	for _, id := range in.Photos {
		id = strings.ToLower(strings.TrimSpace(id))
		if !fileIDRe.MatchString(id) {
			continue
		}
		var mime string
		if err := s.store.Pool().QueryRow(ctx, `
			SELECT mime FROM files WHERE id = $1 AND owner_id = $2 AND kind = 'review'`, id, userID).Scan(&mime); err != nil {
			continue
		}
		if allowedUploads[mime] != "image" {
			continue
		}
		photos = append(photos, ReviewPhoto{FileID: id, URL: "/files/" + id})
	}
	photosJSON, _ := json.Marshal(photos)

	var (
		r      Review
		author string
	)
	if err := s.store.Pool().QueryRow(ctx, `
		INSERT INTO product_reviews (ext_id, user_id, rating, body, photos)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (ext_id, user_id) DO UPDATE
		   SET rating = $3, body = $4, photos = $5, updated_at = now()
		RETURNING id, created_at, (SELECT COALESCE(name, '') FROM users WHERE id = $2)`,
		p.ExtID, userID, in.Rating, in.Body, photosJSON).Scan(&r.ID, &r.CreatedAt, &author); err != nil {
		return nil, apperr.Internal("failed to save the review", err)
	}
	r.ProductID = productID
	r.Author = reviewAuthor(author)
	r.Rating = in.Rating
	r.Body = in.Body
	r.Photos = photos
	r.Mine = true

	s.refreshReviewDigest(ctx, p.ExtID)
	return &r, nil
}

// DeleteMyReview removes the person's own review of a product.
func (s *Service) DeleteMyReview(ctx context.Context, userID, productID int64) error {
	p, err := s.reviewedProduct(ctx, productID)
	if err != nil {
		return err
	}
	if _, err := s.store.Pool().Exec(ctx, `DELETE FROM product_reviews WHERE ext_id = $1 AND user_id = $2`, p.ExtID, userID); err != nil {
		return apperr.Internal("failed to delete the review", err)
	}
	s.refreshReviewDigest(ctx, p.ExtID)
	return nil
}

// ReviewSummaries reads the count and average for a set of products, for the
// stars on their cards. Products without reviews are left out.
func (s *Service) ReviewSummaries(ctx context.Context, ids []int64) ([]ReviewSummary, error) {
	if len(ids) == 0 {
		return []ReviewSummary{}, nil
	}
	if len(ids) > 200 {
		ids = ids[:200]
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT p.id, d.count, d.avg::float8
		  FROM products p JOIN product_review_digests d ON d.ext_id = p.ext_id
		 WHERE p.id = ANY($1::bigint[]) AND d.count > 0`, ids)
	if err != nil {
		return nil, apperr.Internal("failed to read the ratings", err)
	}
	defer rows.Close()
	out := []ReviewSummary{}
	for rows.Next() {
		var r ReviewSummary
		if err := rows.Scan(&r.ProductID, &r.Count, &r.Avg); err == nil {
			out = append(out, r)
		}
	}
	return out, nil
}

// Purchases lists what the person has bought, latest first, with whether
// each has been reviewed — the list the app offers to rate.
func (s *Service) Purchases(ctx context.Context, userID int64) ([]Purchase, error) {
	rows, err := s.store.Pool().Query(ctx, `
		WITH b AS (SELECT ext_id, max(bought_at) AS bought_at FROM (`+boughtSQL+`) x GROUP BY ext_id)
		SELECT DISTINCT ON (b.ext_id)
		       p.id, p.ext_id, p.name, COALESCE(p.brand, ''), p.price::float8, COALESCE(p.image_url, ''), b.bought_at,
		       COALESCE(r.rating, 0), COALESCE(d.count, 0), COALESCE(d.avg, 0)::float8
		  FROM b
		  JOIN products p ON p.ext_id = b.ext_id AND p.deleted_at IS NULL
		  LEFT JOIN product_reviews r ON r.ext_id = b.ext_id AND r.user_id = $1
		  LEFT JOIN product_review_digests d ON d.ext_id = b.ext_id
		 ORDER BY b.ext_id, p.stock DESC, p.id`, userID)
	if err != nil {
		return nil, apperr.Internal("failed to read the purchases", err)
	}
	defer rows.Close()
	out := []Purchase{}
	for rows.Next() {
		var p Purchase
		if err := rows.Scan(&p.ProductID, &p.ExtID, &p.Name, &p.Brand, &p.Price, &p.ImageURL, &p.BoughtAt, &p.MyRating, &p.Count, &p.Avg); err != nil {
			return nil, apperr.Internal("failed to read a purchase", err)
		}
		p.Reviewed = p.MyRating > 0
		out = append(out, p)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].BoughtAt.After(out[j].BoughtAt) })
	return out, nil
}

// SaveReviewPhoto stores one image a buyer attaches to a review.
func (s *Service) SaveReviewPhoto(ctx context.Context, userID int64, fh *multipart.FileHeader) (*GuideMedia, error) {
	if fh.Size > maxReviewUpload {
		return nil, apperr.BadRequest("фото — до 12 МБ")
	}
	if allowedUploads[fh.Header.Get("Content-Type")] != "image" {
		return nil, apperr.BadRequest("к отзыву можно приложить фото: jpeg, png, webp")
	}
	return s.SaveUpload(ctx, userID, "review", fh)
}

// ---- The digest --------------------------------------------------------

// refreshReviewDigest recomputes the numbers at once and the summary
// sentence in the background: the numbers are a query, the sentence is a
// model call, and the person who just tapped «Отправить» waits for neither.
func (s *Service) refreshReviewDigest(ctx context.Context, ext string) {
	var (
		count int
		avg   float64
		stars = []int{0, 0, 0, 0, 0}
	)
	rows, err := s.store.Pool().Query(ctx, `SELECT rating FROM product_reviews WHERE ext_id = $1`, ext)
	if err != nil {
		s.log.Warn("reviews: digest", zap.Error(err))
		return
	}
	sum := 0
	for rows.Next() {
		var r int
		if rows.Scan(&r) == nil && r >= 1 && r <= 5 {
			stars[r-1]++
			sum += r
			count++
		}
	}
	rows.Close()
	if count > 0 {
		avg = round1(float64(sum) / float64(count))
	}
	summary := ""
	if count > 0 {
		summary = s.plainReviewSummary(ctx, ext)
	}
	if _, err := s.store.Pool().Exec(ctx, `
		INSERT INTO product_review_digests (ext_id, count, avg, stars, summary)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (ext_id) DO UPDATE SET count = $2, avg = $3, stars = $4, summary = $5, updated_at = now()`,
		ext, count, avg, stars, summary); err != nil {
		s.log.Warn("reviews: digest write", zap.Error(err))
		return
	}
	if count > 0 && s.light != nil && s.light.Enabled() {
		go s.summariseReviews(context.WithoutCancel(ctx), ext)
	}
}

// plainReviewSummary is the digest without a model: the two latest reviews,
// quoted short. What the assistant reads until the model's sentence lands,
// and what it keeps if the model is away.
func (s *Service) plainReviewSummary(ctx context.Context, ext string) string {
	rows, err := s.store.Pool().Query(ctx, `
		SELECT body FROM product_reviews WHERE ext_id = $1 AND body <> '' ORDER BY created_at DESC LIMIT 2`, ext)
	if err != nil {
		return ""
	}
	defer rows.Close()
	var quotes []string
	for rows.Next() {
		var b string
		if rows.Scan(&b) == nil {
			quotes = append(quotes, "«"+clip(strings.Join(strings.Fields(b), " "), 90)+"»")
		}
	}
	if len(quotes) == 0 {
		return ""
	}
	return "Покупатели: " + strings.Join(quotes, "; ")
}

// summariseReviews asks the light model for one sentence over the latest
// reviews and keeps it. Bounded input, bounded output: thirty reviews of
// three hundred characters in, two hundred and twenty out.
func (s *Service) summariseReviews(ctx context.Context, ext string) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	rows, err := s.store.Pool().Query(ctx, `
		SELECT rating, body FROM product_reviews WHERE ext_id = $1 ORDER BY created_at DESC LIMIT 30`, ext)
	if err != nil {
		return
	}
	var b strings.Builder
	n := 0
	for rows.Next() {
		var rating int
		var body string
		if rows.Scan(&rating, &body) != nil {
			continue
		}
		n++
		fmt.Fprintf(&b, "%d. %d/5", n, rating)
		if body = strings.TrimSpace(body); body != "" {
			b.WriteString(": ")
			b.WriteString(clip(strings.Join(strings.Fields(body), " "), 300))
		}
		b.WriteString("\n")
	}
	rows.Close()
	if n == 0 {
		return
	}
	var reply struct {
		Summary string `json:"summary"`
	}
	if err := s.light.Complete(ctx, []llm.Message{
		{Role: llm.RoleSystem, Content: reviewSummaryPrompt},
		{Role: llm.RoleUser, Content: b.String()},
	}, "review_summary", reviewSummarySchema, &reply); err != nil {
		s.log.Warn("reviews: summary", zap.Error(err))
		return
	}
	summary := clip(strings.TrimSpace(reply.Summary), 240)
	if summary == "" {
		return
	}
	_, _ = s.store.Pool().Exec(ctx, `UPDATE product_review_digests SET summary = $2, updated_at = now() WHERE ext_id = $1`, ext, summary)
}

const reviewSummaryPrompt = `Перед тобой отзывы покупателей на один товар косметического магазина: оценка от 1 до 5 и текст. Напиши одно-два коротких предложения по-русски (до 220 знаков): за что хвалят, на что жалуются, кому подошло. Только то, что есть в отзывах; без оценок от себя, без названия товара, без вводных слов.`

var reviewSummarySchema = map[string]any{
	"type":                 "object",
	"additionalProperties": false,
	"properties": map[string]any{
		"summary": map[string]any{"type": "string"},
	},
	"required": []string{"summary"},
}

// reviewLines is what the assistant reads about a set of goods: one line per
// product that has reviews — «4.6/5 по 12 отзывам. Хвалят …». One query,
// however many reviews stand behind it.
func (s *Service) reviewLines(ctx context.Context, exts []string) map[string]string {
	out := map[string]string{}
	if len(exts) == 0 {
		return out
	}
	rows, err := s.store.Pool().Query(ctx, `
		SELECT ext_id, count, avg::float8, summary FROM product_review_digests
		 WHERE ext_id = ANY($1::text[]) AND count > 0`, exts)
	if err != nil {
		s.log.Warn("reviews: lines", zap.Error(err))
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var (
			ext, summary string
			count        int
			avg          float64
		)
		if rows.Scan(&ext, &count, &avg, &summary) != nil {
			continue
		}
		line := fmt.Sprintf("%.1f/5 по %d %s", avg, count, pluralRU(count, "отзыву", "отзывам", "отзывам"))
		if summary != "" {
			line += ". " + summary
		}
		out[ext] = line
	}
	return out
}

func reviewAuthor(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "Покупатель"
	}
	if i := strings.IndexByte(name, ' '); i > 0 {
		name = name[:i]
	}
	return name
}

func decodePhotos(raw []byte) []ReviewPhoto {
	var photos []ReviewPhoto
	_ = json.Unmarshal(raw, &photos)
	if photos == nil {
		photos = []ReviewPhoto{}
	}
	return photos
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n])) + "…"
}

func pluralRU(n int, one, few, many string) string {
	m := n % 100
	if m >= 11 && m <= 19 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	}
	return many
}
