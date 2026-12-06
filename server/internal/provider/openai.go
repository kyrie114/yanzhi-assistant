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
	"time"

	"yanzhi/server/internal/apperr"
)

type Remote struct {
	ID        string
	Kind      string
	Name      string
	Protocol  string
	BaseURL   string
	Model     string
	APIKey    string
	Dimension int
}

type Client struct {
	HTTP *http.Client
}

func (c Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return http.DefaultClient
}

type Usage struct {
	Prompt     int
	Completion int
}

type openaiAdapter struct{}

func (c Client) Embed(ctx context.Context, remote Remote, texts []string) ([][]float32, Usage, error) {
	adapter, ok := c.adapterFor(remote)
	if !ok {
		return nil, Usage{}, apperr.ErrModelDown
	}
	return adapter.Embed(ctx, c, remote, texts)
}

func (c Client) Complete(ctx context.Context, remote Remote, system, user string) (string, Usage, error) {
	adapter, ok := c.adapterFor(remote)
	if !ok {
		return "", Usage{}, apperr.ErrModelDown
	}
	return adapter.Complete(ctx, c, remote, system, user)
}

// DescribeImage 调用已配置的多模态视觉接口识别图片内容或 OCR 文字。
func (c Client) DescribeImage(ctx context.Context, remote Remote, system, prompt, mimeType string, imageBytes []byte) (string, Usage, error) {
	adapter, ok := c.adapterFor(remote)
	if !ok {
		return "", Usage{}, apperr.ErrModelDown
	}
	return adapter.DescribeImage(ctx, c, remote, system, prompt, mimeType, imageBytes)
}

func (c Client) Stream(ctx context.Context, remote Remote, system, user string, onDelta func(string) error) (Usage, error) {
	adapter, ok := c.adapterFor(remote)
	if !ok {
		return Usage{}, apperr.ErrModelDown
	}
	return adapter.Stream(ctx, c, remote, system, user, onDelta)
}

type Probe struct {
	Result    string
	Message   string
	ElapsedMS int
}

func (c Client) Probe(ctx context.Context, remote Remote) Probe {
	adapter, ok := c.adapterFor(remote)
	if !ok {
		return Probe{Result: "unreachable", Message: "不支持的模型协议类型"}
	}
	return adapter.Probe(ctx, c, remote)
}

func (openaiAdapter) Embed(ctx context.Context, c Client, remote Remote, texts []string) ([][]float32, Usage, error) {
	body, _ := json.Marshal(map[string]any{"model": remote.Model, "input": texts})
	var parsed struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int `json:"prompt_tokens"`
			TotalTokens  int `json:"total_tokens"`
		} `json:"usage"`
	}
	if err := c.post(ctx, remote, "/embeddings", body, &parsed); err != nil {
		return nil, Usage{}, err
	}
	out := make([][]float32, len(texts))
	for _, row := range parsed.Data {
		if row.Index >= 0 && row.Index < len(out) {
			out[row.Index] = row.Embedding
		}
	}
	for _, vec := range out {
		if len(vec) == 0 {
			return nil, Usage{}, apperr.ErrModelDown
		}
	}
	return out, Usage{Prompt: parsed.Usage.PromptTokens}, nil
}

func (openaiAdapter) Complete(ctx context.Context, c Client, remote Remote, system, user string) (string, Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"model": remote.Model,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := c.post(ctx, remote, "/chat/completions", body, &parsed); err != nil {
		return "", Usage{}, err
	}
	if len(parsed.Choices) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return parsed.Choices[0].Message.Content, Usage{Prompt: parsed.Usage.PromptTokens, Completion: parsed.Usage.CompletionTokens}, nil
}

func (openaiAdapter) DescribeImage(ctx context.Context, c Client, remote Remote, system, prompt, mimeType string, imageBytes []byte) (string, Usage, error) {
	if len(imageBytes) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/png"
	}
	dataURI := "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(imageBytes)
	messages := []map[string]any{}
	if strings.TrimSpace(system) != "" {
		messages = append(messages, map[string]any{"role": "system", "content": system})
	}
	messages = append(messages, map[string]any{
		"role": "user",
		"content": []map[string]any{
			{"type": "text", "text": prompt},
			{"type": "image_url", "image_url": map[string]string{"url": dataURI}},
		},
	})
	body, _ := json.Marshal(map[string]any{
		"model":    remote.Model,
		"messages": messages,
	})
	var parsed struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
	}
	if err := c.post(ctx, remote, "/chat/completions", body, &parsed); err != nil {
		return "", Usage{}, err
	}
	if len(parsed.Choices) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return parsed.Choices[0].Message.Content, Usage{Prompt: parsed.Usage.PromptTokens, Completion: parsed.Usage.CompletionTokens}, nil
}

func (openaiAdapter) Stream(ctx context.Context, c Client, remote Remote, system, user string, onDelta func(string) error) (Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"model":  remote.Model,
		"stream": true,
		"messages": []map[string]string{
			{"role": "system", "content": system},
			{"role": "user", "content": user},
		},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint(remote.BaseURL, "/chat/completions"), bytes.NewReader(body))
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	req.Header.Set("Content-Type", "application/json")
	if remote.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+remote.APIKey)
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return Usage{}, apperr.ErrModelDown
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Usage{}, apperr.ErrModelDown
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 2<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ":") {
			continue
		}
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		if len(chunk.Choices) == 0 || chunk.Choices[0].Delta.Content == "" {
			continue
		}
		if err := onDelta(chunk.Choices[0].Delta.Content); err != nil {
			return Usage{}, err
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return Usage{}, apperr.ErrModelDown
	}
	return Usage{}, nil
}

func (openaiAdapter) Probe(ctx context.Context, c Client, remote Remote) Probe {
	var path string
	var body []byte
	switch remote.Kind {
	case "embedding":
		path = "/embeddings"
		body, _ = json.Marshal(map[string]any{"model": remote.Model, "input": "ping"})
	case "rerank":
		path = "/rerank"
		body, _ = json.Marshal(map[string]any{"model": remote.Model, "query": "ping", "documents": []string{"ping"}})
	default:
		path = "/chat/completions"
		body, _ = json.Marshal(map[string]any{
			"model": remote.Model, "max_tokens": 1,
			"messages": []map[string]string{{"role": "user", "content": "ping"}},
		})
	}
	var headers map[string]string
	if remote.APIKey != "" {
		headers = map[string]string{"Authorization": "Bearer " + remote.APIKey}
	}
	return c.probeRequest(ctx, endpoint(remote.BaseURL, path), headers, body, nil)
}

func (c Client) post(ctx context.Context, remote Remote, path string, body []byte, dest any) error {
	var headers map[string]string
	if remote.APIKey != "" {
		headers = map[string]string{"Authorization": "Bearer " + remote.APIKey}
	}
	return c.doJSON(ctx, endpoint(remote.BaseURL, path), headers, body, dest)
}

func endpoint(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

func ms(start time.Time) int {
	return int(time.Since(start).Milliseconds())
}
