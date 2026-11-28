package chunks_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/chunks"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/reading"
	"yanzhi/server/internal/retrieval"
)

func openChunksPG(t *testing.T) *pgxpool.Pool {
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

type mockGateway struct {
	gen  int64
	vecs [][]float32
	err  error
}

func (m *mockGateway) RequireModel(context.Context, string) (provider.Remote, error) {
	return provider.Remote{Kind: "embedding", Model: "bge-m3", Dimension: 1024}, nil
}
func (m *mockGateway) ActiveGeneration(context.Context) (int64, error) { return m.gen, nil }
func (m *mockGateway) Embed(context.Context, provider.CallMeta, []string) ([][]float32, error) {
	return m.vecs, m.err
}
func (m *mockGateway) Rerank(context.Context, provider.CallMeta, string, []string) ([]int, string) {
	return nil, ""
}
func (m *mockGateway) Complete(context.Context, provider.CallMeta, string, string) (string, error) {
	return "", nil
}
func (m *mockGateway) Stream(context.Context, provider.CallMeta, string, string, func(string) error) error {
	return nil
}

func vec1024(hot int, v float32) []float32 {
	out := make([]float32, 1024)
	out[hot] = v
	return out
}

func TestPGStoreRevisionReindexSuspendAndTranslationInvalidation(t *testing.T) {
	pool := openChunksPG(t)
	ctx := context.Background()

	owner := uuid.NewString()
	other := uuid.NewString()
	kbID := uuid.NewString()
	docID := uuid.NewString()
	parentID := uuid.NewString()
	c1 := uuid.NewString()
	c2 := uuid.NewString()
	ePaper := uuid.NewString()
	eMethod := uuid.NewString()
	relID := uuid.NewString()

	t.Cleanup(func() {
		bg := context.Background()
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(bg, `DELETE FROM jobs WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM kg_relations WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM kg_entities WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'chk-a', 'x', 'user', now()),
		       ($3::uuid, $4, 'chk-b', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, graph_enabled, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, 'chk-kb', true, now(), now())`, kbID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, status, graph_status, page_count, has_physical_pages, embedding_generation, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'pdf', 'ChunkPGDoc', 'ready', 'ready', 4, true, 1, now(), now())`,
		docID, owner, kbID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO parent_chunks (id, document_id, position, page_start, text)
		VALUES ($1::uuid, $2::uuid, 1, 2, 'parent p2')`, parentID, docID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO chunks (id, document_id, parent_id, kind, page_start, paragraph_index, overlap_prefix, text, version_no, char_count, term_count, embedding, embedding_generation, created_at, updated_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, 'text', 2, 1, 10, 'OLD-CHUNK-PG sentence', 1, 21, 3, $4::vector, 1, now(), now()),
		       ($5::uuid, $2::uuid, $3::uuid, 'text', 3, 2, 0, 'Support neighbor evidence sentence', 1, 34, 4, $6::vector, 1, now(), now())`,
		c1, docID, parentID, "["+strings.Trim(strings.Join(strings.Fields("1"+strings.Repeat(" 0", 1023)), ","), "")+"]",
		c2, "["+strings.Trim(strings.Join(strings.Fields("0 0 1"+strings.Repeat(" 0", 1021)), ","), "")+"]"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO chunk_postings (chunk_id, term, field, tf) VALUES ($1::uuid, 'oldchunkpg', 'text', 1)`, c1); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO term_stats (owner_id, term, df) VALUES ($1::uuid, 'oldchunkpg', 1) ON CONFLICT DO NOTHING`, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO kg_entities (id, owner_id, type, name, merge_key, document_id, created_at)
		VALUES ($1::uuid, $2::uuid, 'paper', 'ChunkPGDoc', $3, $4::uuid, now()),
		       ($5::uuid, $2::uuid, 'method', 'SparseLoRA', 'method:sparselora', NULL, now())`,
		ePaper, owner, "paper:"+docID, docID, eMethod); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO kg_relations (id, owner_id, type, source_id, target_id, suspended, created_at)
		VALUES ($1::uuid, $2::uuid, 'proposes', $3::uuid, $4::uuid, false, now())`,
		relID, owner, ePaper, eMethod); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO kg_evidence (id, relation_id, document_id, chunk_id, chunk_version, page_start, sentence, created_at)
		VALUES ($1::uuid, $2::uuid, $3::uuid, $4::uuid, 1, 2, 'OLD-CHUNK-PG sentence', now()),
		       ($5::uuid, $2::uuid, $3::uuid, $6::uuid, 1, 3, 'Support neighbor evidence sentence', now())`,
		uuid.NewString(), relID, docID, c1, uuid.NewString(), c2); err != nil {
		t.Fatal(err)
	}

	readStore := reading.NewPGStore(pool)
	if err := readStore.SaveTranslation(ctx, owner, docID, 2, "stale-hash", "旧的第2页译文"); err != nil {
		t.Fatal(err)
	}

	gw := &mockGateway{gen: 1, vecs: [][]float32{vec1024(1, 1)}}
	svc := chunks.NewService(chunks.NewPGStore(pool), gw)

	// List pagination & non-owner isolation
	if _, _, err := svc.List(ctx, other, docID, 1, 20); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner PG list, got %v", err)
	}
	listed, total, err := svc.List(ctx, owner, docID, 1, 1)
	if err != nil || total != 2 || len(listed) != 1 || listed[0].ID != c1 {
		t.Fatalf("unexpected PG page 1 chunks: items=%+v total=%d err=%v", listed, total, err)
	}
	listed2, _, err := svc.List(ctx, owner, docID, 2, 1)
	if err != nil || len(listed2) != 1 || listed2[0].ID != c2 {
		t.Fatalf("unexpected PG page 2 chunks: items=%+v err=%v", listed2, err)
	}

	// AC-19-02: non-owner receives 404
	if _, err := svc.Update(ctx, chunks.UpdateRequest{Owner: other, DocID: docID, ChunkID: c1, Text: "HACK"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other user, got %v", err)
	}
	if _, err := svc.ListRevisions(ctx, other, docID, c1); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner PG revisions, got %v", err)
	}

	// Owner updates chunk c1 -> NEW-CHUNK-PG
	updated, err := svc.Update(ctx, chunks.UpdateRequest{
		Owner: owner, DocID: docID, ChunkID: c1, Text: "NEW-CHUNK-PG updated content", RequestID: uuid.NewString(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.VersionNo != 2 || updated.PageStart != 2 || updated.Text != "NEW-CHUNK-PG updated content" {
		t.Fatalf("unexpected PG updated chunk: %+v", updated)
	}

	// Verify chunk_revisions has v1 old text
	revs, err := svc.ListRevisions(ctx, owner, docID, c1)
	if err != nil || len(revs) != 1 || revs[0].VersionNo != 1 || revs[0].Text != "OLD-CHUNK-PG sentence" {
		t.Fatalf("unexpected PG revisions: %+v err=%v", revs, err)
	}

	// Verify overlap_prefix cleared & old posting removed & page_translations deleted
	var overlap int
	var transCount int
	var suspended bool
	var graphStatus string
	var jobCount int
	if err := pool.QueryRow(ctx, `SELECT overlap_prefix FROM chunks WHERE id = $1::uuid`, c1).Scan(&overlap); err != nil || overlap != 0 {
		t.Fatalf("expected overlap_prefix=0, got %d err=%v", overlap, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM page_translations WHERE document_id = $1::uuid AND page_no = 2`, docID).Scan(&transCount); err != nil || transCount != 0 {
		t.Fatalf("expected page_translations deleted, count=%d err=%v", transCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT suspended FROM kg_relations WHERE id = $1::uuid`, relID).Scan(&suspended); err != nil || !suspended {
		t.Fatalf("expected relation suspended=true, got %v err=%v", suspended, err)
	}
	if err := pool.QueryRow(ctx, `SELECT graph_status FROM documents WHERE id = $1::uuid`, docID).Scan(&graphStatus); err != nil || graphStatus != "pending" {
		t.Fatalf("expected document graph_status=pending, got %q err=%v", graphStatus, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE target_id = $1::uuid AND kind = 'graph_extract' AND status = 'pending'`, docID).Scan(&jobCount); err != nil || jobCount != 1 {
		t.Fatalf("expected queued graph_extract job, count=%d err=%v", jobCount, err)
	}

	// Verify PG retrieval finds NEW-CHUNK-PG and not OLD-CHUNK-PG
	kbSvc := knowledge.Service{Pool: pool}
	scope, err := kbSvc.ResolveScope(ctx, owner, knowledge.ScopeInput{Type: "documents", DocumentIDs: []string{docID}})
	if err != nil {
		t.Fatal(err)
	}
	graphSvc := graph.Service{Pool: pool}
	supps, err := graphSvc.Supplement(ctx, scope, []string{c1}, 1, 10)
	if err != nil || len(supps) != 0 {
		t.Fatalf("expected suspended PG relation not to supplement, got %v err=%v", supps, err)
	}
	engine := retrieval.NewEngine(retrieval.NewPGCorpus(pool), gw, retrieval.DefaultSearchConfig())
	resNew, err := engine.Search(ctx, "q-new", scope, "NEW-CHUNK-PG")
	if err != nil || len(resNew.Hits) == 0 || resNew.Hits[0].ChunkID != c1 {
		t.Fatalf("expected PG retrieval hit for c1, got %+v err=%v", resNew.Hits, err)
	}
	var oldPostings int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM chunk_postings WHERE chunk_id = $1::uuid AND term = 'oldchunkpg'`, c1).Scan(&oldPostings); err != nil || oldPostings != 0 {
		t.Fatalf("expected old term posting deleted, count=%d err=%v", oldPostings, err)
	}
}
