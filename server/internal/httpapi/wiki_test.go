package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/wiki"
)

func TestHTTPWikiGenerationEditConflictRestoreAndIDOR_AC17(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("wiki-http-secret-bytes-1234567890"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "当前主题为「Topic One」") {
			return "Topic One 摘要 [c1]，关联 [[page:Topic Two]]。", nil
		}
		return "Topic Two 摘要 [c1]，关联 [[page:Topic One]]。", nil
	}
	wikiSvc := wiki.NewService(wiki.NewMemoryStore(kbStore), gw)

	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithWiki(wikiSvc),
	)

	now := time.Now().UTC()
	ownerAcc, _ := accSvc.Register("wiki-owner@example.edu.cn", "Owner", "Abc12345")
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "wiki-owner@example.edu.cn", "Abc12345")

	otherAcc, _ := accSvc.Register("wiki-other@example.edu.cn", "Other", "Abc12345")
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "wiki-other@example.edu.cn", "Abc12345")

	_, _ = accSvc.CreateAdmin("wiki-admin@example.com", "Admin", "Abc12345")
	tokenAdmin := loginSessionToken(t, h, "wiki-admin@example.com", "Abc12345")

	emptyKB, _ := kbStore.CreateKB(t.Context(), ownerAcc.ID, "EmptyWikiKB")
	kbRec, _ := kbStore.CreateKB(t.Context(), ownerAcc.ID, "WikiKB")
	foreignKB, _ := kbStore.CreateKB(t.Context(), ownerAcc.ID, "ForeignKB")

	up1, _ := kbStore.Upload(t.Context(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{FileName: "1.pdf", Title: "Topic One"}, []byte("%PDF-1.4\n%one\n1 0 obj<< /Type /Page >>endobj\n"))
	_ = kbStore.SeedChunks(ownerAcc.ID, up1.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-w1", PageStart: 1, Text: "Parent 1"}},
		[]knowledge.MemoryChunkInput{{ID: "c-w1", ParentID: "p-w1", PageStart: 1, ParagraphIndex: 1, Text: "Chunk 1 text"}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, up1.Doc.ID, "ready")

	up2, _ := kbStore.Upload(t.Context(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{FileName: "2.pdf", Title: "Topic Two"}, []byte("%PDF-1.4\n%two\n1 0 obj<< /Type /Page >>endobj\n"))
	_ = kbStore.SeedChunks(ownerAcc.ID, up2.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-w2", PageStart: 2, Text: "Parent 2"}},
		[]knowledge.MemoryChunkInput{{ID: "c-w2", ParentID: "p-w2", PageStart: 2, ParagraphIndex: 1, Text: "Chunk 2 text"}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, up2.Doc.ID, "ready")

	upForeign, _ := kbStore.Upload(t.Context(), ownerAcc.ID, foreignKB.ID, knowledge.UploadMeta{FileName: "3.pdf", Title: "Foreign"}, []byte("%PDF-1.4\n%three\n1 0 obj<< /Type /Page >>endobj\n"))
	_ = kbStore.SeedChunks(ownerAcc.ID, upForeign.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-wf", PageStart: 1, Text: "Parent F"}},
		[]knowledge.MemoryChunkInput{{ID: "c-wf", ParentID: "p-wf", PageStart: 1, ParagraphIndex: 1, Text: "Foreign chunk"}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, upForeign.Doc.ID, "ready")

	// 1. 空库触发 Wiki 生成返回 409 NO_READY_DOCUMENTS
	st, _, body := do(t, h, http.MethodPost, "/api/v1/kbs/"+emptyKB.ID+"/wiki/generations", tokenOwner, nil)
	mustError(t, st, body, http.StatusConflict, "NO_READY_DOCUMENTS", "知识库暂无已完成解析的资料，无法生成 Wiki")

	// 2. 启动生成 -> 202 Accepted，等待完成后轮询状态与页面列表
	st, _, body = do(t, h, http.MethodPost, "/api/v1/kbs/"+kbRec.ID+"/wiki/generations", tokenOwner, nil)
	if st != http.StatusAccepted {
		t.Fatalf("expected 202, got %d %s", st, body)
	}
	var gen wiki.Generation
	decode(t, body, &gen)
	wikiSvc.Wait()

	st, _, body = do(t, h, http.MethodGet, "/api/v1/kbs/"+kbRec.ID+"/wiki/generations/"+gen.ID, tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("get generation: %d %s", st, body)
	}
	decode(t, body, &gen)
	if gen.Status != wiki.GenSucceeded || gen.CompletedPages != 2 {
		t.Fatalf("unexpected generation: %+v", gen)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/kbs/"+kbRec.ID+"/wiki/pages", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("list wiki pages: %d %s", st, body)
	}
	var listResp struct {
		Items []wiki.PageSummary `json:"items"`
	}
	decode(t, body, &listResp)
	if len(listResp.Items) != 2 {
		t.Fatalf("expected 2 pages, got %+v", listResp.Items)
	}
	pageID := listResp.Items[0].ID

	// 3. 页面详情包含正文、出处与双向链接
	st, _, body = do(t, h, http.MethodGet, "/api/v1/wiki/pages/"+pageID, tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("get wiki page: %d %s", st, body)
	}
	var detail wiki.PageDetail
	decode(t, body, &detail)
	if len(detail.Sources) == 0 || len(detail.OutgoingLinks) == 0 || len(detail.Backlinks) == 0 {
		t.Fatalf("expected sources + bidirectional links: %+v", detail)
	}
	v1ID := detail.CurrentVersionID
	chunkID := detail.Sources[0].ChunkID

	// 4. 跨库切块被 422 VALIDATION_ERROR 拒绝
	st, _, body = do(t, h, http.MethodPut, "/api/v1/wiki/pages/"+pageID, tokenOwner, map[string]any{
		"title":           detail.Title,
		"body":            "bad edit",
		"base_version_id": v1ID,
		"sources":         []map[string]string{{"chunk_id": "c-wf"}},
	})
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for foreign chunk, got %d %s", st, body)
	}

	// 5. 合法修订生成 v2，陈旧 base_version_id 返回 409 VERSION_CONFLICT
	st, _, body = do(t, h, http.MethodPut, "/api/v1/wiki/pages/"+pageID, tokenOwner, map[string]any{
		"title":           detail.Title,
		"body":            "人工编辑 v2 正文 [c1]",
		"base_version_id": v1ID,
		"sources":         []map[string]string{{"chunk_id": chunkID}},
	})
	if st != http.StatusOK {
		t.Fatalf("put wiki page: %d %s", st, body)
	}
	var v2 wiki.PageDetail
	decode(t, body, &v2)
	if v2.VersionNo != 2 {
		t.Fatalf("expected version 2, got %+v", v2)
	}

	st, _, body = do(t, h, http.MethodPut, "/api/v1/wiki/pages/"+pageID, tokenOwner, map[string]any{
		"title":           detail.Title,
		"body":            "stale update",
		"base_version_id": v1ID,
		"sources":         []map[string]string{{"chunk_id": chunkID}},
	})
	mustError(t, st, body, http.StatusConflict, "VERSION_CONFLICT", "Wiki 页面已被更新，请刷新后再试")

	// 6. 恢复 v1 -> 追加为 v3，且版本列表包含全部 3 个历史记录
	st, _, body = do(t, h, http.MethodPost, "/api/v1/wiki/pages/"+pageID+"/versions/"+v1ID+"/restore", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("restore wiki version: %d %s", st, body)
	}
	var v3 wiki.PageDetail
	decode(t, body, &v3)
	if v3.VersionNo != 3 || v3.Body != detail.Body {
		t.Fatalf("unexpected v3 after restore: %+v", v3)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/wiki/pages/"+pageID+"/versions", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("list versions: %d %s", st, body)
	}
	var vers struct {
		Items []wiki.PageVersion `json:"items"`
	}
	decode(t, body, &vers)
	if len(vers.Items) != 3 {
		t.Fatalf("expected 3 versions preserved, got %+v", vers.Items)
	}

	// 7. 他人或管理员访问全部返回 404
	for _, actor := range []string{tokenOther, tokenAdmin} {
		st, _, body = do(t, h, http.MethodGet, "/api/v1/wiki/pages/"+pageID, actor, nil)
		mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
	}
}
