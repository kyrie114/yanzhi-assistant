package preference_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/preference"
)

func openPrefPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStorePreferencesLifecycle(t *testing.T) {
	pool := openPrefPG(t)
	ctx := context.Background()
	store := preference.NewPGStore(pool)

	owner := uuid.NewString()
	other := uuid.NewString()
	t.Cleanup(func() {
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'pref-owner', 'x', 'user', now()),
		       ($3::uuid, $4, 'pref-other', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}

	p1, err := store.Propose(ctx, owner, preference.KindLanguage, "英文", "以后用英文回答")
	if err != nil || p1.Status != preference.StatusPending {
		t.Fatalf("Propose p1: %+v err=%v", p1, err)
	}
	p1Dup, err := store.Propose(ctx, owner, preference.KindLanguage, "英文", "repeat")
	if err != nil || p1Dup.ID != p1.ID {
		t.Fatalf("expected deduplicated propose id=%q, got %+v err=%v", p1.ID, p1Dup, err)
	}

	if conf, err := store.ListConfirmed(ctx, owner); err != nil || len(conf) != 0 {
		t.Fatalf("pending preference must not be listed in ListConfirmed, got %+v err=%v", conf, err)
	}
	if _, err := store.Confirm(ctx, other, p1.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("other Confirm got err=%v, want ErrNotFound", err)
	}

	c1, err := store.Confirm(ctx, owner, p1.ID)
	if err != nil || c1.Status != preference.StatusConfirmed || c1.ConfirmedAt == nil {
		t.Fatalf("owner Confirm p1: %+v err=%v", c1, err)
	}
	conf1, err := store.ListConfirmed(ctx, owner)
	if err != nil || len(conf1) != 1 || conf1[0].Value != "英文" {
		t.Fatalf("ListConfirmed after p1 confirm: %+v err=%v", conf1, err)
	}

	// Second language preference replaces previous confirmed language preference on confirm
	p2, err := store.Propose(ctx, owner, preference.KindLanguage, "简体中文", "用中文回答")
	if err != nil {
		t.Fatalf("Propose p2: %v", err)
	}
	if _, err := store.Confirm(ctx, owner, p2.ID); err != nil {
		t.Fatalf("Confirm p2: %v", err)
	}
	conf2, err := store.ListConfirmed(ctx, owner)
	if err != nil || len(conf2) != 1 || conf2[0].Value != "简体中文" {
		t.Fatalf("expected confirmed language replaced with 简体中文, got %+v err=%v", conf2, err)
	}

	if err := store.Delete(ctx, other, p2.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("other Delete got err=%v, want ErrNotFound", err)
	}
	if err := store.Delete(ctx, owner, p2.ID); err != nil {
		t.Fatalf("owner Delete: %v", err)
	}
	if confAfter, err := store.ListConfirmed(ctx, owner); err != nil || len(confAfter) != 0 {
		t.Fatalf("expected empty ListConfirmed after delete, got %+v err=%v", confAfter, err)
	}
}
