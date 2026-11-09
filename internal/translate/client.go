package translate

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	DefaultAPIBase = "https://index-translate.bilibili.com/v1"
	DefaultModel   = "Index-Translate-35B-A3B"
	userAgent      = "Index-Translate-Client/1.0"
)

// Request is one translation job. Image is an optional data URL / http(s) URL.
// Target "auto" is resolved with DetectTarget.
type Request struct {
	Text        string `json:"text"`
	Image       string `json:"image"`
	Target      string `json:"target"`
	Source      string `json:"source"`
	Instruction string `json:"instruction"`
	Glossary    string `json:"glossary"`
}

// ResolveTarget returns the concrete target language for the request.
func (r Request) ResolveTarget() string {
	if r.Target == "" || strings.EqualFold(r.Target, "auto") {
		return DetectTarget(r.Text)
	}
	return r.Target
}

// Client calls the OpenAI-compatible chat/completions endpoint.
type Client struct {
	APIBase   string
	Model     string
	MaxTokens int
	HTTP      *http.Client
}

func NewClient(apiBase, model string) *Client {
	if apiBase == "" {
		apiBase = DefaultAPIBase
	}
	if model == "" {
		model = DefaultModel
	}
	// No overall timeout: streams may legitimately run long; callers cancel via ctx.
	return &Client{APIBase: apiBase, Model: model, MaxTokens: 2048, HTTP: &http.Client{
		Transport: &http.Transport{
			Proxy:                 http.ProxyFromEnvironment,
			ResponseHeaderTimeout: 120 * time.Second,
			TLSHandshakeTimeout:   15 * time.Second,
		},
	}}
}

// BuildMessageContent returns the user message content: a string for text, or an
// OpenAI multimodal part list when an image is attached.
func BuildMessageContent(req Request) (any, error) {
	target := req.ResolveTarget()
	if strings.TrimSpace(req.Image) != "" {
		prompt, err := BuildImagePrompt(req.Text, target, req.Source, req.Instruction, req.Glossary)
		if err != nil {
			return nil, err
		}
		return []map[string]any{
			{"type": "text", "text": prompt},
			{"type": "image_url", "image_url": map[string]string{"url": strings.TrimSpace(req.Image)}},
		}, nil
	}
	if strings.TrimSpace(req.Text) == "" {
		return nil, fmt.Errorf("empty input")
	}
	return BuildPrompt(req.Text, target, req.Source, req.Instruction, req.Glossary)
}

// Stream sends the request with stream=true and calls onDelta for every content
// chunk. It returns the full translation with any think block stripped.
func (c *Client) Stream(ctx context.Context, req Request, onDelta func(string)) (string, error) {
	content, err := BuildMessageContent(req)
	if err != nil {
		return "", err
	}
	payload := map[string]any{
		"model":                c.Model,
		"messages":             []map[string]any{{"role": "user", "content": content}},
		"temperature":          0.0,
		"max_tokens":           c.MaxTokens,
		"stream":               true,
		"chat_template_kwargs": map[string]bool{"enable_thinking": false},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	url := strings.TrimRight(c.APIBase, "/") + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "text/event-stream")
	httpReq.Header.Set("User-Agent", userAgent)

	resp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return "", fmt.Errorf("API error (%d): %s", resp.StatusCode, strings.TrimSpace(string(msg)))
	}

	// Some servers ignore stream=true and answer with a single JSON body.
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		return readJSONCompletion(resp.Body, onDelta)
	}
	return readSSE(resp.Body, onDelta)
}

type completionChunk struct {
	Choices []struct {
		Delta   struct{ Content string } `json:"delta"`
		Message struct{ Content string } `json:"message"`
	} `json:"choices"`
	Error json.RawMessage `json:"error"`
}

func chunkError(raw json.RawMessage) error {
	if len(raw) == 0 || string(raw) == "null" {
		return nil
	}
	var e struct{ Message string }
	if json.Unmarshal(raw, &e) == nil && e.Message != "" {
		return fmt.Errorf("API error: %s", e.Message)
	}
	return fmt.Errorf("API error: %s", string(raw))
}

func readSSE(r io.Reader, onDelta func(string)) (string, error) {
	var full strings.Builder
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		data, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		data = strings.TrimSpace(data)
		if data == "[DONE]" {
			break
		}
		var chunk completionChunk
		if json.Unmarshal([]byte(data), &chunk) != nil {
			continue
		}
		if err := chunkError(chunk.Error); err != nil {
			return full.String(), err
		}
		if len(chunk.Choices) == 0 {
			continue
		}
		if d := chunk.Choices[0].Delta.Content; d != "" {
			full.WriteString(d)
			onDelta(d)
		}
	}
	if err := sc.Err(); err != nil {
		return full.String(), fmt.Errorf("stream interrupted: %w", err)
	}
	return StripThink(full.String()), nil
}

func readJSONCompletion(r io.Reader, onDelta func(string)) (string, error) {
	var chunk completionChunk
	if err := json.NewDecoder(r).Decode(&chunk); err != nil {
		return "", fmt.Errorf("invalid response: %w", err)
	}
	if err := chunkError(chunk.Error); err != nil {
		return "", err
	}
	if len(chunk.Choices) == 0 {
		return "", fmt.Errorf("invalid response: no choices")
	}
	out := StripThink(chunk.Choices[0].Message.Content)
	onDelta(out)
	return out, nil
}
