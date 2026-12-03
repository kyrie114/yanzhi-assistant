package retrieval_test

import (
	"context"
	"testing"

	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/retrieval"
	"yanzhi/server/internal/textutil"
)

func TestMemoryCorpusQuestionRecallAndEngineIntegration(t *testing.T) {
	owner := "owner-1"
	snapshots := []retrieval.ChunkSnapshot{
		{
			ChunkID:             "chunk-obscure",
			DocumentID:          "doc-1",
			Title:               "微调技术笔记",
			PageStart:           4,
			Text:                "Frozen backbone tensor decomposition maintains rank k.",
			ParentText:          "Full section on rank decomposition.",
			Embedding:           []float32{0, 1, 0, 0},
			EmbeddingGeneration: 1,
			Terms:               map[string]int{"frozen": 1, "tensor": 1},
			TermCount:           2,
			Questions: []retrieval.QuestionSnapshot{
				{
					Text:      "为什么不用全量重训大模型？",
					Embedding: []float32{1, 0, 0, 0},
					Terms:     map[string]int{"全量": 1, "重训": 1, "大模型": 1},
				},
			},
		},
		{
			ChunkID:             "chunk-gen-failed",
			DocumentID:          "doc-1",
			Title:               "微调技术笔记",
			PageStart:           5,
			Text:                "Fallback keyword section about quantization bits.",
			ParentText:          "Quantization details.",
			Embedding:           []float32{0, 0, 1, 0},
			EmbeddingGeneration: 1,
			Terms:               map[string]int{"quantization": 1, "bits": 1},
			TermCount:           2,
		},
		{
			ChunkID:             "chunk-stale-gen",
			DocumentID:          "doc-1",
			Title:               "微调技术笔记",
			PageStart:           6,
			Text:                "Stale generation chunk.",
			Embedding:           []float32{0, 0, 0, 1},
			EmbeddingGeneration: 0,
			Questions: []retrieval.QuestionSnapshot{
				{
					Text:      "旧代际问题",
					Embedding: []float32{1, 0, 0, 0},
					Terms:     map[string]int{"旧代际": 1},
				},
			},
		},
	}

	corpus := retrieval.NewMemoryCorpus(retrieval.ChunkSourceFunc(func(reqOwner string, docs []string) []retrieval.ChunkSnapshot {
		if reqOwner != owner || len(docs) == 0 {
			return nil
		}
		return snapshots
	}))
	gw := provider.NewMemoryGateway()
	gw.EmbedFn = func(_ context.Context, inputs []string) ([][]float32, error) {
		out := make([][]float32, len(inputs))
		for i, q := range inputs {
			if q == "为什么不用全量重训大模型？" {
				out[i] = []float32{1, 0, 0, 0}
			} else {
				out[i] = []float32{0, 0, 1, 0}
			}
		}
		return out, nil
	}

	eng := retrieval.NewEngine(
		corpus,
		gw,
		retrieval.DefaultSearchConfig(),
		retrieval.WithQuestionRecaller(corpus),
	)
	scope := pgScope{owner: owner, docs: []string{"doc-1"}}

	// AC-13-02 part 1: asking by generated phrasing hits chunk-obscure via QuestionRecall even though chunk text itself has zero overlap.
	res, err := eng.Search(context.Background(), "req-q1", scope, "为什么不用全量重训大模型？")
	if err != nil || len(res.Hits) == 0 || res.Hits[0].ChunkID != "chunk-obscure" {
		t.Fatalf("expected chunk-obscure first via generated question, got hits=%+v err=%v", res.Hits, err)
	}
	for _, h := range res.Hits {
		if h.ChunkID == "chunk-stale-gen" {
			t.Fatal("stale generation question vector must not be recalled")
		}
	}

	// AC-13-02 part 2: chunk whose question generation failed is still retrieved via original text/embedding.
	resFallback, err := eng.Search(context.Background(), "req-q2", scope, "quantization bits")
	if err != nil || len(resFallback.Hits) == 0 || resFallback.Hits[0].ChunkID != "chunk-gen-failed" {
		t.Fatalf("expected chunk-gen-failed via original text fallback, got hits=%+v err=%v", resFallback.Hits, err)
	}
	_ = textutil.Terms("ok")
}
