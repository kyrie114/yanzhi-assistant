package prompts

import "testing"

func TestRenderLeavesBracesInsideValues(t *testing.T) {
	got := Render("Q {query}\n{sources}", map[string]string{
		"query":   "数据集",
		"sources": "原文里写了 {query} 和 [[c1]]",
	})
	want := "Q 数据集\n原文里写了 {query} 和 [[c1]]"
	if got != want {
		t.Fatalf("got %q", got)
	}
}

func TestReadingTranslatePromptRendersSafely(t *testing.T) {
	if ReadingTranslate == "" {
		t.Fatal("ReadingTranslate prompt must not be empty")
	}
	got := Render(ReadingTranslate, map[string]string{
		"language":    "简体中文",
		"title":       "Paper {A}",
		"page":        "2",
		"source_text": "Equation {x} + {title}",
	})
	if got == ReadingTranslate {
		t.Fatal("expected placeholders to render")
	}
}

func TestNotePromptsRenderSafely(t *testing.T) {
	if NoteDraft == "" || NoteSegment == "" {
		t.Fatal("NoteDraft and NoteSegment prompts must not be empty")
	}
	draft := Render(NoteDraft, map[string]string{
		"title":  "LoRA {Paper}",
		"chunks": "[c1 | 第 1 页] {formula}",
	})
	if draft == NoteDraft {
		t.Fatal("expected NoteDraft placeholders to render")
	}
	seg := Render(NoteSegment, map[string]string{
		"segment_index": "1",
		"segment_total": "2",
		"title":         "LoRA {Paper}",
		"chunks":        "[c1 | 第 1 页] {formula}",
	})
	if seg == NoteSegment {
		t.Fatal("expected NoteSegment placeholders to render")
	}
}

func TestWikiPagePromptRendersSafely(t *testing.T) {
	if WikiPage == "" {
		t.Fatal("WikiPage prompt must not be empty")
	}
	got := Render(WikiPage, map[string]string{
		"kb_name":        "NLP 知识库",
		"topic":          "LoRA 微调 {2021}",
		"related_topics": "[[page:Transformer]]",
		"chunks":         "[c1 | 第 1 页] {formula}",
	})
	if got == WikiPage {
		t.Fatal("expected WikiPage placeholders to render")
	}
}

func TestResearchPromptsRenderSafely(t *testing.T) {
	if ResearchPlan == "" || ResearchAnswer == "" {
		t.Fatal("ResearchPlan and ResearchAnswer must not be empty")
	}
	plan := Render(ResearchPlan, map[string]string{
		"step_pos":   "1",
		"step_limit": "8",
		"question":   "比较实验设置 {a}",
		"history":    "[]",
	})
	if plan == ResearchPlan {
		t.Fatal("expected ResearchPlan placeholders to render")
	}
	ans := Render(ResearchAnswer, map[string]string{
		"limit_note": "请整理回答。",
		"question":   "比较实验设置",
		"evidence":   "[[c1]] {raw}",
	})
	if ans == ResearchAnswer {
		t.Fatal("expected ResearchAnswer placeholders to render")
	}
}

func TestChunkQuestionsPromptRendersSafely(t *testing.T) {
	if ChunkQuestions == "" {
		t.Fatal("ChunkQuestions must not be empty")
	}
	got := Render(ChunkQuestions, map[string]string{
		"chunk": "低秩适配方法通过冻结主干权重减少可训练参数 {formula}",
	})
	if got == ChunkQuestions {
		t.Fatal("expected ChunkQuestions placeholders to render")
	}
}