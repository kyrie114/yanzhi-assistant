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
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
)

func TestHTTPObserveAdminLogsAndDocIngest_AC24(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("observe-http-secret-bytes-123456"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	obsMem := observe.NewMemoryStore(kbStore, gw)
	obsSvc := observe.NewService(obsMem)

	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithObserve(obsSvc),
		WithRequestLogSink(obsMem),
	)

	now := time.Now().UTC()
	ownerAcc, _ := accSvc.Register("obs-owner@example.edu.cn", "Owner", "Abc12345")
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "obs-owner@example.edu.cn", "Abc12345")

	otherAcc, _ := accSvc.Register("obs-other@example.edu.cn", "Other", "Abc12345")
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "obs-other@example.edu.cn", "Abc12345")

	_, _ = accSvc.CreateAdmin("obs-admin@example.com", "Admin", "Abc12345")
	tokenAdmin := loginSessionToken(t, h, "obs-admin@example.com", "Abc12345")

	kbRec, err := kbStore.CreateKB(t.Context(), ownerAcc.ID, "ObsKB")
	if err != nil {
		t.Fatal(err)
	}
	up, err := kbStore.Upload(t.Context(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "paper.pdf", Title: "ObsPaper",
	}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj\n"))
	if err != nil {
		t.Fatal(err)
	}
	_ = kbStore.SetDocStatus(ownerAcc.ID, up.Doc.ID, "parsing")

	// 1. 触发一次带用户身份和 query secret 的真实 HTTP 请求，验证 AccessMiddleware 自动捕获 user_id 且不落敏感参数
	st, _, _ := do(t, h, http.MethodGet, "/api/v1/documents/"+up.Doc.ID+"?secret=SENTINEL_QS_SECRET", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("owner get doc status=%d", st)
	}

	// 2. 触发一次脱敏模型调用记录
	_, _ = gw.Complete(context.Background(), provider.CallMeta{
		RequestID:  "11111111-1111-4111-8111-111111111111",
		UserID:     ownerAcc.ID,
		Kind:       "chat",
		Model:      "gpt-4o-mini",
		ElapsedMS:  25,
		PromptHash: "abc123",
	}, "SENTINEL_PROMPT_BODY", "SENTINEL_USER_PROMPT")

	// 3. 普通用户与未登录用户访问 /admin/logs 均被拒绝
	st, _, body := do(t, h, http.MethodGet, "/api/v1/admin/logs", tokenOwner, nil)
	mustError(t, st, body, http.StatusForbidden, "FORBIDDEN", "没有权限执行此操作")

	st, _, body = do(t, h, http.MethodGet, "/api/v1/admin/logs", "", nil)
	mustError(t, st, body, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录或登录已过期")

	// 4. 非法筛选参数返回 422 VALIDATION_ERROR
	st, _, body = do(t, h, http.MethodGet, "/api/v1/admin/logs?type=bad", tokenAdmin, nil)
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid type, got %d %s", st, body)
	}
	st, _, body = do(t, h, http.MethodGet, "/api/v1/admin/logs?page=abc", tokenAdmin, nil)
	if st != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid page, got %d %s", st, body)
	}

	// 5. 管理员按 user_id 查询 request 与 model 日志，确认 page_size=50 且零敏感泄露
	st, _, body = do(t, h, http.MethodGet, "/api/v1/admin/logs?type=request&user_id="+ownerAcc.ID, tokenAdmin, nil)
	if st != http.StatusOK {
		t.Fatalf("admin request logs status=%d body=%s", st, body)
	}
	var reqPage observe.LogPage
	decode(t, body, &reqPage)
	if reqPage.PageSize != 50 || reqPage.Total < 1 || reqPage.Items[0].UserID != ownerAcc.ID {
		t.Fatalf("unexpected reqPage: %+v", reqPage)
	}
	if strings.Contains(string(body), "SENTINEL_QS_SECRET") {
		t.Fatalf("query string secret leaked in admin logs: %s", body)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/admin/logs?type=model&user_id="+ownerAcc.ID, tokenAdmin, nil)
	if st != http.StatusOK {
		t.Fatalf("admin model logs status=%d body=%s", st, body)
	}
	var modPage observe.LogPage
	decode(t, body, &modPage)
	if modPage.PageSize != 50 || modPage.Total != 1 || modPage.Items[0].Kind != "chat" || modPage.Items[0].Model == "" {
		t.Fatalf("unexpected modPage: %+v", modPage)
	}
	for _, secret := range []string{"SENTINEL_PROMPT_BODY", "SENTINEL_USER_PROMPT"} {
		if strings.Contains(string(body), secret) {
			t.Fatalf("prompt secret %q leaked in model logs: %s", secret, body)
		}
	}

	// 6. 文档入库五阶段进度接口（所有者 200，非所有者与管理员 404）
	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+up.Doc.ID+"/ingest", tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("owner ingest status=%d body=%s", st, body)
	}
	var prog observe.IngestProgress
	decode(t, body, &prog)
	if prog.DocumentStatus == "" || len(prog.Stages) != 5 ||
		prog.Stages[0].Name != "fetch" || prog.Stages[0].Status != "succeeded" ||
		prog.Stages[1].Name != "parse" || prog.Stages[1].Status != "running" ||
		prog.Stages[4].Name != "embed" {
		t.Fatalf("unexpected ingest progress: %+v", prog)
	}

	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+up.Doc.ID+"/ingest", tokenOther, nil)
	mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")

	st, _, body = do(t, h, http.MethodGet, "/api/v1/documents/"+up.Doc.ID+"/ingest", tokenAdmin, nil)
	mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
}
