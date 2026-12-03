package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

type testImportScope struct {
	owner  string
	docIDs []string
}

func (s testImportScope) OwnerID() string             { return s.owner }
func (s testImportScope) DocIDs() []string            { return s.docIDs }
func (s testImportScope) ThresholdOr(f float64) float64 { return f }

func uploadMultipartImport(t *testing.T, h http.Handler, token, kbID, fieldName, fileName string, content []byte, fields map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	fw, err := mw.CreateFormFile(fieldName, fileName)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbID+"/imports", &buf)
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestImportsEndpoint_AC22_And_AC23_Table(t *testing.T) {
	acc := account.NewMemoryStore()
	acctSvc := account.NewService(acc, nil, []byte("test-jwt-secret"), 4)
	kb := knowledge.NewMemoryStore(acc, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	corpus := retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kb))
	ret := retrieval.NewEngine(corpus, gw, retrieval.DefaultSearchConfig())
	qaSvc := qa.NewService(context.Background(), qa.NewMemoryStore(), kb, gw, ret, nil)

	h := NewHandler(acctSvc, WithKnowledge(kb), WithQA(qaSvc))

	// Register and login user A.
	_, err := acctSvc.Register("alice@example.edu.cn", "Alice", "Passw0rd1")
	if err != nil {
		t.Fatal(err)
	}
	loginRes, err := acctSvc.Login("alice@example.edu.cn", "Passw0rd1")
	if err != nil {
		t.Fatal(err)
	}
	token := loginRes.AccessToken

	kbCreated, err := kb.CreateKB(context.Background(), acctIDForTest(t, acctSvc, token), "imports-kb")
	if err != nil {
		t.Fatal(err)
	}

	// Auth / RBAC checks.
	unauthReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"title":"x","text":"y"}`))
	unauthReq.Header.Set("Content-Type", "application/json")
	unauthRec := httptest.NewRecorder()
	h.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthRec.Code)
	}

	// Unsupported extension -> 415.
	badExtRec := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "malware.exe", []byte("MZ"), nil)
	if badExtRec.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for .exe, got %d body=%s", badExtRec.Code, badExtRec.Body.String())
	}

	// AC-22-01: Markdown upload -> 201, ready, has_physical_pages=false, detail + download work.
	mdRec := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "notes.md", []byte("# 笔记\n\n这是导入测试的正文段落。\n"), nil)
	if mdRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for markdown, got %d body=%s", mdRec.Code, mdRec.Body.String())
	}
	var mdDoc knowledge.Doc
	if err := json.Unmarshal(mdRec.Body.Bytes(), &mdDoc); err != nil {
		t.Fatal(err)
	}
	if mdDoc.SourceType != "markdown" || mdDoc.HasPhysicalPages == nil || *mdDoc.HasPhysicalPages {
		t.Fatalf("expected markdown with has_physical_pages=false, got %+v", mdDoc)
	}
	if mdDoc.Status != "已完成" {
		t.Fatalf("expected markdown status 已完成, got %q", mdDoc.Status)
	}

	// AC-22-02: SSRF blocked URLs -> 422 UNSAFE_URL; failing unreachable URL -> failed with 网页抓取失败.
	for _, unsafe := range []string{"http://127.0.0.1/admin", "http://169.254.169.254/latest", "file:///etc/passwd"} {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"url":"`+unsafe+`"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "UNSAFE_URL") {
			t.Fatalf("expected 422 UNSAFE_URL for %q, got %d body=%s", unsafe, rec.Code, rec.Body.String())
		}
	}

	badURLReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"url":"https://example.invalid/paper","title":"Broken Web"}`))
	badURLReq.Header.Set("Authorization", "Bearer "+token)
	badURLReq.Header.Set("Content-Type", "application/json")
	badURLRec := httptest.NewRecorder()
	h.ServeHTTP(badURLRec, badURLReq)
	if badURLRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 creating async/failed web import, got %d body=%s", badURLRec.Code, badURLRec.Body.String())
	}
	var webDoc knowledge.Doc
	_ = json.Unmarshal(badURLRec.Body.Bytes(), &webDoc)
	if webDoc.Status != "失败" || webDoc.FailureReason == nil || !strings.Contains(*webDoc.FailureReason, apperr.MsgWebFetchFailed) {
		t.Fatalf("expected failed web doc with %q, got %+v", apperr.MsgWebFetchFailed, webDoc)
	}

	// AC-22-03: Manual text entry -> appears as ready doc and QA hits it.
	textReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"title":"实验记录","text":"今天记录了手工条目-18的关键参数设置。"}`))
	textReq.Header.Set("Authorization", "Bearer "+token)
	textReq.Header.Set("Content-Type", "application/json")
	textRec := httptest.NewRecorder()
	h.ServeHTTP(textRec, textReq)
	if textRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for manual text, got %d body=%s", textRec.Code, textRec.Body.String())
	}
	var textDoc knowledge.Doc
	_ = json.Unmarshal(textRec.Body.Bytes(), &textDoc)
	if textDoc.SourceType != "text" || textDoc.Status != "已完成" {
		t.Fatalf("unexpected text doc: %+v", textDoc)
	}

	// AC-22-04: Folder batch upload preserves relative_path and isolates 51 MB failures.
	f1 := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "a.pdf", []byte("%PDF-1.4\n1 0 obj<<>>endobj\ntrailer<<>>\n%%EOF"), map[string]string{
		"title":         "Folder PDF A",
		"relative_path": "notes/a.pdf",
	})
	if f1.Code != http.StatusCreated {
		t.Fatalf("expected 201 for notes/a.pdf, got %d body=%s", f1.Code, f1.Body.String())
	}
	var docA knowledge.Doc
	_ = json.Unmarshal(f1.Body.Bytes(), &docA)
	if docA.RelativePath == nil || *docA.RelativePath != "notes/a.pdf" {
		t.Fatalf("expected relative_path notes/a.pdf, got %v", docA.RelativePath)
	}

	// Oversized 51 MB file is rejected with 413 FILE_TOO_LARGE without blocking papers/b.pdf.
	oversized := make([]byte, apperr.MaxUploadBytes+1024)
	copy(oversized, []byte("%PDF-1.4\n"))
	bigRec := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "big.pdf", oversized, map[string]string{
		"relative_path": "papers/big.pdf",
	})
	if bigRec.Code != http.StatusRequestEntityTooLarge || !strings.Contains(bigRec.Body.String(), "50 MB") {
		t.Fatalf("expected 413 exceeding 50 MB, got %d body=%s", bigRec.Code, bigRec.Body.String())
	}
	f2 := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "b.pdf", []byte("%PDF-1.4\n2 0 obj<<>>endobj\ntrailer<<>>\n%%EOF"), map[string]string{
		"title":         "Folder PDF B",
		"relative_path": "papers/b.pdf",
	})
	if f2.Code != http.StatusCreated {
		t.Fatalf("expected 201 for papers/b.pdf after rejected big file, got %d body=%s", f2.Code, f2.Body.String())
	}

	// AC-23-02: CSV with Table-Cell-77 -> ready + searchable.
	csvRec := uploadMultipartImport(t, h, token, kbCreated.ID, "file", "table.csv", []byte("Metric,Val\nTable-Cell-77,98.6\n"), nil)
	if csvRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 for csv, got %d body=%s", csvRec.Code, csvRec.Body.String())
	}
	var csvDoc knowledge.Doc
	_ = json.Unmarshal(csvRec.Body.Bytes(), &csvDoc)
	if csvDoc.Status != "已完成" {
		t.Fatalf("expected csv ready, got %+v", csvDoc)
	}

	// Verify keyword recall hits Markdown ("导入测试"), manual text ("手工条目-18"), and CSV ("Table-Cell-77") on page 1.
	ownerID := acctIDForTest(t, acctSvc, token)
	scope := testImportScope{owner: ownerID, docIDs: []string{mdDoc.ID, textDoc.ID, csvDoc.ID}}
	for _, needle := range []string{"导入测试", "手工条目-18", "Table-Cell-77"} {
		ids, err := corpus.KeywordRecall(context.Background(), scope, needle, 1.2, 0.75, 5)
		if err != nil || len(ids) == 0 {
			t.Fatalf("expected KeywordRecall hit for %q, got ids=%v err=%v", needle, ids, err)
		}
		hits, err := corpus.LoadChunks(context.Background(), scope, ids)
		if err != nil || len(hits) == 0 {
			t.Fatalf("expected LoadChunks hit for %q, got hits=%v err=%v", needle, hits, err)
		}
		if hits[0].PageStart != 1 {
			t.Fatalf("expected page_start=1 for %q, got %d", needle, hits[0].PageStart)
		}
	}

	// Unverified email restriction -> 403 EMAIL_UNVERIFIED; Admin -> 404.
	restrictedHandler := NewHandler(acctSvc, WithKnowledge(kb), WithEmailRestriction(true))
	unverifiedReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"title":"blocked","text":"hi"}`))
	unverifiedReq.Header.Set("Authorization", "Bearer "+token)
	unverifiedReq.Header.Set("Content-Type", "application/json")
	unverifiedRec := httptest.NewRecorder()
	restrictedHandler.ServeHTTP(unverifiedRec, unverifiedReq)
	if unverifiedRec.Code != http.StatusForbidden || !strings.Contains(unverifiedRec.Body.String(), "EMAIL_UNVERIFIED") {
		t.Fatalf("expected 403 EMAIL_UNVERIFIED, got %d body=%s", unverifiedRec.Code, unverifiedRec.Body.String())
	}
	if _, err := acctSvc.CreateAdmin("admin@example.edu.cn", "Admin", "Passw0rd1"); err != nil {
		t.Fatal(err)
	}
	adminLogin, err := acctSvc.Login("admin@example.edu.cn", "Passw0rd1")
	if err != nil {
		t.Fatal(err)
	}
	adminReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"title":"admin","text":"hi"}`))
	adminReq.Header.Set("Authorization", "Bearer "+adminLogin.AccessToken)
	adminReq.Header.Set("Content-Type", "application/json")
	adminRec := httptest.NewRecorder()
	h.ServeHTTP(adminRec, adminReq)
	if adminRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for admin import, got %d body=%s", adminRec.Code, adminRec.Body.String())
	}

	// Non-PDF file download uses text/markdown rather than application/pdf.
	dlReq := httptest.NewRequest(http.MethodGet, "/api/v1/documents/"+mdDoc.ID+"/file", nil)
	dlReq.Header.Set("Authorization", "Bearer "+token)
	dlRec := httptest.NewRecorder()
	h.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || !strings.Contains(dlRec.Header().Get("Content-Type"), "text/markdown") {
		t.Fatalf("expected 200 text/markdown download, got %d ct=%s", dlRec.Code, dlRec.Header().Get("Content-Type"))
	}

	// User B cannot import into user A's KB (404 IDOR check).
	_, _ = acctSvc.Register("bob@example.edu.cn", "Bob", "Passw0rd1")
	bobLogin, _ := acctSvc.Login("bob@example.edu.cn", "Passw0rd1")
	idorReq := httptest.NewRequest(http.MethodPost, "/api/v1/kbs/"+kbCreated.ID+"/imports", strings.NewReader(`{"title":"stolen","text":"hello"}`))
	idorReq.Header.Set("Authorization", "Bearer "+bobLogin.AccessToken)
	idorReq.Header.Set("Content-Type", "application/json")
	idorRec := httptest.NewRecorder()
	h.ServeHTTP(idorRec, idorReq)
	if idorRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 cross-user import, got %d", idorRec.Code)
	}
}

func acctIDForTest(t *testing.T, svc *account.Service, token string) string {
	t.Helper()
	caller, err := svc.Authenticate(token)
	if err != nil {
		t.Fatal(err)
	}
	return caller.User.ID
}
