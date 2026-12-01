package wiki_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/wiki"
)

func seedWikiKB(t *testing.T) (*knowledge.MemoryStore, *provider.MemoryGateway, *wiki.Service, string, string, string, string) {
	t.Helper()
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()

	kbA, err := kbStore.CreateKB(ctx, "owner-1", "Wiki KB")
	if err != nil {
		t.Fatal(err)
	}
	up1, err := kbStore.Upload(ctx, "owner-1", kbA.ID, knowledge.UploadMeta{FileName: "a.pdf", Title: "LoRA 微调"}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page /MediaBox [0 0 1 1] >>endobj\n%a\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = kbStore.SeedChunks("owner-1", up1.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-lora", PageStart: 2, Text: "LoRA parent"}},
		[]knowledge.MemoryChunkInput{{ID: "c-lora-1", ParentID: "p-lora", PageStart: 2, ParagraphIndex: 1, Text: "LoRA 通过低秩分解减少微调参数量。"}},
	)
	_ = kbStore.SetDocStatus("owner-1", up1.Doc.ID, "ready")

	up2, err := kbStore.Upload(ctx, "owner-1", kbA.ID, knowledge.UploadMeta{FileName: "b.pdf", Title: "QLoRA 量化"}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page /MediaBox [0 0 2 2] >>endobj\n%b\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = kbStore.SeedChunks("owner-1", up2.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-qlora", PageStart: 4, Text: "QLoRA parent"}},
		[]knowledge.MemoryChunkInput{{ID: "c-qlora-1", ParentID: "p-qlora", PageStart: 4, ParagraphIndex: 1, Text: "QLoRA 在 4-bit NormalFloat 上训练 LoRA 适配器。"}},
	)
	_ = kbStore.SetDocStatus("owner-1", up2.Doc.ID, "ready")

	// 另一个知识库及其切块，用于验证 422 跨库切块拒绝
	kbB, _ := kbStore.CreateKB(ctx, "owner-1", "Foreign KB")
	upForeign, err := kbStore.Upload(ctx, "owner-1", kbB.ID, knowledge.UploadMeta{FileName: "c.pdf", Title: "Foreign"}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page /MediaBox [0 0 3 3] >>endobj\n%c\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = kbStore.SeedChunks("owner-1", upForeign.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-for", PageStart: 1, Text: "Foreign parent"}},
		[]knowledge.MemoryChunkInput{{ID: "c-foreign-1", ParentID: "p-for", PageStart: 1, ParagraphIndex: 1, Text: "Foreign text"}},
	)
	_ = kbStore.SetDocStatus("owner-1", upForeign.Doc.ID, "ready")

	svc := wiki.NewService(wiki.NewMemoryStore(kbStore), gw)
	return kbStore, gw, svc, "owner-1", kbA.ID, "c-lora-1", "c-foreign-1"
}

func TestWikiGenerationLinksConflictAndRestore_AC17(t *testing.T) {
	ctx := context.Background()
	kbStore, gw, svc, owner, kbID, chunkLora, chunkForeign := seedWikiKB(t)

	// 空知识库无法生成 Wiki（409 NO_READY_DOCUMENTS）
	emptyKB, _ := kbStore.CreateKB(ctx, owner, "Empty KB")
	if _, err := svc.StartGeneration(ctx, owner, emptyKB.ID); err == nil || apperr.As(err).Code != "NO_READY_DOCUMENTS" {
		t.Fatalf("expected NO_READY_DOCUMENTS, got %v", err)
	}

	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "当前主题为「LoRA 微调」") {
			return "LoRA 降低显存开销 [c1]，详见 [[page:QLoRA 量化]]。", nil
		}
		return "QLoRA 使用 NF4 量化 [c1]，配合 [[page:LoRA 微调]] 使用。", nil
	}

	// AC-17-01: 触发异步生成并轮询完成
	gen, err := svc.StartGeneration(ctx, owner, kbID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()

	finished, err := svc.GetGeneration(ctx, owner, kbID, gen.ID)
	if err != nil || finished.Status != wiki.GenSucceeded || finished.CompletedPages != 2 {
		t.Fatalf("unexpected finished generation: %+v err=%v", finished, err)
	}

	pages, err := svc.ListPages(ctx, owner, kbID)
	if err != nil || len(pages) != 2 {
		t.Fatalf("expected 2 wiki pages, got %+v err=%v", pages, err)
	}
	detail, err := svc.GetPage(ctx, owner, pages[0].ID)
	if err != nil || len(detail.Sources) == 0 || len(detail.OutgoingLinks) == 0 || len(detail.Backlinks) == 0 {
		t.Fatalf("expected grounded sources, outgoing_links, and backlinks: %+v err=%v", detail, err)
	}
	v1ID := detail.CurrentVersionID
	v1Body := detail.Body

	// AC-17-02: 空出处或跨库切块被 422 VALIDATION_ERROR 拒绝
	if _, err := svc.UpdatePage(ctx, owner, detail.ID, wiki.UpdatePageInput{
		Title:         detail.Title,
		Body:          "新正文",
		BaseVersionID: v1ID,
		Sources:       []wiki.SourceInput{},
	}); err == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR on empty sources, got %v", err)
	}
	if _, err := svc.UpdatePage(ctx, owner, detail.ID, wiki.UpdatePageInput{
		Title:         detail.Title,
		Body:          "新正文",
		BaseVersionID: v1ID,
		Sources:       []wiki.SourceInput{{ChunkID: chunkForeign}},
	}); err == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR on foreign chunk, got %v", err)
	}

	// AC-17-02: 正常保存生成 v2，旧 base_version_id 再保存触发 409 VERSION_CONFLICT
	edited, err := svc.UpdatePage(ctx, owner, detail.ID, wiki.UpdatePageInput{
		Title:         detail.Title,
		Body:          "人工修订正文 [c1]，关联 [[page:QLoRA 量化]]。",
		BaseVersionID: v1ID,
		Sources:       []wiki.SourceInput{{ChunkID: chunkLora}},
	})
	if err != nil || edited.VersionNo != 2 || edited.CurrentVersionID == v1ID {
		t.Fatalf("unexpected edited page: %+v err=%v", edited, err)
	}
	if _, err := svc.UpdatePage(ctx, owner, detail.ID, wiki.UpdatePageInput{
		Title:         detail.Title,
		Body:          "陈旧版本覆盖尝试",
		BaseVersionID: v1ID,
		Sources:       []wiki.SourceInput{{ChunkID: chunkLora}},
	}); err == nil || apperr.As(err).Code != "VERSION_CONFLICT" {
		t.Fatalf("expected VERSION_CONFLICT on stale base_version_id, got %v", err)
	}

	// AC-17-03: 恢复 v1 -> 追加新版本 v3（origin=restored），v1/v2 均不丢失
	restored, err := svc.RestoreVersion(ctx, owner, detail.ID, v1ID)
	if err != nil || restored.VersionNo != 3 || restored.Body != v1Body {
		t.Fatalf("unexpected restored page: %+v err=%v", restored, err)
	}
	versions, err := svc.ListVersions(ctx, owner, detail.ID)
	if err != nil || len(versions) != 3 || versions[0].Origin != wiki.OriginRestored || versions[1].Origin != wiki.OriginEdited || versions[2].Origin != wiki.OriginGenerated {
		t.Fatalf("unexpected version history: %+v err=%v", versions, err)
	}

	// 非所有者访问均返回 404
	if _, err := svc.GetPage(ctx, "other-user", detail.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other user, got %v", err)
	}
}

