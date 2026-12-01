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
	"yanzhi/server/internal/faq"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

func TestHTTPFAQLifecycleQAIntegrationAndIDOR(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("faq-http-test-secret-bytes-123456"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	gw := provider.NewMemoryGateway()
	gw.EmbedFn = func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i, text := range inputs {
			switch {
			case strings.Contains(text, "数据集"):
				out[i] = []float32{0, 1, 0, 0}
			case strings.Contains(text, "服务器") || strings.Contains(text, "实验室机器"):
				out[i] = []float32{0.96, 0.28, 0, 0}
			default:
				out[i] = []float32{1, 0, 0, 0}
			}
		}
		return out, nil
	}
	gw.StreamFn = func(_ context.Context, _, _ string, onDelta func(string) error) error {
		return onDelta("论文使用 GLUE 数据集 [[c1]]。")
	}

	faqSvc := faq.NewService(faq.NewMemoryStore(kbStore), gw)
	ret := retrieval.NewEngine(retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)), gw, retrieval.DefaultSearchConfig())
	graphMem := graph.NewMemoryStore()
	qaStore := qa.NewMemoryStore(qa.WithAliveCheck(qa.MemoryAliveChecker(kbStore)))
	qaSvc := qa.NewService(t.Context(), qaStore, kbStore, gw, ret, graphMem, qa.WithFAQMatcher(faqSvc))

	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithQA(qaSvc),
		WithFAQ(faqSvc),
	)

	now := time.Now().UTC()
	ownerAcc, _ := accSvc.Register("faq-owner@example.edu.cn", "Owner", "Abc12345")
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "faq-owner@example.edu.cn", "Abc12345")

	otherAcc, _ := accSvc.Register("faq-other@example.edu.cn", "Other", "Abc12345")
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "faq-other@example.edu.cn", "Abc12345")

	_, _ = accSvc.CreateAdmin("faq-admin@example.com", "Admin", "Abc12345")
	tokenAdmin := loginSessionToken(t, h, "faq-admin@example.com", "Abc12345")

	kbRec, err := kbStore.CreateKB(t.Context(), ownerAcc.ID, "FAQKB")
	if err != nil {
		t.Fatal(err)
	}
	up, err := kbStore.Upload(t.Context(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "paper.pdf", Title: "ServerPaper",
	}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj\n"))
	if err != nil {
		t.Fatal(err)
	}
	const c1 = "11111111-1111-4111-8111-111111111111"
	_ = kbStore.SeedChunks(ownerAcc.ID, up.Doc.ID, 1,
		[]knowledge.MemoryParentChunk{{ID: "22222222-2222-4222-8222-222222222222", PageStart: 1, Text: "Parent text"}},
		[]knowledge.MemoryChunkInput{{ID: c1, ParentID: "22222222-2222-4222-8222-222222222222", PageStart: 1, ParagraphIndex: 1, Text: "服务器论文使用 GLUE 数据集评测。", Embedding: []float32{0, 1, 0, 0}}},
	)
	_ = kbStore.SetDocStatus(ownerAcc.ID, up.Doc.ID, "ready")

	// 1. 创建 FAQ
	st, _, body := do(t, h, http.MethodPost, "/api/v1/kbs/"+kbRec.ID+"/faqs", tokenOwner, map[string]any{
		"question": "服务器地址",
		"answer":   "10.0.0.8",
		"similar":  []string{"实验室机器在哪"},
		"negative": []string{"服务器论文用了什么数据集"},
	})
	if st != http.StatusCreated {
		t.Fatalf("POST faqs status=%d body=%s", st, body)
	}
	var created faq.Item
	decode(t, body, &created)

	st, _, body = do(t, h, http.MethodGet, "/api/v1/kbs/"+kbRec.ID+"/faqs", tokenOwner, nil)
	if st != http.StatusOK || !strings.Contains(string(body), "10.0.0.8") {
		t.Fatalf("GET faqs status=%d body=%s", st, body)
	}

	// 创建问答会话
	st, _, body = do(t, h, http.MethodPost, "/api/v1/qa/sessions", tokenOwner, map[string]string{"title": "FAQQA"})
	if st != http.StatusCreated {
		t.Fatal(st)
	}
	var sess struct {
		ID string `json:"id"`
	}
	decode(t, body, &sess)

	// AC-18-01: 命中相似问法 -> 返回 10.0.0.8 且出处为 来自 FAQ（无页码）
	st, _, sse1 := do(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sess.ID+"/turns", tokenOwner, map[string]any{
		"question": "实验室机器在哪",
		"scope":    map[string]any{"type": "kb", "kb_id": kbRec.ID},
	})
	if st != http.StatusOK || !strings.Contains(string(sse1), "10.0.0.8") || !strings.Contains(string(sse1), "来自 FAQ") {
		t.Fatalf("AC-18-01 turn status=%d sse=%s", st, sse1)
	}

	// AC-18-02: 不应命中问法走正常资料检索，不返回 10.0.0.8
	st, _, sse2 := do(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sess.ID+"/turns", tokenOwner, map[string]any{
		"question": "服务器论文用了什么数据集",
		"scope":    map[string]any{"type": "kb", "kb_id": kbRec.ID},
	})
	if st != http.StatusOK || strings.Contains(string(sse2), "10.0.0.8") || !strings.Contains(string(sse2), "GLUE") {
		t.Fatalf("AC-18-02 negative turn status=%d sse=%s", st, sse2)
	}

	// 验证会话详情已持久化 answer_kind == "faq"
	st, _, detailBody := do(t, h, http.MethodGet, "/api/v1/qa/sessions/"+sess.ID, tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatal(st)
	}
	var detail qa.Session
	_ = json.Unmarshal(detailBody, &detail)
	if len(detail.Turns) < 1 || detail.Turns[0].AnswerKind != "faq" {
		t.Fatalf("expected persisted turn 0 answer_kind=faq, got %+v", detail.Turns)
	}

	// PUT /faqs/{id} 更新后生效，然后跨用户/管理员 404 检查
	st, _, body = do(t, h, http.MethodPut, "/api/v1/faqs/"+created.ID, tokenOwner, map[string]any{
		"question": "服务器地址",
		"answer":   "10.0.0.9",
		"similar":  []string{"实验室机器在哪"},
	})
	if st != http.StatusOK || !strings.Contains(string(body), "10.0.0.9") {
		t.Fatalf("PUT faqs status=%d body=%s", st, body)
	}

	for _, actorToken := range []string{tokenOther, tokenAdmin} {
		for _, tc := range []struct {
			method string
			path   string
			body   any
		}{
			{http.MethodGet, "/api/v1/kbs/" + kbRec.ID + "/faqs", nil},
			{http.MethodPost, "/api/v1/kbs/" + kbRec.ID + "/faqs", map[string]any{"question": "q", "answer": "a"}},
			{http.MethodPut, "/api/v1/faqs/" + created.ID, map[string]any{"question": "q", "answer": "a"}},
			{http.MethodDelete, "/api/v1/faqs/" + created.ID, nil},
		} {
			code, _, b := do(t, h, tc.method, tc.path, actorToken, tc.body)
			mustError(t, code, b, http.StatusNotFound, "NOT_FOUND", "资源不存在")
		}
	}

	// AC-18-03: 删除后不再命中
	st, _, _ = do(t, h, http.MethodDelete, "/api/v1/faqs/"+created.ID, tokenOwner, nil)
	if st != http.StatusOK {
		t.Fatalf("DELETE faq status=%d", st)
	}
	st, _, sse3 := do(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sess.ID+"/turns", tokenOwner, map[string]any{
		"question": "服务器地址",
		"scope":    map[string]any{"type": "kb", "kb_id": kbRec.ID},
	})
	if st != http.StatusOK || strings.Contains(string(sse3), "10.0.0.9") {
		t.Fatalf("AC-18-03 expected no FAQ answer after delete, got status=%d sse=%s", st, sse3)
	}
}
