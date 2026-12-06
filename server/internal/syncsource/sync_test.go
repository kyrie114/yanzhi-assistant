package syncsource_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/syncsource"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func publicTestChecker() *fetch.Checker {
	return &fetch.Checker{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	}
}

func handlerHTTPClient(h http.Handler) *http.Client {
	return &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r.Clone(r.Context()))
			resp := rec.Result()
			resp.Request = r
			return resp, nil
		}),
	}
}

func setupSyncFixture(t *testing.T, h http.Handler, nowFn func() time.Time) (*syncsource.Service, *knowledge.MemoryStore, string, string, string) {
	t.Helper()
	ctx := context.Background()
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("sync-test-secret-with-at-least-32b"), bcrypt.MinCost)
	owner, err := accSvc.Register("sync-a@example.com", "Owner A", "Password123")
	if err != nil {
		t.Fatalf("Register A: %v", err)
	}
	other, err := accSvc.Register("sync-b@example.com", "Other B", "Password123")
	if err != nil {
		t.Fatalf("Register B: %v", err)
	}
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	kb, err := kbStore.CreateKB(ctx, owner.ID, "同步知识库")
	if err != nil {
		t.Fatalf("CreateKB: %v", err)
	}
	svc := syncsource.NewService(
		syncsource.NewMemoryStore(),
		kbStore,
		syncsource.WithURLChecker(publicTestChecker()),
		syncsource.WithHTTPClient(handlerHTTPClient(h)),
		syncsource.WithNowFunc(nowFn),
	)
	return svc, kbStore, owner.ID, other.ID, kb.ID
}

func TestRSSSyncDeduplicationAndDailyCap(t *testing.T) {
	ctx := context.Background()
	var (
		mu       sync.Mutex
		hasItem2 = false
		now      = time.Date(2026, 6, 1, 10, 0, 0, 0, clock.Shanghai).UTC()
	)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /feed.xml", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		second := hasItem2
		mu.Unlock()
		w.Header().Set("Content-Type", "application/rss+xml; charset=utf-8")
		extra := ""
		if second {
			extra = `<item><title>Second Article</title><link>https://feeds.example.com/post-2</link></item>`
		}
		_, _ = fmt.Fprintf(w, `<?xml version="1.0" encoding="UTF-8"?>
			<rss version="2.0"><channel><title>Lab Feed</title>
			<item><title>First Article</title><link>https://feeds.example.com/post-1</link></item>%s
			</channel></rss>`, extra)
	})
	mux.HandleFunc("GET /post-1", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><head><title>First Article</title></head><body><p>SYNCED_RSS_ARTICLE_ONE_CONTENT</p></body></html>`)
	})
	mux.HandleFunc("GET /post-2", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><head><title>Second Article</title></head><body><p>SYNCED_RSS_ARTICLE_TWO_CONTENT</p></body></html>`)
	})

	svc, kbStore, ownerID, otherID, kbID := setupSyncFixture(t, mux, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	})

	// SSRF targets must be rejected on CreateSource
	for _, unsafe := range []string{"http://127.0.0.1/rss.xml", "http://169.254.169.254/latest", "file:///etc/passwd"} {
		if _, err := svc.CreateSource(ctx, ownerID, kbID, syncsource.CreateInput{
			Kind: syncsource.KindRSS,
			URL:  unsafe,
		}); err == nil {
			t.Fatalf("expected SSRF rejection for %s", unsafe)
		}
	}

	// Cross-user CreateSource fails with ErrNotFound
	if _, err := svc.CreateSource(ctx, otherID, kbID, syncsource.CreateInput{
		Kind: syncsource.KindRSS,
		URL:  "https://feeds.example.com/feed.xml",
	}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("cross-user CreateSource got err=%v, want ErrNotFound", err)
	}

	src, err := svc.CreateSource(ctx, ownerID, kbID, syncsource.CreateInput{
		Kind:  syncsource.KindRSS,
		URL:   "https://feeds.example.com/feed.xml",
		Title: "研究组 RSS",
	})
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	if src.Status != syncsource.StatusIdle {
		t.Fatalf("expected idle initial status, got %q", src.Status)
	}

	// AC-28-01: First sync imports post-1 via FR-21 pipeline
	res1, err := svc.SyncSource(ctx, ownerID, src.ID, "req-sync-1")
	if err != nil {
		t.Fatalf("SyncSource #1: %v", err)
	}
	if res1.CreatedCount != 1 || res1.Skipped || res1.Source.Status != syncsource.StatusOK {
		t.Fatalf("unexpected SyncSource #1 result: %+v", res1)
	}
	docs1, total1, err := kbStore.ListDocs(ctx, ownerID, kbID, "", nil, 1, 20)
	if err != nil || total1 != 1 || docs1[0].Status != "已完成" {
		t.Fatalf("expected 1 ready doc after sync #1, got total=%d docs=%+v err=%v", total1, docs1, err)
	}

	// Same-day re-sync skips (max once per day) even if feed updates
	mu.Lock()
	hasItem2 = true
	mu.Unlock()

	resSameDay, err := svc.SyncSource(ctx, ownerID, src.ID, "req-sync-same-day")
	if err != nil {
		t.Fatalf("SyncSource same day: %v", err)
	}
	if !resSameDay.Skipped || resSameDay.CreatedCount != 0 {
		t.Fatalf("expected same-day sync to skip, got %+v", resSameDay)
	}
	if _, totalSame, _ := kbStore.ListDocs(ctx, ownerID, kbID, "", nil, 1, 20); totalSame != 1 {
		t.Fatalf("expected still 1 doc on same day, got %d", totalSame)
	}

	// Next day scheduler run imports post-2 and skips post-1
	mu.Lock()
	now = now.Add(24 * time.Hour)
	mu.Unlock()
	if err := svc.RunDueOnce(ctx); err != nil {
		t.Fatalf("RunDueOnce next day: %v", err)
	}
	docs2, total2, err := kbStore.ListDocs(ctx, ownerID, kbID, "", nil, 1, 20)
	if err != nil || total2 != 2 {
		t.Fatalf("expected 2 docs after next-day sync, got total=%d docs=%+v err=%v", total2, docs2, err)
	}
}

