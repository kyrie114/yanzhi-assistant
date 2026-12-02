package research_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/research"
	"yanzhi/server/internal/retrieval"
)

func setupResearchEnv(t *testing.T) (*knowledge.MemoryStore, *provider.MemoryGateway, *research.Service, string, string, string) {
	t.Helper()
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	ret := retrieval.NewEngine(retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)), gw, retrieval.DefaultSearchConfig())

	kbA, err := kbStore.CreateKB(ctx, "user-a", "Research KB A")
	if err != nil {
		t.Fatal(err)
	}
	for idx, spec := range []struct {
		id, title, chunkID, text string
		page                     int
	}{
		{"doc-a1", "Paper Alpha", "c-a1", "Alpha uses SGD with lr=0.01 on ImageNet.", 2},
		{"doc-a2", "Paper Beta", "c-a2", "Beta uses AdamW on CIFAR-100.", 4},
		{"doc-a3", "Paper Gamma", "c-a3", "Gamma uses Lion optimizer with cosine decay.", 6},
	} {
		up, err := kbStore.Upload(ctx, "user-a", kbA.ID, knowledge.UploadMeta{
			FileName: spec.title + ".pdf",
			Title:    spec.title,
		}, []byte("%PDF-1.4\n%"+string(rune('a'+idx))+"\n1 0 obj<< /Type /Page >>endobj\n"))
		if err != nil {
			t.Fatal(err)
		}
		_ = kbStore.SeedChunks("user-a", up.Doc.ID, 1,
			[]knowledge.MemoryParentChunk{{ID: "p-" + spec.chunkID, PageStart: spec.page, Text: spec.text}},
			[]knowledge.MemoryChunkInput{{ID: spec.chunkID, ParentID: "p-" + spec.chunkID, PageStart: spec.page, ParagraphIndex: 1, Text: spec.text, Embedding: []float32{1, 0, 0, 0}}},
		)
		_ = kbStore.SetDocStatus("user-a", up.Doc.ID, "ready")
	}

	// 用户 B 的独有资料，必须绝不能出现在用户 A 的深度查阅中（AC-15-04）
	kbB, _ := kbStore.CreateKB(ctx, "user-b", "Research KB B")
	upB, _ := kbStore.Upload(ctx, "user-b", kbB.ID, knowledge.UploadMeta{
		FileName: "secret.pdf", Title: "User B Secret Paper",
	}, []byte("%PDF-1.4\n%secret-b\n1 0 obj<< /Type /Page >>endobj\n"))
	_ = kbStore.SeedChunks("user-b", upB.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "p-b1", PageStart: 9, Text: "USER_B_SECRET_EVIDENCE"}},
		[]knowledge.MemoryChunkInput{{ID: "c-b1", ParentID: "p-b1", PageStart: 9, ParagraphIndex: 1, Text: "USER_B_SECRET_EVIDENCE", Embedding: []float32{1, 0, 0, 0}}},
	)
	_ = kbStore.SetDocStatus("user-b", upB.Doc.ID, "ready")

	svc := research.NewService(
		context.Background(),
		research.NewMemoryStore(),
		kbStore,
		gw,
		ret,
		research.WithDocTool(research.MemoryDocTool{KB: kbStore}),
	)
	return kbStore, gw, svc, kbA.ID, kbB.ID, upB.Doc.ID
}

