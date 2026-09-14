// Package llm is the transport for structured model calls.
//
// Every caller wants the same thing: send a system prompt and a conversation,
// get back JSON that matches a schema. Keeping that in one place means the
// planner and the admin assistant share retry, limits and error handling
// instead of each growing their own copy.
package llm

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
)

const defaultEndpoint = "https://api.openai.com/v1/chat/completions"

// maxResponseBytes bounds a reply so a misbehaving endpoint cannot exhaust
// memory.
const maxResponseBytes = 1 << 20

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role    Role
	Content string

	// Images attached to this message, as data URLs or https URLs.
	//
	// Optional, and absent for every existing caller — which is why they are a
	// separate field rather than a change to Content. When empty the request
	// is byte-for-byte what it was before vision existed, so the planner and
	// the judge cannot be broken by a feature they do not use.
	Images []string
}

type Config struct {
	APIKey string
	Model  string

	// EmbeddingModel may be left empty: the default is the small one, which is
	// what the canonical sentences here are sized for.
	EmbeddingModel string

	Endpoint string
	Timeout  time.Duration

	// Temperature is sent on every call. Left to the provider's default of 1.0
	// the same request produced a different list each time — and sometimes no
	// list at all, which the planner then mistook for the model being down.
	Temperature float64
}

type Client struct {
	http           *http.Client
	apiKey         string
	model          string
	embeddingModel string
	endpoint       string
	temperature    float64
}

func New(cfg Config) *Client {
	endpoint := cfg.Endpoint
	if endpoint == "" {
		endpoint = defaultEndpoint
	}

	embeddingModel := cfg.EmbeddingModel
	if embeddingModel == "" {
		embeddingModel = defaultEmbeddingModel
	}

	return &Client{
		http:           &http.Client{Timeout: cfg.Timeout},
		apiKey:         cfg.APIKey,
		model:          cfg.Model,
		embeddingModel: embeddingModel,
		endpoint:       endpoint,
		temperature:    cfg.Temperature,
	}
}

func (c *Client) Model() string { return c.model }

func (c *Client) Enabled() bool { return c != nil && c.apiKey != "" && c.model != "" }

// sendAttempts is how many times one call is tried; sendBackoff is the wait
// before the second, doubled before the third.
const (
	sendAttempts = 4
	sendBackoff  = time.Second
)

// send posts the body and reads the reply, trying again on the failures a
// second attempt can fix: a lookup that failed, a connection that never
// opened or was reset, a 429, a 5xx. Not on a timeout — a buyer is watching
// a spinner, and a call that took the whole deadline once will take it
// again — and not on any other 4xx, which is our request being wrong.
//
// It exists because of one log line: «lookup api.openai.com on
// 127.0.0.11:53: server misbehaving». Docker's resolver blinked, the planner
// fell over on the first try, and the buyer got a basket built out of words.
func (c *Client) send(ctx context.Context, endpoint string, body []byte, maxBytes int64, what string) (int, []byte, error) {
	var lastErr error
	for attempt := 0; attempt < sendAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return 0, nil, ctx.Err()
			case <-time.After(sendBackoff << (attempt - 1)):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return 0, nil, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+c.apiKey)

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s: %w", what, err)
			var netErr net.Error
			if ctx.Err() != nil || (errors.As(err, &netErr) && netErr.Timeout()) {
				return 0, nil, lastErr
			}
			continue
		}

		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
		_ = resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("read response: %w", err)
			continue
		}
		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = fmt.Errorf("%s: status %d", what, resp.StatusCode)
			if attempt < sendAttempts-1 {
				continue
			}
		}
		// OpenRouter reports an overloaded upstream as HTTP 200 with an error
		// body; that is a retry, not an answer.
		if resp.StatusCode == http.StatusOK {
			if code, msg := upstreamError(raw); code == http.StatusTooManyRequests || code >= 500 {
				lastErr = fmt.Errorf("%s: upstream %d: %s", what, code, msg)
				if attempt < sendAttempts-1 {
					continue
				}
				return code, raw, nil
			}
		}
		return resp.StatusCode, raw, nil
	}
	return 0, nil, lastErr
}