func TestSyncAuthGated401AndLoginWallRejectedWithoutCreatingDoc(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 6, 1, 10, 0, 0, 0, clock.Shanghai).UTC()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /protected-401", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = fmt.Fprint(w, "Unauthorized")
	})
	mux.HandleFunc("GET /login-wall", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = fmt.Fprint(w, `<html><head><title>请先登录</title></head><body><form action="/auth"><input type="text" name="user"><input type="password" name="pass"><button>Sign In</button></form></body></html>`)
	})

	svc, kbStore, ownerID, _, kbID := setupSyncFixture(t, mux, func() time.Time { return now })

	// AC-28-02: HTTP 401 webpage marks source failed ("需要登录...") and creates 0 documents
	src401, err := svc.CreateSource(ctx, ownerID, kbID, syncsource.CreateInput{
		Kind:  syncsource.KindWebpage,
		URL:   "https://private.example.com/protected-401",
		Title: "受保护页面",
	})
	if err != nil {
		t.Fatalf("CreateSource 401: %v", err)
	}
	res401, err := svc.SyncSource(ctx, ownerID, src401.ID, "req-401")
	if err != nil {
		t.Fatalf("SyncSource 401: %v", err)
	}
	if res401.Source.Status != syncsource.StatusFailed || res401.Source.LastError == nil || !strings.Contains(*res401.Source.LastError, "需要登录") {
		t.Fatalf("expected failed login-required status, got %+v", res401.Source)
	}
	if res401.CreatedCount != 0 {
		t.Fatalf("expected 0 docs created on 401, got %d", res401.CreatedCount)
	}

	// HTML login form page is also rejected without saving login page as a document
	srcLogin, err := svc.CreateSource(ctx, ownerID, kbID, syncsource.CreateInput{
		Kind:  syncsource.KindWebpage,
		URL:   "https://private.example.com/login-wall",
		Title: "SSO 登录墙",
	})
	if err != nil {
		t.Fatalf("CreateSource login-wall: %v", err)
	}
	resLogin, err := svc.SyncSource(ctx, ownerID, srcLogin.ID, "req-login-wall")
	if err != nil {
		t.Fatalf("SyncSource login-wall: %v", err)
	}
	if resLogin.Source.Status != syncsource.StatusFailed || resLogin.Source.LastError == nil || !strings.Contains(*resLogin.Source.LastError, "需要登录") {
		t.Fatalf("expected failed login-required for HTML form, got %+v", resLogin.Source)
	}

	if _, total, _ := kbStore.ListDocs(ctx, ownerID, kbID, "", nil, 1, 20); total != 0 {
		t.Fatalf("expected 0 docs in KB after failed login-gated syncs, got %d", total)
	}
}
