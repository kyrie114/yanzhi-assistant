package ingest

import (
	"context"
	"encoding/json"
	"strings"
	"unicode"
)

const (
	MaxChunkQuestions = 3
	maxQuestionRunes  = 200
)

// ChunkInput identifies a persisted chunk whose text needs pre-generated recall questions.
type ChunkInput struct {
	ID   string
	Text string
}

// GeneratedQuestion pairs a normalized candidate question with its chunk and optional embedding.
type GeneratedQuestion struct {
	ChunkID   string
	Text      string
	Embedding []float32
}

// ParseChunkQuestions extracts up to max unique concise questions from JSON or line-based LLM output.
func ParseChunkQuestions(raw string, max int) []string {
	if max <= 0 {
		max = MaxChunkQuestions
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	cleaned := stripMarkdownFence(trimmed)

	var candidates []string
	if err := json.Unmarshal([]byte(cleaned), &candidates); err != nil {
		for _, line := range strings.Split(cleaned, "\n") {
			candidates = append(candidates, stripListPrefix(line))
		}
	}

	out := make([]string, 0, min(max, len(candidates)))
	seen := make(map[string]struct{}, len(candidates))
	for _, cand := range candidates {
		q := normalizeQuestionText(cand)
		if q == "" {
			continue
		}
		key := strings.ToLower(q)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, q)
		if len(out) >= max {
			break
		}
	}
	return out
}

// GenerateQuestionsForChunks generates up to 3 questions per chunk and embeds them in batches.
// Any per-chunk generation error or embedding error is skipped gracefully so original chunk search still succeeds.
func GenerateQuestionsForChunks(
	ctx context.Context,
	chunks []ChunkInput,
	genFn func(ctx context.Context, chunkText string) (string, error),
	embedFn func(ctx context.Context, questions []string) ([][]float32, error),
) []GeneratedQuestion {
	if len(chunks) == 0 || genFn == nil {
		return nil
	}
	var results []GeneratedQuestion
	for _, ch := range chunks {
		if ctx.Err() != nil {
			break
		}
		if strings.TrimSpace(ch.ID) == "" || strings.TrimSpace(ch.Text) == "" {
			continue
		}
		raw, err := genFn(ctx, ch.Text)
		if err != nil {
			continue
		}
		for _, q := range ParseChunkQuestions(raw, MaxChunkQuestions) {
			results = append(results, GeneratedQuestion{
				ChunkID: ch.ID,
				Text:    q,
			})
		}
	}
	if len(results) == 0 || embedFn == nil {
		return results
	}

	const batchSize = 16
	for start := 0; start < len(results); start += batchSize {
		if ctx.Err() != nil {
			break
		}
		end := min(start+batchSize, len(results))
		texts := make([]string, end-start)
		for i := start; i < end; i++ {
			texts[i-start] = results[i].Text
		}
		vecs, err := embedFn(ctx, texts)
		if err != nil || len(vecs) != len(texts) {
			continue
		}
		for i, vec := range vecs {
			if len(vec) > 0 {
				results[start+i].Embedding = vec
			}
		}
	}
	return results
}

func stripMarkdownFence(s string) string {
	if !strings.HasPrefix(s, "```") {
		return s
	}
	lines := strings.Split(s, "\n")
	if len(lines) <= 1 {
		return strings.Trim(s, "` ")
	}
	end := len(lines)
	if strings.HasPrefix(strings.TrimSpace(lines[end-1]), "```") {
		end--
	}
	return strings.TrimSpace(strings.Join(lines[1:end], "\n"))
}

func stripListPrefix(line string) string {
	s := strings.TrimSpace(line)
	for _, prefix := range []string{"- ", "* ", "• ", "· "} {
		if strings.HasPrefix(s, prefix) {
			s = strings.TrimSpace(s[len(prefix):])
			break
		}
	}
	// Strip leading numeric list markers like "1. " or "2) " or "3、".
	i := 0
	for i < len(s) && unicode.IsDigit(rune(s[i])) {
		i++
	}
	if i > 0 && i < len(s) {
		rest := s[i:]
		for _, sep := range []string{".", ")", "、", ":"} {
			if strings.HasPrefix(rest, sep) {
				s = strings.TrimSpace(rest[len(sep):])
				break
			}
		}
	}
	s = strings.Trim(s, `"'“”‘’`)
	return strings.TrimSpace(s)
}

func normalizeQuestionText(s string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	if cleaned == "" {
		return ""
	}
	rs := []rune(cleaned)
	if len(rs) > maxQuestionRunes {
		cleaned = string(rs[:maxQuestionRunes])
	}
	return cleaned
}
