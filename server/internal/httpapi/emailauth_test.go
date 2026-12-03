package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/emailauth"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/mailer"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/reading"
	"yanzhi/server/internal/research"
	"yanzhi/server/internal/retrieval"
)

func extractTokenFromEmail(t *testing.T, body string) string {
	t.Helper()
	for _, tok := range strings.Fields(body) {
		if u, err := url.Parse(tok); err == nil && u.Query().Get("token") != "" {
			return u.Query().Get("token")
		}
	}
	t.Fatalf("token URL not found in %q", body)
	return ""
}

func multipartUploadRequest(t *testing.T, h http.Handler, path, token, title string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("title", title)
	fw, err := mw.CreateFormFile("file", title+".pdf")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fw.Write(content)
	_ = mw.Close()

	req := httptest.NewRequest(http.MethodPost, path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestEmailAuthAC2501AndAC2502HTTPFlow(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	clk := clock.NewManual(time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC))
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clk, []byte("emailauth-http-secret-at-least-32b"), bcrypt.MinCost)
	mm := &mailer.MemoryMailer{}
	emailAuthSvc := emailauth.NewService(
		emailauth.NewMemoryStore(),
		emailauth.NewAccountAdapter(accSvc),
		mm,
		clk,
		"https://app.example.edu.cn",
		nil,
		emailauth.WithSyncDispatch(true),
	)

	kbStore := knowledge.NewMemoryStore(accStore, nil, nil)
	gw := provider.NewMemoryGateway()
	graphMem := graph.NewMemoryStore()
	ret := retrieval.NewEngine(retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore)), gw, retrieval.DefaultSearchConfig())
	qaSvc := qa.NewService(ctx, qa.NewMemoryStore(), kbStore, gw, ret, graphMem)
	readingSvc := reading.NewService(reading.NewMemoryStore(kbStore), gw)
	researchSvc := research.NewService(ctx, research.NewMemoryStore(), kbStore, gw, ret)

	h := NewHandler(
		accSvc,
		WithEmailAuth(emailAuthSvc),
		WithKnowledge(kbStore),
		WithQA(qaSvc),
		WithReading(readingSvc),
		WithResearch(researchSvc),
		WithEmailRestriction(true),
	)

	// 1. Register while mail works -> 201 with email_dispatched: true.
	code, _, regBody := do(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "d@example.edu.cn", "name": "验证测试", "password": "OldPassword1",
	})
	if code != http.StatusCreated {
		t.Fatalf("register expected 201, got %d: %s", code, regBody)
	}
	var regResp map[string]any
	decode(t, regBody, &regResp)
	if regResp["email_verified"] != false || regResp["email_dispatched"] != true {
		t.Fatalf("unexpected register response: %+v", regResp)
	}
	if len(mm.Sent()) != 1 {
		t.Fatalf("expected 1 verify email sent, got %d", len(mm.Sent()))
	}
	verifyTok := extractTokenFromEmail(t, mm.Sent()[0].Body)

	// 2. Unverified login succeeds with email_verified: false (AC-25-01).
	code, _, loginBody := do(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "d@example.edu.cn", "password": "OldPassword1",
	})
	if code != http.StatusOK {
		t.Fatalf("login expected 200, got %d: %s", code, loginBody)
	}
	var loginResp map[string]any
	decode(t, loginBody, &loginResp)
	tok := loginResp["access_token"].(string)
	if loginResp["email_verified"] != false {
		t.Fatalf("expected email_verified false on login, got %+v", loginResp)
	}

	// Create KB & QA session (allowed before email verification), then confirm upload/ask/research/translate return 403 EMAIL_UNVERIFIED.
	code, _, kbBody := do(t, h, http.MethodPost, "/api/v1/kbs", tok, map[string]string{"name": "待验证库"})
	if code != http.StatusCreated {
		t.Fatalf("create KB expected 201, got %d: %s", code, kbBody)
	}
	var kb knowledge.KB
	decode(t, kbBody, &kb)

	upRec := multipartUploadRequest(t, h, "/api/v1/kbs/"+kb.ID+"/documents", tok, "UnverifiedDoc", []byte("%PDF-1.4\n/Type /Page\n%%EOF"))
	mustError(t, upRec.Code, upRec.Body.Bytes(), http.StatusForbidden, "EMAIL_UNVERIFIED", "请先完成邮箱验证")

	code, _, sessBody := do(t, h, http.MethodPost, "/api/v1/qa/sessions", tok, map[string]string{"title": "未验证会话"})
	if code != http.StatusCreated {
		t.Fatalf("create session expected 201, got %d: %s", code, sessBody)
	}
	var sess qa.Session
	decode(t, sessBody, &sess)

	code, _, askBody := do(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sess.ID+"/turns", tok, map[string]any{
		"question": "test", "scope": map[string]any{"type": "all"},
	})
	mustError(t, code, askBody, http.StatusForbidden, "EMAIL_UNVERIFIED", "请先完成邮箱验证")

	code, _, resBody := do(t, h, http.MethodPost, "/api/v1/research-tasks", tok, map[string]any{
		"question": "test research", "scope": map[string]any{"type": "all"},
	})
	mustError(t, code, resBody, http.StatusForbidden, "EMAIL_UNVERIFIED", "请先完成邮箱验证")

	code, _, trBody := do(t, h, http.MethodPost, "/api/v1/documents/11111111-1111-4111-8111-111111111111/pages/1/translation", tok, nil)
	mustError(t, code, trBody, http.StatusForbidden, "EMAIL_UNVERIFIED", "请先完成邮箱验证")

	// 3. Resend verification while mail fails returns 200 email_dispatched: false (no extra account).
	mm.SendErr = apperr.ErrMailDown
	code, _, resendFailBody := do(t, h, http.MethodPost, "/api/v1/auth/email-verifications", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("resend expected 200, got %d: %s", code, resendFailBody)
	}
	var resendFail map[string]any
	decode(t, resendFailBody, &resendFail)
	if resendFail["email_dispatched"] != false {
		t.Fatalf("expected email_dispatched=false when mailer fails, got %+v", resendFail)
	}
	mm.SendErr = nil

	// 4. Confirm verification token -> GET /me shows email_verified: true, gated routes pass email check.
	code, _, confirmBody := do(t, h, http.MethodPost, "/api/v1/auth/email-verifications/confirm", "", map[string]string{
		"token": verifyTok,
	})
	if code != http.StatusOK {
		t.Fatalf("confirm verify expected 200, got %d: %s", code, confirmBody)
	}
	code, _, meBody := do(t, h, http.MethodGet, "/api/v1/me", tok, nil)
	if code != http.StatusOK {
		t.Fatalf("GET /me expected 200, got %d: %s", code, meBody)
	}
	var me map[string]any
	decode(t, meBody, &me)
	if me["email_verified"] != true {
		t.Fatalf("expected email_verified=true after confirm, got %+v", me)
	}
	code, _, askAfterBody := do(t, h, http.MethodPost, "/api/v1/qa/sessions/"+sess.ID+"/turns", tok, map[string]any{
		"question": "test", "scope": map[string]any{"type": "all"},
	})
	mustError(t, code, askAfterBody, http.StatusConflict, "NO_READY_DOCUMENTS", "请先上传资料并等待处理完成")

	// 5. AC-25-02 Password reset anti-enumeration & token revocation.
	mm.ProbeErr = apperr.ErrMailDown
	code, _, probeFailBody := do(t, h, http.MethodPost, "/api/v1/auth/password-resets", "", map[string]string{
		"email": "d@example.edu.cn",
	})
	mustError(t, code, probeFailBody, http.StatusServiceUnavailable, "MAIL_UNAVAILABLE", "邮件服务暂时不可用，请稍后再试")
	mm.ProbeErr = nil

	sentBefore := len(mm.Sent())
	code, _, unkBody := do(t, h, http.MethodPost, "/api/v1/auth/password-resets", "", map[string]string{
		"email": "unknown@example.edu.cn",
	})
	if code != http.StatusOK || len(mm.Sent()) != sentBefore {
		t.Fatalf("unknown email expected 200 and 0 mails, got code=%d sent=%d body=%s", code, len(mm.Sent())-sentBefore, unkBody)
	}

	code, _, resetReqBody := do(t, h, http.MethodPost, "/api/v1/auth/password-resets", "", map[string]string{
		"email": "d@example.edu.cn",
	})
	if code != http.StatusOK || len(mm.Sent()) != sentBefore+1 {
		t.Fatalf("verified email reset expected 200 and 1 mail, got code=%d sent=%d body=%s", code, len(mm.Sent())-sentBefore, resetReqBody)
	}
	resetTok := extractTokenFromEmail(t, mm.Sent()[len(mm.Sent())-1].Body)

	code, _, resetConfirmBody := do(t, h, http.MethodPost, "/api/v1/auth/password-resets/confirm", "", map[string]string{
		"token": resetTok, "new_password": "Abc123456",
	})
	if code != http.StatusOK {
		t.Fatalf("reset confirm expected 200, got %d: %s", code, resetConfirmBody)
	}

	// Old JWT invalidated (401), old password fails (401), new password succeeds (200), token reuse fails (422).
	code, _, meAfterReset := do(t, h, http.MethodGet, "/api/v1/me", tok, nil)
	mustError(t, code, meAfterReset, http.StatusUnauthorized, "UNAUTHENTICATED", "未登录或登录已过期")

	code, _, oldPassBody := do(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "d@example.edu.cn", "password": "OldPassword1",
	})
	mustError(t, code, oldPassBody, http.StatusUnauthorized, "INVALID_CREDENTIALS", "邮箱或密码错误")

	code, _, newPassBody := do(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "d@example.edu.cn", "password": "Abc123456",
	})
	if code != http.StatusOK {
		t.Fatalf("login with new password expected 200, got %d: %s", code, newPassBody)
	}

	code, _, reuseBody := do(t, h, http.MethodPost, "/api/v1/auth/password-resets/confirm", "", map[string]string{
		"token": resetTok, "new_password": "Abc123456",
	})
	mustError(t, code, reuseBody, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "重置链接无效或已过期")
}

