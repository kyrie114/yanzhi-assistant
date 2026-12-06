package provider

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestValidateKindProtocolAndCapabilities(t *testing.T) {
	cases := []struct {
		kind     string
		protocol string
		wantOK   bool
	}{
		{"chat", "", true},
		{"chat", ProtocolOpenAI, true},
		{"chat", ProtocolAnthropic, true},
		{"chat", ProtocolGemini, true},
		{"chat", ProtocolOllama, true},
		{"vision", ProtocolAnthropic, true},
		{"vision", ProtocolGemini, true},
		{"vision", ProtocolOllama, true},
		{"embedding", ProtocolOpenAI, true},
		{"embedding", ProtocolGemini, true},
		{"embedding", ProtocolOllama, true},
		{"embedding", ProtocolAnthropic, false},
		{"rerank", ProtocolOpenAI, true},
		{"rerank", ProtocolAnthropic, false},
		{"rerank", ProtocolGemini, false},
		{"rerank", ProtocolOllama, false},
		{"chat", "unknown-proto", false},
		{"bad-kind", ProtocolOpenAI, false},
	}
	for _, tc := range cases {
		err := ValidateKindProtocol(tc.kind, tc.protocol)
		if tc.wantOK && err != nil {
			t.Fatalf("ValidateKindProtocol(%q, %q) unexpected error: %v", tc.kind, tc.protocol, err)
		}
		if !tc.wantOK && err == nil {
			t.Fatalf("ValidateKindProtocol(%q, %q) expected error, got nil", tc.kind, tc.protocol)
		}
	}
	if RequiresAPIKey(ProtocolOllama) {
		t.Fatal("ollama must not require an API key")
	}
	for _, p := range []string{ProtocolOpenAI, ProtocolAnthropic, ProtocolGemini} {
		if !RequiresAPIKey(p) {
			t.Fatalf("protocol %q should require API key", p)
		}
	}
}

func TestAnthropicAdapterCompleteStreamVisionProbe(t *testing.T) {
	var (
		mu      sync.Mutex
		paths   []string
		apiKeys []string
		vers    []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		mu.Lock()
		paths = append(paths, r.URL.Path)
		apiKeys = append(apiKeys, r.Header.Get("x-api-key"))
		vers = append(vers, r.Header.Get("anthropic-version"))
		mu.Unlock()

		var req map[string]any
		_ = json.Unmarshal(bodyBytes, &req)
		if r.Header.Get("x-api-key") == "bad-key" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if stream, _ := req["stream"].(bool); stream {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":11}}}\n\n"))
			_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"你好\"}}\n\n"))
			_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Claude\"}}\n\n"))
			_, _ = w.Write([]byte("event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":7}}\n\n"))
			_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"content": []map[string]string{{"type": "text", "text": "anthropic-ok"}},
			"usage":   map[string]int{"input_tokens": 9, "output_tokens": 4},
		})
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client()}
	remote := Remote{Kind: "chat", Protocol: ProtocolAnthropic, BaseURL: srv.URL, Model: "claude-3-7-sonnet", APIKey: "sk-ant-123"}

	text, usage, err := c.Complete(context.Background(), remote, "sys prompt", "hi")
	if err != nil || text != "anthropic-ok" || usage.Prompt != 9 || usage.Completion != 4 {
		t.Fatalf("Complete = (%q, %+v, %v)", text, usage, err)
	}

	var streamed strings.Builder
	streamUsage, err := c.Stream(context.Background(), remote, "sys prompt", "hi", func(d string) error {
		streamed.WriteString(d)
		return nil
	})
	if err != nil || streamed.String() != "你好Claude" || streamUsage.Prompt != 11 || streamUsage.Completion != 7 {
		t.Fatalf("Stream = (%q, %+v, %v)", streamed.String(), streamUsage, err)
	}

	vis, _, err := c.DescribeImage(context.Background(), Remote{
		Kind: "vision", Protocol: ProtocolAnthropic, BaseURL: srv.URL + "/v1", Model: "claude-3-7-sonnet", APIKey: "sk-ant-123",
	}, "", "describe", "image/png", []byte{1, 2, 3})
	if err != nil || vis != "anthropic-ok" {
		t.Fatalf("DescribeImage = (%q, %v)", vis, err)
	}

	if p := c.Probe(context.Background(), remote); p.Result != "ok" {
		t.Fatalf("Probe ok failed: %+v", p)
	}
	badRemote := remote
	badRemote.APIKey = "bad-key"
	if p := c.Probe(context.Background(), badRemote); p.Result != "unauthorized" {
		t.Fatalf("Probe bad key expected unauthorized, got %+v", p)
	}

	mu.Lock()
	defer mu.Unlock()
	for i, p := range paths {
		if p != "/v1/messages" {
			t.Fatalf("call %d path = %q, want /v1/messages", i, p)
		}
		if vers[i] != anthropicAPIVersion {
			t.Fatalf("call %d version = %q", i, vers[i])
		}
	}
	if apiKeys[0] != "sk-ant-123" {
		t.Fatalf("expected x-api-key header, got %v", apiKeys)
	}
}

