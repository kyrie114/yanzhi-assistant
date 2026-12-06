package apikey_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apikey"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

func setupTestFixture(t *testing.T) (*apikey.Service, *knowledge.MemoryStore, string, string, string) {
	t.Helper()
	ctx := context.Background()
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("apikey-test-secret-bytes-12345678"), bcrypt.MinCost)
	userA, err := accSvc.Register("apikey-a@example.com", "User A", "Password123")
	if err != nil {
		t.Fatalf("Register A: %v", err)
	}
	userB, err := accSvc.Register("apikey-b@example.com", "User B", "Password123")
	if err != nil {
		t.Fatalf("Register B: %v", err)
	}
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	ret := retrieval.NewEngine(
		retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)),
		gw,
		retrieval.DefaultSearchConfig(),
	)
	svc := apikey.NewService(apikey.NewMemoryStore(), kbStore, ret)

	ownerA := userA.ID
	ownerB := userB.ID

	kbA, err := kbStore.CreateKB(ctx, ownerA, "A的知识库")
	if err != nil {
		t.Fatalf("CreateKB A: %v", err)
	}
	upA, err := kbStore.Upload(ctx, ownerA, kbA.ID, knowledge.UploadMeta{FileName: "a.pdf", Title: "Doc A"}, []byte("%PDF-1.4\n% doc-a\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload A: %v", err)
	}
	pAID := uuid.NewString()
	if err := kbStore.SeedChunks(ownerA, upA.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pAID, PageStart: 2, Text: "A 的父段落 ALPHA_UNIQUE_FR26"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pAID, PageStart: 2, ParagraphIndex: 1, Text: "这是用户 A 的独有片段 ALPHA_UNIQUE_FR26"}},
	); err != nil {
		t.Fatalf("SeedChunks A: %v", err)
	}
	_ = kbStore.SetDocStatus(ownerA, upA.Doc.ID, "ready")

	// Pending document belonging to A must NOT be searchable
	upPending, err := kbStore.Upload(ctx, ownerA, kbA.ID, knowledge.UploadMeta{FileName: "pending.pdf", Title: "Pending A"}, []byte("%PDF-1.4\n% pending-a\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload Pending A: %v", err)
	}
	pPendingID := uuid.NewString()
	if err := kbStore.SeedChunks(ownerA, upPending.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pPendingID, PageStart: 1, Text: "UNREADY_CHUNK_SHOULD_NOT_APPEAR"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pPendingID, PageStart: 1, ParagraphIndex: 1, Text: "UNREADY_CHUNK_SHOULD_NOT_APPEAR"}},
	); err != nil {
		t.Fatalf("SeedChunks Pending A: %v", err)
	}

	kbB, err := kbStore.CreateKB(ctx, ownerB, "B的知识库")
	if err != nil {
		t.Fatalf("CreateKB B: %v", err)
	}
	upB, err := kbStore.Upload(ctx, ownerB, kbB.ID, knowledge.UploadMeta{FileName: "b.pdf", Title: "Doc B"}, []byte("%PDF-1.4\n% doc-b\n/Type /Page\n%%EOF"))
	if err != nil {
		t.Fatalf("Upload B: %v", err)
	}
	pBID := uuid.NewString()
	if err := kbStore.SeedChunks(ownerB, upB.Doc.ID, 0,
		[]knowledge.MemoryParentChunk{{ID: pBID, PageStart: 3, Text: "B 的父段落 BETA_SECRET_CONTENT"}},
		[]knowledge.MemoryChunkInput{{ID: uuid.NewString(), ParentID: pBID, PageStart: 3, ParagraphIndex: 1, Text: "这是用户 B 的独有保密内容 BETA_SECRET_CONTENT"}},
	); err != nil {
		t.Fatalf("SeedChunks B: %v", err)
	}
	_ = kbStore.SetDocStatus(ownerB, upB.Doc.ID, "ready")

	return svc, kbStore, ownerA, ownerB, kbB.ID
}

