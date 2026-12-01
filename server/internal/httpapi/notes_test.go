package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/notes"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
)

func TestHTTPNotesLifecycleValidationAndIDOR(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("notes-http-test-secret-bytes-123456"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)

	callCount := 0
	gw := provider.NewMemoryGateway()
	gw.CompleteFn = func(_ context.Context, _, _ string) (string, error) {
		callCount++
		if callCount == 1 {
			return `{"sections":[
				{"key":"research_problem","title":"研究问题","content":"第一版研究问题","citations":["c1"]},
				{"key":"method","title":"方法","content":"第一版方法","citations":["c2"]},
				{"key":"experiment_setup","title":"实验设置","content":"第一版实验","citations":["c2"]},
				{"key":"main_conclusions","title":"主要结论","content":"第一版结论","citations":["c2"]},
				{"key":"limitations","title":"局限性","content":"第一版局限","citations":["c2"]}
			]}`, nil
		}
		return `{"sections":[
			{"key":"research_problem","title":"研究问题","content":"第二版研究问题","citations":["c1"]},
			{"key":"method","title":"方法","content":"第二版方法","citations":["c2"]},
			{"key":"experiment_setup","title":"实验设置","content":"第二版实验","citations":["c2"]},
			{"key":"main_conclusions","title":"主要结论","content":"第二版结论","citations":["c2"]},
			{"key":"limitations","title":"局限性","content":"第二版局限","citations":["c2"]}
		]}`, nil
	}

	noteSvc := notes.NewService(notes.NewMemoryStore(kbStore), gw)
	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithNotes(noteSvc),
	)

	now := time.Now().UTC()
	ownerAcc, err := accSvc.Register("notes-owner@example.edu.cn", "Owner", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "notes-owner@example.edu.cn", "Abc12345")

	otherAcc, err := accSvc.Register("notes-other@example.edu.cn", "Other", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "notes-other@example.edu.cn", "Abc12345")
	if _, err := accSvc.CreateAdmin("notes-admin@example.com", "Admin", "Abc12345"); err != nil {
		t.Fatal(err)
	}
	tokenAdmin := loginSessionToken(t, h, "notes-admin@example.com", "Abc12345")

	kbRec, err := kbStore.CreateKB(context.Background(), ownerAcc.ID, "NotesKB")
	if err != nil {
		t.Fatal(err)
	}
	pages := strings.Repeat("1 0 obj<< /Type /Page >>endobj\n", 5)
	pdfReady := []byte("%PDF-1.4\n" + pages + "trailer<<>>\n%%EOF")
	upReady, err := kbStore.Upload(context.Background(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "ready.pdf", Title: "ReadyPaper",
	}, pdfReady)
	if err != nil {
		t.Fatal(err)
	}
	c1 := "11111111-1111-4111-8111-111111111111"
	c2 := "22222222-2222-4222-8222-222222222222"
	_ = kbStore.SeedChunks(ownerAcc.ID, upReady.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "33333333-3333-4333-8333-333333333333", PageStart: 2, Text: "parent p2"}},
		[]knowledge.MemoryChunkInput{
			{ID: c1, ParentID: "33333333-3333-4333-8333-333333333333", PageStart: 2, ParagraphIndex: 1, Text: "Chunk one."},
			{ID: c2, ParentID: "33333333-3333-4333-8333-333333333333", PageStart: 4, ParagraphIndex: 2, Text: "Chunk two."},
		},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, upReady.Doc.ID, "ready")

	upPending, err := kbStore.Upload(context.Background(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "pending.pdf", Title: "PendingPaper",
	}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj\n%p2"))
	if err != nil {
		t.Fatal(err)
	}

	// AC-21-02: 未完成资料调用草稿/保存均返回 409 DOCUMENT_NOT_READY
	st, _, body := do(t, h, http.MethodPost, "/api/v1/documents/"+upPending.Doc.ID+"/notes/drafts", tokenOwner, nil)
	mustError(t, st, body, http.StatusConflict, "DOCUMENT_NOT_READY", "资料尚未完成")

	// 初始查询返回 note: null
	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+upReady.Doc.ID+"/notes", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("GET notes status=%d body=%s", st, body)
	}
	var initResp struct {
		Note *notes.Note `json:"note"`
	}
	decode(t, body, &initResp)
	if initResp.Note != nil {
		t.Fatalf("expected nil note initially, got %+v", initResp.Note)
	}

	// AC-21-01: 生成五小节草稿
	st, _, body = do(t, h, http.MethodPost, "/api/v1/documents/"+upReady.Doc.ID+"/notes/drafts", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("POST draft status=%d body=%s", st, body)
	}
	var draft1 notes.Draft
	decode(t, body, &draft1)
	if len(draft1.Sections) != 5 {
		t.Fatalf("expected 5 sections, got %d", len(draft1.Sections))
	}

	// AC-21-04: 保存时混入不存在页码(99)并附带一个有效出处(c2/4)，有效保留、无效清除
	draft1.Sections[0].Content = "第 99 页伪造出处；第 4 页有效出处。"
	draft1.Sections[0].Citations = []notes.Citation{
		{ChunkID: c1, PageStart: 99},
		{ChunkID: c2, PageStart: 4},
	}
	st, _, body = do(t, h, http.MethodPost, "/api/v1/documents/"+upReady.Doc.ID+"/notes", tokenOwner, map[string]any{
		"sections": draft1.Sections,
	})
	if st != http.StatusCreated {
		t.Fatalf("POST notes v1 status=%d body=%s", st, body)
	}
	var saved1 notes.Note
	decode(t, body, &saved1)
	if saved1.VersionNo != 1 || len(saved1.Sections[0].Citations) != 1 || saved1.Sections[0].Citations[0].PageStart != 4 {
		t.Fatalf("unexpected saved v1: %+v", saved1)
	}
	rawSaved, _ := json.Marshal(saved1.Sections)
	if strings.Contains(string(rawSaved), "99") {
		t.Fatalf("expected invalid page 99 stripped, got %s", rawSaved)
	}

	// AC-21-03: 再次生成并保存 v2，历史版本保留 v1
	st, _, body = do(t, h, http.MethodPost, "/api/v1/documents/"+upReady.Doc.ID+"/notes/drafts", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("POST draft2 status=%d body=%s", st, body)
	}
	var draft2 notes.Draft
	decode(t, body, &draft2)
	st, _, body = do(t, h, http.MethodPost, "/api/v1/documents/"+upReady.Doc.ID+"/notes", tokenOwner, map[string]any{
		"sections": draft2.Sections,
	})
	if st != http.StatusCreated {
		t.Fatalf("POST notes v2 status=%d body=%s", st, body)
	}
	var saved2 notes.Note
	decode(t, body, &saved2)
	if saved2.VersionNo != 2 || saved2.ID != saved1.ID {
		t.Fatalf("expected v2 with same note id, got %+v", saved2)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/notes/"+saved2.ID+"/versions", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("GET versions status=%d body=%s", st, body)
	}
	var verResp struct {
		Items []notes.Version `json:"items"`
	}
	decode(t, body, &verResp)
	if len(verResp.Items) != 2 || verResp.Items[0].VersionNo != 2 || verResp.Items[1].VersionNo != 1 {
		t.Fatalf("unexpected versions: %+v", verResp.Items)
	}

	// 跨用户 & 管理员 404 IDOR 检查
	for _, actor := range []struct {
		name  string
		token string
	}{
		{"other", tokenOther},
		{"admin", tokenAdmin},
	} {
		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodPost, "/api/v1/documents/" + upReady.Doc.ID + "/notes/drafts", nil},
			{http.MethodPost, "/api/v1/documents/" + upReady.Doc.ID + "/notes", map[string]any{"sections": draft2.Sections}},
			{http.MethodGet, "/api/v1/documents/" + upReady.Doc.ID + "/notes", nil},
			{http.MethodGet, "/api/v1/notes/" + saved2.ID + "/versions", nil},
		} {
			st, _, b := do(t, h, tc.method, tc.path, actor.token, tc.body)
			mustError(t, st, b, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		}
	}
}
