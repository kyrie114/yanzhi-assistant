package provider

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDescribeImage(t *testing.T) {
	var capturedURL, authHeader, imgURL string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		capturedURL = r.URL.Path
		authHeader = r.Header.Get("Authorization")
		var payload struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string          `json:"role"`
				Content json.RawMessage `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		var parts []struct {
			Type     string `json:"type"`
			Text     string `json:"text"`
			ImageURL struct {
				URL string `json:"url"`
			} `json:"image_url"`
		}
		_ = json.Unmarshal(payload.Messages[len(payload.Messages)-1].Content, &parts)
		for _, p := range parts {
			if p.Type == "image_url" {
				imgURL = p.ImageURL.URL
			}
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OCR-SENTENCE-42"}}],"usage":{"prompt_tokens":10,"completion_tokens":5}}`))
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client()}
	rem := Remote{Kind: "vision", BaseURL: srv.URL, Model: "qwen-vl", APIKey: "sk-test"}
	out, usage, err := c.DescribeImage(context.Background(), rem, "sys", "read text", "", []byte("\x89PNG\r\n\x1a\n123"))
	if err != nil {
		t.Fatalf("DescribeImage: %v", err)
	}
	if out != "OCR-SENTENCE-42" || usage.Prompt != 10 || usage.Completion != 5 {
		t.Fatalf("unexpected response: out=%q usage=%+v", out, usage)
	}
	if capturedURL != "/chat/completions" || authHeader != "Bearer sk-test" {
		t.Fatalf("unexpected request: path=%s auth=%s", capturedURL, authHeader)
	}
	if !strings.HasPrefix(imgURL, "data:image/png;base64,") {
		t.Fatalf("expected data URI, got %q", imgURL)
	}
	if _, _, err := c.DescribeImage(context.Background(), rem, "", "empty", "image/png", nil); err == nil {
		t.Fatal("expected error for empty image bytes")
	}
}
