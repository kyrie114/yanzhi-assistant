package apikey

import (
	"context"
	"sort"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// MemoryStore 为单测与 `--in-memory` 模式提供并发安全的外部检索密钥存储。
type MemoryStore struct {
	mu     sync.RWMutex
	byID   map[string]*storedKey
	byHash map[string]*storedKey
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byID:   make(map[string]*storedKey),
		byHash: make(map[string]*storedKey),
	}
}

func (s *MemoryStore) Create(_ context.Context, ownerID, name, prefix, keyHash string) (KeyRecord, error) {
	now := time.Now().UTC()
	rec := &storedKey{
		ID:        db.NewID(),
		OwnerID:   ownerID,
		Name:      name,
		Prefix:    prefix,
		Hash:      keyHash,
		CreatedAt: now,
	}
	s.mu.Lock()
	s.byID[rec.ID] = rec
	s.byHash[keyHash] = rec
	out := formatRecord(*rec)
	s.mu.Unlock()
	return out, nil
}

func (s *MemoryStore) List(_ context.Context, ownerID string) ([]KeyRecord, error) {
	s.mu.RLock()
	var list []*storedKey
	for _, rec := range s.byID {
		if rec.OwnerID == ownerID {
			cp := *rec
			list = append(list, &cp)
		}
	}
	s.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].CreatedAt.Equal(list[j].CreatedAt) {
			return list[i].ID > list[j].ID
		}
		return list[i].CreatedAt.After(list[j].CreatedAt)
	})
	out := make([]KeyRecord, 0, len(list))
	for _, rec := range list {
		out = append(out, formatRecord(*rec))
	}
	return out, nil
}

func (s *MemoryStore) Revoke(_ context.Context, ownerID, keyID string) (KeyRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byID[keyID]
	if !ok || rec.OwnerID != ownerID {
		return KeyRecord{}, apperr.ErrNotFound
	}
	if rec.RevokedAt == nil {
		now := time.Now().UTC()
		rec.RevokedAt = &now
	}
	return formatRecord(*rec), nil
}

func (s *MemoryStore) ResolveActiveByHash(_ context.Context, keyHash string) (string, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[keyHash]
	if !ok || rec.RevokedAt != nil {
		return "", "", false, nil
	}
	now := time.Now().UTC()
	rec.LastUsedAt = &now
	return rec.OwnerID, rec.ID, true, nil
}
