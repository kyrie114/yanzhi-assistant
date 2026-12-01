package faq

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/provider"
)

const (
	// DefaultThreshold 是 FAQ 独立相似度命中阈值，不复用知识库切块检索阈值（module-design.md 第 10 节）。
	DefaultThreshold = 0.80
	// CitationLabel 是 FAQ 直接命中时在出处中展示的固定来源标签（无论文页码）。
	CitationLabel = "来自 FAQ"

	maxQuestionRunes = 500
	maxAnswerRunes   = 4000
	maxVariantItems  = 30
)

// Item 表示面向界面与 API 暴露的一条 FAQ 完整结构。
type Item struct {
	ID        string   `json:"id"`
	KBID      string   `json:"kb_id"`
	Question  string   `json:"question"`
	Answer    string   `json:"answer"`
	Similar   []string `json:"similar"`
	Negative  []string `json:"negative"`
	CreatedAt string   `json:"created_at"`
	UpdatedAt string   `json:"updated_at"`
}

// Input 描述创建或整体替换一条 FAQ 的请求体。
type Input struct {
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Similar  []string `json:"similar"`
	Negative []string `json:"negative"`
}

// VariantRecord 表示附带向量的一条相似问法或不应命中问法。
type VariantRecord struct {
	Kind      string
	Text      string
	Embedding []float32
}

// Record 表示持久层保存的带向量 FAQ 完整记录。
type Record struct {
	Item
	OwnerID           string
	QuestionEmbedding []float32
	Generation        int64
	Variants          []VariantRecord
}

// Store 定义 FAQ 领域服务依赖的持久化与作用域查询契约。
type Store interface {
	ListByKB(ctx context.Context, owner, kbID string) ([]Item, error)
	Create(ctx context.Context, owner, kbID string, rec Record) (Item, error)
	Update(ctx context.Context, owner, faqID string, rec Record) (Item, error)
	Delete(ctx context.Context, owner, faqID string) error
	MatchCandidates(ctx context.Context, owner string, kbIDs []string) ([]Record, error)
	KBIDsForDocs(ctx context.Context, owner string, docIDs []string) ([]string, error)
}

// Service 实现 FAQ 维护及与直接问答流水线联动的正向/负向匹配。
type Service struct {
	store     Store
	models    provider.Gateway
	Threshold float64
}

// NewService 构造 FAQ 领域服务。
func NewService(store Store, models provider.Gateway) *Service {
	return &Service{
		store:     store,
		models:    models,
		Threshold: DefaultThreshold,
	}
}

func (s *Service) threshold() float64 {
	if s.Threshold > 0 && s.Threshold <= 1 {
		return s.Threshold
	}
	return DefaultThreshold
}

// ListByKB 列出所有者指定知识库下的全部 FAQ。
func (s *Service) ListByKB(ctx context.Context, owner, kbID string) ([]Item, error) {
	items, err := s.store.ListByKB(ctx, owner, kbID)
	if err != nil {
		return nil, err
	}
	if items == nil {
		return []Item{}, nil
	}
	return items, nil
}

// Create 校验输入、尽力计算标准问与各变体问法向量后写入知识库 FAQ。
func (s *Service) Create(ctx context.Context, owner, kbID string, in Input) (Item, error) {
	cleaned, err := ValidateInput(in)
	if err != nil {
		return Item{}, err
	}
	rec := s.buildRecord(ctx, owner, kbID, cleaned)
	return s.store.Create(ctx, owner, kbID, rec)
}

// Update 校验输入并用完整替换语义更新指定 FAQ 及其全部问法。
func (s *Service) Update(ctx context.Context, owner, faqID string, in Input) (Item, error) {
	cleaned, err := ValidateInput(in)
	if err != nil {
		return Item{}, err
	}
	rec := s.buildRecord(ctx, owner, "", cleaned)
	return s.store.Update(ctx, owner, faqID, rec)
}

// Delete 删除所有者指定的 FAQ（级联清理所有变体问法），删除后不再命中。
func (s *Service) Delete(ctx context.Context, owner, faqID string) error {
	return s.store.Delete(ctx, owner, faqID)
}

