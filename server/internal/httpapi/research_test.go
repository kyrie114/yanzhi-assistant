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
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/research"
	"yanzhi/server/internal/retrieval"
)

func TestHTTPResearchLifecycleSSEReplayStopAndIDOR_AC15(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("research-http-secret-bytes-123456"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()

	var stepN int
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			stepN++
			if stepN == 1 {
				return `{"action":"list_documents"}`, nil
			}
			if stepN == 2 {
				return `{"action":"search_kb","query":"Optimizer AdamW"}`, nil
			}
			return `{"action":"answer"}`, nil
		}
		return "实验采用 AdamW 优化器 [[c1]]。", nil
	}

	ret := retrieval.NewEngine(retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)), gw, retrieval.DefaultSearchConfig())
	researchSvc := research.NewService(
		context.Background(),
		research.NewMemoryStore(),
		kbStore,
		gw,
		ret,
		research.WithDocTool(research.MemoryDocTool{KB: kbStore}),
	)

	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithResearch(researchSvc),
	)

	now := time.Now().UTC()
	ownerAcc, _ := accSvc.Register("res-owner@example.edu.cn", "Owner", "Abc12345")
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "res-owner@example.edu.cn", "Abc12345")

	otherAcc, _ := accSvc.Register("res-other@example.edu.cn", "Other", "Abc12345")
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "res-other@example.edu.cn", "Abc12345")

	_, _ = accSvc.CreateAdmin("res-admin@example.com", "Admin", "Abc12345")
	tokenAdmin := loginSessionToken(t, h, "res-admin@example.com", "Abc12345")

	emptyKB, _ := kbStore.CreateKB(t.Context(), ownerAcc.ID, "EmptyResKB")
	kbRec, _ := kbStore.CreateKB(t.Context(), ownerAcc.ID, "ResKB")
	up, _ := kbStore.Upload(t.Context(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "opt.pdf", Title: "OptPaper",
	}, []byte("%PDF-1.4\n%opt\n1 0 obj<< /Type /Page >>endobj\n"))
	_ = kbStore.SeedChunks(ownerAcc.ID, up.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-r1", PageStart: 3, Text: "Parent"}},
		[]knowledge.MemoryChunkInput{{ID: "c-r1", ParentID: "p-r1", PageStart: 3, ParagraphIndex: 1, Text: "We train using Optimizer AdamW on CIFAR."}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, up.Doc.ID, "ready")

	// 1. 空库发起深度查阅返回 409 NO_READY_DOCUMENTS
	st, _, body := do(t, h, http.MethodPost, "/api/v1/research-tasks", tokenOwner, map[string]any{
		"question": "比较实验设置",
		"scope":    map[string]any{"type": "kb", "kb_id": emptyKB.ID},
	})
	mustError(t, st, body, http.StatusConflict, "NO_READY_DOCUMENTS", "请先上传资料并等待处理完成")

	// 2. 启动深度查阅 -> 201 Created
	st, _, body = do(t, h, http.MethodPost, "/api/v1/research-tasks", tokenOwner, map[string]any{
		"question": "优化器设置是什么",
		"scope":    map[string]any{"type": "kb", "kb_id": kbRec.ID},
	})
	if st != http.StatusCreated {
		t.Fatalf("expected 201, got %d %s", st, body)
	}
	var task research.Task
	decode(t, body, &task)
	researchSvc.Wait()

	// 3. GET 任务详情返回完成步骤与页码出处，列表也可见
	st, _, body = do(t, h, http.MethodGet, "/api/v1/research-tasks/"+task.ID, tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("get task: %d %s", st, body)
	}
	decode(t, body, &task)
	if task.Status != research.StatusCompleted || len(task.Steps) != 3 || len(task.Citations) != 1 {
		t.Fatalf("unexpected completed task: %+v", task)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/research-tasks", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(body), task.ID) {
		t.Fatalf("list tasks missing created task: %d %s", st, body)
	}

	// 4. SSE /events 流回放 step / answer / done 事件
	st, _, sseBody := do(t, h, http.MethodGet, "/api/v1/research-tasks/"+task.ID+"/events", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(sseBody), "event: step") || !strings.Contains(string(sseBody), "event: answer") || !strings.Contains(string(sseBody), "event: done") {
		t.Fatalf("unexpected SSE replay: status=%d body=%s", st, sseBody)
	}

	// 5. stop 接口幂等返回 200
	st, _, body = do(t, h, http.MethodPost, "/api/v1/research-tasks/"+task.ID+"/stop", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(body), `"stopped":true`) {
		t.Fatalf("expected stopped=true, got %d %s", st, body)
	}

	// 6. 他人或管理员访问全部返回 404（包括管理员调用 POST /research-tasks）
	for _, actor := range []string{tokenOther, tokenAdmin} {
		for _, ep := range []struct{ method, path string }{
			{http.MethodGet, "/api/v1/research-tasks/" + task.ID},
			{http.MethodGet, "/api/v1/research-tasks/" + task.ID + "/events"},
			{http.MethodPost, "/api/v1/research-tasks/" + task.ID + "/stop"},
		} {
			st, _, body = do(t, h, ep.method, ep.path, actor, nil)
			mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		}
	}
	st, _, body = do(t, h, http.MethodPost, "/api/v1/research-tasks", tokenAdmin, map[string]any{
		"question": "admin hack",
		"scope":    map[string]any{"type": "all"},
	})
	mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
}
