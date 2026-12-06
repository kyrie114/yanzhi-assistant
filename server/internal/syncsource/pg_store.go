package syncsource

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL 实现来源同步存储。
type PGStore struct {
	Pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{Pool: pool}
}

func (s *PGStore) CreateSource(ctx context.Context, ownerID, kbID, kind, rawURL, title string) (Source, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return Source{}, apperr.ErrNotFound
	}
	id := db.NewID()
	now := time.Now().UTC()
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO sync_sources (id, owner_id, kb_id, kind, url, title, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, 'idle', $7, $7)`,
		db.MustUUID(id), ownerUUID, kbUUID, kind, rawURL, title, now)
	if err != nil {
		return Source{}, err
	}
	return formatSource(storedSource{
		ID:        id,
		OwnerID:   ownerID,
		KBID:      kbID,
		Kind:      kind,
		URL:       rawURL,
		Title:     title,
		Status:    StatusIdle,
		CreatedAt: now,
		UpdatedAt: now,
	}), nil
}

func (s *PGStore) ListSources(ctx context.Context, ownerID, kbID string) ([]Source, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return []Source{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, owner_id::text, kb_id::text, kind, url, title, status,
		       last_error, last_synced_at, last_synced_day, created_at, updated_at
		FROM sync_sources
		WHERE owner_id = $1 AND kb_id = $2
		ORDER BY created_at DESC, id DESC`, ownerUUID, kbUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Source{}
	for rows.Next() {
		rec, err := scanStoredSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, formatSource(rec))
	}
	return out, rows.Err()
}

func (s *PGStore) GetSource(ctx context.Context, ownerID, sourceID string) (storedSource, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	srcUUID, okSrc := db.UUID(sourceID)
	if !okOwner || !okSrc {
		return storedSource{}, apperr.ErrNotFound
	}
	row := s.Pool.QueryRow(ctx, `
		SELECT id::text, owner_id::text, kb_id::text, kind, url, title, status,
		       last_error, last_synced_at, last_synced_day, created_at, updated_at
		FROM sync_sources
		WHERE id = $1 AND owner_id = $2`, srcUUID, ownerUUID)
	rec, err := scanStoredSource(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return storedSource{}, apperr.ErrNotFound
	}
	return rec, err
}

func (s *PGStore) DeleteSource(ctx context.Context, ownerID, sourceID string) error {
	ownerUUID, okOwner := db.UUID(ownerID)
	srcUUID, okSrc := db.UUID(sourceID)
	if !okOwner || !okSrc {
		return apperr.ErrNotFound
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM sync_sources WHERE id = $1 AND owner_id = $2`, srcUUID, ownerUUID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *PGStore) HasItem(ctx context.Context, sourceID, itemKey string) (bool, error) {
	srcUUID, okSrc := db.UUID(sourceID)
	if !okSrc {
		return false, nil
	}
	var exists bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM sync_source_items WHERE source_id = $1 AND item_key = $2)`,
		srcUUID, itemKey).Scan(&exists)
	return exists, err
}

func (s *PGStore) RecordItem(ctx context.Context, sourceID, itemKey, docID string) error {
	srcUUID, okSrc := db.UUID(sourceID)
	if !okSrc {
		return apperr.ErrNotFound
	}
	var docArg any
	if docUUID, okDoc := db.UUID(docID); okDoc {
		docArg = docUUID
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO sync_source_items (source_id, item_key, document_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (source_id, item_key) DO NOTHING`, srcUUID, itemKey, docArg)
	return err
}

func (s *PGStore) MarkResult(ctx context.Context, sourceID, status string, lastError *string, syncedAt time.Time, syncedDay *string) (Source, error) {
	srcUUID, okSrc := db.UUID(sourceID)
	if !okSrc {
		return Source{}, apperr.ErrNotFound
	}
	row := s.Pool.QueryRow(ctx, `
		UPDATE sync_sources
		SET status = $2,
		    last_error = $3,
		    last_synced_at = $4,
		    last_synced_day = COALESCE($5, last_synced_day),
		    updated_at = $4
		WHERE id = $1
		RETURNING id::text, owner_id::text, kb_id::text, kind, url, title, status,
		          last_error, last_synced_at, last_synced_day, created_at, updated_at`,
		srcUUID, status, lastError, syncedAt.UTC(), syncedDay)
	rec, err := scanStoredSource(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return Source{}, apperr.ErrNotFound
	}
	if err != nil {
		return Source{}, err
	}
	return formatSource(rec), nil
}

func (s *PGStore) ListDueSources(ctx context.Context, todayDay string) ([]storedSource, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, owner_id::text, kb_id::text, kind, url, title, status,
		       last_error, last_synced_at, last_synced_day, created_at, updated_at
		FROM sync_sources
		WHERE NOT (status = 'ok' AND last_synced_day = $1)
		ORDER BY created_at`, todayDay)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []storedSource{}
	for rows.Next() {
		rec, err := scanStoredSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func scanStoredSource(row pgx.Row) (storedSource, error) {
	var rec storedSource
	var lastErr, lastDay pgtype.Text
	var lastAt pgtype.Timestamptz
	if err := row.Scan(
		&rec.ID,
		&rec.OwnerID,
		&rec.KBID,
		&rec.Kind,
		&rec.URL,
		&rec.Title,
		&rec.Status,
		&lastErr,
		&lastAt,
		&lastDay,
		&rec.CreatedAt,
		&rec.UpdatedAt,
	); err != nil {
		return storedSource{}, err
	}
	if lastErr.Valid {
		v := lastErr.String
		rec.LastError = &v
	}
	if lastAt.Valid {
		t := lastAt.Time
		rec.LastSyncedAt = &t
	}
	if lastDay.Valid {
		v := lastDay.String
		rec.LastSyncedDay = &v
	}
	return rec, nil
}
