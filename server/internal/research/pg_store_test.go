package research_test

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
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/research"
	"yanzhi/server/internal/retrieval"
)

func openResearchPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreResearchLifecycleObserveAndIsolation(t *testing.T) {
	pool := openResearchPG(t)
	ctx := context.Background()

	ownerA := uuid.New()
	ownerB := uuid.New()
	kbID := uuid.New()
	docID := uuid.New()
	parentID := uuid.New()
	chunkID := uuid.New()

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM research_tasks WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1 OR id = $2`, ownerA, ownerB)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, email_verified_at, created_at)
		VALUES
			($1, $3, 'Research A', 'hash', 'user', now(), now()),
			($2, $4, 'Research B', 'hash', 'user', now(), now())`,
		ownerA, ownerB,
		"res-a-"+ownerA.String()+"@example.edu.cn",
		"res-b-"+ownerB.String()+"@example.edu.cn",
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1, $2, 'Research PG KB', now(), now())`, kbID, ownerA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, sha256, status, created_at, updated_at)
		VALUES ($1, $2, $3, 'pdf', 'PG Research Doc', 'sha-res-pg-1', 'ready', now(), now())`, docID, ownerA, kbID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `INSERT INTO parent_chunks (id, document_id, position, page_start, text) VALUES ($1, $2, 1, 3, 'PG Research Parent')`, parentID, docID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO chunks (id, document_id, parent_id, kind, page_start, paragraph_index, text, version_no, char_count, term_count, embedding_generation, created_at, updated_at)
		VALUES ($1, $2, $3, 'text', 3, 1, 'PG Research uses AdamW optimizer on ImageNet.', 1, 44, 7, 1, now(), now())`, chunkID, docID, parentID)
	if err != nil {
		t.Fatal(err)
	}

	gw := provider.NewMemoryGateway()
	var n int
	gw.CompleteFn = func(_ context.Context, _, user string) (string, error) {
		if strings.Contains(user, "决定下一步动作") {
			n++
			if n == 1 {
				return `{"action":"read_chunks","document_id":"` + docID.String() + `"}`, nil
			}
			return `{"action":"answer"}`, nil
		}
		return "实验采用 AdamW 优化器 [[c1]]。", nil
	}

	ret := retrieval.NewEngine(retrieval.NewPGCorpus(pool), gw, retrieval.DefaultSearchConfig())
	kbSvc := knowledge.Service{Pool: pool}
	svc := research.NewService(
		ctx,
		research.NewPGStore(pool),
		kbSvc,
		gw,
		ret,
		research.WithDocTool(research.PGDocTool{Pool: pool}),
	)

	task, err := svc.StartTask(ctx, ownerA.String(), uuid.NewString(), research.StartInput{
		Question: "使用了什么优化器",
		Scope:    knowledge.ScopeInput{Type: "kb", KBID: kbID.String()},
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Wait()

	done, err := svc.GetTask(ctx, ownerA.String(), task.ID)
	if err != nil || done.Status != research.StatusCompleted || len(done.Citations) != 1 || len(done.Steps) != 2 {
		t.Fatalf("unexpected PG research task: %+v err=%v", done, err)
	}
	if _, err := svc.GetTask(ctx, ownerB.String(), task.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ownerB GetTask, got %v", err)
	}

	// 验证 observe.QueryLogs(type=research) 可从 research_steps 读取脱敏步骤元数据（FR-23 联动）
	obsSvc := observe.NewService(observe.NewPGStore(pool))
	resLogs, err := obsSvc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeResearch, UserID: ownerA.String()})
	if err != nil || resLogs.Total != 2 {
		t.Fatalf("expected 2 research log entries, got %+v err=%v", resLogs, err)
	}
}
