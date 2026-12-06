package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/syncsource"
)

type syncRoundTripFunc func(*http.Request) (*http.Response, error)

func (f syncRoundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func doSyncReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestSyncSourceHTTPRoutesAC28AndIDOR(t *testing.T) {
	f := newQAHTTPFixture(t)
	ownerID, ownerToken := f.registerAndLogin(t, "sync-owner@example.com", "user", true)
	_, otherToken := f.registerAndLogin(t, "sync-other@example.com", "user", true)
	_, adminToken := f.registerAndLogin(t, "sync-admin@example.com", "admin", true)

	ctx := context.Background()
	kb, err := f.kb.CreateKB(ctx, ownerID, "HTTP同步知识库")
	if err != nil {
		t.Fatalf("CreateKB: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /rss.xml", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		_, _ = fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>
			<rss version="2.0"><channel><title>Public Feed</title>
			<item><title>Daily Article</title><link>https://public.example.com/article-1</link></item>
			</channel></rss>`)
	})
	mux.HandleFunc("GET /article-1", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><head><title>Daily Article</title></head><body><p>PUBLIC_SYNC_ARTICLE_TEXT</p></body></html>`)
	})
	mux.HandleFunc("GET /auth-401", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})

	checker := &fetch.Checker{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	}
	client := &http.Client{
		Transport: syncRoundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, r.Clone(r.Context()))
			resp := rec.Result()
			resp.Request = r
			return resp, nil
		}),
	}
	now := time.Date(2026, 6, 2, 10, 0, 0, 0, clock.Shanghai).UTC()
	syncSvc := syncsource.NewService(
		syncsource.NewMemoryStore(),
		f.kb,
		syncsource.WithURLChecker(checker),
		syncsource.WithHTTPClient(client),
		syncsource.WithNowFunc(func() time.Time { return now }),
	)
	h := NewHandler(f.acctSvc, WithKnowledge(f.kb), WithSyncSources(syncSvc))

	// Unauthenticated -> 401
	if rec := doSyncReq(t, h, http.MethodGet, "/api/v1/kbs/"+kb.ID+"/sync-sources", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth list sync = %d, want 401", rec.Code)
	}

	// SSRF URL -> 422
	if rec := doSyncReq(t, h, http.MethodPost, "/api/v1/kbs/"+kb.ID+"/sync-sources", ownerToken, map[string]any{
		"kind": "rss",
		"url":  "http://127.0.0.1/feed",
	}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("SSRF create sync = %d, want 422", rec.Code)
	}

	// AC-28-01: Create RSS source and sync
	createRec := doSyncReq(t, h, http.MethodPost, "/api/v1/kbs/"+kb.ID+"/sync-sources", ownerToken, map[string]any{
		"kind":  "rss",
		"url":   "https://public.example.com/rss.xml",
		"title": "公开订阅",
	})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create sync source = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var src syncsource.Source
	if err := json.Unmarshal(createRec.Body.Bytes(), &src); err != nil {
		t.Fatalf("decode Source: %v", err)
	}

	syncRec := doSyncReq(t, h, http.MethodPost, "/api/v1/sync-sources/"+src.ID+"/sync", ownerToken, nil)
	if syncRec.Code != http.StatusOK {
		t.Fatalf("run sync = %d, body=%s", syncRec.Code, syncRec.Body.String())
	}
	var syncRes syncsource.SyncResult
	if err := json.Unmarshal(syncRec.Body.Bytes(), &syncRes); err != nil {
		t.Fatalf("decode SyncResult: %v", err)
	}
	if syncRes.CreatedCount != 1 || syncRes.Source.Status != syncsource.StatusOK {
		t.Fatalf("expected 1 created doc and status ok, got %+v", syncRes)
	}

	// Same-day repeat skips without creating duplicate document
	syncAgain := doSyncReq(t, h, http.MethodPost, "/api/v1/sync-sources/"+src.ID+"/sync", ownerToken, nil)
	if syncAgain.Code != http.StatusOK {
		t.Fatalf("repeat sync = %d", syncAgain.Code)
	}
	var againRes syncsource.SyncResult
	_ = json.Unmarshal(syncAgain.Body.Bytes(), &againRes)
	if !againRes.Skipped || againRes.CreatedCount != 0 {
		t.Fatalf("expected same-day skip, got %+v", againRes)
	}

	// Cross-user and admin IDOR -> 404
	if rec := doSyncReq(t, h, http.MethodPost, "/api/v1/sync-sources/"+src.ID+"/sync", otherToken, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("other user sync = %d, want 404", rec.Code)
	}
	if rec := doSyncReq(t, h, http.MethodDelete, "/api/v1/sync-sources/"+src.ID, adminToken, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("admin delete sync = %d, want 404", rec.Code)
	}

	// AC-28-02: 401 URL marks source failed and creates 0 documents
	c401 := doSyncReq(t, h, http.MethodPost, "/api/v1/kbs/"+kb.ID+"/sync-sources", ownerToken, map[string]any{
		"kind":  "webpage",
		"url":   "https://public.example.com/auth-401",
		"title": "需登录网页",
	})
	var src401 syncsource.Source
	_ = json.Unmarshal(c401.Body.Bytes(), &src401)
	s401 := doSyncReq(t, h, http.MethodPost, "/api/v1/sync-sources/"+src401.ID+"/sync", ownerToken, nil)
	var r401 syncsource.SyncResult
	_ = json.Unmarshal(s401.Body.Bytes(), &r401)
	if r401.Source.Status != syncsource.StatusFailed || r401.Source.LastError == nil || !strings.Contains(*r401.Source.LastError, "需要登录") {
		t.Fatalf("expected failed login error, got %+v", r401.Source)
	}
	if r401.CreatedCount != 0 {
		t.Fatalf("expected 0 docs created on 401, got %d", r401.CreatedCount)
	}

	// Delete source cleanly
	if delRec := doSyncReq(t, h, http.MethodDelete, "/api/v1/sync-sources/"+src401.ID, ownerToken, nil); delRec.Code != http.StatusOK {
		t.Fatalf("delete sync source = %d", delRec.Code)
	}
}