func TestGeminiAdapterCompleteStreamEmbedVisionProbe(t *testing.T) {
	var (
		mu       sync.Mutex
		queries  []string
		headers  []string
		reqPaths []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		queries = append(queries, r.URL.RawQuery)
		headers = append(headers, r.Header.Get("x-goog-api-key"))
		reqPaths = append(reqPaths, r.URL.Path)
		mu.Unlock()

		if r.Header.Get("x-goog-api-key") == "invalid-gem" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"status":"INVALID_ARGUMENT","message":"API key not valid"}}`))
			return
		}
		if strings.HasSuffix(r.URL.Path, ":streamGenerateContent") {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"gem-\"}]}}]}\n\n"))
			_, _ = w.Write([]byte("data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"stream\"}]}}],\"usageMetadata\":{\"promptTokenCount\":6,\"candidatesTokenCount\":5}}\n\n"))
			return
		}
		if strings.HasSuffix(r.URL.Path, ":batchEmbedContents") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embeddings": []map[string]any{
					{"values": []float32{0.1, 0.2}},
					{"values": []float32{0.3, 0.4}},
				},
			})
			return
		}
		if strings.HasSuffix(r.URL.Path, ":embedContent") {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embedding": map[string]any{"values": []float32{0.5, 0.6}},
			})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"candidates":    []map[string]any{{"content": map[string]any{"parts": []map[string]string{{"text": "gemini-ok"}}}}},
			"usageMetadata": map[string]int{"promptTokenCount": 8, "candidatesTokenCount": 3},
		})
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client()}
	chatRemote := Remote{Kind: "chat", Protocol: ProtocolGemini, BaseURL: srv.URL, Model: "gemini-2.5-flash", APIKey: "gem-secret"}

	out, usage, err := c.Complete(context.Background(), chatRemote, "sys", "hello")
	if err != nil || out != "gemini-ok" || usage.Prompt != 8 || usage.Completion != 3 {
		t.Fatalf("Gemini Complete = (%q, %+v, %v)", out, usage, err)
	}

	var streamed strings.Builder
	sUsage, err := c.Stream(context.Background(), chatRemote, "sys", "hello", func(d string) error {
		streamed.WriteString(d)
		return nil
	})
	if err != nil || streamed.String() != "gem-stream" || sUsage.Prompt != 6 || sUsage.Completion != 5 {
		t.Fatalf("Gemini Stream = (%q, %+v, %v)", streamed.String(), sUsage, err)
	}

	embRemote := Remote{Kind: "embedding", Protocol: ProtocolGemini, BaseURL: srv.URL, Model: "text-embedding-004", APIKey: "gem-secret", Dimension: 2}
	vecs, _, err := c.Embed(context.Background(), embRemote, []string{"a", "b"})
	if err != nil || len(vecs) != 2 || vecs[1][1] != 0.4 {
		t.Fatalf("Gemini Embed = (%v, %v)", vecs, err)
	}
	if p := c.Probe(context.Background(), embRemote); p.Result != "ok" {
		t.Fatalf("Gemini Embed Probe = %+v", p)
	}

	vis, _, err := c.DescribeImage(context.Background(), Remote{
		Kind: "vision", Protocol: ProtocolGemini, BaseURL: srv.URL, Model: "gemini-2.5-flash", APIKey: "gem-secret",
	}, "", "what is this?", "image/jpeg", []byte{9, 8, 7})
	if err != nil || vis != "gemini-ok" {
		t.Fatalf("Gemini DescribeImage = (%q, %v)", vis, err)
	}

	badRemote := chatRemote
	badRemote.APIKey = "invalid-gem"
	if p := c.Probe(context.Background(), badRemote); p.Result != "unauthorized" {
		t.Fatalf("Gemini invalid key probe = %+v", p)
	}

	mu.Lock()
	defer mu.Unlock()
	for i, q := range queries {
		if strings.Contains(q, "gem-secret") || strings.Contains(q, "invalid-gem") || strings.Contains(q, "key=") {
			t.Fatalf("call %d leaked api key in query: %q", i, q)
		}
	}
	if len(headers) == 0 || headers[0] != "gem-secret" {
		t.Fatalf("expected x-goog-api-key header, got %v", headers)
	}
	if reqPaths[0] != "/v1beta/models/gemini-2.5-flash:generateContent" {
		t.Fatalf("unexpected gemini path: %q", reqPaths[0])
	}
}

func TestOllamaAdapterKeylessCompleteStreamEmbedProbe(t *testing.T) {
	var (
		mu       sync.Mutex
		authSeen []string
		paths    []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, _ := io.ReadAll(r.Body)
		mu.Lock()
		authSeen = append(authSeen, r.Header.Get("Authorization"))
		paths = append(paths, r.URL.Path)
		mu.Unlock()

		var req map[string]any
		_ = json.Unmarshal(bodyBytes, &req)
		if r.URL.Path == "/api/embed" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"embeddings":        [][]float32{{0.7, 0.8}},
				"prompt_eval_count": 3,
			})
			return
		}
		if stream, _ := req["stream"].(bool); stream {
			_, _ = w.Write([]byte("{\"message\":{\"content\":\"local-\"},\"done\":false}\n"))
			_, _ = w.Write([]byte("{\"message\":{\"content\":\"ollama\"},\"done\":true,\"prompt_eval_count\":4,\"eval_count\":2}\n"))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"message":           map[string]string{"content": "ollama-ok"},
			"done":              true,
			"prompt_eval_count": 5,
			"eval_count":        2,
		})
	}))
	defer srv.Close()

	c := Client{HTTP: srv.Client()}
	remote := Remote{Kind: "chat", Protocol: ProtocolOllama, BaseURL: srv.URL + "/v1", Model: "qwen2.5:7b"}

	out, usage, err := c.Complete(context.Background(), remote, "sys", "hi")
	if err != nil || out != "ollama-ok" || usage.Prompt != 5 || usage.Completion != 2 {
		t.Fatalf("Ollama Complete = (%q, %+v, %v)", out, usage, err)
	}

	var streamed strings.Builder
	sUsage, err := c.Stream(context.Background(), remote, "", "hi", func(d string) error {
		streamed.WriteString(d)
		return nil
	})
	if err != nil || streamed.String() != "local-ollama" || sUsage.Prompt != 4 || sUsage.Completion != 2 {
		t.Fatalf("Ollama Stream = (%q, %+v, %v)", streamed.String(), sUsage, err)
	}

	vecs, _, err := c.Embed(context.Background(), Remote{
		Kind: "embedding", Protocol: ProtocolOllama, BaseURL: srv.URL, Model: "nomic-embed-text",
	}, []string{"hello"})
	if err != nil || len(vecs) != 1 || vecs[0][0] != 0.7 {
		t.Fatalf("Ollama Embed = (%v, %v)", vecs, err)
	}

	if p := c.Probe(context.Background(), remote); p.Result != "ok" {
		t.Fatalf("Ollama Probe = %+v", p)
	}

	mu.Lock()
	defer mu.Unlock()
	for i, a := range authSeen {
		if a != "" {
			t.Fatalf("call %d expected empty Authorization for keyless ollama, got %q", i, a)
		}
	}
	if paths[0] != "/api/chat" {
		t.Fatalf("expected /v1 stripped to /api/chat, got %q", paths[0])
	}
}
