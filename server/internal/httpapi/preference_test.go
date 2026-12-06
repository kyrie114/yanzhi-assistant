package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/preference"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

func doPrefReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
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

func runQATurnPrompt(t *testing.T, h http.Handler, token, sessID, kbID, question string) {
	t.Helper()
	rec := doPrefReq(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sessID+"/turns", token, map[string]any{
		"question": question,
		"scope": map[string]any{
			"type":  "kb",
			"kb_id": kbID,
		},
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("ask turn %q failed: status=%d body=%s", question, rec.Code, rec.Body.String())
	}
	_, _ = io.ReadAll(rec.Body)
}

func TestPreferenceHTTPRoutesQAIntegrationAC29(t *testing.T) {
	prefSvc := preference.NewService(preference.NewMemoryStore())
	f := newQAHTTPFixture(t)

	// Re-mount QA service with preference reader + observer wired identically to main.go
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	ret := retrieval.NewEngine(
		retrieval.NewMemoryCorpus(qa.MemoryChunkSource(f.kb)),
		f.gw,
		retrieval.DefaultSearchConfig(),
	)
	var (
		mu      sync.Mutex
		prompts []string
	)
	f.gw.StreamFn = func(_ context.Context, system, _ string, onDelta func(string) error) error {
		mu.Lock()
		prompts = append(prompts, system)
		mu.Unlock()
		return onDelta("回答完成 [S1]")
	}
	qaSvc := qa.NewService(ctx, f.qaStore, f.kb, f.gw, ret, f.graphMem,
		qa.WithStreamTTL(15*time.Minute),
		qa.WithPreferences(prefSvc),
		qa.WithPreferenceObserver(prefSvc),
	)
	h := NewHandler(f.acctSvc, WithKnowledge(f.kb), WithQA(qaSvc), WithPreferences(prefSvc))

	ownerA, tokenA := f.registerAndLogin(t, "pref-a@example.com", "user", true)
	_, tokenB := f.registerAndLogin(t, "pref-b@example.com", "user", true)
	_, adminToken := f.registerAndLogin(t, "pref-admin@example.com", "admin", true)

	kbA, err := f.kb.CreateKB(ctx, ownerA, "偏好库")
	if err != nil {
		t.Fatalf("CreateKB: %v", err)
	}
	upA, err := f.kb.Upload(ctx, ownerA, kbA.ID, knowledge.UploadMeta{FileName: "a.pdf", Title: "Doc A"}, []byte("%PDF-1.4\n% pref-a\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload: %v", err)
	}
	pID := uuid.NewString()
	if err := f.kb.SeedChunks(ownerA, upA.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pID, PageStart: 1, Text: "RAG 检索系统核心架构说明"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pID, PageStart: 1, ParagraphIndex: 1, Text: "RAG 检索系统核心架构说明"}},
	); err != nil {
		t.Fatalf("SeedChunks: %v", err)
	}
	_ = f.kb.SetDocStatus(ownerA, upA.Doc.ID, "ready")

	// Unauthenticated -> 401; admin create -> 403
	if rec := doPrefReq(t, h, http.MethodGet, "/api/v1/preferences", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth list prefs = %d, want 401", rec.Code)
	}
	if rec := doPrefReq(t, h, http.MethodPost, "/api/v1/preferences", adminToken, map[string]any{"kind": "language", "value": "英文"}); rec.Code != http.StatusForbidden {
		t.Fatalf("admin create pref = %d, want 403", rec.Code)
	}

	// Create session 1 and ask with candidate phrase "以后用英文回答：核心架构是什么？"
	s1Rec := doPrefReq(t, h, http.MethodPost, "/api/v1/qa/sessions", tokenA, map[string]any{"title": "会话1"})
	var s1 qa.Session
	_ = json.Unmarshal(s1Rec.Body.Bytes(), &s1)
	runQATurnPrompt(t, h, tokenA, s1.ID, kbA.ID, "以后用英文回答：核心架构是什么？")

	// Verify candidate is proposed as pending, NOT active yet
	listRec := doPrefReq(t, h, http.MethodGet, "/api/v1/preferences", tokenA, nil)
	if listRec.Code != http.StatusOK {
		t.Fatalf("list prefs = %d, body=%s", listRec.Code, listRec.Body.String())
	}
	var listEnv struct {
		Items []preference.Preference `json:"items"`
	}
	_ = json.Unmarshal(listRec.Body.Bytes(), &listEnv)
	if len(listEnv.Items) != 1 || listEnv.Items[0].Status != preference.StatusPending || listEnv.Items[0].Value != "英文" {
		t.Fatalf("expected 1 pending language preference, got %+v", listEnv.Items)
	}
	prefID := listEnv.Items[0].ID

	// AC-29-01: In a NEW session BEFORE confirmation, preference must NOT take effect
	s2Rec := doPrefReq(t, h, http.MethodPost, "/api/v1/qa/sessions", tokenA, map[string]any{"title": "会话2"})
	var s2 qa.Session
	_ = json.Unmarshal(s2Rec.Body.Bytes(), &s2)
	runQATurnPrompt(t, h, tokenA, s2.ID, kbA.ID, "核心架构是什么？")

	mu.Lock()
	promptBeforeConfirm := prompts[len(prompts)-1]
	mu.Unlock()
	if strings.Contains(promptBeforeConfirm, "回答语言：英文") {
		t.Fatalf("unconfirmed preference must not affect session before confirmation: %s", promptBeforeConfirm)
	}

	// Cross-user isolation: B lists empty, B & admin get 404 on confirm/delete
	listB := doPrefReq(t, h, http.MethodGet, "/api/v1/preferences", tokenB, nil)
	var envB struct {
		Items []preference.Preference `json:"items"`
	}
	_ = json.Unmarshal(listB.Body.Bytes(), &envB)
	if len(envB.Items) != 0 {
		t.Fatalf("user B must see 0 preferences, got %+v", envB.Items)
	}
	if rec := doPrefReq(t, h, http.MethodPost, "/api/v1/preferences/"+prefID+"/confirm", tokenB, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("other user confirm = %d, want 404", rec.Code)
	}
	if rec := doPrefReq(t, h, http.MethodDelete, "/api/v1/preferences/"+prefID, adminToken, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("admin delete = %d, want 404", rec.Code)
	}

	// Confirm preference -> takes effect in subsequent QA turn
	if rec := doPrefReq(t, h, http.MethodPost, "/api/v1/preferences/"+prefID+"/confirm", tokenA, nil); rec.Code != http.StatusOK {
		t.Fatalf("owner confirm = %d, body=%s", rec.Code, rec.Body.String())
	}
	runQATurnPrompt(t, h, tokenA, s2.ID, kbA.ID, "核心架构是什么？")
	mu.Lock()
	promptAfterConfirm := prompts[len(prompts)-1]
	mu.Unlock()
	if !strings.Contains(promptAfterConfirm, "回答语言：英文") {
		t.Fatalf("confirmed preference must appear in prompt: %s", promptAfterConfirm)
	}

	// AC-29-02: Delete confirmed preference -> stops affecting subsequent sessions
	if rec := doPrefReq(t, h, http.MethodDelete, "/api/v1/preferences/"+prefID, tokenA, nil); rec.Code != http.StatusOK {
		t.Fatalf("owner delete = %d, body=%s", rec.Code, rec.Body.String())
	}
	runQATurnPrompt(t, h, tokenA, s2.ID, kbA.ID, "核心架构是什么？")
	mu.Lock()
	promptAfterDelete := prompts[len(prompts)-1]
	mu.Unlock()
	if strings.Contains(promptAfterDelete, "回答语言：英文") {
		t.Fatalf("deleted preference must not affect subsequent turns: %s", promptAfterDelete)
	}
}
