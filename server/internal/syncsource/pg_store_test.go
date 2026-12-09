package syncsource_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/syncsource"
)

func openSyncPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreSyncSourcesAndItems(t *testing.T) {
	pool := openSyncPG(t)
	ctx := context.Background()
	store := syncsource.NewPGStore(pool)

	owner := uuid.NewString()
	other := uuid.NewString()
	kbID := uuid.NewString()
	t.Cleanup(func() {
		bg := context.Background()
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'sync-owner', 'x', 'user', now()),
		       ($3::uuid, $4, 'sync-other', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'sync-pg-kb', now(), now())`, kbID, owner); err != nil {
		t.Fatal(err)
	}

	src, err := store.CreateSource(ctx, owner, kbID, syncsource.KindRSS, "https://example.org/rss.xml", "PG订阅")
	if err != nil {
		t.Fatalf("CreateSource: %v", err)
	}
	listOwner, err := store.ListSources(ctx, owner, kbID)
	if err != nil || len(listOwner) != 1 || listOwner[0].ID != src.ID {
		t.Fatalf("ListSources owner: %+v err=%v", listOwner, err)
	}
	listOther, err := store.ListSources(ctx, other, kbID)
	if err != nil || len(listOther) != 0 {
		t.Fatalf("ListSources other expected empty: %+v err=%v", listOther, err)
	}
	if _, err := store.GetSource(ctx, other, src.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("other GetSource got err=%v, want ErrNotFound", err)
	}

	seenBefore, err := store.HasItem(ctx, src.ID, "https://example.org/p1")
	if err != nil || seenBefore {
		t.Fatalf("HasItem before expected false, got %v err=%v", seenBefore, err)
	}
	if err := store.RecordItem(ctx, src.ID, "https://example.org/p1", ""); err != nil {
		t.Fatalf("RecordItem: %v", err)
	}
	if err := store.RecordItem(ctx, src.ID, "https://example.org/p1", ""); err != nil {
		t.Fatalf("idempotent RecordItem: %v", err)
	}
	seenAfter, err := store.HasItem(ctx, src.ID, "https://example.org/p1")
	if err != nil || !seenAfter {
		t.Fatalf("HasItem after expected true, got %v err=%v", seenAfter, err)
	}

	day1 := "2026-06-05"
	updated, err := store.MarkResult(ctx, src.ID, syncsource.StatusOK, nil, time.Now().UTC(), &day1)
	if err != nil || updated.Status != syncsource.StatusOK {
		t.Fatalf("MarkResult ok: %+v err=%v", updated, err)
	}
	dueSameDay, err := store.ListDueSources(ctx, "2026-06-05")
	if err != nil {
		t.Fatalf("ListDueSources same day: %v", err)
	}
	for _, d := range dueSameDay {
		if d.ID == src.ID {
			t.Fatalf("source already synced on 2026-06-05 must not be due on same day")
		}
	}
	dueNextDay, err := store.ListDueSources(ctx, "2026-06-06")
	if err != nil {
		t.Fatalf("ListDueSources next day: %v", err)
	}
	foundNextDay := false
	for _, d := range dueNextDay {
		if d.ID == src.ID {
			foundNextDay = true
			break
		}
	}
	if !foundNextDay {
		t.Fatalf("expected source due on 2026-06-06")
	}

	if err := store.DeleteSource(ctx, other, src.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("other DeleteSource got err=%v, want ErrNotFound", err)
	}
	if err := store.DeleteSource(ctx, owner, src.ID); err != nil {
		t.Fatalf("owner DeleteSource: %v", err)
	}
	if _, err := store.GetSource(ctx, owner, src.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("GetSource after delete got err=%v, want ErrNotFound", err)
	}
}
