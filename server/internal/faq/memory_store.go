package faq

import (
	"context"
	"slices"
	"sort"
	"sync"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
)

// MemoryStore 基于 knowledge.MemoryStore 与内存索引实现 FAQ 存储。
type MemoryStore struct {
	kb    *knowledge.MemoryStore
	clock clock.Clock
	mu    sync.RWMutex
	faqs  map[string]Record
}

// NewMemoryStore 创建内存 FAQ 存储。
func NewMemoryStore(kb *knowledge.MemoryStore) *MemoryStore {
	return &MemoryStore{
		kb:    kb,
		clock: clock.System{},
		faqs:  make(map[string]Record),
	}
}

func (m *MemoryStore) ListByKB(_ context.Context, owner, kbID string) ([]Item, error) {
	if m.kb == nil || !m.kb.OwnsKB(owner, kbID) {
		return nil, apperr.ErrNotFound
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	var items []Item
	for _, rec := range m.faqs {
		if rec.OwnerID == owner && rec.KBID == kbID {
			items = append(items, cloneItem(rec.Item))
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].UpdatedAt != items[j].UpdatedAt {
			return items[i].UpdatedAt > items[j].UpdatedAt
		}
		return items[i].ID > items[j].ID
	})
	if items == nil {
		return []Item{}, nil
	}
	return items, nil
}

func (m *MemoryStore) Create(_ context.Context, owner, kbID string, rec Record) (Item, error) {
	if m.kb == nil || !m.kb.OwnsKB(owner, kbID) {
		return Item{}, apperr.ErrNotFound
	}
	now := clock.Format(m.clock.Now().UTC())
	id := uuid.NewString()
	rec.ID = id
	rec.KBID = kbID
	rec.OwnerID = owner
	rec.CreatedAt = now
	rec.UpdatedAt = now
	rec.QuestionEmbedding = slices.Clone(rec.QuestionEmbedding)
	rec.Variants = cloneVariants(rec.Variants)
	rec.Similar = nonEmptySlice(rec.Similar)
	rec.Negative = nonEmptySlice(rec.Negative)

	m.mu.Lock()
	m.faqs[id] = rec
	m.mu.Unlock()

	return cloneItem(rec.Item), nil
}

func (m *MemoryStore) Update(_ context.Context, owner, faqID string, rec Record) (Item, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.faqs[faqID]
	if !ok || existing.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, existing.KBID) {
		return Item{}, apperr.ErrNotFound
	}
	now := clock.Format(m.clock.Now().UTC())
	updated := Record{
		Item: Item{
			ID:        existing.ID,
			KBID:      existing.KBID,
			Question:  rec.Question,
			Answer:    rec.Answer,
			Similar:   nonEmptySlice(rec.Similar),
			Negative:  nonEmptySlice(rec.Negative),
			CreatedAt: existing.CreatedAt,
			UpdatedAt: now,
		},
		OwnerID:           owner,
		QuestionEmbedding: slices.Clone(rec.QuestionEmbedding),
		Generation:        rec.Generation,
		Variants:          cloneVariants(rec.Variants),
	}
	m.faqs[faqID] = updated
	return cloneItem(updated.Item), nil
}

func (m *MemoryStore) Delete(_ context.Context, owner, faqID string) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	existing, ok := m.faqs[faqID]
	if !ok || existing.OwnerID != owner {
		return apperr.ErrNotFound
	}
	delete(m.faqs, faqID)
	return nil
}

func (m *MemoryStore) MatchCandidates(_ context.Context, owner string, kbIDs []string) ([]Record, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var kbSet map[string]struct{}
	if kbIDs != nil {
		kbSet = make(map[string]struct{}, len(kbIDs))
		for _, id := range kbIDs {
			kbSet[id] = struct{}{}
		}
	}

	var out []Record
	for _, rec := range m.faqs {
		if rec.OwnerID != owner || m.kb == nil || !m.kb.OwnsKB(owner, rec.KBID) {
			continue
		}
		if kbSet != nil {
			if _, ok := kbSet[rec.KBID]; !ok {
				continue
			}
		}
		copyRec := Record{
			Item:              cloneItem(rec.Item),
			OwnerID:           rec.OwnerID,
			QuestionEmbedding: slices.Clone(rec.QuestionEmbedding),
			Generation:        rec.Generation,
			Variants:          cloneVariants(rec.Variants),
		}
		out = append(out, copyRec)
	}
	return out, nil
}

func (m *MemoryStore) KBIDsForDocs(_ context.Context, owner string, docIDs []string) ([]string, error) {
	if m.kb == nil {
		return nil, nil
	}
	return m.kb.DocKBIDs(owner, docIDs), nil
}

func cloneItem(it Item) Item {
	it.Similar = nonEmptySlice(it.Similar)
	it.Negative = nonEmptySlice(it.Negative)
	return it
}

func cloneVariants(in []VariantRecord) []VariantRecord {
	if len(in) == 0 {
		return nil
	}
	out := make([]VariantRecord, len(in))
	for i, v := range in {
		out[i] = VariantRecord{
			Kind:      v.Kind,
			Text:      v.Text,
			Embedding: slices.Clone(v.Embedding),
		}
	}
	return out
}

func nonEmptySlice(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	return slices.Clone(in)
}
