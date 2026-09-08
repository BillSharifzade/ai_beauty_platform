// Package vision reads a photograph into the same structure the catalogue is
// stored in.
//
// The customer's request is often a picture: a bottle they liked at a friend's
// house, a shelfie, a screenshot of a wishlist, a photograph of the back of a
// box. Asking them to type out "Cerapure сыворотка ниацинамид 10% 30 мл" is
// asking them to do the work the system exists to do.
//
// The design decision that makes this safe is that recognition produces
// *fields*, not an answer. The model reads the label into brand, type, volume,
// actives — the same axes every product in the catalogue carries — and then
// the existing, deterministic matcher decides whether the shop has it. The
// model is never asked "do we have this", because it does not know, and a
// model asked a question it cannot answer will answer it anyway.
package vision

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"

	"go.uber.org/zap"

	"beauty-ai/internal/llm"
)

// Item is one product read off a photograph.
type Item struct {
	// What the label says, verbatim, before any interpretation. Kept so a
	// wrong match can be traced to a misreading rather than to the matcher.
	RawLabel string `json:"raw_label"`

	Brand       string  `json:"brand"`
	ProductType string  `json:"product_type"`
	Texture     string  `json:"texture"`
	VolumeML    float64 `json:"volume_ml"`

	Actives []ItemActive `json:"actives"`

	SPF   int    `json:"spf"`
	Shade string `json:"shade"`

	// The model's own reading of how sure it is, 0..1.
	//
	// Worth having and worth distrusting. It is useful for ordering results
	// and for deciding when to say "не уверен" — it is not evidence, and no
	// threshold on it makes a wrong reading right.
	Confidence float64 `json:"confidence"`

	// What stopped a confident reading: blur, glare, an angle, a language the
	// model could not read. Shown to the customer, because "переснимите
	// этикетку прямо" is a more useful answer than a wrong product.
	Uncertainty string `json:"uncertainty"`
}

type ItemActive struct {
	Name    string  `json:"name"`
	Percent float64 `json:"percent"`
}

// Reading is everything found in one set of images.
type Reading struct {
	Items []Item `json:"items"`

	// What kind of picture this was: a single product, a shelf, a screenshot
	// of a list, a receipt, a face. It changes what a sensible answer looks
	// like — one bottle deserves a detailed match, a shelf of forty deserves a
	// summary, and a face deserves a refusal (see KindFacePhoto).
	Kind string `json:"kind"`

	Notes string `json:"notes"`
}

// KindFacePhoto is a photograph of a person rather than of a product.
//
// It gets its own kind because it is the request the feature will be asked for
// most and can least honestly serve: «подберите уход по моему лицу». Skin type
// is not readable from a phone photograph — lighting alone moves it — and an
// answer that sounds like a diagnosis is worse than no answer, because it is
// acted on. The pipeline refuses and asks instead.
const KindFacePhoto = "face_photo"

// InputError is a refusal caused by what was sent, not by the service.
//
// Kept apart from every other failure here so the handler can show its text to
// the buyer. A provider error must not be shown — that is how "You uploaded an
// unsupported image" reached a customer — but "пришлите JPEG или PNG" is the
// only useful thing we can say, and hiding it behind a generic message leaves
// them re-sending the same file.
type InputError struct{ msg string }

func (e *InputError) Error() string { return e.msg }

func inputErrorf(format string, a ...any) error {
	return &InputError{msg: fmt.Sprintf(format, a...)}
}

// Recogniser reads photographs.
type Recogniser struct {
	llm *llm.Client
}

func New(client *llm.Client) *Recogniser { return &Recogniser{llm: client} }

const systemPrompt = `Ты читаешь фотографии косметики и переносишь то, что видно на этикетке, в структуру.

Правила, которые важнее полноты ответа:

1. Пиши только то, что действительно видно. Если объём не читается — оставь 0, не угадывай по размеру флакона.
2. Концентрацию активного вещества указывай только если она напечатана на упаковке. Большинство средств её не печатают, и это нормально: 0 означает «не указано», а не «ноль процентов».
3. Бренд переписывай ровно так, как он написан, латиницей или кириллицей — как на упаковке.
4. product_type — на русском, обычным словом покупателя: «сыворотка», «крем для лица», «гель для умывания», «солнцезащитный крем», «шампунь», «помада», «тушь для ресниц», «тональный крем», «парфюмерная вода».
5. Если на фото несколько разных средств — верни их все, по одному элементу на средство. Если это список или скриншот — прочитай каждую строку.
6. Если что-то мешает прочитать — блик, угол, размытие, незнакомый язык — напиши это в uncertainty и снизь confidence. Честное «не разобрал» полезнее уверенной ошибки.
7. Никаких выводов о коже человека, никаких диагнозов и рекомендаций. Только то, что написано на упаковке.
8. Если на фото лицо или участок кожи человека, а не средство — поставь kind = "face_photo", верни пустой items и ничего не пиши о состоянии кожи. По фотографии тип кожи не определяется, и правдоподобная догадка здесь хуже отказа.`

var readingSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"kind": map[string]any{
			"type":        "string",
			"enum":        []string{"single_product", "shelf", "list_screenshot", "receipt", KindFacePhoto, "unclear"},
			"description": "что изображено",
		},
		"notes": map[string]any{"type": "string"},
		"items": map[string]any{
			"type": "array",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"raw_label":    map[string]any{"type": "string"},
					"brand":        map[string]any{"type": "string"},
					"product_type": map[string]any{"type": "string"},
					"texture":      map[string]any{"type": "string"},
					"volume_ml":    map[string]any{"type": "number"},
					"spf":          map[string]any{"type": "integer"},
					"shade":        map[string]any{"type": "string"},
					"confidence":   map[string]any{"type": "number"},
					"uncertainty":  map[string]any{"type": "string"},
					"actives": map[string]any{
						"type": "array",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"name":    map[string]any{"type": "string"},
								"percent": map[string]any{"type": "number"},
							},
							"required":             []string{"name", "percent"},
							"additionalProperties": false,
						},
					},
				},
				"required": []string{
					"raw_label", "brand", "product_type", "texture",
					"volume_ml", "spf", "shade", "confidence", "uncertainty", "actives",
				},
				"additionalProperties": false,
			},
		},
	},
	"required":             []string{"kind", "notes", "items"},
	"additionalProperties": false,
}

// Read recognises the products in one or more images.
//
// Images are passed as raw bytes and encoded here rather than by the caller,
// so there is one place that knows the size limit and one place that gets the
// MIME type right.
func (r *Recogniser) Read(ctx context.Context, images [][]byte, hint string) (*Reading, error) {
	if r == nil || r.llm == nil || !r.llm.Enabled() {
		return nil, fmt.Errorf("распознавание недоступно: модель не настроена")
	}
	if len(images) == 0 {
		return nil, inputErrorf("нет изображений")
	}
	if len(images) > 4 {
		// Four is enough for a product from several angles or a couple of
		// shelves. Beyond that the cost per request climbs faster than the
		// answer improves, and a customer sending twenty photographs is better
		// served by being asked which one matters.
		return nil, inputErrorf("за один раз можно разобрать не больше 4 фотографий")
	}

	urls := make([]string, 0, len(images))
	for i, img := range images {
		if len(img) == 0 {
			return nil, inputErrorf("изображение %d пустое", i+1)
		}
		if len(img) > MaxImageBytes {
			return nil, inputErrorf("изображение %d больше %d МБ — пришлите снимок поменьше",
				i+1, MaxImageBytes>>20)
		}
		url, err := dataURL(img)
		if err != nil {
			return nil, err
		}
		urls = append(urls, url)
	}

	user := "Разбери, что на фотографии."
	if hint != "" {
		// The customer's own words about the picture. Useful and untrusted:
		// "это ниацинамид 10%" is a claim about the photo, not a reading of
		// it, and the model is told to prefer what it can actually see.
		user += "\n\nПодсказка от покупателя (проверь её по фото, не принимай на веру): " + hint
	}

	var out Reading
	err := r.llm.Complete(ctx,
		[]llm.Message{
			{Role: llm.RoleSystem, Content: systemPrompt},
			{Role: llm.RoleUser, Content: user, Images: urls},
		},
		"photo_reading", readingSchema, &out)
	if err != nil {
		return nil, fmt.Errorf("распознавание не удалось: %w", err)
	}

	// Enforced here rather than trusted to the prompt. A model that read a
	// tube in the corner of a selfie would otherwise send a product match back
	// alongside a refusal to look at skin, which reads as the diagnosis we
	// just declined to give.
	if out.Kind == KindFacePhoto {
		out.Items = nil
	}

	return &out, nil
}

// MaxImageBytes bounds one photograph. Phone cameras produce 3–6 MB and the
// provider re-encodes anyway; the limit is about not paying to send a 40 MB
// panorama of a shelf.
//
// Exported so the handler can refuse an oversized file before reading it into
// memory. It used to accept everything under its own 24 MB request limit and
// let this check fail afterwards, which turned a plain "too big" into a late
// and confusing error.
const MaxImageBytes = 8 << 20

// supportedImageTypes is what the provider actually accepts.
var supportedImageTypes = map[string]bool{
	"image/jpeg": true,
	"image/png":  true,
	"image/webp": true,
	"image/gif":  true,
}

// dataURL encodes one photograph, refusing what the provider will not take.
//
// The previous version relabelled anything unrecognised as image/jpeg, on the
// theory that the sniffer is imperfect and a wrong guess would refuse a working
// photograph. It did the opposite: a HEIC file, or a body mangled in transit,
// went out labelled JPEG and came back as an English provider error about an
// unsupported image, which told the buyer nothing they could act on. Refusing
// here costs a rare false negative and buys a sentence they can act on.
func dataURL(img []byte) (string, error) {
	mime := http.DetectContentType(img)
	if !supportedImageTypes[mime] {
		zap.L().Warn("vision: unsupported image format",
			zap.String("detected_type", mime),
			zap.Int("bytes", len(img)),
		)
		return "", inputErrorf(
			"этот формат фотографии не поддерживается — пришлите JPEG, PNG, WebP или GIF")
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(img), nil
}