// Complete sends the conversation and decodes the reply into out, which the
// model is forced to fill by the supplied JSON schema.
func (c *Client) Complete(
	ctx context.Context,
	messages []Message,
	schemaName string,
	schema any,
	out any,
) error {
	if !c.Enabled() {
		return fmt.Errorf("model is not configured")
	}

	payload := chatRequest{
		Model:       c.model,
		Temperature: c.temperature,
		Messages:    make([]chatMessage, 0, len(messages)),
		ResponseFormat: responseFormat{
			Type:       "json_schema",
			JSONSchema: jsonSchema{Name: schemaName, Strict: true, Schema: schema},
		},
	}
	for _, m := range messages {
		payload.Messages = append(payload.Messages, buildMessage(m))
	}
	if strings.Contains(c.endpoint, "openrouter.ai") {
		payload.Reasoning = &reasoningOpts{Enabled: false}
	}
	if strings.Contains(c.endpoint, "api.nvidia.com") {
		payload.ChatTemplateKwargs = map[string]any{"enable_thinking": false}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode request: %w", err)
	}

	status, raw, err := c.send(ctx, c.endpoint, body, maxResponseBytes, "call model")
	if err != nil {
		return err
	}

	var parsed chatResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return fmt.Errorf("decode response (status %d): %w", status, err)
	}

	if status != http.StatusOK {
		if parsed.Error != nil {
			return fmt.Errorf("model returned %d: %s", status, parsed.Error.Message)
		}
		return fmt.Errorf("model returned %d", status)
	}

	if parsed.Error != nil && parsed.Error.Message != "" {
		return fmt.Errorf("model returned %s", parsed.Error.Message)
	}
	if len(parsed.Choices) == 0 {
		return fmt.Errorf("model returned no choices")
	}
	if refusal := parsed.Choices[0].Message.Refusal; refusal != "" {
		return fmt.Errorf("model refused: %s", refusal)
	}

	if err := json.Unmarshal([]byte(parsed.Choices[0].Message.Content), out); err != nil {
		return fmt.Errorf("decode payload: %w", err)
	}
	return nil
}

