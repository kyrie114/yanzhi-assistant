package chunks

import (
	"context"
	"strings"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/textutil"
)

const maxChunkRunes = 10000

// ChunkItem 表示按段落分页返回或修订后返回的切块摘要，不包含向量列。
type ChunkItem struct {
	ID             string `json:"id"`
	Text           string `json:"text"`
	PageStart      int    `json:"page_start"`
	Kind           string `json:"kind"`
	VersionNo      int    `json:"version_no"`
	ParagraphIndex int    `json:"paragraph_index"`
}

// Revision 表示切块修订前保留的一条历史版本文本。
type Revision struct {
	ID        string `json:"id"`
	VersionNo int    `json:"version_no"`
	Text      string `json:"text"`
	CreatedAt string `json:"created_at"`
}

// ChunkSnapshot 携带切块当前文本与物理页码用于空更新短路与修订前置校验。
type ChunkSnapshot struct {
	Item ChunkItem
}

// UpdateRequest 描述一次切块修订请求。
type UpdateRequest struct {
	Owner     string
	DocID     string
	ChunkID   string
	Text      string
	RequestID string
}

// ApplyRevisionInput 保存已完成向量与词频准备后的持久化修订输入。
type ApplyRevisionInput struct {
	Owner      string
	DocID      string
	ChunkID    string
	NewText    string
	Embedding  []float32
	Generation int64
	RequestID  string
}

// Store 定义切块查询、修订持久化（含索引/缓存/图谱联动）及修订历史读取契约。
type Store interface {
	List(ctx context.Context, owner, docID string, page, size int) ([]ChunkItem, int, error)
	GetForUpdate(ctx context.Context, owner, docID, chunkID string) (ChunkSnapshot, error)
	ApplyRevision(ctx context.Context, in ApplyRevisionInput) (ChunkItem, error)
	ListRevisions(ctx context.Context, owner, docID, chunkID string) ([]Revision, error)
}

// Service 实现 FR-18 切块列表、安全校验、重算向量/倒排与图谱/译文失效联动。
type Service struct {
	store  Store
	models provider.Gateway
}

// NewService 构造切块管理与修订服务。
func NewService(store Store, models provider.Gateway) *Service {
	return &Service{store: store, models: models}
}

// List 按段落序号分页返回所有者文档的切块。
func (s *Service) List(ctx context.Context, owner, docID string, page, size int) ([]ChunkItem, int, error) {
	return s.store.List(ctx, owner, docID, page, size)
}

// ListRevisions 返回指定切块的旧版本修订记录（按版本号倒序）。
func (s *Service) ListRevisions(ctx context.Context, owner, docID, chunkID string) ([]Revision, error) {
	return s.store.ListRevisions(ctx, owner, docID, chunkID)
}

// Update 校验新文本长度与所有权后重新生成切块向量，再原子写入修订记录并触发联动失效与图谱重抽。
func (s *Service) Update(ctx context.Context, req UpdateRequest) (ChunkItem, error) {
	trimmed := strings.TrimSpace(req.Text)
	if trimmed == "" || textutil.RuneCount(trimmed) > maxChunkRunes {
		return ChunkItem{}, apperr.WithDetails(
			"VALIDATION_ERROR",
			"切块正文需要 1 到 10000 个字符",
			map[string]any{"field": "text"},
		)
	}

	snap, err := s.store.GetForUpdate(ctx, req.Owner, req.DocID, req.ChunkID)
	if err != nil {
		return ChunkItem{}, err
	}
	if trimmed == snap.Item.Text {
		return snap.Item, nil
	}

	var vec []float32
	var gen int64
	if s.models != nil {
		gen, err = s.models.ActiveGeneration(ctx)
		if err != nil {
			return ChunkItem{}, err
		}
		vecs, err := s.models.Embed(ctx, provider.CallMeta{
			RequestID: req.RequestID,
			UserID:    req.Owner,
			Kind:      "embedding",
		}, []string{trimmed})
		if err != nil {
			return ChunkItem{}, err
		}
		if len(vecs) != 1 || len(vecs[0]) == 0 {
			return ChunkItem{}, apperr.ErrModelDown
		}
		vec = vecs[0]
	}

	return s.store.ApplyRevision(ctx, ApplyRevisionInput{
		Owner:      req.Owner,
		DocID:      req.DocID,
		ChunkID:    req.ChunkID,
		NewText:    trimmed,
		Embedding:  vec,
		Generation: gen,
		RequestID:  req.RequestID,
	})
}
