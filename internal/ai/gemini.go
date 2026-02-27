package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type GeminiClient struct {
	APIKey string
	Model  string // e.g. "gemini-2.0-flash"
	HTTP   *http.Client
}

type APIError struct {
	StatusCode int
	APIVersion string
	Model      string
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf(
		"gemini http %d (%s model=%s): %s",
		e.StatusCode,
		e.APIVersion,
		e.Model,
		e.Body,
	)
}

func IsStatusCode(err error, statusCode int) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == statusCode
}

func NewGeminiClient(apiKey, model string) *GeminiClient {
	return &GeminiClient{
		APIKey: apiKey,
		Model:  model,
		HTTP: &http.Client{
			Timeout: 25 * time.Second,
		},
	}
}

// GenerateText sends system + recent messages and returns text.
func (g *GeminiClient) GenerateText(ctx context.Context, system string, messages []string) (string, error) {
	if g == nil {
		return "", fmt.Errorf("gemini client is nil")
	}
	if g.APIKey == "" {
		return "", fmt.Errorf("gemini api key is empty")
	}
	if g.Model == "" {
		return "", fmt.Errorf("gemini model is empty")
	}

	type part struct {
		Text string `json:"text"`
	}
	type content struct {
		Role  string `json:"role,omitempty"` // "user" | "model"
		Parts []part `json:"parts"`
	}

	contents := make([]content, 0, len(messages))
	for _, m := range messages {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		role := "user"
		switch {
		case strings.HasPrefix(strings.ToLower(m), "loja:"):
			role = "model"
			m = strings.TrimSpace(m[len("Loja:"):])
		case strings.HasPrefix(strings.ToLower(m), "cliente:"):
			role = "user"
			m = strings.TrimSpace(m[len("Cliente:"):])
		}
		contents = append(contents, content{
			Role:  role,
			Parts: []part{{Text: m}},
		})
	}

	body := map[string]any{
		"systemInstruction": map[string]any{
			"parts": []map[string]string{{"text": system}},
		},
		"contents": contents,
		"generationConfig": map[string]any{
			"temperature":      0.6,
			"maxOutputTokens":  300,
			"topP":             0.9,
			"responseMimeType": "text/plain",
		},
	}

	raw, err := json.Marshal(body)
	if err != nil {
		return "", err
	}

	respRaw, err := g.generateContent(ctx, "v1beta", raw)
	if err != nil && IsStatusCode(err, http.StatusNotFound) {
		// Some projects now serve only v1 for generateContent.
		respRaw, err = g.generateContent(ctx, "v1", raw)
	}
	if err != nil {
		return "", err
	}

	var parsed struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	if err := json.Unmarshal(respRaw, &parsed); err != nil {
		return "", fmt.Errorf("gemini decode: %w; raw=%s", err, string(respRaw))
	}
	if len(parsed.Candidates) == 0 || len(parsed.Candidates[0].Content.Parts) == 0 {
		return "", fmt.Errorf("gemini empty response: %s", string(respRaw))
	}

	out := strings.TrimSpace(parsed.Candidates[0].Content.Parts[0].Text)
	if out == "" {
		return "", fmt.Errorf("gemini empty text: %s", string(respRaw))
	}

	return out, nil
}

func (g *GeminiClient) generateContent(ctx context.Context, apiVersion string, raw []byte) ([]byte, error) {
	url := fmt.Sprintf(
		"https://generativelanguage.googleapis.com/%s/models/%s:generateContent",
		apiVersion,
		g.Model,
	)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("x-goog-api-key", g.APIKey)

	resp, err := g.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	defer resp.Body.Close()

	const maxBody = 1 << 20 // 1MB
	respRaw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{
			StatusCode: resp.StatusCode,
			APIVersion: apiVersion,
			Model:      g.Model,
			Body:       strings.TrimSpace(string(respRaw)),
		}
	}

	return respRaw, nil
}
