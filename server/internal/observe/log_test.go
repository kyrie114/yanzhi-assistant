package observe_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/applog"
	"yanzhi/server/internal/provider"
)

func TestObserveQueryLogsFiltersPaginationAndRole_AC2401_03(t *testing.T) {
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	mem := observe.NewMemoryStore(kbStore, gw)
	svc := observe.NewService(mem)

	base := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	for i := 1; i <= 55; i++ {
		uid := "user-a"
		if i%2 == 0 {
			uid = "user-b"
		}
		mem.RecordRequest(ctx, applog.RequestLogEntry{
			RequestID: fmt.Sprintf("req-%d", i),
			UserID:    uid,
			Method:    "GET",
			Path:      fmt.Sprintf("/api/v1/kbs?token=SENTINEL_QUERY_SECRET_%d", i),
			Status:    200,
			ElapsedMS: i,
			CreatedAt: base.Add(time.Duration(i) * time.Minute),
		})
	}
	mem.RecordJob(observe.MemoryJobRecord{
		Type:      observe.TypeIngest,
		Kind:      "ingest",
		UserID:    "user-a",
		TargetID:  "doc-1",
		RequestID: "req-job-1",
		Status:    "succeeded",
		Attempt:   1,
		CreatedAt: base.Add(60 * time.Minute),
	})
	_, _ = gw.Complete(ctx, provider.CallMeta{
		RequestID:  "req-model-1",
		UserID:     "user-a",
		Kind:       "chat",
		Model:      "gpt-4o",
		ElapsedMS:  42,
		PromptHash: "sha256:deadbeef",
	}, "SENTINEL_SYSTEM_PROMPT_LEAK", "SENTINEL_USER_PROMPT_LEAK")

	// 非管理员被拒绝（403）
	if _, err := svc.QueryLogs(ctx, "user", observe.LogQuery{Type: observe.TypeRequest}); !errors.Is(err, apperr.ErrForbidden) {
		t.Fatalf("expected ErrForbidden for non-admin, got %v", err)
	}

	// 固定每页 50 条（AC-24-01）
	p1, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeRequest, Page: 1})
	if err != nil {
		t.Fatal(err)
	}
	if p1.PageSize != 50 || p1.Total != 55 || len(p1.Items) != 50 {
		t.Fatalf("unexpected page1 metadata: total=%d len=%d pageSize=%d", p1.Total, len(p1.Items), p1.PageSize)
	}
	p2, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeRequest, Page: 2})
	if err != nil {
		t.Fatal(err)
	}
	if len(p2.Items) != 5 || p2.Page != 2 || p2.PageSize != 50 {
		t.Fatalf("unexpected page2 metadata: len=%d page=%d pageSize=%d", len(p2.Items), p2.Page, p2.PageSize)
	}

	// 按 user_id 与时间窗口筛选
	from := base.Add(50 * time.Minute)
	to := base.Add(55 * time.Minute)
	filtered, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{
		Type:   observe.TypeRequest,
		UserID: "user-a",
		From:   &from,
		To:     &to,
		Page:   1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if filtered.Total != 3 { // 51, 53, 55
		t.Fatalf("expected 3 filtered items for user-a in window, got %d", filtered.Total)
	}
	for _, it := range filtered.Items {
		if it.UserID != "user-a" {
			t.Fatalf("unexpected user_id %q", it.UserID)
		}
	}

	// model 与 ingest 类型查询及零敏感信息泄漏（AC-24-03）
	modelPage, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeModel, UserID: "user-a"})
	if err != nil || modelPage.Total != 1 {
		t.Fatalf("unexpected modelPage=%+v err=%v", modelPage, err)
	}
	ingestPage, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeIngest, UserID: "user-a"})
	if err != nil || ingestPage.Total != 1 || ingestPage.Items[0].TargetID != "doc-1" {
		t.Fatalf("unexpected ingestPage=%+v err=%v", ingestPage, err)
	}

	blob, _ := json.Marshal(struct {
		R observe.LogPage
		M observe.LogPage
		I observe.LogPage
	}{p1, modelPage, ingestPage})
	raw := string(blob)
	for _, forbidden := range []string{"SENTINEL_QUERY_SECRET", "SENTINEL_SYSTEM_PROMPT_LEAK", "SENTINEL_USER_PROMPT_LEAK"} {
		if strings.Contains(raw, forbidden) {
			t.Fatalf("sensitive string %q leaked into admin log output: %s", forbidden, raw)
		}
	}

	// 非法筛选参数返回 VALIDATION_ERROR
	if _, err := observe.ParseLogQuery("unknown", "", "", "", 1); err == nil {
		t.Fatal("expected validation error for unsupported log type")
	}
	if _, err := observe.ParseLogQuery("request", "", "not-a-date", "", 1); err == nil {
		t.Fatal("expected validation error for invalid from timestamp")
	}
}

func TestObserveIngestProgressStagesAndOwnership_AC2402(t *testing.T) {
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, knowledge.NewMemoryBlobStore(), nil)
	mem := observe.NewMemoryStore(kbStore, nil)
	svc := observe.NewService(mem)

	kbRec, err := kbStore.CreateKB(ctx, "owner-1", "Ingest KB")
	if err != nil {
		t.Fatal(err)
	}
	up, err := kbStore.Upload(ctx, "owner-1", kbRec.ID, knowledge.UploadMeta{
		FileName: "paper.pdf",
		Title:    "Paper One",
	}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj\n"))
	if err != nil {
		t.Fatal(err)
	}

	hb := time.Date(2026, 11, 20, 12, 30, 0, 0, time.UTC)
	started := "2026-11-20T20:29:50+08:00"
	finished := "2026-11-20T20:29:55+08:00"
	mem.RecordIngest(observe.MemoryIngestRecord{
		DocumentID:  up.Doc.ID,
		OwnerID:     "owner-1",
		Attempt:     2,
		HeartbeatAt: &hb,
		Stages: []observe.StageInfo{
			{Name: "fetch", Status: "succeeded", StartedAt: &started, FinishedAt: &finished},
			{Name: "parse", Status: "running", StartedAt: &started},
		},
	})

	prog, err := svc.GetIngestProgress(ctx, "owner-1", up.Doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if prog.Attempt != 2 || prog.HeartbeatAt == nil || len(prog.Stages) != 5 {
		t.Fatalf("unexpected progress: %+v", prog)
	}
	if prog.Stages[0].Name != "fetch" || prog.Stages[0].Status != "succeeded" ||
		prog.Stages[1].Name != "parse" || prog.Stages[1].Status != "running" ||
		prog.Stages[2].Name != "recognize" || prog.Stages[2].Status != "pending" ||
		prog.Stages[3].Name != "chunk" || prog.Stages[4].Name != "embed" {
		t.Fatalf("unexpected stage ordering/status: %+v", prog.Stages)
	}

	// 非文档所有者必须返回 404（含管理员与他者）
	if _, err := svc.GetIngestProgress(ctx, "other-user", up.Doc.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner, got %v", err)
	}
}
