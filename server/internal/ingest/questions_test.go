package ingest_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"yanzhi/server/internal/ingest"
)

func TestParseChunkQuestionsJSONFenceBulletsAndCap(t *testing.T) {
	jsonOut := "```json\n[\"如何降低训练成本？\", \"怎样降低微调代价？\", \"如何降低训练成本？\", \"哪些权重需要冻结？\", \"第四个问题应截断？\"]\n```"
	got := ingest.ParseChunkQuestions(jsonOut, ingest.MaxChunkQuestions)
	if len(got) != 3 {
		t.Fatalf("expected 3 deduplicated/capped questions, got %+v", got)
	}
	if got[0] != "如何降低训练成本？" || got[1] != "怎样降低微调代价？" || got[2] != "哪些权重需要冻结？" {
		t.Fatalf("unexpected questions: %+v", got)
	}

	bulletOut := "1. 什么是低秩适配？\n2) 原主干矩阵是否冻结？\n- 适用哪些层？\n   \n4、多余问题"
	got2 := ingest.ParseChunkQuestions(bulletOut, 3)
	if len(got2) != 3 || got2[0] != "什么是低秩适配？" || got2[1] != "原主干矩阵是否冻结？" || got2[2] != "适用哪些层？" {
		t.Fatalf("unexpected bullet parsing: %+v", got2)
	}

	longLine := strings.Repeat("问", 260)
	got3 := ingest.ParseChunkQuestions(longLine, 3)
	if len(got3) != 1 || len([]rune(got3[0])) != 200 {
		t.Fatalf("expected long question truncated to 200 runes, got %+v", got3)
	}
	if empty := ingest.ParseChunkQuestions("   \n ", 3); len(empty) != 0 {
		t.Fatalf("expected nil on blank output, got %+v", empty)
	}
}

func TestGenerateQuestionsForChunksPartialFailureAndEmbedFallback(t *testing.T) {
	chunks := []ingest.ChunkInput{
		{ID: "chunk-1", Text: "LoRA freezes pretrained weights and trains low-rank matrices."},
		{ID: "chunk-2", Text: "Quantization reduces memory footprint."},
		{ID: "chunk-3", Text: "   "},
	}

	got := ingest.GenerateQuestionsForChunks(
		context.Background(),
		chunks,
		func(_ context.Context, text string) (string, error) {
			if strings.Contains(text, "Quantization") {
				return "", errors.New("upstream chat timeout")
			}
			return `["如何微调同时保持原权重不变？", "低秩矩阵用于哪一步？"]`, nil
		},
		func(_ context.Context, qs []string) ([][]float32, error) {
			out := make([][]float32, len(qs))
			for i := range qs {
				out[i] = []float32{0.6, 0.8}
			}
			return out, nil
		},
	)
	if len(got) != 2 {
		t.Fatalf("expected 2 questions for chunk-1 despite chunk-2 error (AC-13-02), got %+v", got)
	}
	if got[0].ChunkID != "chunk-1" || len(got[0].Embedding) != 2 {
		t.Fatalf("expected chunk-1 embedded question, got %+v", got[0])
	}

	// Embed failure still returns textual questions so keyword search ('question' field) works.
	degraded := ingest.GenerateQuestionsForChunks(
		context.Background(),
		chunks[:1],
		func(_ context.Context, _ string) (string, error) {
			return `["通俗问法测试？"]`, nil
		},
		func(_ context.Context, _ []string) ([][]float32, error) {
			return nil, errors.New("embed down")
		},
	)
	if len(degraded) != 1 || degraded[0].Text != "通俗问法测试？" || len(degraded[0].Embedding) != 0 {
		t.Fatalf("expected textual question preserved when embed fails, got %+v", degraded)
	}
}
