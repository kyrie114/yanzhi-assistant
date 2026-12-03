package emailauth_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/emailauth"
	"yanzhi/server/internal/platform/db"
)

func openEmailAuthPG(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL is required")
	}
	ctx := context.Background()
	migrations := os.Getenv("MIGRATIONS_DIR")
	if migrations == "" {
		migrations = filepath.Join("..", "..", "migrations")
	}
	if err := db.Migrate(ctx, url, migrations); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestPGStoreTokenLifecycle(t *testing.T) {
	pool := openEmailAuthPG(t)
	ctx := context.Background()
	store := emailauth.NewPGStore(pool)

	userID := uuid.NewString()
	t.Cleanup(func() {
		bg := context.Background()
		uid, _ := db.UUID(userID)
		_, _ = pool.Exec(bg, `DELETE FROM email_tokens WHERE user_id = $1`, uid)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, uid)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'email-pg', 'x', 'user', now())`,
		userID, userID+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}

	now := time.Now().UTC()
	hash1 := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	if err := store.SaveToken(ctx, emailauth.TokenRecord{
		ID:        uuid.NewString(),
		UserID:    userID,
		Purpose:   emailauth.PurposeVerify,
		TokenHash: hash1,
		ExpiresAt: now.Add(24 * time.Hour),
	}); err != nil {
		t.Fatalf("SaveToken verify: %v", err)
	}

	// Wrong purpose must fail without consuming.
	if _, err := store.ConsumeToken(ctx, hash1, emailauth.PurposeReset, now); apperr.As(err) == nil {
		t.Fatal("expected wrong purpose failure")
	}

	// Valid purpose succeeds once and fails on reuse.
	gotUID, err := store.ConsumeToken(ctx, hash1, emailauth.PurposeVerify, now)
	if err != nil || gotUID != userID {
		t.Fatalf("ConsumeToken got %q err=%v", gotUID, err)
	}
	if _, err := store.ConsumeToken(ctx, hash1, emailauth.PurposeVerify, now); err == nil {
		t.Fatal("reusing consumed token must fail")
	}

	// Expired token must fail.
	hash2 := "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if err := store.SaveToken(ctx, emailauth.TokenRecord{
		ID:        uuid.NewString(),
		UserID:    userID,
		Purpose:   emailauth.PurposeReset,
		TokenHash: hash2,
		ExpiresAt: now.Add(-time.Minute),
	}); err != nil {
		t.Fatalf("SaveToken expired: %v", err)
	}
	if _, err := store.ConsumeToken(ctx, hash2, emailauth.PurposeReset, now); err == nil {
		t.Fatal("expired reset token must fail")
	}
}
