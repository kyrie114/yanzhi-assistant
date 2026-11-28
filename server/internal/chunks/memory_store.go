package chunks

import (
	"context"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/reading"
)

// MemoryStore 基于 knowledge/graph/reading 内存存储实现 FR-18 切块列表、修订与联动失效。
type MemoryStore struct {
	kb      *knowledge.MemoryStore
	graph   *graph.MemoryStore
	reading *reading.MemoryStore
}

// NewMemoryStore 创建内存切块存储。
func NewMemoryStore(kb *knowledge.MemoryStore, g *graph.MemoryStore, r *reading.MemoryStore) *MemoryStore {
	return &MemoryStore{kb: kb, graph: g, reading: r}
}

func fromMemoryChunk(it knowledge.MemoryChunkItem) ChunkItem {
	return ChunkItem{
		ID:             it.ID,
		Text:           it.Text,
		PageStart:      it.PageStart,
		Kind:           it.Kind,
		VersionNo:      it.VersionNo,
		ParagraphIndex: it.ParagraphIndex,
	}
}

func (m *MemoryStore) List(_ context.Context, owner, docID string, page, size int) ([]ChunkItem, int, error) {
	if m.kb == nil {
		return nil, 0, apperr.ErrNotFound
	}
	raw, total, err := m.kb.ListChunks(owner, docID, page, size)
	if err != nil {
		return nil, 0, err
	}
	out := make([]ChunkItem, len(raw))
	for i, it := range raw {
		out[i] = fromMemoryChunk(it)
	}
	return out, total, nil
}

func (m *MemoryStore) GetForUpdate(_ context.Context, owner, docID, chunkID string) (ChunkSnapshot, error) {
	if m.kb == nil {
		return ChunkSnapshot{}, apperr.ErrNotFound
	}
	it, err := m.kb.ChunkForRevision(owner, docID, chunkID)
	if err != nil {
		return ChunkSnapshot{}, err
	}
	return ChunkSnapshot{Item: fromMemoryChunk(it)}, nil
}

func (m *MemoryStore) ApplyRevision(_ context.Context, in ApplyRevisionInput) (ChunkItem, error) {
	if m.kb == nil {
		return ChunkItem{}, apperr.ErrNotFound
	}
	updated, changed, err := m.kb.ReviseChunk(in.Owner, in.DocID, in.ChunkID, in.NewText, in.Embedding, in.Generation)
	if err != nil {
		return ChunkItem{}, err
	}
	if changed {
		if m.graph != nil {
			m.graph.SuspendChunkRelations(in.Owner, in.ChunkID)
		}
		if m.reading != nil {
			m.reading.InvalidatePage(in.Owner, in.DocID, updated.PageStart)
		}
	}
	return fromMemoryChunk(updated), nil
}

func (m *MemoryStore) ListRevisions(_ context.Context, owner, docID, chunkID string) ([]Revision, error) {
	if m.kb == nil {
		return nil, apperr.ErrNotFound
	}
	raw, err := m.kb.ListChunkRevisions(owner, docID, chunkID)
	if err != nil {
		return nil, err
	}
	out := make([]Revision, len(raw))
	for i, r := range raw {
		out[i] = Revision{
			ID:        r.ID,
			VersionNo: r.VersionNo,
			Text:      r.Text,
			CreatedAt: r.CreatedAt,
		}
	}
	return out, nil
}
