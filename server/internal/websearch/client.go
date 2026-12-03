package websearch

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/qa"
)

const (
	defaultLimit     = 5
	maxSnippetRunes  = 600
	defaultTimeout   = 10 * time.Second
)

// HTTPClient queries a configured public web search JSON endpoint (e.g., SearXNG or compatible).
type HTTPClient struct {
	Endpoint string
	APIKey   string
	Client   *http.Client
	CheckURL func(ctx context.Context, rawURL string) error
}

// NewHTTPClient creates a public web search adapter without cookie storage.
func NewHTTPClient(endpoint, apiKey string) *HTTPClient {
	return &HTTPClient{
		Endpoint: strings.TrimSpace(endpoint),
		APIKey:   strings.TrimSpace(apiKey),
		Client:   &http.Client{Timeout: defaultTimeout},
		CheckURL: fetch.Check,
	}
}

type rawSearchResponse struct {
	Results []rawSearchItem `json:"results"`
	Items   []rawSearchItem `json:"items"`
}

type rawSearchItem struct {
	Title   string `json:"title"`
	URL     string `json:"url"`
	Content string `json:"content"`
	Snippet string `json:"snippet"`
}

// SearchWeb executes a public web search and returns SSRF-filtered sources capped at limit.
func (c *HTTPClient) SearchWeb(ctx context.Context, query string, limit int) ([]qa.WebSource, error) {
	if c == nil || strings.TrimSpace(c.Endpoint) == "" {
		return nil, nil
	}
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, nil
	}
	limit = clampLimit(limit)

	parsed, err := url.Parse(c.Endpoint)
	if err != nil {
		return nil, fmt.Errorf("invalid web search endpoint: %w", err)
	}
	params := parsed.Query()
	params.Set("q", q)
	if params.Get("format") == "" {
		params.Set("format", "json")
	}
	parsed.RawQuery = params.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, parsed.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if c.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	client := c.Client
	if client == nil {
		client = &http.Client{Timeout: defaultTimeout}
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("web search returned status %d", resp.StatusCode)
	}

	var decoded rawSearchResponse
	if err := json.NewDecoder(resp.Body).Decode(&decoded); err != nil {
		return nil, err
	}
	rawItems := decoded.Results
	if len(rawItems) == 0 {
		rawItems = decoded.Items
	}
	candidates := make([]qa.WebSource, 0, len(rawItems))
	for _, item := range rawItems {
		snip := item.Snippet
		if strings.TrimSpace(snip) == "" {
			snip = item.Content
		}
		candidates = append(candidates, qa.WebSource{
			Title:   item.Title,
			URL:     item.URL,
			Snippet: snip,
		})
	}
	return filterSources(ctx, c.CheckURL, candidates, limit), nil
}

// MemorySearcher is a deterministic public web searcher for tests and local harnesses.
type MemorySearcher struct {
	mu       sync.Mutex
	Calls    []string
	Fn       func(ctx context.Context, query string, limit int) ([]qa.WebSource, error)
	Sources  []qa.WebSource
	CheckURL func(ctx context.Context, rawURL string) error
}

// SearchWeb records the query and returns SSRF-filtered results.
func (m *MemorySearcher) SearchWeb(ctx context.Context, query string, limit int) ([]qa.WebSource, error) {
	m.mu.Lock()
	m.Calls = append(m.Calls, query)
	fn := m.Fn
	static := append([]qa.WebSource(nil), m.Sources...)
	checker := m.CheckURL
	m.mu.Unlock()

	limit = clampLimit(limit)
	if fn != nil {
		items, err := fn(ctx, query, limit)
		if err != nil {
			return nil, err
		}
		return filterSources(ctx, checker, items, limit), nil
	}
	return filterSources(ctx, checker, static, limit), nil
}

// RecordedCalls returns a copy of queries passed to MemorySearcher.
func (m *MemorySearcher) RecordedCalls() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]string, len(m.Calls))
	copy(out, m.Calls)
	return out
}

func clampLimit(limit int) int {
	if limit <= 0 || limit > defaultLimit {
		return defaultLimit
	}
	return limit
}

func filterSources(
	ctx context.Context,
	checkFn func(ctx context.Context, rawURL string) error,
	items []qa.WebSource,
	limit int,
) []qa.WebSource {
	if checkFn == nil {
		checkFn = fetch.Check
	}
	out := make([]qa.WebSource, 0, min(limit, len(items)))
	seen := make(map[string]struct{}, len(items))
	for _, item := range items {
		title := strings.TrimSpace(item.Title)
		rawURL := strings.TrimSpace(item.URL)
		if title == "" || rawURL == "" {
			continue
		}
		if _, dup := seen[rawURL]; dup {
			continue
		}
		if err := checkFn(ctx, rawURL); err != nil {
			continue
		}
		seen[rawURL] = struct{}{}
		out = append(out, qa.WebSource{
			Title:   title,
			URL:     rawURL,
			Snippet: truncateRunes(strings.TrimSpace(item.Snippet), maxSnippetRunes),
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

func truncateRunes(s string, maxRunes int) string {
	if maxRunes <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= maxRunes {
		return s
	}
	return string(rs[:maxRunes])
}
