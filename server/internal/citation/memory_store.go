package citation

import (
	"context"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
)

// MemoryStore 基于 knowledge.MemoryStore 实现单机内存引用导出读取。
type MemoryStore struct {
	kb *knowledge.MemoryStore
}

// NewMemoryStore 创建内存引用导出存储。
func NewMemoryStore(kb *knowledge.MemoryStore) *MemoryStore {
	return &MemoryStore{kb: kb}
}

func (m *MemoryStore) LoadRecords(_ context.Context, owner string, docIDs []string) ([]Record, error) {
	if m.kb == nil {
		return nil, apperr.ErrNotFound
	}
	snaps, err := m.kb.CitationDocs(owner, docIDs)
	if err != nil {
		return nil, err
	}
	out := make([]Record, len(snaps))
	for i, s := range snaps {
		out[i] = Record{
			DocumentID: s.ID,
			Title:      s.Title,
			Authors:    s.Authors,
			Year:       s.Year,
			Venue:      s.Venue,
			Volume:     s.Volume,
			Issue:      s.Issue,
			Pages:      s.Pages,
			DOI:        s.DOI,
			ExtraMeta:  s.ExtraMeta,
		}
	}
	return out, nil
}
