package emailauth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// PGStore persists email verification and reset tokens in PostgreSQL email_tokens.
type PGStore struct {
	Pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{Pool: pool}
}

func (s *PGStore) SaveToken(ctx context.Context, rec TokenRecord) error {
	id, okID := db.UUID(rec.ID)
	uid, okUser := db.UUID(rec.UserID)
	if !okID || !okUser {
		return apperr.WithDetails("VALIDATION_ERROR", "无效的用户或令牌标识", map[string]any{"field": "token"})
	}
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO email_tokens (id, user_id, purpose, token_hash, expires_at)
		VALUES ($1, $2, $3, $4, $5)`,
		id, uid, rec.Purpose, rec.TokenHash, rec.ExpiresAt.UTC())
	return err
}

func (s *PGStore) ConsumeToken(ctx context.Context, tokenHash, purpose string, now time.Time) (string, error) {
	var userID string
	err := s.Pool.QueryRow(ctx, `
		UPDATE email_tokens
		SET used_at = $3
		WHERE token_hash = $1
		  AND purpose = $2
		  AND used_at IS NULL
		  AND expires_at > $3
		RETURNING user_id::text`,
		tokenHash, purpose, now.UTC()).Scan(&userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.WithDetails("VALIDATION_ERROR", invalidTokenMessage(purpose), map[string]any{"field": "token"})
	}
	if err != nil {
		return "", err
	}
	return userID, nil
}