func TestWikiGenerationFallsBackWhenModelMissing(t *testing.T) {
	ctx := context.Background()
	_, _, svc, owner, kbID, _, _ := seedWikiKB(t)

	// gw 未配置 chat 模型且未设置 CompleteFn（返回 MODEL_NOT_CONFIGURED）时降级为切块摘要而不崩溃
	gen, err := svc.StartGeneration(ctx, owner, kbID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	got, err := svc.GetGeneration(ctx, owner, kbID, gen.ID)
	if err != nil || got.Status != wiki.GenSucceeded || got.CompletedPages != 2 {
		t.Fatalf("expected fallback generation succeeded, got %+v err=%v", got, err)
	}
}

func TestWikiGenerationFailureStatusRecorded(t *testing.T) {
	ctx := context.Background()
	_, gw, svc, owner, kbID, _, _ := seedWikiKB(t)
	gw.CompleteFn = func(context.Context, string, string) (string, error) {
		return "", apperr.New("MODEL_UNAVAILABLE", "上游模型超时")
	}

	gen, err := svc.StartGeneration(ctx, owner, kbID)
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	got, err := svc.GetGeneration(ctx, owner, kbID, gen.ID)
	if err != nil || got.Status != wiki.GenFailed || got.ErrorMessage == nil {
		t.Fatalf("expected failed generation status recorded, got %+v err=%v", got, err)
	}
}
