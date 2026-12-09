package qa_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/qa"
)

func openQAPG(t *testing.T) *pgxpool.Pool {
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

func TestPGStoreSessionTurnsAndCitations(t *testing.T) {
	pool := openQAPG(t)
	ctx := context.Background()
	store := qa.NewPGStore(pool)

	owner := uuid.NewString()
	other := uuid.NewString()
	kbID := uuid.NewString()
	docID := uuid.NewString()
	parentID := uuid.NewString()
	chunkID := uuid.NewString()

	t.Cleanup(func() {
		bg := context.Background()
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(bg, `DELETE FROM qa_sessions WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	_, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'qa-a', 'x', 'user', now()),
		       ($3::uuid, $4, 'qa-b', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'qa-kb', now(), now())`, kbID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO documents (id, owner_id, kb_id, source_type, title, status, created_at, updated_at) VALUES ($1::uuid, $2::uuid, $3::uuid, 'pdf', 'QADoc', 'ready', now(), now())`, docID, owner, kbID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO parent_chunks (id, document_id, position, page_start, text) VALUES ($1::uuid, $2::uuid, 0, 3, 'parent text')`, parentID, docID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO chunks (id, document_id, parent_id, kind, page_start, paragraph_index, overlap_prefix, text, version_no, char_count, term_count, embedding_generation, created_at, updated_at) VALUES ($1::uuid, $2::uuid, $3::uuid, 'paragraph', 3, 0, 0, 'chunk text', 1, 10, 2, 1, now(), now())`, chunkID, docID, parentID); err != nil {
		t.Fatal(err)
	}

	sess, err := store.CreateSession(ctx, owner, "")
	if err != nil || sess.Title != "新会话" {
		t.Fatalf("CreateSession: %+v %v", sess, err)
	}
	if _, err := store.CreateSession(ctx, owner, string(make([]rune, 81))); err == nil {
		t.Fatal("expected long title validation error")
	}
	list, total, err := store.ListSessions(ctx, owner, 1, 20)
	if err != nil || total != 1 || len(list) != 1 {
		t.Fatalf("ListSessions: len=%d total=%d err=%v", len(list), total, err)
	}
	title, err := store.EnsureSessionOwner(ctx, owner, sess.ID)
	if err != nil || title != "新会话" {
		t.Fatalf("EnsureSessionOwner: %q %v", title, err)
	}
	if _, err := store.EnsureSessionOwner(ctx, other, sess.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for other user, got %v", err)
	}

	turnID := uuid.NewString()
	err = store.SaveTurn(ctx, sess.Title, qa.PersistTurn{
		ID:            turnID,
		SessionID:     sess.ID,
		Question:      "What is LoRA?",
		Answer:        "Low-rank adaptation [c1]",
		AnswerKind:    "kb",
		Scope:         knowledge.ScopeInput{Type: "kb", KBID: kbID},
		CandidateIDs:  []string{chunkID},
		GraphExtraIDs: []string{},
		Citations: []qa.PersistCitation{{
			ChunkID:       chunkID,
			DocumentID:    docID,
			TitleSnapshot: "QADoc",
			PageStart:     3,
			Origin:        "kb",
			Label:         "QADoc, 第 3 页",
		}},
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("SaveTurn: %v", err)
	}

	if ok, err := store.TurnExists(ctx, owner, sess.ID, turnID); err != nil || !ok {
		t.Fatalf("TurnExists got %v %v", ok, err)
	}
	hist, err := store.RecentHistory(ctx, owner, sess.ID, 5)
	if err != nil || len(hist) != 1 || hist[0].Question != "What is LoRA?" {
		t.Fatalf("RecentHistory got %+v err=%v", hist, err)
	}

	detail, err := store.GetSession(ctx, owner, sess.ID)
	if err != nil || len(detail.Turns) != 1 || len(detail.Turns[0].Citations) != 1 || detail.Turns[0].Citations[0].Label != "QADoc, 第 3 页" {
		t.Fatalf("GetSession got %+v err=%v", detail, err)
	}

	// Web citation + KB citation round-trip (FR-15)
	webTurnID := uuid.NewString()
	err = store.SaveTurn(ctx, "新会话", qa.PersistTurn{
		ID:         webTurnID,
		SessionID:  sess.ID,
		Question:   "Compare with online guide",
		Answer:     "KB plus external guide",
		AnswerKind: "kb",
		WebSearch:  true,
		Scope:      knowledge.ScopeInput{Type: "kb", KBID: kbID},
		Citations: []qa.PersistCitation{
			{
				ChunkID:       chunkID,
				DocumentID:    docID,
				TitleSnapshot: "QADoc",
				PageStart:     3,
				Origin:        "kb",
				Label:         "QADoc, 第 3 页",
			},
			{
				TitleSnapshot: "Public Guide",
				PageStart:     0,
				Origin:        "web",
				Label:         "Public Guide",
				ExternalURL:   "https://example.org/guide",
			},
		},
		CreatedAt: time.Now().UTC().Add(time.Second),
	})
	if err != nil {
		t.Fatalf("SaveTurn web: %v", err)
	}
	detailWithWeb, err := store.GetSession(ctx, owner, sess.ID)
	if err != nil || len(detailWithWeb.Turns) != 2 {
		t.Fatalf("GetSession web turns: %+v err=%v", detailWithWeb, err)
	}
	wt := detailWithWeb.Turns[1]
	if !wt.WebSearch || len(wt.Citations) != 1 || len(wt.ExternalSources) != 1 {
		t.Fatalf("unexpected web turn separation: %+v", wt)
	}
	if wt.ExternalSources[0].Title != "Public Guide" || wt.ExternalSources[0].URL != "https://example.org/guide" {
		t.Fatalf("unexpected external source: %+v", wt.ExternalSources[0])
	}

	// Deleting doc normalizes only KB citation label to 来源已删除, preserving external sources
	_, _ = pool.Exec(ctx, `DELETE FROM documents WHERE id = $1::uuid`, docID)
	detailAfterDelete, err := store.GetSession(ctx, owner, sess.ID)
	if err != nil || detailAfterDelete.Turns[0].Citations[0].Label != "来源已删除" || len(detailAfterDelete.Turns[1].ExternalSources) != 1 {
		t.Fatalf("expected 来源已删除 for KB and preserved external source, got %+v err=%v", detailAfterDelete, err)
	}

	patched, err := store.PatchSession(ctx, owner, sess.ID, "重命名会话")
	if err != nil || patched.Title != "重命名会话" {
		t.Fatalf("PatchSession got %+v err=%v", patched, err)
	}
	if err := store.DeleteSession(ctx, owner, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	if _, err := store.GetSession(ctx, owner, sess.ID); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestPGStoreFeedbackAndDailyExport(t *testing.T) {
	pool := openQAPG(t)
	ctx := context.Background()
	store := qa.NewPGStore(pool)

	owner := uuid.NewString()
	other := uuid.NewString()
	kbID := uuid.NewString()
	docID := uuid.NewString()

	t.Cleanup(func() {
		bg := context.Background()
		uids, _ := db.UUIDs([]string{owner, other})
		_, _ = pool.Exec(bg, `DELETE FROM qa_sessions WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = ANY($1::uuid[])`, uids)
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = ANY($1::uuid[])`, uids)
	})

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, created_at)
		VALUES ($1::uuid, $2, 'fb-owner', 'x', 'user', now()),
		       ($3::uuid, $4, 'fb-other', 'x', 'user', now())`,
		owner, owner+"@example.edu.cn", other, other+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_bases (id, owner_id, name, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'fb-kb', now(), now())`, kbID, owner); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO documents (id, owner_id, kb_id, source_type, title, status, created_at, updated_at) VALUES ($1::uuid, $2::uuid, $3::uuid, 'pdf', 'FBDoc', 'ready', now(), now())`, docID, owner, kbID); err != nil {
		t.Fatal(err)
	}

	sess, err := store.CreateSession(ctx, owner, "PG 反馈测试")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	turn1 := uuid.NewString()
	turn2 := uuid.NewString()
	const secretQ = "PG_SECRET_Q_NEVER_EXPORT"
	const secretA = "PG_SECRET_A_NEVER_EXPORT"

	for i, tid := range []string{turn1, turn2} {
		if err := store.SaveTurn(ctx, sess.Title, qa.PersistTurn{
			ID:         tid,
			SessionID:  sess.ID,
			Question:   secretQ,
			Answer:     secretA,
			AnswerKind: "kb",
			Scope:      knowledge.ScopeInput{Type: "kb", KBID: kbID},
			CreatedAt:  time.Now().UTC().Add(time.Duration(i) * time.Second),
		}); err != nil {
			t.Fatalf("SaveTurn %d: %v", i, err)
		}
	}

	// Non-owner receives ErrNotFound (IDOR)
	if _, err := store.PutFeedback(ctx, other, turn1, "up", ""); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("non-owner PutFeedback got %v, want ErrNotFound", err)
	}

	// Downvote with wrong_relation persists in GetSession
	fb1, err := store.PutFeedback(ctx, owner, turn1, "down", "wrong_relation")
	if err != nil || fb1.Rating != "down" || fb1.Reason != "wrong_relation" {
		t.Fatalf("PutFeedback down: %+v err=%v", fb1, err)
	}
	loaded, err := store.GetSession(ctx, owner, sess.ID)
	if err != nil || len(loaded.Turns) != 2 || loaded.Turns[0].Feedback == nil || loaded.Turns[0].Feedback.Reason != "wrong_relation" {
		t.Fatalf("GetSession feedback missing: %+v err=%v", loaded, err)
	}

	// Switch down -> up clears reason
	fbUp, err := store.PutFeedback(ctx, owner, turn1, "up", "")
	if err != nil || fbUp.Rating != "up" || fbUp.Reason != "" {
		t.Fatalf("switch down->up: %+v err=%v", fbUp, err)
	}

	// Turn2 unspecified downvote
	if _, err := store.PutFeedback(ctx, owner, turn2, "down", ""); err != nil {
		t.Fatalf("PutFeedback turn2 down: %v", err)
	}

	// Daily export summary & filtered query must exclude question/answer text
	from := time.Now().UTC().Add(-24 * time.Hour)
	to := time.Now().UTC().Add(24 * time.Hour)
	summaryAll, err := store.ExportDailyFeedbackSummary(ctx, nil, nil)
	if err != nil || len(summaryAll) == 0 {
		t.Fatalf("ExportDailyFeedbackSummary all: %+v err=%v", summaryAll, err)
	}
	summaryRange, err := store.ExportDailyFeedbackSummary(ctx, &from, &to)
	if err != nil || len(summaryRange) == 0 {
		t.Fatalf("ExportDailyFeedbackSummary range: %+v err=%v", summaryRange, err)
	}
	if summaryRange[0].UpCount < 1 || summaryRange[0].DownCount < 1 || summaryRange[0].Reasons.Unspecified < 1 {
		t.Fatalf("unexpected PG daily summary counts: %+v", summaryRange[0])
	}
	csvBytes, err := qa.FormatFeedbackCSV(summaryRange)
	if err != nil {
		t.Fatalf("FormatFeedbackCSV: %v", err)
	}
	if len(csvBytes) == 0 {
		t.Fatal("expected non-empty CSV export")
	}
	csvStr := string(csvBytes)
	if strings.Contains(csvStr, secretQ) || strings.Contains(csvStr, secretA) {
		t.Fatalf("PG CSV export leaked secret text: %s", csvStr)
	}

	// Deleting session cascades qa_feedback rows cleanly
	if err := store.DeleteSession(ctx, owner, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	turnUUIDs, _ := db.UUIDs([]string{turn1, turn2})
	var remaining int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*)::int FROM qa_feedback WHERE turn_id = ANY($1::uuid[])`, turnUUIDs).Scan(&remaining); err != nil {
		t.Fatalf("count remaining feedback: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("expected 0 qa_feedback rows after DeleteSession cascade, got %d", remaining)
	}
}
