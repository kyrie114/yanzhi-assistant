package citation_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/citation"
	"yanzhi/server/internal/platform/db"
)

func openCitationPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreLoadRecordsOrderAndIsolation(t *testing.T) {
	pool := openCitationPG(t)
	ctx := context.Background()

	owner := uuid.NewString()
	other := uuid.NewString()
	kbID := uuid.NewString()
	d1 := uuid.NewString()
	d2 := uuid.NewString()

	t.Cleanup(func() {
		bg := context.Background()
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'cit-a', 'x', 'user', now()),
		       ($3::uuid, $4, 'cit-b', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'cit-kb', now(), now())`, kbID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, authors, year, venue, volume, issue, pages, doi, extra_meta, status, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'pdf', 'First Doc', '["Zhang, San"]', 2025, 'JCRD', '10', '2', '1-10', '10.1000/1', '{"entry_type":"journal"}'::jsonb, 'ready', now(), now()),
		       ($4::uuid, $2::uuid, $3::uuid, 'pdf', 'Missing Year', '["Li, Si"]', NULL, 'JCRD', NULL, NULL, NULL, NULL, '{}'::jsonb, 'ready', now(), now())`,
		d1, owner, kbID, d2); err != nil {
		t.Fatal(err)
	}

	svc := citation.NewService(citation.NewPGStore(pool))
	if _, err := svc.Export(ctx, citation.ExportRequest{Owner: other, DocumentIDs: []string{d1}, Style: "bibtex"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner PG export, got %v", err)
	}
	res, err := svc.Export(ctx, citation.ExportRequest{Owner: owner, DocumentIDs: []string{d2, d1}, Style: "bibtex"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 1 || res.Missing[0].DocumentID != d2 || res.Content == "" {
		t.Fatalf("unexpected PG citation export: %+v", res)
	}
}
