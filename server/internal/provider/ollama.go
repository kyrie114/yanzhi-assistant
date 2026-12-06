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

type ollamaAdapter struct{}

func ollamaEndpoint(base, suffix string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	b = strings.TrimSuffix(b, "/v1")
	b = strings.TrimSuffix(b, "/api")
	return strings.TrimRight(b, "/") + suffix
}

func ollamaHeaders(apiKey string) map[string]string {
	if strings.TrimSpace(apiKey) == "" {
		return nil
	}
	return map[string]string{"Authorization": "Bearer " + strings.TrimSpace(apiKey)}
}

func ollamaMessages(system, user string) []map[string]string {
	msgs := make([]map[string]string, 0, 2)
	if strings.TrimSpace(system) != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": system})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": user})
	return msgs
}

type ollamaChatResp struct {
	Message struct {
		Content string `json:"content"`
	} `json:"message"`
	Done            bool `json:"done"`
	PromptEvalCount int  `json:"prompt_eval_count"`
	EvalCount       int  `json:"eval_count"`
}

func (ollamaAdapter) Complete(ctx context.Context, c Client, remote Remote, system, user string) (string, Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"model":    remote.Model,
		"stream":   false,
		"messages": ollamaMessages(system, user),
	})
	var parsed ollamaChatResp
	if err := c.doJSON(ctx, ollamaEndpoint(remote.BaseURL, "/api/chat"), ollamaHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	return parsed.Message.Content, Usage{
		Prompt:     parsed.PromptEvalCount,
		Completion: parsed.EvalCount,
	}, nil
}

func (ollamaAdapter) Stream(ctx context.Context, c Client, remote Remote, system, user string, onDelta func(string) error) (Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"model":    remote.Model,
		"stream":   true,
		"messages": ollamaMessages(system, user),
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ollamaEndpoint(remote.BaseURL, "/api/chat"), bytes.NewReader(body))
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	req.Header.Set("Content-Type", "application/json")
	if strings.TrimSpace(remote.APIKey) != "" {
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(remote.APIKey))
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
		if line == "" {
			continue
		}
		var chunk ollamaChatResp
		if json.Unmarshal([]byte(line), &chunk) != nil {
			continue
		}
		if chunk.Message.Content != "" {
			if err := onDelta(chunk.Message.Content); err != nil {
				return usage, err
			}
		}
		if chunk.Done {
			usage = Usage{
				Prompt:     chunk.PromptEvalCount,
				Completion: chunk.EvalCount,
			}
			break
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return usage, apperr.ErrModelDown
	}
	return usage, nil
}

func (ollamaAdapter) DescribeImage(ctx context.Context, c Client, remote Remote, system, prompt, _ string, imageBytes []byte) (string, Usage, error) {
	if len(imageBytes) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	msgs := make([]map[string]any, 0, 2)
	if strings.TrimSpace(system) != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": system})
	}
	msgs = append(msgs, map[string]any{
		"role":    "user",
		"content": prompt,
		"images":  []string{base64.StdEncoding.EncodeToString(imageBytes)},
	})
	body, _ := json.Marshal(map[string]any{
		"model":    remote.Model,
		"stream":   false,
		"messages": msgs,
	})
	var parsed ollamaChatResp
	if err := c.doJSON(ctx, ollamaEndpoint(remote.BaseURL, "/api/chat"), ollamaHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	return parsed.Message.Content, Usage{
		Prompt:     parsed.PromptEvalCount,
		Completion: parsed.EvalCount,
	}, nil
}

func (ollamaAdapter) Embed(ctx context.Context, c Client, remote Remote, texts []string) ([][]float32, Usage, error) {
	body, _ := json.Marshal(map[string]any{
		"model": remote.Model,
		"input": texts,
	})
	var parsed struct {
		Embeddings      [][]float32 `json:"embeddings"`
		PromptEvalCount int         `json:"prompt_eval_count"`
	}
	if err := c.doJSON(ctx, ollamaEndpoint(remote.BaseURL, "/api/embed"), ollamaHeaders(remote.APIKey), body, &parsed); err != nil {
		return nil, Usage{}, err
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, Usage{}, apperr.ErrModelDown
	}
	for _, vec := range parsed.Embeddings {
		if len(vec) == 0 {
			return nil, Usage{}, apperr.ErrModelDown
		}
	}
	return parsed.Embeddings, Usage{Prompt: parsed.PromptEvalCount}, nil
}

func (ollamaAdapter) Rerank(context.Context, Client, Remote, string, []string) ([]RerankResult, Usage, error) {
	return nil, Usage{}, apperr.ErrModelDown
}

func (ollamaAdapter) Probe(ctx context.Context, c Client, remote Remote) Probe {
	if remote.Kind == "embedding" {
		body, _ := json.Marshal(map[string]any{"model": remote.Model, "input": "ping"})
		return c.probeRequest(ctx, ollamaEndpoint(remote.BaseURL, "/api/embed"), ollamaHeaders(remote.APIKey), body, nil)
	}
	body, _ := json.Marshal(map[string]any{
		"model":    remote.Model,
		"stream":   false,
		"messages": []map[string]string{{"role": "user", "content": "ping"}},
		"options":  map[string]int{"num_predict": 1},
	})
	return c.probeRequest(ctx, ollamaEndpoint(remote.BaseURL, "/api/chat"), ollamaHeaders(remote.APIKey), body, nil)
}
