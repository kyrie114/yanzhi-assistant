package qa_test

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/qa"
)

func TestNormalizeFeedbackInput(t *testing.T) {
	cases := []struct {
		name       string
		rating     string
		reason     string
		wantRating string
		wantReason string
		wantErr    bool
	}{
		{name: "up_clean", rating: "UP", reason: "", wantRating: "up", wantReason: ""},
		{name: "up_clears_reason", rating: "up", reason: "wrong_citation", wantRating: "up", wantReason: ""},
		{name: "down_no_reason", rating: "down", reason: "", wantRating: "down", wantReason: ""},
		{name: "down_wrong_citation", rating: "down", reason: "wrong_citation", wantRating: "down", wantReason: "wrong_citation"},
		{name: "down_off_topic", rating: "down", reason: "off_topic", wantRating: "down", wantReason: "off_topic"},
		{name: "down_incomplete", rating: "down", reason: "incomplete", wantRating: "down", wantReason: "incomplete"},
		{name: "down_wrong_relation", rating: "down", reason: "wrong_relation", wantRating: "down", wantReason: "wrong_relation"},
		{name: "down_other", rating: "down", reason: "other", wantRating: "down", wantReason: "other"},
		{name: "invalid_rating", rating: "meh", reason: "", wantErr: true},
		{name: "invalid_reason", rating: "down", reason: "unknown_reason", wantErr: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rating, reason, err := qa.NormalizeFeedbackInput(tc.rating, tc.reason)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got rating=%q reason=%q", rating, reason)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if rating != tc.wantRating || reason != tc.wantReason {
				t.Fatalf("got (%q, %q), want (%q, %q)", rating, reason, tc.wantRating, tc.wantReason)
			}
		})
	}
}

func TestFeedbackLifecycleAndDailySummary(t *testing.T) {
	ctx := context.Background()
	var (
		mu  sync.Mutex
		now = time.Date(2026, 5, 10, 23, 30, 0, 0, clock.Shanghai).UTC()
	)
	store := qa.NewMemoryStore(qa.WithMemoryNow(func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}))

	owner := db.NewID()
	other := db.NewID()
	sess, err := store.CreateSession(ctx, owner, "测试会话")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	turn1 := db.NewID()
	turn2 := db.NewID()
	if err := store.SaveTurn(ctx, sess.Title, qa.PersistTurn{
		ID:         turn1,
		SessionID:  sess.ID,
		Question:   "机密问题不应出现在导出里",
		Answer:     "机密回答不应出现在导出里",
		AnswerKind: "grounded",
		CreatedAt:  now,
	}); err != nil {
		t.Fatalf("SaveTurn turn1: %v", err)
	}
	if err := store.SaveTurn(ctx, sess.Title, qa.PersistTurn{
		ID:         turn2,
		SessionID:  sess.ID,
		Question:   "第二轮问题",
		Answer:     "第二轮回答",
		AnswerKind: "grounded",
		CreatedAt:  now,
	}); err != nil {
		t.Fatalf("SaveTurn turn2: %v", err)
	}

	// Non-owner gets ErrNotFound
	if _, err := store.PutFeedback(ctx, other, turn1, "up", ""); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("non-owner PutFeedback got err=%v, want ErrNotFound", err)
	}

	// Downvote with reason on May 10 (Asia/Shanghai)
	fb, err := store.PutFeedback(ctx, owner, turn1, "down", "wrong_relation")
	if err != nil {
		t.Fatalf("PutFeedback down: %v", err)
	}
	if fb.Rating != "down" || fb.Reason != "wrong_relation" {
		t.Fatalf("unexpected feedback: %+v", fb)
	}
	gotSess, err := store.GetSession(ctx, owner, sess.ID)
	if err != nil {
		t.Fatalf("GetSession: %v", err)
	}
	if gotSess.Turns[0].Feedback == nil || gotSess.Turns[0].Feedback.Reason != "wrong_relation" {
		t.Fatalf("turn1 feedback not persisted in GetSession: %+v", gotSess.Turns[0].Feedback)
	}

	// Switch down -> up clears reason; stays single row per turn
	fb2, err := store.PutFeedback(ctx, owner, turn1, "up", "")
	if err != nil {
		t.Fatalf("PutFeedback up: %v", err)
	}
	if fb2.Rating != "up" || fb2.Reason != "" {
		t.Fatalf("expected up to clear reason, got %+v", fb2)
	}

	// Advance clock to May 11 (Asia/Shanghai) and record turn2 down without reason
	mu.Lock()
	now = time.Date(2026, 5, 11, 9, 0, 0, 0, clock.Shanghai).UTC()
	mu.Unlock()
	if _, err := store.PutFeedback(ctx, owner, turn2, "down", ""); err != nil {
		t.Fatalf("PutFeedback turn2: %v", err)
	}

	summary, err := store.ExportDailyFeedbackSummary(ctx, nil, nil)
	if err != nil {
		t.Fatalf("ExportDailyFeedbackSummary: %v", err)
	}
	if len(summary) != 2 {
		t.Fatalf("expected 2 daily rows, got %d: %+v", len(summary), summary)
	}
	if summary[0].Date != "2026-05-11" || summary[0].DownCount != 1 || summary[0].Reasons.Unspecified != 1 {
		t.Fatalf("unexpected May 11 summary: %+v", summary[0])
	}
	if summary[1].Date != "2026-05-10" || summary[1].UpCount != 1 || summary[1].DownCount != 0 || summary[1].Total != 1 {
		t.Fatalf("unexpected May 10 summary (switch must overwrite previous down): %+v", summary[1])
	}

	csvBytes, err := qa.FormatFeedbackCSV(summary)
	if err != nil {
		t.Fatalf("FormatFeedbackCSV: %v", err)
	}
	csvText := string(csvBytes)
	if strings.Contains(csvText, "机密问题") || strings.Contains(csvText, "机密回答") {
		t.Fatalf("CSV export leaked question or answer text: %s", csvText)
	}
	rows, err := csv.NewReader(bytes.NewReader(csvBytes)).ReadAll()
	if err != nil {
		t.Fatalf("parse CSV: %v", err)
	}
	if len(rows) != 3 || rows[0][0] != "date" || rows[1][0] != "2026-05-11" || rows[2][0] != "2026-05-10" {
		t.Fatalf("unexpected CSV rows: %+v", rows)
	}

	// Date filtering for May 10 only
	q, err := qa.ParseFeedbackExportQuery("2026-05-10", "2026-05-10")
	if err != nil {
		t.Fatalf("ParseFeedbackExportQuery: %v", err)
	}
	filtered, err := store.ExportDailyFeedbackSummary(ctx, q.From, q.To)
	if err != nil {
		t.Fatalf("filtered ExportDailyFeedbackSummary: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Date != "2026-05-10" {
		t.Fatalf("expected only 2026-05-10, got %+v", filtered)
	}

	// Deleting session cleans up its feedback entries
	if err := store.DeleteSession(ctx, owner, sess.ID); err != nil {
		t.Fatalf("DeleteSession: %v", err)
	}
	afterDelete, err := store.ExportDailyFeedbackSummary(ctx, nil, nil)
	if err != nil {
		t.Fatalf("after DeleteSession ExportDailyFeedbackSummary: %v", err)
	}
	if len(afterDelete) != 0 {
		t.Fatalf("expected empty summary after session deletion, got %+v", afterDelete)
	}
}