func TestAPIKeyLifecycleIsolationAndRevocation(t *testing.T) {
	ctx := context.Background()
	svc, _, ownerA, ownerB, kbBID := setupTestFixture(t)

	// Invalid name validation
	if _, err := svc.CreateKey(ctx, ownerA, "   "); err == nil {
		t.Fatal("expected validation error for blank key name")
	}

	// Create key for user A
	created, err := svc.CreateKey(ctx, ownerA, "本地脚本")
	if err != nil {
		t.Fatalf("CreateKey: %v", err)
	}
	if !strings.HasPrefix(created.APIKey, apikey.KeyPrefixToken) {
		t.Fatalf("expected prefix %q, got %q", apikey.KeyPrefixToken, created.APIKey)
	}
	if created.Status != apikey.StatusActive {
		t.Fatalf("expected active status, got %q", created.Status)
	}

	// List keys hides plaintext and hash
	listed, err := svc.ListKeys(ctx, ownerA)
	if err != nil {
		t.Fatalf("ListKeys: %v", err)
	}
	if len(listed) != 1 || listed[0].ID != created.ID || listed[0].Prefix != created.Prefix {
		t.Fatalf("unexpected key list: %+v", listed)
	}

	// AC-27-01: search hits user A's ready chunk
	resA, err := svc.SearchWithKey(ctx, created.APIKey, "req-1", apikey.SearchInput{Query: "ALPHA_UNIQUE_FR26"})
	if err != nil {
		t.Fatalf("SearchWithKey A ready: %v", err)
	}
	if len(resA.Items) != 1 || !strings.Contains(resA.Items[0].Text, "ALPHA_UNIQUE_FR26") {
		t.Fatalf("expected A's ready chunk, got %+v", resA.Items)
	}

	// User A's non-ready chunk is never returned
	resPending, err := svc.SearchWithKey(ctx, created.APIKey, "req-2", apikey.SearchInput{Query: "UNREADY_CHUNK_SHOULD_NOT_APPEAR"})
	if err != nil {
		t.Fatalf("SearchWithKey A pending: %v", err)
	}
	if len(resPending.Items) != 0 {
		t.Fatalf("expected unready chunk to be excluded, got %+v", resPending.Items)
	}

	// AC-27-01: searching B's unique content with A's key returns empty
	resB, err := svc.SearchWithKey(ctx, created.APIKey, "req-3", apikey.SearchInput{Query: "BETA_SECRET_CONTENT"})
	if err != nil {
		t.Fatalf("SearchWithKey B content: %v", err)
	}
	if len(resB.Items) != 0 {
		t.Fatalf("expected empty result for B's content, got %+v", resB.Items)
	}

	// Passing B's KB ID returns ErrNotFound
	if _, err := svc.SearchWithKey(ctx, created.APIKey, "req-4", apikey.SearchInput{
		Query: "BETA_SECRET_CONTENT",
		KBID:  kbBID,
	}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for foreign kb_id, got %v", err)
	}

	// Cross-user revoke fails with ErrNotFound
	if _, err := svc.RevokeKey(ctx, ownerB, created.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on cross-user revoke, got %v", err)
	}

	// AC-27-02: revoke key (idempotent) then search returns ErrUnauthenticated
	revoked, err := svc.RevokeKey(ctx, ownerA, created.ID)
	if err != nil || revoked.Status != apikey.StatusRevoked {
		t.Fatalf("RevokeKey: rec=%+v err=%v", revoked, err)
	}
	revokedAgain, err := svc.RevokeKey(ctx, ownerA, created.ID)
	if err != nil || revokedAgain.Status != apikey.StatusRevoked {
		t.Fatalf("idempotent RevokeKey: rec=%+v err=%v", revokedAgain, err)
	}

	if _, err := svc.SearchWithKey(ctx, created.APIKey, "req-5", apikey.SearchInput{Query: "ALPHA_UNIQUE_FR26"}); !errors.Is(err, apperr.ErrUnauthenticated) {
		t.Fatalf("expected ErrUnauthenticated after revoke, got %v", err)
	}
}
