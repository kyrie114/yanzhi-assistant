package apikey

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

// PGStore 基于 PostgreSQL 实现外部检索密钥持久化。
type PGStore struct {
	Pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{Pool: pool}
}

func (s *PGStore) Create(ctx context.Context, ownerID, name, prefix, keyHash string) (KeyRecord, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	if !okOwner {
		return KeyRecord{}, apperr.ErrNotFound
	}
	id := db.NewID()
	now := time.Now().UTC()
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO retrieval_api_keys (id, owner_id, name, key_prefix, key_hash, created_at)
		VALUES ($1, $2, $3, $4, $5, $6)`,
		db.MustUUID(id), ownerUUID, name, prefix, keyHash, now)
	if err != nil {
		return KeyRecord{}, err
	}
	return formatRecord(storedKey{
		ID:        id,
		OwnerID:   ownerID,
		Name:      name,
		Prefix:    prefix,
		CreatedAt: now,
	}), nil
}

func (s *PGStore) List(ctx context.Context, ownerID string) ([]KeyRecord, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	if !okOwner {
		return []KeyRecord{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, name, key_prefix, created_at, last_used_at, revoked_at
		FROM retrieval_api_keys
		WHERE owner_id = $1
		ORDER BY created_at DESC, id DESC`, ownerUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []KeyRecord{}
	for rows.Next() {
		rec, err := scanStoredKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, formatRecord(rec))
	}
	return out, rows.Err()
}

func (s *PGStore) Revoke(ctx context.Context, ownerID, keyID string) (KeyRecord, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	keyUUID, okKey := db.UUID(keyID)
	if !okOwner || !okKey {
		return KeyRecord{}, apperr.ErrNotFound
	}
	row := s.Pool.QueryRow(ctx, `
		UPDATE retrieval_api_keys
		SET revoked_at = COALESCE(revoked_at, now())
		WHERE id = $1 AND owner_id = $2
		RETURNING id::text, name, key_prefix, created_at, last_used_at, revoked_at`,
		keyUUID, ownerUUID)
	rec, err := scanStoredKey(row)
	if errors.Is(err, pgx.ErrNoRows) {
		return KeyRecord{}, apperr.ErrNotFound
	}
	if err != nil {
		return KeyRecord{}, err
	}
	return formatRecord(rec), nil
}

func (s *PGStore) ResolveActiveByHash(ctx context.Context, keyHash string) (string, string, bool, error) {
	var ownerID, keyID string
	err := s.Pool.QueryRow(ctx, `
		UPDATE retrieval_api_keys
		SET last_used_at = now()
		WHERE key_hash = $1 AND revoked_at IS NULL
		RETURNING owner_id::text, id::text`, keyHash).Scan(&ownerID, &keyID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return ownerID, keyID, true, nil
}

func scanStoredKey(row pgx.Row) (storedKey, error) {
	var rec storedKey
	var lastUsed, revoked pgtype.Timestamptz
	if err := row.Scan(&rec.ID, &rec.Name, &rec.Prefix, &rec.CreatedAt, &lastUsed, &revoked); err != nil {
		return storedKey{}, err
	}
	if lastUsed.Valid {
		t := lastUsed.Time
		rec.LastUsedAt = &t
	}
	if revoked.Valid {
		t := revoked.Time
		rec.RevokedAt = &t
	}
	return rec, nil
}
