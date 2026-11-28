package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/chunks"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/reading"
)

func TestHTTPChunkRoutesReindexRevisionsIDORAndReadingCacheInvalidation(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("chunks-http-test-secret-bytes-123456"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	graphMem := graph.NewMemoryStore()
	readMem := reading.NewMemoryStore(kbStore)

	gw := provider.NewMemoryGateway()
	gw.SetModel("embedding", provider.Remote{Kind: "embedding", Model: "embed-test"})
	gw.SetModel("chat", provider.Remote{Kind: "chat", Model: "chat-test"})
	gw.EmbedFn = func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i := range inputs {
			out[i] = []float32{0, 1, 0, 0}
		}
		return out, nil
	}
	gw.StreamFn = func(_ context.Context, _, _ string, onDelta func(string) error) error {
		return onDelta("第一版译文")
	}

	readSvc := reading.NewService(readMem, gw)
	chunkSvc := chunks.NewService(chunks.NewMemoryStore(kbStore, graphMem, readMem), gw)
	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithReading(readSvc),
		WithChunks(chunkSvc),
	)

	now := time.Now().UTC()
	ownerAcc, err := accSvc.Register("chunk-owner@example.edu.cn", "Owner", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "chunk-owner@example.edu.cn", "Abc12345")

	otherAcc, err := accSvc.Register("chunk-other@example.edu.cn", "Other", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "chunk-other@example.edu.cn", "Abc12345")
	if _, err := accSvc.CreateAdmin("chunk-admin@example.com", "Admin", "Abc12345"); err != nil {
		t.Fatal(err)
	}
	tokenAdmin := loginSessionToken(t, h, "chunk-admin@example.com", "Abc12345")

	kbRec, err := kbStore.CreateKB(context.Background(), ownerAcc.ID, "ChunksKB")
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Repeat("1 0 obj<< /Type /Page >>endobj\n", 4)
	pdf := []byte("%PDF-1.4\n" + pages + "trailer<<>>\n%%EOF")
	upReady, err := kbStore.Upload(context.Background(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "chunks.pdf", Title: "ChunksDoc",
	}, pdf)
	if err != nil {
		t.Fatal(err)
	}
	const chunkID = "11111111-1111-4111-8111-111111111111"
	_ = kbStore.SeedChunks(ownerAcc.ID, upReady.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "22222222-2222-4222-8222-222222222222", PageStart: 2, Text: "parent p2"}},
		[]knowledge.MemoryChunkInput{{ID: chunkID, ParentID: "22222222-2222-4222-8222-222222222222", PageStart: 2, ParagraphIndex: 1, Text: "OLD-CHUNK", Embedding: []float32{1, 0, 0, 0}}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, upReady.Doc.ID, "ready")

	// Seed FR-29 translation cache for page 2
	sseReq := httptest.NewRequest(http.MethodPost, "/api/v1/documents/"+upReady.Doc.ID+"/pages/2/translation", nil)
	sseReq.Header.Set("Authorization", "Bearer "+tokenOwner)
	sseRec := httptest.NewRecorder()
	h.ServeHTTP(sseRec, sseReq)
	if sseRec.Code != http.StatusOK {
		t.Fatalf("seed page 2 translation failed: %d %s", sseRec.Code, sseRec.Body.String())
	}

	// GET /documents/{id}/chunks returns paginated chunks without embedding vector
	st, _, body := do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/chunks?page=1&page_size=10", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(body), "OLD-CHUNK") || strings.Contains(string(body), "embedding") {
		t.Fatalf("unexpected GET chunks: status=%d body=%s", st, body)
	}

	// Blank text PATCH -> 422 VALIDATION_ERROR
	st, _, body = do(t, h, http.MethodPatch, "/api/v1/documents/"+upReady.Doc.ID+"/chunks/"+chunkID, tokenOwner, map[string]string{"text": "  "})
	mustError(t, st, body, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "切块正文需要 1 到 10000 个字符")

	// AC-19-02: Other user and admin get 404 without altering text
	for _, tok := range []string{tokenOther, tokenAdmin} {
		st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/chunks", tok, nil)
		mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		st, _, body = do(t, h, http.MethodPatch, "/api/v1/documents/"+upReady.Doc.ID+"/chunks/"+chunkID, tok, map[string]string{"text": "HIJACK"})
		mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/chunks/"+chunkID+"/revisions", tok, nil)
		mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
	}

	// Owner PATCH updates chunk -> v2, keeps page_start=2, records OLD-CHUNK revision
	st, _, body = do(t, h, http.MethodPatch, "/api/v1/documents/"+upReady.Doc.ID+"/chunks/"+chunkID, tokenOwner, map[string]string{"text": "NEW-CHUNK"})
	if st != http.StatusOK {
		t.Fatalf("PATCH chunk status=%d body=%s", st, body)
	}
	var updated chunks.ChunkItem
	decode(t, body, &updated)
	if updated.VersionNo != 2 || updated.PageStart != 2 || updated.Text != "NEW-CHUNK" {
		t.Fatalf("unexpected updated chunk: %+v", updated)
	}

	// Revisions endpoint returns OLD-CHUNK
	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/chunks/"+chunkID+"/revisions", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(body), "OLD-CHUNK") {
		t.Fatalf("unexpected revisions: status=%d body=%s", st, body)
	}

	// Cross-route AC-30-04 closure: page 2 cached translation is invalidated immediately
	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/pages/2", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("GET page 2 after chunk edit failed: %d %s", st, body)
	}
	var p2 reading.PageData
	decode(t, body, &p2)
	if p2.Cached || p2.Translation != nil || p2.SourceText != "NEW-CHUNK" {
		t.Fatalf("expected page 2 translation invalidated with updated source text, got %+v", p2)
	}
}