func (s *Service) buildRecord(ctx context.Context, owner, kbID string, in Input) Record {
	texts := make([]string, 0, 1+len(in.Similar)+len(in.Negative))
	texts = append(texts, in.Question)
	texts = append(texts, in.Similar...)
	texts = append(texts, in.Negative...)

	var vecs [][]float32
	var gen int64
	if s.models != nil {
		if activeGen, err := s.models.ActiveGeneration(ctx); err == nil {
			gen = activeGen
		}
		if got, err := s.models.Embed(ctx, provider.CallMeta{
			UserID: owner,
			Kind:   "embedding",
		}, texts); err == nil && len(got) == len(texts) {
			vecs = got
		}
	}

	var qVec []float32
	if len(vecs) > 0 {
		qVec = vecs[0]
	}
	variants := make([]VariantRecord, 0, len(in.Similar)+len(in.Negative))
	offset := 1
	for _, txt := range in.Similar {
		var emb []float32
		if offset < len(vecs) {
			emb = vecs[offset]
		}
		variants = append(variants, VariantRecord{
			Kind:      "similar",
			Text:      txt,
			Embedding: emb,
		})
		offset++
	}
	for _, txt := range in.Negative {
		var emb []float32
		if offset < len(vecs) {
			emb = vecs[offset]
		}
		variants = append(variants, VariantRecord{
			Kind:      "negative",
			Text:      txt,
			Embedding: emb,
		})
		offset++
	}

	return Record{
		Item: Item{
			KBID:     kbID,
			Question: in.Question,
			Answer:   in.Answer,
			Similar:  slices.Clone(in.Similar),
			Negative: slices.Clone(in.Negative),
		},
		OwnerID:           owner,
		QuestionEmbedding: qVec,
		Generation:        gen,
		Variants:          variants,
	}
}

// Match 实现 qa.FAQMatcher：先计算与标准问/相似问法的最高相似度 p 及与不应命中问法的最高相似度 n；
// 仅当 p >= 阈值 且 p > n 时命中，否则返回 matched=false 交回普通检索流程。
func (s *Service) Match(ctx context.Context, scope knowledge.ResolvedScope, query string) (string, bool, error) {
	owner := scope.OwnerID()
	if owner == "" || strings.TrimSpace(query) == "" {
		return "", false, nil
	}

	wire := scope.WireScope()
	var kbFilter []string
	switch wire.Type {
	case "kb":
		if strings.TrimSpace(wire.KBID) == "" {
			return "", false, nil
		}
		kbFilter = []string{wire.KBID}
	case "tags", "documents":
		docIDs := scope.DocIDs()
		if len(docIDs) == 0 {
			return "", false, nil
		}
		kbIDs, err := s.store.KBIDsForDocs(ctx, owner, docIDs)
		if err != nil {
			return "", false, err
		}
		if len(kbIDs) == 0 {
			return "", false, nil
		}
		kbFilter = kbIDs
	case "", "all":
		kbFilter = nil
	default:
		return "", false, nil
	}

	candidates, err := s.store.MatchCandidates(ctx, owner, kbFilter)
	if err != nil {
		return "", false, err
	}
	if len(candidates) == 0 {
		return "", false, nil
	}

	var queryVec []float32
	if s.models != nil && hasAnyEmbedding(candidates) {
		if got, err := s.models.Embed(ctx, provider.CallMeta{
			UserID: owner,
			Kind:   "embedding",
		}, []string{query}); err == nil && len(got) == 1 {
			queryVec = got[0]
		}
	}

	thresh := s.threshold()
	bestScore := -1.0
	bestAnswer := ""
	for _, rec := range candidates {
		pos, neg := ScoreRecord(query, queryVec, rec)
		if pos >= thresh && pos > neg && pos > bestScore {
			bestScore = pos
			bestAnswer = rec.Answer
		}
	}
	if bestScore < thresh {
		return "", false, nil
	}
	return bestAnswer, true, nil
}

