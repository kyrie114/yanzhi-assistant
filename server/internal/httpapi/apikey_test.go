package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/apikey"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/applog"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

func doAPIKeyReq(t *testing.T, h http.Handler, method, path, bearer, apiKeyHeader string, body any) *httptest.ResponseRecorder {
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
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if apiKeyHeader != "" {
		req.Header.Set("X-API-Key", apiKeyHeader)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPIKeyHTTPRoutesIsolationRevocationAndAuthBoundary(t *testing.T) {
	var logBuf bytes.Buffer
	logger := applog.New(&logBuf)

	f := newQAHTTPFixture(t)
	ret := retrieval.NewEngine(
		retrieval.NewMemoryCorpus(qa.MemoryChunkSource(f.kb)),
		f.gw,
		retrieval.DefaultSearchConfig(),
	)
	apiKeySvc := apikey.NewService(apikey.NewMemoryStore(), f.kb, ret)
	obsSvc := observe.NewService(observe.NewMemoryStore(f.kb, f.gw))
	h := NewHandler(f.acctSvc,
		WithKnowledge(f.kb),
		WithQA(f.qaSvc),
		WithObserve(obsSvc),
		WithAPIKeys(apiKeySvc),
		WithLogger(logger),
	)

	userAID, tokenA := f.registerAndLogin(t, "key-owner@example.com", "user", true)
	userBID, tokenB := f.registerAndLogin(t, "key-other@example.com", "user", true)
	_, adminToken := f.registerAndLogin(t, "key-admin@example.com", "admin", true)

	ctx := context.Background()
	kbA, err := f.kb.CreateKB(ctx, userAID, "A的知识库")
	if err != nil {
		t.Fatalf("CreateKB A: %v", err)
	}
	upA, err := f.kb.Upload(ctx, userAID, kbA.ID, knowledge.UploadMeta{FileName: "a.pdf", Title: "Doc A"}, []byte("%PDF-1.4\n% a-content\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload A: %v", err)
	}
	pAID := uuid.NewString()
	if err := f.kb.SeedChunks(userAID, upA.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pAID, PageStart: 1, Text: "Parent A ALPHAXYZDOCUMENT"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pAID, PageStart: 1, ParagraphIndex: 1, Text: "Chunk A ALPHAXYZDOCUMENT"}},
	); err != nil {
		t.Fatalf("SeedChunks A: %v", err)
	}
	_ = f.kb.SetDocStatus(userAID, upA.Doc.ID, "ready")

	kbB, err := f.kb.CreateKB(ctx, userBID, "B的知识库")
	if err != nil {
		t.Fatalf("CreateKB B: %v", err)
	}
	upB, err := f.kb.Upload(ctx, userBID, kbB.ID, knowledge.UploadMeta{FileName: "b.pdf", Title: "Doc B"}, []byte("%PDF-1.4\n% b-content\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload B: %v", err)
	}
	pBID := uuid.NewString()
	if err := f.kb.SeedChunks(userBID, upB.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pBID, PageStart: 4, Text: "Parent B BETAUQCONTENT"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pBID, PageStart: 4, ParagraphIndex: 1, Text: "Chunk B BETAUQCONTENT"}},
	); err != nil {
		t.Fatalf("SeedChunks B: %v", err)
	}
	_ = f.kb.SetDocStatus(userBID, upB.Doc.ID, "ready")

	// Unauthenticated requests get 401
	if rec := doAPIKeyReq(t, h, http.MethodGet, "/api/v1/api-keys", "", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth list = %d, want 401", rec.Code)
	}
	if rec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/external/search", "", "", map[string]any{"query": "ALPHAXYZDOCUMENT"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth search = %d, want 401", rec.Code)
	}

	// Admin cannot create keys (403); admin lists empty keys (200)
	if rec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/api-keys", adminToken, "", map[string]any{"name": "admin-key"}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin create key = %d, want 403", rec.Code)
	}
	if rec := doAPIKeyReq(t, h, http.MethodGet, "/api/v1/api-keys", adminToken, "", nil); rec.Code != http.StatusOK {
		t.Fatalf("admin list keys = %d, want 200", rec.Code)
	}

	// User A creates a key
	createRec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/api-keys", tokenA, "", map[string]any{"name": "工作脚本"})
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create key = %d, body=%s", createRec.Code, createRec.Body.String())
	}
	var created apikey.CreatedKey
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode CreatedKey: %v", err)
	}
	if !strings.HasPrefix(created.APIKey, apikey.KeyPrefixToken) {
		t.Fatalf("unexpected api_key: %q", created.APIKey)
	}

	// AC-27-01: User A key retrieves A's ready chunk (supports Authorization: Bearer and X-API-Key)
	searchA := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/external/search", created.APIKey, "", map[string]any{"query": "ALPHAXYZDOCUMENT"})
	if searchA.Code != http.StatusOK {
		t.Fatalf("external search A = %d, body=%s", searchA.Code, searchA.Body.String())
	}
	var respA apikey.SearchResponse
	if err := json.Unmarshal(searchA.Body.Bytes(), &respA); err != nil {
		t.Fatalf("decode searchA: %v", err)
	}
	if len(respA.Items) != 1 || !strings.Contains(respA.Items[0].Text, "ALPHAXYZDOCUMENT") {
		t.Fatalf("expected A's chunk via external search, got %+v", respA.Items)
	}

	// AC-27-01: Searching B's unique content via X-API-Key returns empty list
	searchB := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/external/search", "", created.APIKey, map[string]any{"query": "BETAUQCONTENT"})
	if searchB.Code != http.StatusOK {
		t.Fatalf("external search B = %d, body=%s", searchB.Code, searchB.Body.String())
	}
	var respB apikey.SearchResponse
	if err := json.Unmarshal(searchB.Body.Bytes(), &respB); err != nil {
		t.Fatalf("decode searchB: %v", err)
	}
	if len(respB.Items) != 0 {
		t.Fatalf("expected empty items for B's content, got %+v", respB.Items)
	}

	// Passing B's kb_id returns 404
	if rec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/external/search", created.APIKey, "", map[string]any{
		"query": "BETAUQCONTENT",
		"kb_id": kbB.ID,
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("foreign kb_id = %d, want 404", rec.Code)
	}

	// AC-27-02 boundary: active retrieval key CANNOT call non-search APIs (kbs, document file download, api-keys, admin endpoints)
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/kbs"},
		{http.MethodGet, "/api/v1/documents/" + upA.Doc.ID + "/file"},
		{http.MethodGet, "/api/v1/api-keys"},
		{http.MethodGet, "/api/v1/admin/logs"},
	} {
		rec := doAPIKeyReq(t, h, tc.method, tc.path, created.APIKey, "", nil)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("active API key on %s %s = %d, want 401", tc.method, tc.path, rec.Code)
		}
	}

	// User B and Admin cannot revoke User A's key (404)
	if rec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/api-keys/"+created.ID+"/revoke", tokenB, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("other user revoke = %d, want 404", rec.Code)
	}
	if rec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/api-keys/"+created.ID+"/revoke", adminToken, "", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("admin revoke = %d, want 404", rec.Code)
	}

	// AC-27-02: User A revokes key; subsequent external search gets 401 with zero chunks
	revRec := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/api-keys/"+created.ID+"/revoke", tokenA, "", nil)
	if revRec.Code != http.StatusOK {
		t.Fatalf("owner revoke = %d, body=%s", revRec.Code, revRec.Body.String())
	}
	afterRevoke := doAPIKeyReq(t, h, http.MethodPost, "/api/v1/external/search", created.APIKey, "", map[string]any{"query": "ALPHAXYZDOCUMENT"})
	if afterRevoke.Code != http.StatusUnauthorized {
		t.Fatalf("search after revoke = %d, want 401", afterRevoke.Code)
	}
	if strings.Contains(afterRevoke.Body.String(), "ALPHAXYZDOCUMENT") {
		t.Fatalf("revoked key search leaked chunk content: %s", afterRevoke.Body.String())
	}

	// NFR-07: raw API key must never appear in access logs
	if strings.Contains(logBuf.String(), created.APIKey) {
		t.Fatalf("raw API key leaked into structured logs: %s", logBuf.String())
	}
}
