package syncsource

import (
	"context"
	"sort"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// MemoryStore 为单测与 `--in-memory` 模式提供并发安全的来源同步内存存储。
type MemoryStore struct {
	mu      sync.RWMutex
	sources map[string]*storedSource
	items   map[string]map[string]recordedItem
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		sources: make(map[string]*storedSource),
		items:   make(map[string]map[string]recordedItem),
	}
}

func cloneStored(rec *storedSource) storedSource {
	cp := *rec
	if rec.LastError != nil {
		v := *rec.LastError
		cp.LastError = &v
	}
	if rec.LastSyncedAt != nil {
		v := *rec.LastSyncedAt
		cp.LastSyncedAt = &v
	}
	if rec.LastSyncedDay != nil {
		v := *rec.LastSyncedDay
		cp.LastSyncedDay = &v
	}
	return cp
}

func (s *MemoryStore) CreateSource(_ context.Context, ownerID, kbID, kind, rawURL, title string) (Source, error) {
	now := time.Now().UTC()
	rec := &storedSource{
		ID:        db.NewID(),
		OwnerID:   ownerID,
		KBID:      kbID,
		Kind:      kind,
		URL:       rawURL,
		Title:     title,
		Status:    StatusIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.mu.Lock()
	s.sources[rec.ID] = rec
	s.items[rec.ID] = make(map[string]recordedItem)
	out := formatSource(*rec)
	s.mu.Unlock()
	return out, nil
}

func (s *MemoryStore) ListSources(_ context.Context, ownerID, kbID string) ([]Source, error) {
	s.mu.RLock()
	var list []storedSource
	for _, rec := range s.sources {
		if rec.OwnerID == ownerID && rec.KBID == kbID {
			list = append(list, cloneStored(rec))
		}
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID > list[j].ID
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	out := make([]Source, 0, len(list))
	for _, rec := range list {
		out = append(out, formatSource(rec))
	}
	return out, nil
}

func (s *MemoryStore) GetSource(_ context.Context, ownerID, sourceID string) (storedSource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rec, ok := s.sources[sourceID]
	if !ok || rec.OwnerID != ownerID {
		return storedSource{}, apperr.ErrNotFound
	}
	return cloneStored(rec), nil
}

func (s *MemoryStore) DeleteSource(_ context.Context, ownerID, sourceID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.sources[sourceID]
	if !ok || rec.OwnerID != ownerID {
		return apperr.ErrNotFound
	}
	delete(s.sources, sourceID)
	delete(s.items, sourceID)
	return nil
}

func (s *MemoryStore) HasItem(_ context.Context, sourceID, itemKey string) (bool, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	byKey, ok := s.items[sourceID]
	if !ok {
		return false, nil
	}
	_, exists := byKey[itemKey]
	return exists, nil
}

func (s *MemoryStore) RecordItem(_ context.Context, sourceID, itemKey, docID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	byKey, ok := s.items[sourceID]
	if !ok {
		byKey = make(map[string]recordedItem)
		s.items[sourceID] = byKey
	}
	byKey[itemKey] = recordedItem{
		SourceID:   sourceID,
		ItemKey:    itemKey,
		DocumentID: docID,
	}
	return nil
}

func (s *MemoryStore) MarkResult(_ context.Context, sourceID, status string, lastError *string, syncedAt time.Time, syncedDay *string) (Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.sources[sourceID]
	if !ok {
		return Source{}, apperr.ErrNotFound
	}
	rec.Status = status
	if lastError != nil {
		msg := *lastError
		rec.LastError = &msg
	} else {
		rec.LastError = nil
	}
	ts := syncedAt.UTC()
	rec.LastSyncedAt = &ts
	if syncedDay != nil {
		d := *syncedDay
		rec.LastSyncedDay = &d
	}
	rec.UpdatedAt = ts
	return formatSource(*rec), nil
}

func (s *MemoryStore) ListDueSources(_ context.Context, todayDay string) ([]storedSource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var due []storedSource
	for _, rec := range s.sources {
		if rec.Status == StatusOK && rec.LastSyncedDay != nil && *rec.LastSyncedDay == todayDay {
			continue
		}
		due = append(due, cloneStored(rec))
	}
	return due, nil
}
