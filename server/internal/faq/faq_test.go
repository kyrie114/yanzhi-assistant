package faq_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/faq"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
)

func seedKBScope(t *testing.T) (*knowledge.MemoryStore, string, string, string, string) {
	t.Helper()
	ctx := context.Background()
	userA := uuid.NewString()
	userB := uuid.NewString()
	kbStore := knowledge.NewMemoryStore(nil, knowledge.NewMemoryBlobStore(), nil)
	kb1, err := kbStore.CreateKB(ctx, userA, "KB1")
	if err != nil {
		t.Fatal(err)
	}
	kb2, err := kbStore.CreateKB(ctx, userA, "KB2")
	if err != nil {
		t.Fatal(err)
	}
	// Seed one ready doc in kb1 so ResolveScope("kb", kb1) returns ResolvedScope
	res, err := kbStore.Upload(ctx, userA, kb1.ID, knowledge.UploadMeta{
		FileName: "paper.pdf", Title: "Paper1",
	}, []byte("%PDF-1.4\n1 0 obj<< /Type /Page >>endobj\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := kbStore.SetDocStatus(userA, res.Doc.ID, "ready"); err != nil {
		t.Fatal(err)
	}
	return kbStore, userA, userB, kb1.ID, kb2.ID
}

func TestFAQMatchSimilarNegativeAndDelete(t *testing.T) {
	ctx := context.Background()
	kbStore, userA, userB, kb1ID, kb2ID := seedKBScope(t)

	// 模型网关：按问题语义返回接近/远离向量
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
				out[i] = []float32{0, 0, 1, 0}
			}
		}
		return out, nil
	}

	svc := faq.NewService(faq.NewMemoryStore(kbStore), gw)
	item, err := svc.Create(ctx, userA, kb1ID, faq.Input{
		Question: "服务器地址",
		Answer:   "10.0.0.8",
		Similar:  []string{"实验室机器在哪"},
		Negative: []string{"服务器论文用了什么数据集"},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	scopeKB1, err := kbStore.ResolveScope(ctx, userA, knowledge.ScopeInput{Type: "kb", KBID: kb1ID})
	if err != nil {
		t.Fatal(err)
	}
	scopeAll := knowledge.EmptyScope(userA, knowledge.ScopeInput{Type: "all"})
	scopeOtherKB := knowledge.EmptyScope(userA, knowledge.ScopeInput{Type: "kb", KBID: kb2ID})

	// AC-18-01: 精确命中相似问与语义接近问法
	ans, matched, err := svc.Match(ctx, scopeKB1, "实验室机器在哪？")
	if err != nil || !matched || ans != "10.0.0.8" {
		t.Fatalf("AC-18-01 exact similar got ans=%q matched=%v err=%v", ans, matched, err)
	}
	ans, matched, err = svc.Match(ctx, scopeAll, "实验室机器怎么连接")
	if err != nil || !matched || ans != "10.0.0.8" {
		t.Fatalf("AC-18-01 vector similar got ans=%q matched=%v err=%v", ans, matched, err)
	}

	// 范围隔离：仅查 kb2 时不应命中 kb1 的 FAQ
	_, matched, err = svc.Match(ctx, scopeOtherKB, "服务器地址")
	if err != nil || matched {
		t.Fatalf("expected no match in kb2, got matched=%v err=%v", matched, err)
	}

	// AC-18-02: 不应命中的问法挡住命中（含相似字词与向量靠近）
	_, matched, err = svc.Match(ctx, scopeKB1, "服务器论文用了什么数据集")
	if err != nil || matched {
		t.Fatalf("AC-18-02 expected negative block, got matched=%v err=%v", matched, err)
	}

	// 更新与校验边界
	if _, err := svc.Update(ctx, userB, item.ID, faq.Input{Question: "hack", Answer: "x"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for userB Update, got %v", err)
	}
	if _, err := svc.Create(ctx, userA, kb1ID, faq.Input{Question: " ", Answer: "10.0.0.8"}); apperr.As(err) == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR for empty question, got %v", err)
	}

	updated, err := svc.Update(ctx, userA, item.ID, faq.Input{
		Question: "服务器地址",
		Answer:   "10.0.0.9",
		Similar:  []string{"实验室机器在哪"},
	})
	if err != nil || updated.Answer != "10.0.0.9" {
		t.Fatalf("Update got %+v err=%v", updated, err)
	}

	// AC-18-03: 删除后不再命中
	if err := svc.Delete(ctx, userB, item.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for userB Delete, got %v", err)
	}
	if err := svc.Delete(ctx, userA, item.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	_, matched, err = svc.Match(ctx, scopeKB1, "服务器地址")
	if err != nil || matched {
		t.Fatalf("AC-18-03 expected no match after delete, got matched=%v err=%v", matched, err)
	}
}
