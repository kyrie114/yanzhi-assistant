package faq_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/faq"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/provider"
)

func openFAQPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreFAQLifecycleAndMatch(t *testing.T) {
	pool := openFAQPG(t)
	ctx := context.Background()

	ownerA := uuid.New()
	ownerB := uuid.New()
	kbID := uuid.New()

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1 OR id = $2`, ownerA, ownerB)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, email_verified_at, created_at)
		VALUES
			($1, $3, 'User A', 'hash', 'user', now(), now()),
			($2, $4, 'User B', 'hash', 'user', now(), now())`,
		ownerA, ownerB,
		"faq-a-"+ownerA.String()+"@example.edu.cn",
		"faq-b-"+ownerB.String()+"@example.edu.cn",
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1, $2, 'FAQ PG KB', now(), now())`, kbID, ownerA)
	if err != nil {
		t.Fatal(err)
	}

	gw := provider.NewMemoryGateway()
	svc := faq.NewService(faq.NewPGStore(pool), gw)

	created, err := svc.Create(ctx, ownerA.String(), kbID.String(), faq.Input{
		Question: "服务器地址",
		Answer:   "10.0.0.8",
		Similar:  []string{"实验室机器在哪"},
		Negative: []string{"服务器论文用了什么数据集"},
	})
	if err != nil {
		t.Fatal(err)
	}

	list, err := svc.ListByKB(ctx, ownerA.String(), kbID.String())
	if err != nil || len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("ListByKB = %+v, err=%v", list, err)
	}
	if _, err := svc.ListByKB(ctx, ownerB.String(), kbID.String()); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ownerB ListByKB, got %v", err)
	}

	scope := knowledge.EmptyScope(ownerA.String(), knowledge.ScopeInput{Type: "kb", KBID: kbID.String()})
	ans, ok, err := svc.Match(ctx, scope, "实验室机器在哪")
	if err != nil || !ok || ans != "10.0.0.8" {
		t.Fatalf("PG Match similar failed: ans=%q ok=%v err=%v", ans, ok, err)
	}
	_, ok, err = svc.Match(ctx, scope, "服务器论文用了什么数据集")
	if err != nil || ok {
		t.Fatalf("PG Match negative should not hit: ok=%v err=%v", ok, err)
	}

	if err := svc.Delete(ctx, ownerA.String(), created.ID); err != nil {
		t.Fatal(err)
	}
	_, ok, err = svc.Match(ctx, scope, "服务器地址")
	if err != nil || ok {
		t.Fatalf("PG Match after delete should not hit: ok=%v err=%v", ok, err)
	}
}
