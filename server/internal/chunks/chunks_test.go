package chunks_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/chunks"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/reading"
	"yanzhi/server/internal/retrieval"
)

func seedMemoryDoc(t *testing.T, kb *knowledge.MemoryStore, owner, kbID, title, status string, pageCount int, list []knowledge.MemoryChunkInput) string {
	t.Helper()
	ctx := context.Background()
	pages := strings.Repeat("1 0 obj<< /Type /Page >>endobj\n", pageCount)
	pdf := []byte("%PDF-1.4\n" + pages + "trailer<<>>\n%%EOF")
	res, err := kb.Upload(ctx, owner, kbID, knowledge.UploadMeta{
		FileName: title + ".pdf",
		Title:    title,
	}, pdf)
	if err != nil {
		t.Fatal(err)
	}
	if err := kb.SetDocStatus(owner, res.Doc.ID, status); err != nil {
		t.Fatal(err)
	}
	if len(list) > 0 {
		if err := kb.SeedChunks(owner, res.Doc.ID, 1, []knowledge.MemoryParentChunk{{
			ID: uuid.NewString(), PageStart: list[0].PageStart, Text: "parent",
		}}, list); err != nil {
			t.Fatal(err)
		}
	}
	return res.Doc.ID
}

func TestChunksServiceValidationReindexSuspensionAndReadingInvalidation(t *testing.T) {
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, nil, nil)
	graphMem := graph.NewMemoryStore()
	readMem := reading.NewMemoryStore(kbStore)

	gw := provider.NewMemoryGateway()
	gw.SetModel("embedding", provider.Remote{Kind: "embedding", Model: "embed-test"})
	gw.SetModel("chat", provider.Remote{Kind: "chat", Model: "chat-test"})
	gw.EmbedFn = func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i, text := range inputs {
			if strings.Contains(text, "NEW-CHUNK") {
				out[i] = []float32{0, 1, 0, 0}
			} else {
				out[i] = []float32{1, 0, 0, 0}
			}
		}
		return out, nil
	}
	gw.StreamFn = func(_ context.Context, _, _ string, onDelta func(string) error) error {
		return onDelta("旧译文缓存")
	}

	owner := uuid.NewString()
	other := uuid.NewString()
	kbRec, err := kbStore.CreateKB(ctx, owner, "ChunkKB")
	if err != nil {
		t.Fatal(err)
	}

	pendingID := seedMemoryDoc(t, kbStore, owner, kbRec.ID, "PendingDoc", "parsing", 2, []knowledge.MemoryChunkInput{
		{ID: uuid.NewString(), PageStart: 1, ParagraphIndex: 1, Text: "Pending chunk"},
	})
	chunkID := uuid.NewString()
	suppChunkID := uuid.NewString()
	docID := seedMemoryDoc(t, kbStore, owner, kbRec.ID, "ChunkDoc", "ready", 4, []knowledge.MemoryChunkInput{
		{ID: chunkID, PageStart: 3, ParagraphIndex: 1, Text: "OLD-CHUNK original wording", Embedding: []float32{1, 0, 0, 0}},
		{ID: suppChunkID, PageStart: 4, ParagraphIndex: 1, Text: "Graph neighbor support sentence", Embedding: []float32{0, 0, 1, 0}},
	})

	graphMem.SeedRelation("rel-1", owner, false, []graph.MemoryEvidence{
		{OwnerID: owner, DocumentID: docID, ChunkID: chunkID, DocReady: true, Generation: 1},
		{OwnerID: owner, DocumentID: docID, ChunkID: suppChunkID, DocReady: true, Generation: 1},
	})

	readSvc := reading.NewService(readMem, gw)
	plan, _, err := readSvc.PrepareTranslation(ctx, reading.TranslateRequest{Owner: owner, DocID: docID, Page: 3, RequestID: "r1"})
	if err != nil {
		t.Fatal(err)
	}
	if err := readSvc.StreamTranslation(ctx, plan, func(string, any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	p3Before, err := readSvc.GetPage(ctx, owner, docID, 3)
	if err != nil || !p3Before.Cached {
		t.Fatalf("expected cached page 3 before revision, got %+v err=%v", p3Before, err)
	}

	svc := chunks.NewService(chunks.NewMemoryStore(kbStore, graphMem, readMem), gw)

	// AC-19-02: non-owner receives 404 ErrNotFound
	if _, _, err := svc.List(ctx, other, docID, 1, 20); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner list, got %v", err)
	}
	if _, err := svc.Update(ctx, chunks.UpdateRequest{Owner: other, DocID: docID, ChunkID: chunkID, Text: "HACK"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner update, got %v", err)
	}

	// Non-ready document -> 409 DOCUMENT_NOT_READY
	pendingItems, total, err := svc.List(ctx, owner, pendingID, 1, 20)
	if err != nil || total != 1 {
		t.Fatalf("list pending items err=%v total=%d", err, total)
	}
	if _, err := svc.Update(ctx, chunks.UpdateRequest{Owner: owner, DocID: pendingID, ChunkID: pendingItems[0].ID, Text: "NEW"}); !errors.Is(err, apperr.ErrNotReady) {
		t.Fatalf("expected ErrNotReady for pending doc, got %v", err)
	}

	// Validation: empty or > 10000 runes -> 422 VALIDATION_ERROR
	if _, err := svc.Update(ctx, chunks.UpdateRequest{Owner: owner, DocID: docID, ChunkID: chunkID, Text: "   "}); err == nil || apperr.As(err) == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR for blank text, got %v", err)
	}
	tooLong := strings.Repeat("文", 10001)
	if _, err := svc.Update(ctx, chunks.UpdateRequest{Owner: owner, DocID: docID, ChunkID: chunkID, Text: tooLong}); err == nil || apperr.As(err) == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR for >10000 runes, got %v", err)
	}

	// No-op update keeps version 1 and zero revisions
	same, err := svc.Update(ctx, chunks.UpdateRequest{Owner: owner, DocID: docID, ChunkID: chunkID, Text: "OLD-CHUNK original wording"})
	if err != nil || same.VersionNo != 1 {
		t.Fatalf("expected noop v1, got %+v err=%v", same, err)
	}
	revs, err := svc.ListRevisions(ctx, owner, docID, chunkID)
	if err != nil || len(revs) != 0 {
		t.Fatalf("expected 0 revisions after noop, got %+v err=%v", revs, err)
	}

	// AC-19-01 + AC-19-03 + AC-30-04: revise OLD-CHUNK -> NEW-CHUNK
	updated, err := svc.Update(ctx, chunks.UpdateRequest{
		Owner: owner, DocID: docID, ChunkID: chunkID, Text: "NEW-CHUNK revised text", RequestID: "req-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.VersionNo != 2 || updated.PageStart != 3 || updated.Text != "NEW-CHUNK revised text" {
		t.Fatalf("unexpected updated chunk: %+v", updated)
	}

	revs, err = svc.ListRevisions(ctx, owner, docID, chunkID)
	if err != nil || len(revs) != 1 || revs[0].VersionNo != 1 || revs[0].Text != "OLD-CHUNK original wording" {
		t.Fatalf("unexpected revisions: %+v err=%v", revs, err)
	}

	// Page 3 reading translation cache must be invalidated immediately.
	p3After, err := readSvc.GetPage(ctx, owner, docID, 3)
	if err != nil || p3After.Cached || p3After.Translation != nil {
		t.Fatalf("expected page 3 cache cleared, got %+v err=%v", p3After, err)
	}

	// Graph relation citing chunkID is suspended so Supplement no longer returns suppChunkID.
	scope, err := kbStore.ResolveScope(ctx, owner, knowledge.ScopeInput{Type: "documents", DocumentIDs: []string{docID}})
	if err != nil {
		t.Fatal(err)
	}
	supps, err := graphMem.Supplement(ctx, scope, []string{chunkID}, 1, 10)
	if err != nil || len(supps) != 0 {
		t.Fatalf("expected suspended relation not to supplement, got %v err=%v", supps, err)
	}

	// Retrieval hits NEW-CHUNK and misses OLD-CHUNK
	ret := retrieval.NewEngine(retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)), gw, retrieval.DefaultSearchConfig())
	gw.EmbedFn = func(_ context.Context, inputs []string) ([][]float32, error) {
		return [][]float32{{0, 1, 0, 0}}, nil
	}
	hitsNew, err := ret.Search(ctx, "req-new", scope, "NEW-CHUNK")
	if err != nil || len(hitsNew.Hits) == 0 || hitsNew.Hits[0].ChunkID != chunkID {
		t.Fatalf("expected NEW-CHUNK hit, got %+v err=%v", hitsNew.Hits, err)
	}
	hitsOld, err := ret.Search(ctx, "req-old", scope, "OLD-CHUNK")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range hitsOld.Hits {
		if strings.Contains(c.Text, "OLD-CHUNK") {
			t.Fatalf("OLD-CHUNK should not be indexed in active chunks: %+v", c)
		}
	}
}