func TestResearchMultiStepCitationsAndReplay_AC1501(t *testing.T) {
	ctx := context.Background()
	_, gw, svc, kbAID, _, _ := setupResearchEnv(t)

	var callCount atomic.Int32
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			n := callCount.Add(1)
			switch n {
			case 1:
				return `{"action":"list_documents"}`, nil
			case 2:
				return `{"action":"search_kb","query":"optimizer lr ImageNet AdamW Lion"}`, nil
			default:
				return `{"action":"answer"}`, nil
			}
		}
		return "三篇论文分别使用 SGD [[c1]]、AdamW [[c2]] 与 Lion [[c3]]。", nil
	}

	task, err := svc.StartTask(ctx, "user-a", "req-ac1501", research.StartInput{
		Question: "比较这三篇论文的实验设置",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()

	done, err := svc.GetTask(ctx, "user-a", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if done.Status != research.StatusCompleted || len(done.Steps) != 3 {
		t.Fatalf("expected completed with 3 steps, got status=%s steps=%d (%+v)", done.Status, len(done.Steps), done.Steps)
	}
	if len(done.Citations) != 3 {
		t.Fatalf("expected 3 citations with page numbers, got %+v", done.Citations)
	}

	// 验证断线重连后 SSE 回放完整步骤、最终回答与结束标记
	sub, err := svc.SubscribeEvents(ctx, "user-a", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()
	var events []research.Event
	for {
		evt, ok := sub.Next(ctx)
		if !ok {
			break
		}
		events = append(events, evt)
	}
	if len(events) != 5 || events[0].Name != "step" || events[3].Name != "answer" || events[4].Name != "done" {
		t.Fatalf("unexpected replay events: %+v", events)
	}

	// 验证 step payload 中不包含切块正文
	rawStep, _ := json.Marshal(done.Steps)
	if strings.Contains(string(rawStep), "lr=0.01") || strings.Contains(string(rawStep), "cosine decay") {
		t.Fatalf("step metadata leaked chunk fulltext: %s", rawStep)
	}
}

func TestResearchStopCancelsInFlightAndHaltsModelCalls_AC1502(t *testing.T) {
	ctx := context.Background()
	_, gw, svc, kbAID, _, _ := setupResearchEnv(t)

	entered := make(chan struct{})
	var callsAfterStop atomic.Int32
	var stopped atomic.Bool

	gw.CompleteFn = func(callCtx context.Context, _, _ string) (string, error) {
		if stopped.Load() {
			callsAfterStop.Add(1)
		}
		select {
		case <-entered:
		default:
			close(entered)
		}
		<-callCtx.Done()
		return "", callCtx.Err()
	}

	task, err := svc.StartTask(ctx, "user-a", "req-stop", research.StartInput{
		Question: "持续分析实验设置",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	})
	if err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("model was not invoked in time")
	}

	stopped.Store(true)
	if err := svc.StopTask(ctx, "user-a", task.ID); err != nil {
		t.Fatal(err)
	}
	// 幂等停止再次调用仍成功
	if err := svc.StopTask(ctx, "user-a", task.ID); err != nil {
		t.Fatal(err)
	}

	waitDone := make(chan struct{})
	go func() {
		svc.Wait()
		close(waitDone)
	}()
	select {
	case <-waitDone:
	case <-time.After(3 * time.Second):
		t.Fatal("research loop did not stop within 3s")
	}

	got, err := svc.GetTask(ctx, "user-a", task.ID)
	if err != nil || got.Status != research.StatusStopped {
		t.Fatalf("expected stopped task, got %+v err=%v", got, err)
	}
	if callsAfterStop.Load() != 0 {
		t.Fatalf("expected 0 model calls after stop, got %d", callsAfterStop.Load())
	}
}

func TestResearchHardStepLimitEnforced_AC1503(t *testing.T) {
	ctx := context.Background()
	_, gw, svc, kbAID, _, _ := setupResearchEnv(t)

	var toolSteps int32
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			atomic.AddInt32(&toolSteps, 1)
			return `{"action":"search_kb","query":"Alpha SGD"}`, nil
		}
		return "汇总实验结果 [[c1]]。", nil
	}

	task, err := svc.StartTask(ctx, "user-a", "req-limit", research.StartInput{
		Question: "无限追问实验细节",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()

	got, err := svc.GetTask(ctx, "user-a", task.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 8 {
		t.Fatalf("expected exactly 8 steps, got %d", len(got.Steps))
	}
	if got.Steps[7].Action != research.ActionAnswer {
		t.Fatalf("expected step 8 to be answer, got %s", got.Steps[7].Action)
	}
	if toolSteps != 7 {
		t.Fatalf("expected planner called only 7 times before step 8 forced answer, got %d", toolSteps)
	}
	if !strings.Contains(got.Answer, "上限") {
		t.Fatalf("expected step-limit explanation in final answer: %s", got.Answer)
	}
}

func TestResearchScopeBoundaryAndStepFailurePreservesHistory_AC1504(t *testing.T) {
	ctx := context.Background()
	kbStore, gw, svc, kbAID, _, userBDocID := setupResearchEnv(t)

	// 1. 测试跨用户读取被硬边界拦截，不泄漏 USER_B_SECRET_EVIDENCE
	var n int
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			n++
			switch n {
			case 1:
				return `{"action":"read_chunks","document_id":"` + userBDocID + `"}`, nil
			case 2:
				return `{"action":"search_kb","query":"Alpha SGD"}`, nil
			default:
				return `{"action":"answer"}`, nil
			}
		}
		return "仅来自本人的证据 [[c1]]。", nil
	}

	t1, err := svc.StartTask(ctx, "user-a", "req-bound", research.StartInput{
		Question: "读取资料设置",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	got1, _ := svc.GetTask(ctx, "user-a", t1.ID)
	raw1, _ := json.Marshal(got1)
	if strings.Contains(string(raw1), "USER_B_SECRET_EVIDENCE") || strings.Contains(string(raw1), "c-b1") {
		t.Fatalf("research leaked user B chunk! payload=%s", raw1)
	}

	// 非所有者读取任务返回 404
	if _, err := svc.GetTask(ctx, "user-b", t1.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for user-b GetTask, got %v", err)
	}

	// 2. 步骤失败时保留已完成步骤并标注 failed_step
	var planStep int
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			planStep++
			if planStep == 1 {
				return `{"action":"list_documents"}`, nil
			}
			return "", apperr.New("MODEL_UNAVAILABLE", "上游规划超时")
		}
		return "", nil
	}
	t2, err := svc.StartTask(ctx, "user-a", "req-fail", research.StartInput{
		Question: "触发第二步失败",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	got2, _ := svc.GetTask(ctx, "user-a", t2.ID)
	if got2.Status != research.StatusFailed || got2.FailedStep == nil || *got2.FailedStep != 2 || len(got2.Steps) < 2 || got2.Steps[0].Status != research.StepSucceeded {
		t.Fatalf("expected failed step 2 preserving step 1: %+v", got2)
	}

	// 3. 空就绪资料范围返回 409 NO_READY_DOCUMENTS
	emptyKB, _ := kbStore.CreateKB(ctx, "user-a", "Empty Research KB")
	if _, err := svc.StartTask(ctx, "user-a", "req-empty", research.StartInput{
		Question: "提问空库",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: emptyKB.ID},
	}); err == nil || apperr.As(err).Code != "NO_READY_DOCUMENTS" {
		t.Fatalf("expected NO_READY_DOCUMENTS, got %v", err)
	}

	// 4. 未配置对话模型返回 409 MODEL_NOT_CONFIGURED
	gw.RemoveModel("chat")
	if _, err := svc.StartTask(ctx, "user-a", "req-nomodel", research.StartInput{
		Question: "未配置模型",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbAID},
	}); err == nil || apperr.As(err).Code != "MODEL_NOT_CONFIGURED" {
		t.Fatalf("expected MODEL_NOT_CONFIGURED, got %v", err)
	}
}
