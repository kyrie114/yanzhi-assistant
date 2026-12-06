package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"yanzhi/server/internal/apperr"
)

const anthropicAPIVersion = "2023-06-01"

type anthropicAdapter struct{}

func anthropicEndpoint(base string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if strings.HasSuffix(b, "/v1") {
		return b + "/messages"
	}
	return b + "/v1/messages"
}

func anthropicHeaders(apiKey string) map[string]string {
	return map[string]string{
		"x-api-key":         apiKey,
		"anthropic-version": anthropicAPIVersion,
	}
}

type anthropicMessageResp struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

func joinAnthropicText(resp anthropicMessageResp) string {
	var b strings.Builder
	for _, blk := range resp.Content {
		if blk.Type == "text" || blk.Type == "" {
			b.WriteString(blk.Text)
		}
	}
	return b.String()
}

func (anthropicAdapter) Complete(ctx context.Context, c Client, remote Remote, system, user string) (string, Usage, error) {
	payload := map[string]any{
		"model":      remote.Model,
		"max_tokens": 4096,
		"messages": []map[string]string{
			{"role": "user", "content": user},
		},
	}
	if strings.TrimSpace(system) != "" {
		payload["system"] = system
	}
	body, _ := json.Marshal(payload)
	var parsed anthropicMessageResp
	if err := c.doJSON(ctx, anthropicEndpoint(remote.BaseURL), anthropicHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	text := joinAnthropicText(parsed)
	if text == "" && len(parsed.Content) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return text, Usage{
		Prompt:     parsed.Usage.InputTokens,
		Completion: parsed.Usage.OutputTokens,
	}, nil
}

func (anthropicAdapter) Stream(ctx context.Context, c Client, remote Remote, system, user string, onDelta func(string) error) (Usage, error) {
	payload := map[string]any{
		"model":      remote.Model,
		"max_tokens": 4096,
		"stream":     true,
		"messages": []map[string]string{
			{"role": "user", "content": user},
		},
	}
	if strings.TrimSpace(system) != "" {
		payload["system"] = system
	}
	body, _ := json.Marshal(payload)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, anthropicEndpoint(remote.BaseURL), bytes.NewReader(body))
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range anthropicHeaders(remote.APIKey) {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Usage{}, apperr.ErrModelDown
	}

	var usage Usage
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") || strings.HasPrefix(line, "event:") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "[DONE]" {
			break
		}
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if json.Unmarshal([]byte(data), &ev) != nil {
			continue
		}
		switch ev.Type {
		case "message_start":
			if ev.Message.Usage.InputTokens > 0 {
				usage.Prompt = ev.Message.Usage.InputTokens
			}
		case "content_block_delta":
			if ev.Delta.Text != "" {
				if err := onDelta(ev.Delta.Text); err != nil {
					return usage, err
				}
			}
		case "message_delta":
			if ev.Usage.OutputTokens > 0 {
				usage.Completion = ev.Usage.OutputTokens
			}
		case "message_stop":
			return usage, nil
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return usage, apperr.ErrModelDown
	}
	return usage, nil
}

func (anthropicAdapter) DescribeImage(ctx context.Context, c Client, remote Remote, system, prompt, mimeType string, imageBytes []byte) (string, Usage, error) {
	if len(imageBytes) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/png"
	}
	payload := map[string]any{
		"model":      remote.Model,
		"max_tokens": 2048,
		"messages": []map[string]any{
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "image",
						"source": map[string]string{
							"type":       "base64",
							"media_type": mimeType,
							"data":       base64.StdEncoding.EncodeToString(imageBytes),
						},
					},
					{
						"type": "text",
						"text": prompt,
					},
				},
			},
		},
	}
	if strings.TrimSpace(system) != "" {
		payload["system"] = system
	}
	body, _ := json.Marshal(payload)
	var parsed anthropicMessageResp
	if err := c.doJSON(ctx, anthropicEndpoint(remote.BaseURL), anthropicHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	text := joinAnthropicText(parsed)
	if text == "" && len(parsed.Content) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return text, Usage{
		Prompt:     parsed.Usage.InputTokens,
		Completion: parsed.Usage.OutputTokens,
	}, nil
}

func (anthropicAdapter) Embed(context.Context, Client, Remote, []string) ([][]float32, Usage, error) {
	return nil, Usage{}, apperr.ErrModelDown
}

func (anthropicAdapter) Rerank(context.Context, Client, Remote, string, []string) ([]RerankResult, Usage, error) {
	return nil, Usage{}, apperr.ErrModelDown
}

func (anthropicAdapter) Probe(ctx context.Context, c Client, remote Remote) Probe {
	body, _ := json.Marshal(map[string]any{
		"model":      remote.Model,
		"max_tokens": 1,
		"messages":   []map[string]string{{"role": "user", "content": "ping"}},
	})
	return c.probeRequest(ctx, anthropicEndpoint(remote.BaseURL), anthropicHeaders(remote.APIKey), body, nil)
}
