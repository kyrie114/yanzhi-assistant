package wiki_test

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
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/wiki"
)

func openWikiPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreWikiLifecycleVersionConflictAndRestore(t *testing.T) {
	pool := openWikiPG(t)
	ctx := context.Background()

	ownerA := uuid.New()
	ownerB := uuid.New()
	kbID := uuid.New()
	docID := uuid.New()
	parentID := uuid.New()
	chunkID := uuid.New()

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1 OR id = $2`, ownerA, ownerB)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, email_verified_at, created_at)
		VALUES
			($1, $3, 'Wiki A', 'hash', 'user', now(), now()),
			($2, $4, 'Wiki B', 'hash', 'user', now(), now())`,
		ownerA, ownerB,
		"wiki-a-"+ownerA.String()+"@example.edu.cn",
		"wiki-b-"+ownerB.String()+"@example.edu.cn",
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1, $2, 'Wiki PG KB', now(), now())`, kbID, ownerA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, sha256, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'pdf', 'PG Paper', 'sha-wiki-pg-1', 'ready', now(), now())`, docID, ownerA, kbID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO parent_chunks (id, document_id, position, page_start, text) VALUES ($1, $2, 1, 1, 'Parent')`, parentID, docID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO chunks (id, document_id, parent_id, kind, page_start, paragraph_index, text, version_no, char_count, term_count, embedding_generation, created_at, updated_at)
		VALUES ($1, $2, $3, 'text', 1, 1, 'PG chunk text', 1, 13, 3, 1, now(), now())`, chunkID, docID, parentID)
	if err != nil {
		t.Fatal(err)
	}

	svc := wiki.NewService(wiki.NewPGStore(pool), provider.NewMemoryGateway())
	gen, err := svc.StartGeneration(ctx, ownerA.String(), kbID.String())
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()
	finished, err := svc.GetGeneration(ctx, ownerA.String(), kbID.String(), gen.ID)
	if err != nil || finished.Status != wiki.GenSucceeded {
		t.Fatalf("unexpected generation: %+v err=%v", finished, err)
	}

	pages, err := svc.ListPages(ctx, ownerA.String(), kbID.String())
	if err != nil || len(pages) != 1 {
		t.Fatalf("ListPages = %+v err=%v", pages, err)
	}
	detail, err := svc.GetPage(ctx, ownerA.String(), pages[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	edited, err := svc.UpdatePage(ctx, ownerA.String(), detail.ID, wiki.UpdatePageInput{
		Title:         detail.Title,
		Body:          "PG 手工修订 [c1]",
		BaseVersionID: detail.CurrentVersionID,
		Sources:       []wiki.SourceInput{{ChunkID: chunkID.String()}},
	})
	if err != nil || edited.VersionNo != 2 {
		t.Fatalf("UpdatePage = %+v err=%v", edited, err)
	}
	restored, err := svc.RestoreVersion(ctx, ownerA.String(), detail.ID, detail.CurrentVersionID)
	if err != nil || restored.VersionNo != 3 {
		t.Fatalf("RestoreVersion = %+v err=%v", restored, err)
	}
	if _, err := svc.GetPage(ctx, ownerB.String(), detail.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ownerB, got %v", err)
	}
}
