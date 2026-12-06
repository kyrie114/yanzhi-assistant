package preference

import (
	"context"
	"sort"
	"strings"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// MemoryStore 为单测与 `--in-memory` 模式提供并发安全的用户偏好存储。
type MemoryStore struct {
	mu    sync.RWMutex
	items map[string]*storedPreference
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		items: make(map[string]*storedPreference),
	}
}

func clonePref(rec *storedPreference) storedPreference {
	cp := *rec
	if rec.SourceText != nil {
		v := *rec.SourceText
		cp.SourceText = &v
	}
	if rec.ConfirmedAt != nil {
		v := *rec.ConfirmedAt
		cp.ConfirmedAt = &v
	}
	return cp
}

func (s *MemoryStore) Propose(_ context.Context, ownerID, kind, value, sourceText string) (Preference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, existing := range s.items {
		if existing.OwnerID == ownerID && existing.Kind == kind && strings.EqualFold(existing.Value, value) {
			return formatPreference(*existing), nil
		}
	}
	now := time.Now().UTC()
	var srcPtr *string
	if sourceText != "" {
		v := sourceText
		srcPtr = &v
	}
	rec := &storedPreference{
		ID:         db.NewID(),
		OwnerID:    ownerID,
		Kind:       kind,
		Value:      value,
		Status:     StatusPending,
		SourceText: srcPtr,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	s.items[rec.ID] = rec
	return formatPreference(*rec), nil
}

func (s *MemoryStore) List(_ context.Context, ownerID string) ([]Preference, error) {
	s.mu.RLock()
	var list []storedPreference
	for _, rec := range s.items {
		if rec.OwnerID == ownerID {
			list = append(list, clonePref(rec))
		}
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].UpdatedAt.Equal(list[j].UpdatedAt) {
			return list[i].ID > list[j].ID
		}
		return list[i].UpdatedAt.After(list[j].UpdatedAt)
	})
	out := make([]Preference, 0, len(list))
	for _, rec := range list {
		out = append(out, formatPreference(rec))
	}
	return out, nil
}

func (s *MemoryStore) Confirm(_ context.Context, ownerID, id string) (Preference, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	target, ok := s.items[id]
	if !ok || target.OwnerID != ownerID {
		return Preference{}, apperr.ErrNotFound
	}
	now := time.Now().UTC()
	// 同类型只保留最新一条已确认偏好，避免互相冲突。
	for otherID, rec := range s.items {
		if otherID != id && rec.OwnerID == ownerID && rec.Kind == target.Kind && rec.Status == StatusConfirmed {
			delete(s.items, otherID)
		}
	}
	target.Status = StatusConfirmed
	target.ConfirmedAt = &now
	target.UpdatedAt = now
	return formatPreference(*target), nil
}

func (s *MemoryStore) Delete(_ context.Context, ownerID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.items[id]
	if !ok || rec.OwnerID != ownerID {
		return apperr.ErrNotFound
	}
	delete(s.items, id)
	return nil
}

func (s *MemoryStore) ListConfirmed(_ context.Context, ownerID string) ([]Preference, error) {
	s.mu.RLock()
	var list []storedPreference
	for _, rec := range s.items {
		if rec.OwnerID == ownerID && rec.Status == StatusConfirmed {
			list = append(list, clonePref(rec))
		}
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		return list[i].Kind < list[j].Kind
	})
	out := make([]Preference, 0, len(list))
	for _, rec := range list {
		out = append(out, formatPreference(rec))
	}
	return out, nil
}
