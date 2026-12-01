package notes_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/notes"
	"yanzhi/server/internal/platform/db"
)

func openNotesPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreNotesLifecycleAndIDOR(t *testing.T) {
	pool := openNotesPG(t)
	ctx := context.Background()

	ownerA := uuid.New()
	ownerB := uuid.New()
	kbID := uuid.New()
	docID := uuid.New()
	parentID := uuid.New()
	c1 := uuid.New()
	c2 := uuid.New()

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1 OR id = $2`, ownerA, ownerB)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, email_verified_at, created_at)
		VALUES
			($1, $3, 'User A', 'hash', 'user', now(), now()),
			($2, $4, 'User B', 'hash', 'user', now(), now())`,
		ownerA, ownerB,
		"notes-a-"+ownerA.String()+"@example.edu.cn",
		"notes-b-"+ownerB.String()+"@example.edu.cn",
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1, $2, 'Notes KB', now(), now())`, kbID, ownerA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, sha256, size_bytes, status, has_physical_pages, page_count, created_at, updated_at)
		VALUES ($1, $2, $3, 'pdf', 'PG Notes Paper', $4, 256, 'ready', true, 5, now(), now())`,
		docID, ownerA, kbID, "sha-"+docID.String(),
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO parent_chunks (id, document_id, position, page_start, text)
		VALUES ($1, $2, 1, 2, 'Parent chunk text')`,
		parentID, docID,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO chunks (id, document_id, parent_id, kind, page_start, paragraph_index, text, overlap_prefix, version_no, char_count, term_count, embedding_generation, created_at, updated_at)
		VALUES
			($1, $3, $4, 'text', 2, 1, 'Chunk 1 defines problem.', 0, 1, 24, 4, 1, now(), now()),
			($2, $3, $4, 'text', 4, 2, 'Chunk 2 describes method and setup.', 0, 1, 35, 6, 1, now(), now())`,
		c1, c2, docID, parentID,
	)
	if err != nil {
		t.Fatal(err)
	}

	gw := &stubGateway{
		outputs: []string{
			`{"sections":[
				{"key":"research_problem","title":"研究问题","content":"第一版问题。","citations":["c1"]},
				{"key":"method","title":"方法","content":"第一版方法。","citations":["c2"]},
				{"key":"experiment_setup","title":"实验设置","content":"第一版设置。","citations":["c2"]},
				{"key":"main_conclusions","title":"主要结论","content":"第一版结论。","citations":["c2"]},
				{"key":"limitations","title":"局限性","content":"第一版局限。","citations":["c2"]}
			]}`,
			`{"sections":[
				{"key":"research_problem","title":"研究问题","content":"第二版问题。","citations":["c1"]},
				{"key":"method","title":"方法","content":"第二版方法。","citations":["c2"]},
				{"key":"experiment_setup","title":"实验设置","content":"第二版设置。","citations":["c2"]},
				{"key":"main_conclusions","title":"主要结论","content":"第二版结论。","citations":["c2"]},
				{"key":"limitations","title":"局限性","content":"第二版局限。","citations":["c2"]}
			]}`,
		},
	}

	store := notes.NewPGStore(pool)
	svc := notes.NewService(store, gw)

	if n, err := svc.GetNote(ctx, ownerA.String(), docID.String()); err != nil || n != nil {
		t.Fatalf("expected nil before first save, got n=%+v err=%v", n, err)
	}

	d1, err := svc.GenerateDraft(ctx, ownerA.String(), docID.String(), "pg-req-1")
	if err != nil {
		t.Fatal(err)
	}
	s1, err := svc.SaveNote(ctx, ownerA.String(), docID.String(), d1.Sections)
	if err != nil || s1.VersionNo != 1 {
		t.Fatalf("SaveNote v1 failed: s1=%+v err=%v", s1, err)
	}

	d2, err := svc.GenerateDraft(ctx, ownerA.String(), docID.String(), "pg-req-2")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := svc.SaveNote(ctx, ownerA.String(), docID.String(), d2.Sections)
	if err != nil || s2.VersionNo != 2 || s2.ID != s1.ID {
		t.Fatalf("SaveNote v2 failed: s2=%+v err=%v", s2, err)
	}

	vers, err := svc.ListVersions(ctx, ownerA.String(), s2.ID)
	if err != nil || len(vers) != 2 || vers[0].VersionNo != 2 || vers[1].VersionNo != 1 {
		t.Fatalf("ListVersions mismatch: %+v err=%v", vers, err)
	}

	if _, err := svc.ListVersions(ctx, ownerB.String(), s2.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ownerB ListVersions, got %v", err)
	}
}