// EmbeddingDimensions is the width of the vectors this client asks for, and
// the width the products table is declared with. Changing it means rebuilding
// every stored vector, so it is a constant rather than a setting.
// upstreamError reads a provider error carried in a 200 body (OpenRouter's
// habit): its code and message, or 0 when the body is an ordinary answer.
func upstreamError(raw []byte) (int, string) {
	var probe struct {
		Error *struct {
			Code    any    `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &probe); err != nil || probe.Error == nil {
		return 0, ""
	}
	switch v := probe.Error.Code.(type) {
	case float64:
		return int(v), probe.Error.Message
	case string:
		var n int
		fmt.Sscanf(v, "%d", &n)
		return n, probe.Error.Message
	}
	return 500, probe.Error.Message
}

const EmbeddingDimensions = 1536

// defaultEmbeddingModel is small on purpose. What is embedded here is a short
// canonical sentence — a kind, a few qualifiers, a domain — and on strings that
// short a larger model buys precision the rest of the pipeline cannot use.
const defaultEmbeddingModel = "text-embedding-3-small"

// maxEmbeddingBatch bounds one call. The provider accepts more; the limit is
// about how much work is lost when a call fails halfway through a catalogue.
const maxEmbeddingBatch = 96

// Embed turns canonical product sentences into vectors, in the order given.
//
// Requests and products are embedded by the same call for a reason: a vector
// only means anything relative to vectors built the same way, and embedding a
// buyer's phrasing against product names written in shop-speak is how semantic
// search quietly stops working.
func (c *Client) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	if !c.Enabled() {
		return nil, fmt.Errorf("model is not configured")
	}
	if len(inputs) == 0 {
		return nil, nil
	}
	if len(inputs) > maxEmbeddingBatch {
		return nil, fmt.Errorf("embedding batch of %d exceeds the limit of %d",
			len(inputs), maxEmbeddingBatch)
	}

	payload := embeddingRequest{
		Model:      c.embeddingModel,
		Input:      inputs,
		Dimensions: EmbeddingDimensions,
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode embedding request: %w", err)
	}

	// Embeddings are far larger than a chat reply: 96 vectors of 1536 floats
	// do not fit in the chat limit.
	status, raw, err := c.send(ctx, c.embeddingEndpoint(), body, maxEmbeddingBytes, "call embeddings")
	if err != nil {
		return nil, err
	}

	var parsed embeddingResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, fmt.Errorf("decode embedding response (status %d): %w", status, err)
	}
	if status != http.StatusOK {
		if parsed.Error != nil {
			return nil, fmt.Errorf("embeddings returned %d: %s", status, parsed.Error.Message)
		}
		return nil, fmt.Errorf("embeddings returned %d", status)
	}
	if len(parsed.Data) != len(inputs) {
		return nil, fmt.Errorf("asked for %d embeddings, got %d", len(inputs), len(parsed.Data))
	}

	// The provider is documented to return these in order, and the index is
	// returned as well. Trusting the order without checking the index would
	// silently attach every vector to the wrong product.
	out := make([][]float32, len(inputs))
	for _, item := range parsed.Data {
		if item.Index < 0 || item.Index >= len(out) {
			return nil, fmt.Errorf("embedding index %d out of range", item.Index)
		}
		if len(item.Embedding) != EmbeddingDimensions {
			return nil, fmt.Errorf("embedding %d has %d dimensions, want %d",
				item.Index, len(item.Embedding), EmbeddingDimensions)
		}
		out[item.Index] = item.Embedding
	}
	for i, vec := range out {
		if vec == nil {
			return nil, fmt.Errorf("no embedding returned for input %d", i)
		}
	}
	return out, nil
}

// embeddingEndpoint derives the embeddings URL from the chat one, so a
// self-hosted or proxied endpoint keeps working without a second setting.
func (c *Client) embeddingEndpoint() string {
	if trimmed, found := strings.CutSuffix(c.endpoint, "/chat/completions"); found {
		return trimmed + "/embeddings"
	}
	return defaultEmbeddingEndpoint
}

const defaultEmbeddingEndpoint = "https://api.openai.com/v1/embeddings"

const maxEmbeddingBytes = 32 << 20

type embeddingRequest struct {
	Model      string   `json:"model"`
	Input      []string `json:"input"`
	Dimensions int      `json:"dimensions"`
}

type embeddingResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

type chatRequest struct {
	Model          string         `json:"model"`
	Temperature    float64        `json:"temperature"`
	Messages       []chatMessage  `json:"messages"`
	ResponseFormat responseFormat `json:"response_format"`

	// Reasoning is OpenRouter's switch for thinking models. Off: a Nemotron
	// asked for a JSON list otherwise spends its answer narrating the task
	// and never reaches the JSON. Sent only to OpenRouter — OpenAI's own API
	// rejects fields it does not know.
	Reasoning *reasoningOpts `json:"reasoning,omitempty"`

	// ChatTemplateKwargs is NVIDIA NIM's switch for the same thing: Nemotron
	// 3 with thinking off answers in under a second and stays on the JSON.
	ChatTemplateKwargs map[string]any `json:"chat_template_kwargs,omitempty"`
}

type reasoningOpts struct {
	Enabled bool `json:"enabled"`
}

type chatMessage struct {
	Role string `json:"role"`

	// Either a plain string or a list of content parts.
	//
	// The provider accepts both, and which one is sent matters: a text-only
	// message serialised as a one-element array is legal but changes the
	// request every existing caller sends, and this package is shared by the
	// planner, the judge and the enrichment. Nothing that does not attach an
	// image should notice that vision was added.
	Content any `json:"content"`
}

type contentPart struct {
	Type     string    `json:"type"`
	Text     string    `json:"text,omitempty"`
	ImageURL *imageURL `json:"image_url,omitempty"`
}

type imageURL struct {
	URL string `json:"url"`

	// "low", "high" or "auto". Left to the caller's default of high for
	// product recognition: the whole task is reading a small label on a
	// bottle, and downsampling to save tokens defeats it.
	Detail string `json:"detail,omitempty"`
}

func buildMessage(m Message) chatMessage {
	if len(m.Images) == 0 {
		return chatMessage{Role: string(m.Role), Content: m.Content}
	}

	parts := make([]contentPart, 0, len(m.Images)+1)
	if m.Content != "" {
		parts = append(parts, contentPart{Type: "text", Text: m.Content})
	}
	for _, img := range m.Images {
		parts = append(parts, contentPart{
			Type:     "image_url",
			ImageURL: &imageURL{URL: img, Detail: "high"},
		})
	}

	return chatMessage{Role: string(m.Role), Content: parts}
}

type responseFormat struct {
	Type       string     `json:"type"`
	JSONSchema jsonSchema `json:"json_schema"`
}

type jsonSchema struct {
	Name   string `json:"name"`
	Strict bool   `json:"strict"`
	Schema any    `json:"schema"`
}

type chatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
			Refusal string `json:"refusal"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}
