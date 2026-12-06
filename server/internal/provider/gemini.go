package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"

	"yanzhi/server/internal/apperr"
)

type geminiAdapter struct{}

func geminiEndpoint(base, model, action string) string {
	b := strings.TrimRight(strings.TrimSpace(base), "/")
	if !strings.Contains(b, "/v1") {
		b += "/v1beta"
	}
	m := strings.TrimPrefix(strings.TrimSpace(model), "models/")
	return b + "/models/" + url.PathEscape(m) + ":" + action
}

func geminiHeaders(apiKey string) map[string]string {
	return map[string]string{
		"x-goog-api-key": apiKey,
	}
}

type geminiGenerateResp struct {
	Candidates []struct {
		Content struct {
			Parts []struct {
				Text string `json:"text"`
			} `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
}

func joinGeminiText(resp geminiGenerateResp) string {
	if len(resp.Candidates) == 0 {
		return ""
	}
	var b strings.Builder
	for _, part := range resp.Candidates[0].Content.Parts {
		b.WriteString(part.Text)
	}
	return b.String()
}

func buildGeminiGenerateBody(system string, parts []map[string]any) []byte {
	payload := map[string]any{
		"contents": []map[string]any{
			{"role": "user", "parts": parts},
		},
	}
	if strings.TrimSpace(system) != "" {
		payload["system_instruction"] = map[string]any{
			"parts": []map[string]string{{"text": system}},
		}
	}
	body, _ := json.Marshal(payload)
	return body
}

func (geminiAdapter) Complete(ctx context.Context, c Client, remote Remote, system, user string) (string, Usage, error) {
	body := buildGeminiGenerateBody(system, []map[string]any{{"text": user}})
	var parsed geminiGenerateResp
	if err := c.doJSON(ctx, geminiEndpoint(remote.BaseURL, remote.Model, "generateContent"), geminiHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	if len(parsed.Candidates) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return joinGeminiText(parsed), Usage{
		Prompt:     parsed.UsageMetadata.PromptTokenCount,
		Completion: parsed.UsageMetadata.CandidatesTokenCount,
	}, nil
}

func (geminiAdapter) Stream(ctx context.Context, c Client, remote Remote, system, user string, onDelta func(string) error) (Usage, error) {
	body := buildGeminiGenerateBody(system, []map[string]any{{"text": user}})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, geminiEndpoint(remote.BaseURL, remote.Model, "streamGenerateContent?alt=sse"), bytes.NewReader(body))
	if err != nil {
		return Usage{}, apperr.ErrModelDown
	}
	req.Header.Set("Content-Type", "application/json")
	if remote.APIKey != "" {
		req.Header.Set("x-goog-api-key", remote.APIKey)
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
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		payload := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if payload == "[DONE]" {
			break
		}
		var chunk geminiGenerateResp
		if json.Unmarshal([]byte(payload), &chunk) != nil {
			continue
		}
		if chunk.UsageMetadata.PromptTokenCount > 0 {
			usage.Prompt = chunk.UsageMetadata.PromptTokenCount
		}
		if chunk.UsageMetadata.CandidatesTokenCount > 0 {
			usage.Completion = chunk.UsageMetadata.CandidatesTokenCount
		}
		if delta := joinGeminiText(chunk); delta != "" {
			if err := onDelta(delta); err != nil {
				return usage, err
			}
		}
	}
	if err := sc.Err(); err != nil && !errors.Is(err, context.Canceled) {
		return usage, apperr.ErrModelDown
	}
	return usage, nil
}

func (geminiAdapter) DescribeImage(ctx context.Context, c Client, remote Remote, system, prompt, mimeType string, imageBytes []byte) (string, Usage, error) {
	if len(imageBytes) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	if strings.TrimSpace(mimeType) == "" {
		mimeType = "image/png"
	}
	body := buildGeminiGenerateBody(system, []map[string]any{
		{"text": prompt},
		{"inline_data": map[string]string{
			"mime_type": mimeType,
			"data":      base64.StdEncoding.EncodeToString(imageBytes),
		}},
	})
	var parsed geminiGenerateResp
	if err := c.doJSON(ctx, geminiEndpoint(remote.BaseURL, remote.Model, "generateContent"), geminiHeaders(remote.APIKey), body, &parsed); err != nil {
		return "", Usage{}, err
	}
	if len(parsed.Candidates) == 0 {
		return "", Usage{}, apperr.ErrModelDown
	}
	return joinGeminiText(parsed), Usage{
		Prompt:     parsed.UsageMetadata.PromptTokenCount,
		Completion: parsed.UsageMetadata.CandidatesTokenCount,
	}, nil
}

func (geminiAdapter) Embed(ctx context.Context, c Client, remote Remote, texts []string) ([][]float32, Usage, error) {
	modelRef := "models/" + strings.TrimPrefix(strings.TrimSpace(remote.Model), "models/")
	reqs := make([]map[string]any, 0, len(texts))
	for _, t := range texts {
		item := map[string]any{
			"model": modelRef,
			"content": map[string]any{
				"parts": []map[string]string{{"text": t}},
			},
		}
		if remote.Dimension > 0 {
			item["outputDimensionality"] = remote.Dimension
		}
		reqs = append(reqs, item)
	}
	body, _ := json.Marshal(map[string]any{"requests": reqs})
	var parsed struct {
		Embeddings []struct {
			Values []float32 `json:"values"`
		} `json:"embeddings"`
	}
	if err := c.doJSON(ctx, geminiEndpoint(remote.BaseURL, remote.Model, "batchEmbedContents"), geminiHeaders(remote.APIKey), body, &parsed); err != nil {
		return nil, Usage{}, err
	}
	if len(parsed.Embeddings) != len(texts) {
		return nil, Usage{}, apperr.ErrModelDown
	}
	out := make([][]float32, len(texts))
	for i, emb := range parsed.Embeddings {
		if len(emb.Values) == 0 {
			return nil, Usage{}, apperr.ErrModelDown
		}
		out[i] = emb.Values
	}
	return out, Usage{}, nil
}

func (geminiAdapter) Rerank(context.Context, Client, Remote, string, []string) ([]RerankResult, Usage, error) {
	return nil, Usage{}, apperr.ErrModelDown
}

func (geminiAdapter) Probe(ctx context.Context, c Client, remote Remote) Probe {
	var targetURL string
	var body []byte
	if remote.Kind == "embedding" {
		targetURL = geminiEndpoint(remote.BaseURL, remote.Model, "embedContent")
		payload := map[string]any{
			"content": map[string]any{"parts": []map[string]string{{"text": "ping"}}},
		}
		if remote.Dimension > 0 {
			payload["outputDimensionality"] = remote.Dimension
		}
		body, _ = json.Marshal(payload)
	} else {
		targetURL = geminiEndpoint(remote.BaseURL, remote.Model, "generateContent")
		body, _ = json.Marshal(map[string]any{
			"contents":         []map[string]any{{"role": "user", "parts": []map[string]string{{"text": "ping"}}}},
			"generationConfig": map[string]int{"maxOutputTokens": 1},
		})
	}
	return c.probeRequest(ctx, targetURL, geminiHeaders(remote.APIKey), body, func(status int, raw []byte) bool {
		if status != http.StatusBadRequest {
			return false
		}
		s := string(raw)
		return strings.Contains(s, "API_KEY_INVALID") || strings.Contains(s, "API key not valid")
	})
}
