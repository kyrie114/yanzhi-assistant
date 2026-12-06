package httpapi

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/qa"
)

func doFeedbackReq(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestFeedbackHTTPWorkflowSecurityAndExport(t *testing.T) {
	f := newQAHTTPFixture(t)
	ownerID, ownerToken := f.registerAndLogin(t, "owner@example.com", "user", true)
	_, otherToken := f.registerAndLogin(t, "other@example.com", "user", true)
	_, adminToken := f.registerAndLogin(t, "admin@example.com", "admin", true)

	ctx := context.Background()
	sess, err := f.qaStore.CreateSession(ctx, ownerID, "反馈测试会话")
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	turnID := uuid.NewString()
	secretQ := "SECRET_QUESTION_SHOULD_NEVER_EXPORT"
	secretA := "SECRET_ANSWER_SHOULD_NEVER_EXPORT"
	if err := f.qaStore.SaveTurn(ctx, sess.Title, qa.PersistTurn{
		ID:         turnID,
		SessionID:  sess.ID,
		Question:   secretQ,
		Answer:     secretA,
		AnswerKind: "grounded",
		CreatedAt:  f.now,
	}); err != nil {
		t.Fatalf("SaveTurn: %v", err)
	}

	// Unauthenticated requests get 401
	if rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", "", map[string]any{"rating": "up"}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated put feedback = %d, want 401", rec.Code)
	}
	if rec := doFeedbackReq(t, f.handler, http.MethodGet, "/api/v1/admin/feedback/export", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated export = %d, want 401", rec.Code)
	}

	// Validation errors get 422
	if rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", ownerToken, map[string]any{"rating": "invalid"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid rating = %d, want 422: %s", rec.Code, rec.Body.String())
	}
	if rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", ownerToken, map[string]any{"rating": "down", "reason": "bogus"}); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid reason = %d, want 422: %s", rec.Code, rec.Body.String())
	}

	// Cross-user and admin IDOR on owner turn must get 404
	if rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", otherToken, map[string]any{"rating": "up"}); rec.Code != http.StatusNotFound {
		t.Fatalf("other user feedback = %d, want 404", rec.Code)
	}
	if rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", adminToken, map[string]any{"rating": "up"}); rec.Code != http.StatusNotFound {
		t.Fatalf("admin non-owner feedback = %d, want 404", rec.Code)
	}

	// AC-26-01: owner downvotes with one of the 5 reasons and sees it on session reload
	rec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", ownerToken, map[string]any{
		"rating": "down",
		"reason": "wrong_citation",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("downvote status = %d, body=%s", rec.Code, rec.Body.String())
	}
	var fb qa.Feedback
	if err := json.Unmarshal(rec.Body.Bytes(), &fb); err != nil {
		t.Fatalf("decode feedback: %v", err)
	}
	if fb.Rating != "down" || fb.Reason != "wrong_citation" {
		t.Fatalf("unexpected feedback payload: %+v", fb)
	}

	sessRec := doFeedbackReq(t, f.handler, http.MethodGet, "/api/v1/qa/sessions/"+sess.ID, ownerToken, nil)
	if sessRec.Code != http.StatusOK {
		t.Fatalf("get session status = %d", sessRec.Code)
	}
	var loaded qa.Session
	if err := json.Unmarshal(sessRec.Body.Bytes(), &loaded); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	if len(loaded.Turns) != 1 || loaded.Turns[0].Feedback == nil || loaded.Turns[0].Feedback.Reason != "wrong_citation" {
		t.Fatalf("expected persisted feedback on session reload, got %+v", loaded.Turns)
	}

	// AC-26-02: switching down -> up clears reason and replaces prior feedback
	upRec := doFeedbackReq(t, f.handler, http.MethodPut, "/api/v1/qa/turns/"+turnID+"/feedback", ownerToken, map[string]any{
		"rating": "up",
	})
	if upRec.Code != http.StatusOK {
		t.Fatalf("upvote status = %d, body=%s", upRec.Code, upRec.Body.String())
	}
	var fbUp qa.Feedback
	if err := json.Unmarshal(upRec.Body.Bytes(), &fbUp); err != nil {
		t.Fatalf("decode up feedback: %v", err)
	}
	if fbUp.Rating != "up" || fbUp.Reason != "" {
		t.Fatalf("expected up with empty reason, got %+v", fbUp)
	}

	// Non-admin export must return 403
	if expErr := doFeedbackReq(t, f.handler, http.MethodGet, "/api/v1/admin/feedback/export", ownerToken, nil); expErr.Code != http.StatusForbidden {
		t.Fatalf("non-admin export = %d, want 403", expErr.Code)
	}

	// Admin JSON export validates counts & zero question/answer leak
	jsonExp := doFeedbackReq(t, f.handler, http.MethodGet, "/api/v1/admin/feedback/export?format=json", adminToken, nil)
	if jsonExp.Code != http.StatusOK {
		t.Fatalf("admin json export = %d, body=%s", jsonExp.Code, jsonExp.Body.String())
	}
	if strings.Contains(jsonExp.Body.String(), secretQ) || strings.Contains(jsonExp.Body.String(), secretA) {
		t.Fatalf("json export leaked question or answer text: %s", jsonExp.Body.String())
	}
	var expPayload struct {
		Items    []qa.FeedbackDailySummary `json:"items"`
		Timezone string                    `json:"timezone"`
	}
	if err := json.Unmarshal(jsonExp.Body.Bytes(), &expPayload); err != nil {
		t.Fatalf("decode json export: %v", err)
	}
	if len(expPayload.Items) != 1 || expPayload.Items[0].UpCount != 1 || expPayload.Items[0].DownCount != 0 || expPayload.Items[0].Total != 1 {
		t.Fatalf("unexpected json export summary (must keep only latest vote per turn): %+v", expPayload.Items)
	}

	// Admin CSV export returns attachment CSV with zero question/answer leak
	csvExp := doFeedbackReq(t, f.handler, http.MethodGet, "/api/v1/admin/feedback/export", adminToken, nil)
	if csvExp.Code != http.StatusOK {
		t.Fatalf("admin csv export = %d, body=%s", csvExp.Code, csvExp.Body.String())
	}
	if ct := csvExp.Header().Get("Content-Type"); !strings.Contains(ct, "text/csv") {
		t.Fatalf("unexpected Content-Type: %q", ct)
	}
	if cd := csvExp.Header().Get("Content-Disposition"); !strings.Contains(cd, "feedback-daily-summary.csv") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	if strings.Contains(csvExp.Body.String(), secretQ) || strings.Contains(csvExp.Body.String(), secretA) {
		t.Fatalf("csv export leaked question or answer text: %s", csvExp.Body.String())
	}
	rows, err := csv.NewReader(bytes.NewReader(csvExp.Body.Bytes())).ReadAll()
	if err != nil {
		t.Fatalf("parse exported csv: %v", err)
	}
	if len(rows) != 2 || rows[0][0] != "date" || rows[1][1] != "1" || rows[1][2] != "1" || rows[1][3] != "0" {
		t.Fatalf("unexpected csv rows: %+v", rows)
	}
}
