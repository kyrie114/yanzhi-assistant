package observe_test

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
	"yanzhi/server/internal/jobs"
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/applog"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/provider"
)

func openObservePG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreObserveLogsAndIngestProgress(t *testing.T) {
	pool := openObservePG(t)
	ctx := context.Background()

	ownerA := uuid.New()
	ownerB := uuid.New()
	kbID := uuid.New()
	docID := uuid.New()
	reqID := uuid.New()

	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM request_logs WHERE user_id = $1 OR user_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM model_call_logs WHERE user_id = $1 OR user_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM jobs WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1 OR owner_id = $2`, ownerA, ownerB)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1 OR id = $2`, ownerA, ownerB)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, email_verified_at, created_at)
		VALUES
			($1, $3, 'Obs A', 'hash', 'user', now(), now()),
			($2, $4, 'Obs B', 'hash', 'user', now(), now())`,
		ownerA, ownerB,
		"obs-a-"+ownerA.String()+"@example.edu.cn",
		"obs-b-"+ownerB.String()+"@example.edu.cn",
	)
	if err != nil {
		t.Fatal(err)
	}

	_, err = pool.Exec(ctx, `
		INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at)
		VALUES ($1, $2, 'Obs KB', now(), now())`, kbID, ownerA)
	if err != nil {
		t.Fatal(err)
	}
	_, err = pool.Exec(ctx, `
		INSERT INTO documents (id, owner_id, kb_id, source_type, title, sha256, status, manual_retry_count, created_at, updated_at)
		VALUES ($1, $2, $3, 'pdf', 'Obs Doc', 'sha-obs-1', 'parsing', 1, now(), now())`, docID, ownerA, kbID)
	if err != nil {
		t.Fatal(err)
	}

	sink := applog.PGRequestLogSink{Pool: pool}
	sink.RecordRequest(ctx, applog.RequestLogEntry{
		RequestID: reqID.String(),
		UserID:    ownerA.String(),
		Method:    "GET",
		Path:      "/api/v1/kbs",
		Status:    200,
		ElapsedMS: 11,
		CreatedAt: time.Now().UTC(),
	})

	provider.RecordModelCall(ctx, pool, nil, provider.CallMeta{
		RequestID:  reqID.String(),
		UserID:     ownerA.String(),
		Kind:       "chat",
		Model:      "gpt-4o",
		ElapsedMS:  35,
		Usage:      provider.Usage{Prompt: 12, Completion: 8},
		Status:     "ok",
		PromptHash: "hash123",
	})

	if err := jobs.Enqueue(ctx, pool, "ingest", ownerA.String(), docID.String(), reqID.String(), 5, 1); err != nil {
		t.Fatal(err)
	}
	job, err := jobs.Claim(ctx, pool, []string{"ingest"})
	if err != nil || job == nil {
		t.Fatalf("Claim job failed: job=%v err=%v", job, err)
	}
	_ = jobs.Stage(ctx, pool, job.ID, "fetch", "succeeded")
	_ = jobs.Stage(ctx, pool, job.ID, "parse", "running")

	svc := observe.NewService(observe.NewPGStore(pool))

	reqPage, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeRequest, UserID: ownerA.String()})
	if err != nil || reqPage.Total < 1 || reqPage.PageSize != 50 {
		t.Fatalf("unexpected reqPage: %+v err=%v", reqPage, err)
	}
	modPage, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeModel, UserID: ownerA.String()})
	if err != nil || modPage.Total < 1 {
		t.Fatalf("unexpected modPage: %+v err=%v", modPage, err)
	}
	ingPage, err := svc.QueryLogs(ctx, "admin", observe.LogQuery{Type: observe.TypeIngest, UserID: ownerA.String()})
	if err != nil || ingPage.Total < 1 {
		t.Fatalf("unexpected ingPage: %+v err=%v", ingPage, err)
	}

	prog, err := svc.GetIngestProgress(ctx, ownerA.String(), docID.String())
	if err != nil || prog.Attempt != 1 || prog.ManualRetryCount != 1 || prog.Stages[0].Status != "succeeded" || prog.Stages[1].Status != "running" {
		t.Fatalf("unexpected prog: %+v err=%v", prog, err)
	}
	if _, err := svc.GetIngestProgress(ctx, ownerB.String(), docID.String()); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for ownerB, got %v", err)
	}
}