func hasAnyEmbedding(recs []Record) bool {
	for _, rec := range recs {
		if len(rec.QuestionEmbedding) > 0 {
			return true
		}
		for _, v := range rec.Variants {
			if len(v.Embedding) > 0 {
				return true
			}
		}
	}
	return false
}

// ScoreRecord 返回提问与一条 FAQ 的正向最高相似度 pos（标准问+相似问）与负向最高相似度 neg（不应命中问法）。
func ScoreRecord(query string, queryVec []float32, rec Record) (float64, float64) {
	nq := NormalizeQuery(query)
	pos := scorePhrase(nq, queryVec, rec.Question, rec.QuestionEmbedding)
	neg := 0.0
	for _, v := range rec.Variants {
		sc := scorePhrase(nq, queryVec, v.Text, v.Embedding)
		switch v.Kind {
		case "similar":
			if sc > pos {
				pos = sc
			}
		case "negative":
			if sc > neg {
				neg = sc
			}
		}
	}
	return pos, neg
}

func scorePhrase(normQuery string, queryVec []float32, phrase string, phraseVec []float32) float64 {
	if normQuery != "" && NormalizeQuery(phrase) == normQuery {
		return 1.0
	}
	if len(queryVec) > 0 && len(queryVec) == len(phraseVec) {
		return cosineSim(queryVec, phraseVec)
	}
	return 0.0
}

func cosineSim(a, b []float32) float64 {
	var dot, normA, normB float64
	for i := range a {
		fa := float64(a[i])
		fb := float64(b[i])
		dot += fa * fb
		normA += fa * fa
		normB += fb * fb
	}
	if normA <= 0 || normB <= 0 {
		return 0
	}
	sim := dot / (math.Sqrt(normA) * math.Sqrt(normB))
	if sim < 0 {
		return 0
	}
	if sim > 1 {
		return 1
	}
	return sim
}

// NormalizeQuery 对问句做空白折叠、ASCII 小写及末尾标点清理，保证精确匹配不受标点差异影响。
func NormalizeQuery(s string) string {
	collapsed := strings.Join(strings.Fields(strings.TrimSpace(s)), " ")
	trimmed := strings.TrimRightFunc(collapsed, func(r rune) bool {
		return unicode.IsPunct(r) || unicode.IsSpace(r)
	})
	return strings.ToLower(trimmed)
}

// ValidateInput 对 FAQ 创建与更新载荷执行边界校验与去重清理。
func ValidateInput(in Input) (Input, error) {
	q := strings.TrimSpace(in.Question)
	if n := utf8.RuneCountInString(q); n == 0 || n > maxQuestionRunes {
		return Input{}, apperr.WithDetails("VALIDATION_ERROR", "标准问需要 1 到 500 个字符", map[string]any{"field": "question"})
	}
	a := strings.TrimSpace(in.Answer)
	if n := utf8.RuneCountInString(a); n == 0 || n > maxAnswerRunes {
		return Input{}, apperr.WithDetails("VALIDATION_ERROR", "标准答案需要 1 到 4000 个字符", map[string]any{"field": "answer"})
	}
	sim, err := cleanVariants(in.Similar, "similar")
	if err != nil {
		return Input{}, err
	}
	neg, err := cleanVariants(in.Negative, "negative")
	if err != nil {
		return Input{}, err
	}
	return Input{
		Question: q,
		Answer:   a,
		Similar:  sim,
		Negative: neg,
	}, nil
}

func cleanVariants(raw []string, field string) ([]string, error) {
	out := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, item := range raw {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		if utf8.RuneCountInString(trimmed) > maxQuestionRunes {
			return nil, apperr.WithDetails("VALIDATION_ERROR", "问法条目不能超过 500 个字符", map[string]any{"field": field})
		}
		key := NormalizeQuery(trimmed)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, trimmed)
		if len(out) > maxVariantItems {
			return nil, apperr.WithDetails("VALIDATION_ERROR", "问法条目数量不能超过 30 条", map[string]any{"field": field})
		}
	}
	return out, nil
}
