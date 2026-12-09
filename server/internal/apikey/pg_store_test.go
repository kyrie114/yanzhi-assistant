package apikey_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apikey"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

func openAPIKeyPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreAPIKeyLifecycle(t *testing.T) {
	pool := openAPIKeyPG(t)
	ctx := context.Background()
	store := apikey.NewPGStore(pool)

	owner := uuid.NewString()
	other := uuid.NewString()
	t.Cleanup(func() {
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'ak-owner', 'x', 'user', now()),
		       ($3::uuid, $4, 'ak-other', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}

	raw, prefix, hashHex, err := apikey.GenerateKey()
	if err != nil {
		t.Fatalf("GenerateKey: %v", err)
	}
	rec, err := store.Create(ctx, owner, "PG 外部检索", prefix, hashHex)
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if rec.Status != apikey.StatusActive {
		t.Fatalf("expected active status, got %q", rec.Status)
	}

	listOwner, err := store.List(ctx, owner)
	if err != nil || len(listOwner) != 1 || listOwner[0].ID != rec.ID {
		t.Fatalf("List owner got %+v err=%v", listOwner, err)
	}
	listOther, err := store.List(ctx, other)
	if err != nil || len(listOther) != 0 {
		t.Fatalf("List other expected empty, got %+v err=%v", listOther, err)
	}

	resolvedOwner, resolvedID, ok, err := store.ResolveActiveByHash(ctx, apikey.HashKey(raw))
	if err != nil || !ok || resolvedOwner != owner || resolvedID != rec.ID {
		t.Fatalf("ResolveActiveByHash: owner=%q id=%q ok=%v err=%v", resolvedOwner, resolvedID, ok, err)
	}

	listAfterUse, err := store.List(ctx, owner)
	if err != nil || len(listAfterUse) != 1 || listAfterUse[0].LastUsedAt == nil {
		t.Fatalf("expected LastUsedAt updated after resolve, got %+v err=%v", listAfterUse, err)
	}

	if _, err := store.Revoke(ctx, other, rec.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("other Revoke got err=%v, want ErrNotFound", err)
	}

	revoked, err := store.Revoke(ctx, owner, rec.ID)
	if err != nil || revoked.Status != apikey.StatusRevoked || revoked.RevokedAt == nil {
		t.Fatalf("owner Revoke: rec=%+v err=%v", revoked, err)
	}
	if _, err := store.Revoke(ctx, owner, rec.ID); err != nil {
		t.Fatalf("idempotent Revoke: %v", err)
	}

	_, _, okAfterRevoke, err := store.ResolveActiveByHash(ctx, apikey.HashKey(raw))
	if err != nil || okAfterRevoke {
		t.Fatalf("expected revoked key not to resolve active, ok=%v err=%v", okAfterRevoke, err)
	}
}