func TestRegisterDegradesCleanlyWhenMailFails(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("reg-mail-fail-secret-at-least-32"), bcrypt.MinCost)
	mm := &mailer.MemoryMailer{SendErr: apperr.ErrMailDown}
	emailAuthSvc := emailauth.NewService(emailauth.NewMemoryStore(), emailauth.NewAccountAdapter(accSvc), mm, clock.System{}, "", nil)
	h := NewHandler(accSvc, WithEmailAuth(emailAuthSvc))

	code, _, body := do(t, h, http.MethodPost, "/api/v1/auth/register", "", map[string]string{
		"email": "failmail@example.edu.cn", "name": "降级注册", "password": "Abc12345",
	})
	if code != http.StatusCreated {
		t.Fatalf("expected 201 even when mail delivery fails, got %d: %s", code, body)
	}
	var resp map[string]any
	if err := json.Unmarshal(body, &resp); err != nil {
		t.Fatal(err)
	}
	if resp["email_dispatched"] != false || !strings.Contains(resp["message"].(string), "验证邮件未发出") {
		t.Fatalf("unexpected degraded register body: %+v", resp)
	}
	if code, _, _ := do(t, h, http.MethodPost, "/api/v1/auth/login", "", map[string]string{
		"email": "failmail@example.edu.cn", "password": "Abc12345",
	}); code != http.StatusOK {
		t.Fatalf("created user should still log in, got %d", code)
	}
}
