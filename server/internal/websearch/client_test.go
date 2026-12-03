package websearch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/qa"
)

func testChecker() func(context.Context, string) error {
	c := &fetch.Checker{
		LookupIP: func(_ context.Context, host string) ([]netip.Addr, error) {
			if host == "127.0.0.1" || host == "localhost" {
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			}
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	}
	return c.Check
}

func TestHTTPClientSearchFiltersUnsafeAndCapsResults(t *testing.T) {
	var gotAuth, gotQuery, gotFormat string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotQuery = r.URL.Query().Get("q")
		gotFormat = r.URL.Query().Get("format")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"results": []map[string]any{
				{"title": "Local Secret", "url": "http://127.0.0.1:8080/secret", "content": "leak"},
				{"title": "Metadata", "url": "http://169.254.169.254/latest/meta-data/", "content": "leak"},
				{"title": "", "url": "https://docs.example.org/empty-title", "content": "skip"},
				{"title": "Public Spec", "url": "https://docs.example.org/spec", "content": strings.Repeat("字", 700)},
				{"title": "Duplicate", "url": "https://docs.example.org/spec", "content": "dup"},
				{"title": "Benchmark Note", "url": "https://docs.example.org/bench", "snippet": "Latency 12ms"},
				{"title": "Extra Item", "url": "https://docs.example.org/extra", "content": "extra"},
			},
		})
	}))
	defer srv.Close()

	client := NewHTTPClient(srv.URL, "secret-token")
	client.CheckURL = testChecker()

	got, err := client.SearchWeb(context.Background(), "attention paper", 2)
	if err != nil {
		t.Fatalf("SearchWeb failed: %v", err)
	}
	if gotAuth != "Bearer secret-token" || gotQuery != "attention paper" || gotFormat != "json" {
		t.Fatalf("unexpected request metadata auth=%q query=%q format=%q", gotAuth, gotQuery, gotFormat)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2 filtered results, got %+v", got)
	}
	if got[0].Title != "Public Spec" || got[0].URL != "https://docs.example.org/spec" {
		t.Fatalf("unexpected first item: %+v", got[0])
	}
	if len([]rune(got[0].Snippet)) != maxSnippetRunes {
		t.Fatalf("expected snippet truncated to %d runes, got %d", maxSnippetRunes, len([]rune(got[0].Snippet)))
	}
	if got[1].Title != "Benchmark Note" || got[1].Snippet != "Latency 12ms" {
		t.Fatalf("unexpected second item: %+v", got[1])
	}
}

func TestHTTPClientHandlesItemsPayloadAndAuthErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "unauthorized" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []map[string]any{
				{"title": "Items Format", "url": "https://wiki.example.org/page", "snippet": "from items"},
			},
		})
	}))
	defer srv.Close()

	client := NewHTTPClient(srv.URL, "")
	client.CheckURL = testChecker()

	items, err := client.SearchWeb(context.Background(), "query", 5)
	if err != nil || len(items) != 1 || items[0].Title != "Items Format" {
		t.Fatalf("expected items payload support, got items=%+v err=%v", items, err)
	}

	if _, err := client.SearchWeb(context.Background(), "unauthorized", 5); err == nil {
		t.Fatal("expected error for HTTP 401")
	}
}

func TestMemorySearcherFiltersUnsafeAndRecordsCalls(t *testing.T) {
	ms := &MemorySearcher{
		Sources: []qa.WebSource{
			{Title: "Bad Internal", URL: "http://10.0.0.5/internal", Snippet: "bad"},
			{Title: "Good Public", URL: "https://arxiv.org/abs/2106.09685", Snippet: "LoRA paper"},
		},
		CheckURL: testChecker(),
	}
	got, err := ms.SearchWeb(context.Background(), "lora", 5)
	if err != nil {
		t.Fatalf("MemorySearcher error: %v", err)
	}
	if len(got) != 1 || got[0].Title != "Good Public" {
		t.Fatalf("unexpected results: %+v", got)
	}
	if calls := ms.RecordedCalls(); len(calls) != 1 || calls[0] != "lora" {
		t.Fatalf("unexpected calls: %+v", calls)
	}
}
