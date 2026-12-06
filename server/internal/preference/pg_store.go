package preference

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

// PGStore 基于 PostgreSQL 实现用户使用偏好持久化。
type PGStore struct {
	Pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{Pool: pool}
}

func (s *PGStore) Propose(ctx context.Context, ownerID, kind, value, sourceText string) (Preference, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	if !okOwner {
		return Preference{}, apperr.ErrNotFound
	}
	var existing storedPreference
	row := s.Pool.QueryRow(ctx, `
		SELECT id::text, owner_id::text, kind, value, status, source_text, created_at, confirmed_at, updated_at
		FROM user_preferences
		WHERE owner_id = $1 AND kind = $2 AND lower(value) = lower($3)
		ORDER BY updated_at DESC
		LIMIT 1`, ownerUUID, kind, value)
	if rec, err := scanStoredPref(row); err == nil {
		return formatPreference(rec), nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Preference{}, err
	}
	_ = existing

	id := db.NewID()
	now := time.Now().UTC()
	var srcArg any
	if sourceText != "" {
		srcArg = sourceText
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO user_preferences (id, owner_id, kind, value, status, source_text, created_at, updated_at)
		VALUES ($1, $2, $3, $4, 'pending', $5, $6, $6)`,
		db.MustUUID(id), ownerUUID, kind, value, srcArg, now)
	if err != nil {
		return Preference{}, err
	}
	var srcPtr *string
	if sourceText != "" {
		v := sourceText
		srcPtr = &v
	}
	return formatPreference(storedPreference{
		ID:         id,
		OwnerID:    ownerID,
		Kind:       kind,
		Value:      value,
		Status:     StatusPending,
		SourceText: srcPtr,
		CreatedAt:  now,
		UpdatedAt:  now,
	}), nil
}

func (s *PGStore) List(ctx context.Context, ownerID string) ([]Preference, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	if !okOwner {
		return []Preference{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, owner_id::text, kind, value, status, source_text, created_at, confirmed_at, updated_at
		FROM user_preferences
		WHERE owner_id = $1
		ORDER BY updated_at DESC, id DESC`, ownerUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Preference{}
	for rows.Next() {
		rec, err := scanStoredPref(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, formatPreference(rec))
	}
	return out, rows.Err()
}

func (s *PGStore) Confirm(ctx context.Context, ownerID, id string) (Preference, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	prefUUID, okPref := db.UUID(id)
	if !okOwner || !okPref {
		return Preference{}, apperr.ErrNotFound
	}
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return Preference{}, err
	}
	defer tx.Rollback(ctx)

	var kind string
	err = tx.QueryRow(ctx, `SELECT kind FROM user_preferences WHERE id = $1 AND owner_id = $2 FOR UPDATE`, prefUUID, ownerUUID).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Preference{}, apperr.ErrNotFound
	}
	if err != nil {
		return Preference{}, err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM user_preferences
		WHERE owner_id = $1 AND kind = $2 AND status = 'confirmed' AND id <> $3`,
		ownerUUID, kind, prefUUID); err != nil {
		return Preference{}, err
	}
	row := tx.QueryRow(ctx, `
		UPDATE user_preferences
		SET status = 'confirmed',
		    confirmed_at = now(),
		    updated_at = now()
		WHERE id = $1 AND owner_id = $2
		RETURNING id::text, owner_id::text, kind, value, status, source_text, created_at, confirmed_at, updated_at`,
		prefUUID, ownerUUID)
	rec, err := scanStoredPref(row)
	if err != nil {
		return Preference{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Preference{}, err
	}
	return formatPreference(rec), nil
}

func (s *PGStore) Delete(ctx context.Context, ownerID, id string) error {
	ownerUUID, okOwner := db.UUID(ownerID)
	prefUUID, okPref := db.UUID(id)
	if !okOwner || !okPref {
		return apperr.ErrNotFound
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM user_preferences WHERE id = $1 AND owner_id = $2`, prefUUID, ownerUUID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *PGStore) ListConfirmed(ctx context.Context, ownerID string) ([]Preference, error) {
	ownerUUID, okOwner := db.UUID(ownerID)
	if !okOwner {
		return []Preference{}, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, owner_id::text, kind, value, status, source_text, created_at, confirmed_at, updated_at
		FROM user_preferences
		WHERE owner_id = $1 AND status = 'confirmed'
		ORDER BY kind ASC`, ownerUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Preference{}
	for rows.Next() {
		rec, err := scanStoredPref(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, formatPreference(rec))
	}
	return out, rows.Err()
}

func scanStoredPref(row pgx.Row) (storedPreference, error) {
	var rec storedPreference
	var sourceText pgtype.Text
	var confirmedAt pgtype.Timestamptz
	if err := row.Scan(
		&rec.ID,
		&rec.OwnerID,
		&rec.Kind,
		&rec.Value,
		&rec.Status,
		&sourceText,
		&rec.CreatedAt,
		&confirmedAt,
		&rec.UpdatedAt,
	); err != nil {
		return storedPreference{}, err
	}
	if sourceText.Valid {
		v := sourceText.String
		rec.SourceText = &v
	}
	if confirmedAt.Valid {
		t := confirmedAt.Time
		rec.ConfirmedAt = &t
	}
	return rec, nil
}
