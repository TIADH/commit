package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Client struct {
	BaseURL    string
	APIKey     string
	Model      string
	MaxOutput  int
	Verbose    bool
	HTTPClient *http.Client
}

type chatRequest struct {
	Model     string        `json:"model"`
	Messages  []chatMessage `json:"messages"`
	MaxTokens int           `json:"max_tokens,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
		Type    string `json:"type"`
	} `json:"error"`
}

func New(baseURL, apiKey, model string, maxOutput int) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		APIKey:     apiKey,
		Model:      model,
		MaxOutput:  maxOutput,
		HTTPClient: &http.Client{Timeout: 120 * time.Second},
	}
}

func (c *Client) Complete(ctx context.Context, systemPrompt, userPrompt string) (string, error) {
	reqBody := chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: systemPrompt},
			{Role: "user", Content: userPrompt},
		},
		MaxTokens: c.MaxOutput,
	}
	b, err := json.Marshal(reqBody)
	if err != nil {
		return "", fmt.Errorf("marshal request: %w", err)
	}

	endpoint := c.BaseURL + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(b))
	if err != nil {
		return "", fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)

	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		if c.Verbose {
			return "", fmt.Errorf("request completion: %w (endpoint: %s)", err, endpoint)
		}
		return "", fmt.Errorf("request completion: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 5<<20))
	if err != nil {
		return "", fmt.Errorf("read response: %w", err)
	}

	var cr chatResponse
	if err := json.Unmarshal(body, &cr); err != nil {
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return "", fmt.Errorf("llm api error (status %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		if c.Verbose {
			return "", fmt.Errorf("decode response: %w\nresponse: %s", err, strings.TrimSpace(string(body)))
		}
		return "", fmt.Errorf("decode response: %w", err)
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		if cr.Error != nil && cr.Error.Message != "" {
			if c.Verbose {
				return "", fmt.Errorf("llm api error (status %d): %s\nresponse: %s", resp.StatusCode, cr.Error.Message, strings.TrimSpace(string(body)))
			}
			return "", fmt.Errorf("llm api error (status %d): %s", resp.StatusCode, cr.Error.Message)
		}
		return "", fmt.Errorf("llm api error (status %d): %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if cr.Error != nil && cr.Error.Message != "" {
		if c.Verbose {
			return "", fmt.Errorf("llm api error: %s\nresponse: %s", cr.Error.Message, strings.TrimSpace(string(body)))
		}
		return "", fmt.Errorf("llm api error: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return "", fmt.Errorf("llm returned no choices")
	}

	msg := strings.TrimSpace(cr.Choices[0].Message.Content)
	msg = cleanMessage(msg)
	if msg == "" {
		return "", fmt.Errorf("llm returned empty message")
	}
	return msg, nil
}

func cleanMessage(s string) string {
	s = strings.TrimSpace(s)
	// Strip markdown code fences if the model wrapped the whole message.
	if strings.HasPrefix(s, "```") {
		lines := strings.Split(s, "\n")
		if len(lines) >= 2 {
			// remove first fence line
			lines = lines[1:]
			// remove trailing fence
			if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "```" {
				lines = lines[:len(lines)-1]
			}
			s = strings.TrimSpace(strings.Join(lines, "\n"))
		}
	}
	return s
}
