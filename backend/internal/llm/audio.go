package llm

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"path"
	"strings"
)

// defaultTranscribeModel is the current speech model rather than whisper-1.
//
// The difference that matters here is not accuracy in English. It is that this
// one holds up on Russian mixed with brand names — "мне нужен Cerapure с
// ниацинамидом" is half a sentence and half a catalogue, and a model that
// transcribes the brand as three Russian words has thrown away the only part
// of the request that identifies a product.
const defaultTranscribeModel = "gpt-4o-transcribe"

const transcribePath = "/audio/transcriptions"

// maxAudioBytes bounds one upload. The provider's own limit is 25 MB; this is
// lower because a voice note describing a skincare routine is seconds long,
// and anything approaching the limit is either a mistake or an attack.
const maxAudioBytes = 8 << 20

// TranscribeOptions tune one call.
type TranscribeOptions struct {
	// Filename is used only for its extension, which is how the provider knows
	// the container format. Getting it wrong is the most common cause of an
	// otherwise unexplained failure here.
	Filename string

	// Language as an ISO-639-1 code. Optional, and usually best left empty.
	//
	// Setting it does not hint, it overrides: a Tajik voice note transcribed
	// with language="ru" is not refused, it is transliterated into Russian
	// words that mean nothing. Auto-detection can also be wrong on a
	// two-second clip, but wrongly detected is visible where forced is not.
	Language string

	// Prompt biases the decoder toward vocabulary it would otherwise mangle.
	// Seeded with the shop's brands and active-ingredient names, which are
	// exactly the words a general speech model has never seen and the only
	// words in the sentence that identify a product.
	Prompt string
}

// Transcribe turns a voice message into text.
//
// It exists because typing out what you want from a serum is tedious and most
// people simply will not: a customer who would happily talk for twenty seconds
// about their skin will type "крем" and leave. The transcript then goes into
// the same planner every typed request goes into — the voice note is an input
// format, not a second assistant, and building it as a second assistant is how
// the two paths drift apart and one of them quietly stops being fixed.
func (c *Client) Transcribe(ctx context.Context, audio io.Reader, opts TranscribeOptions) (string, error) {
	if !c.Enabled() {
		return "", fmt.Errorf("model is not configured")
	}

	data, err := io.ReadAll(io.LimitReader(audio, maxAudioBytes+1))
	if err != nil {
		return "", fmt.Errorf("read audio: %w", err)
	}
	if len(data) > maxAudioBytes {
		return "", fmt.Errorf("audio exceeds %d bytes", maxAudioBytes)
	}
	if len(data) == 0 {
		return "", fmt.Errorf("audio is empty")
	}

	filename := opts.Filename
	if filename == "" || path.Ext(filename) == "" {
		// Telegram voice notes arrive as OGG/Opus and browsers record WebM;
		// both are accepted, but only if the extension says so.
		filename = "voice.ogg"
	}

	var body bytes.Buffer
	form := multipart.NewWriter(&body)

	// CreateFormFile would label the part application/octet-stream. The
	// provider reads the container format from the part's own type as well as
	// from the extension, and a Safari recording announced as octet-stream is
	// rejected as an unsupported file with nothing wrong with it.
	head := make(textproto.MIMEHeader)
	head.Set("Content-Disposition",
		fmt.Sprintf(`form-data; name="file"; filename="%s"`, quoteEscaper.Replace(filename)))
	head.Set("Content-Type", audioContentType(filename))

	part, err := form.CreatePart(head)
	if err != nil {
		return "", fmt.Errorf("build form: %w", err)
	}
	if _, err := part.Write(data); err != nil {
		return "", fmt.Errorf("write audio: %w", err)
	}

	fields := map[string]string{
		"model":           defaultTranscribeModel,
		"response_format": "json",
	}
	if opts.Language != "" {
		fields["language"] = opts.Language
	}
	if opts.Prompt != "" {
		fields["prompt"] = opts.Prompt
	}
	for k, v := range fields {
		if err := form.WriteField(k, v); err != nil {
			return "", fmt.Errorf("write field %s: %w", k, err)
		}
	}
	if err := form.Close(); err != nil {
		return "", fmt.Errorf("close form: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.audioEndpoint(), &body)
	if err != nil {
		return "", fmt.Errorf("build request: %w", err)
	}
	req.Header.Set("Content-Type", form.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("call model: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	var parsed struct {
		Text  string `json:"text"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return "", fmt.Errorf("decode response (status %d): %w", resp.StatusCode, err)
	}

	if resp.StatusCode != http.StatusOK {
		if parsed.Error != nil {
			return "", fmt.Errorf("transcription returned %d: %s", resp.StatusCode, parsed.Error.Message)
		}
		return "", fmt.Errorf("transcription returned %d", resp.StatusCode)
	}

	return strings.TrimSpace(parsed.Text), nil
}

// quoteEscaper matches what CreateFormFile does to a filename, since building
// the part by hand means doing it here.
var quoteEscaper = strings.NewReplacer("\\", "\\\\", `"`, "\\\"")

// audioContentType maps a recording's extension to its container type.
//
// Every browser records something different — Chrome WebM, Firefox OGG, Safari
// MP4 — and the extension is the only thing that says which. Anything
// unrecognised is left as WebM rather than octet-stream: a wrong guess the
// provider can still sniff beats no guess at all.
func audioContentType(filename string) string {
	switch strings.ToLower(path.Ext(filename)) {
	case ".ogg", ".oga", ".opus":
		return "audio/ogg"
	case ".mp4", ".m4a", ".aac":
		return "audio/mp4"
	case ".mp3", ".mpeg", ".mpga":
		return "audio/mpeg"
	case ".wav":
		return "audio/wav"
	case ".flac":
		return "audio/flac"
	default:
		return "audio/webm"
	}
}

// audioEndpoint derives the transcription URL from the configured chat one, so
// a self-hosted or proxied deployment does not need a second setting that can
// be forgotten and left pointing at the public API.
func (c *Client) audioEndpoint() string {
	base := c.endpoint
	if head, _, found := strings.Cut(base, "/chat/completions"); found {
		return head + transcribePath
	}
	return strings.TrimSuffix(base, "/") + transcribePath
}
