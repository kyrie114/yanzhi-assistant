package emailauth

import (
	"context"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
)

// MemoryStore implements Store for in-memory mode and unit tests.
type MemoryStore struct {
	mu     sync.Mutex
	byHash map[string]*TokenRecord
}

func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		byHash: make(map[string]*TokenRecord),
	}
}

func (s *MemoryStore) SaveToken(_ context.Context, rec TokenRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := rec
	s.byHash[rec.TokenHash] = &cp
	return nil
}

func (s *MemoryStore) ConsumeToken(_ context.Context, tokenHash, purpose string, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.byHash[tokenHash]
	if !ok || rec.Purpose != purpose || rec.UsedAt != nil || !now.Before(rec.ExpiresAt) {
		return "", apperr.WithDetails("VALIDATION_ERROR", invalidTokenMessage(purpose), map[string]any{"field": "token"})
	}
	ts := now.UTC()
	rec.UsedAt = &ts
	return rec.UserID, nil
}
