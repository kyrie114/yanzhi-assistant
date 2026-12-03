package emailauth

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/mailer"
)

func extractToken(t *testing.T, body string) string {
	t.Helper()
	for _, line := range strings.Fields(body) {
		if u, err := url.Parse(line); err == nil && u.Query().Get("token") != "" {
			return u.Query().Get("token")
		}
	}
	t.Fatalf("token URL not found in body: %q", body)
	return ""
}

func newTestEmailAuth(t *testing.T) (*account.Service, *mailer.MemoryMailer, *clock.Manual, *Service) {
	t.Helper()
	clk := clock.NewManual(time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC))
	acctSvc := account.NewService(account.NewMemoryStore(), clk, []byte("emailauth-test-secret-at-least-32b"), bcrypt.MinCost)
	mm := &mailer.MemoryMailer{}
	svc := NewService(NewMemoryStore(), NewAccountAdapter(acctSvc), mm, clk, "https://app.yanzhi.local", nil, WithSyncDispatch(true))
	return acctSvc, mm, clk, svc
}

func TestVerificationLifecycleExpiryAndResend(t *testing.T) {
	acctSvc, mm, clk, svc := newTestEmailAuth(t)
	ctx := context.Background()

	u, err := acctSvc.Register("student@example.edu.cn", "张三", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}

	// Mail failure degrades cleanly without breaking registration or resend.
	mm.SendErr = errors.New("smtp timeout")
	already, dispatched, err := svc.SendVerification(ctx, u.ID)
	if err != nil || already || dispatched {
		t.Fatalf("expected clean mail degradation, got already=%v dispatched=%v err=%v", already, dispatched, err)
	}

	// Recovery resend sends valid 24h token.
	mm.SendErr = nil
	already, dispatched, err = svc.SendVerification(ctx, u.ID)
	if err != nil || already || !dispatched {
		t.Fatalf("expected resend success, got already=%v dispatched=%v err=%v", already, dispatched, err)
	}
	msgs := mm.Sent()
	if len(msgs) != 1 || msgs[0].To != "student@example.edu.cn" {
		t.Fatalf("unexpected sent mail: %+v", msgs)
	}
	token1 := extractToken(t, msgs[0].Body)

	// Expired token (>24h) fails.
	clk.Set(clk.Now().Add(24*time.Hour + time.Minute))
	if err := svc.ConfirmVerification(ctx, token1); apperr.As(err) == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected VALIDATION_ERROR on expired verify token, got %v", err)
	}

	// Resend fresh token, confirm succeeds, reuse rejected, resend says already_verified.
	already, dispatched, err = svc.SendVerification(ctx, u.ID)
	if err != nil || already || !dispatched {
		t.Fatalf("expected second send success, got already=%v dispatched=%v err=%v", already, dispatched, err)
	}
	token2 := extractToken(t, mm.Sent()[1].Body)
	if err := svc.ConfirmVerification(ctx, token2); err != nil {
		t.Fatalf("ConfirmVerification failed: %v", err)
	}
	if err := svc.ConfirmVerification(ctx, token2); err == nil {
		t.Fatal("reusing consumed verify token must fail")
	}

	uAfter, _ := acctSvc.FindUserByID(u.ID)
	if uAfter.EmailVerifiedAt == nil {
		t.Fatal("expected user email_verified_at set")
	}
	already, dispatched, err = svc.SendVerification(ctx, u.ID)
	if err != nil || !already || dispatched {
		t.Fatalf("expected alreadyVerified=true, got already=%v dispatched=%v err=%v", already, dispatched, err)
	}
}

func TestPasswordResetAntiEnumerationTokenInvalidationAndAC2502(t *testing.T) {
	acctSvc, mm, clk, svc := newTestEmailAuth(t)
	ctx := context.Background()

	verifiedUser, err := acctSvc.Register("verified@example.edu.cn", "已验证", "OldPass123")
	if err != nil {
		t.Fatal(err)
	}
	unverifiedUser, err := acctSvc.Register("unverified@example.edu.cn", "未验证", "OldPass123")
	if err != nil {
		t.Fatal(err)
	}
	if err := acctSvc.MarkEmailVerified(verifiedUser.ID, clk.Now()); err != nil {
		t.Fatal(err)
	}
	_ = unverifiedUser

	// Step 1 failure (MAIL_UNAVAILABLE) blocks any email identically without leaking existence.
	mm.ProbeErr = apperr.ErrMailDown
	if err := svc.RequestPasswordReset(ctx, "nobody@example.edu.cn"); !errors.Is(err, apperr.ErrMailDown) {
		t.Fatalf("expected MAIL_UNAVAILABLE for unknown email, got %v", err)
	}
	if err := svc.RequestPasswordReset(ctx, "verified@example.edu.cn"); !errors.Is(err, apperr.ErrMailDown) {
		t.Fatalf("expected MAIL_UNAVAILABLE for verified email, got %v", err)
	}

	// Step 1 healthy: unknown and unverified emails return nil with zero emails sent.
	mm.ProbeErr = nil
	if err := svc.RequestPasswordReset(ctx, "nobody@example.edu.cn"); err != nil {
		t.Fatalf("unknown email reset failed: %v", err)
	}
	if err := svc.RequestPasswordReset(ctx, "unverified@example.edu.cn"); err != nil {
		t.Fatalf("unverified email reset failed: %v", err)
	}
	if len(mm.Sent()) != 0 {
		t.Fatalf("expected 0 emails for unknown/unverified, got %d", len(mm.Sent()))
	}

	// Issue active JWT before password reset (AC-25-02).
	oldLogin, err := acctSvc.Login("verified@example.edu.cn", "OldPass123")
	if err != nil {
		t.Fatal(err)
	}

	// Verified user receives 30m reset link.
	if err := svc.RequestPasswordReset(ctx, "verified@example.edu.cn"); err != nil {
		t.Fatalf("verified reset failed: %v", err)
	}
	if len(mm.Sent()) != 1 {
		t.Fatalf("expected 1 reset email, got %d", len(mm.Sent()))
	}
	resetTok := extractToken(t, mm.Sent()[0].Body)

	// Weak password fails BEFORE burning the one-time token.
	if err := svc.ConfirmPasswordReset(ctx, resetTok, "short"); !errors.Is(err, apperr.ErrPasswordWeak) {
		t.Fatalf("expected ErrPasswordWeak, got %v", err)
	}

	// Confirm reset with Abc123456 within 30 minutes -> old password fails, old JWT fails, new password works, token cannot be reused.
	clk.Set(clk.Now().Add(10 * time.Minute))
	if err := svc.ConfirmPasswordReset(ctx, resetTok, "Abc123456"); err != nil {
		t.Fatalf("ConfirmPasswordReset failed: %v", err)
	}
	if _, err := acctSvc.Login("verified@example.edu.cn", "OldPass123"); err == nil {
		t.Fatal("old password must fail after reset")
	}
	if _, err := acctSvc.Authenticate(oldLogin.AccessToken); !errors.Is(err, account.ErrUnauthenticated) {
		t.Fatalf("expected old JWT invalidated after reset, got %v", err)
	}
	newLogin, err := acctSvc.Login("verified@example.edu.cn", "Abc123456")
	if err != nil || newLogin.AccessToken == "" {
		t.Fatalf("new password login failed: %v", err)
	}
	if err := svc.ConfirmPasswordReset(ctx, resetTok, "Abc123456"); err == nil {
		t.Fatal("reused reset token must fail")
	}

	// Request another reset token and verify expiry after 31 minutes.
	if err := svc.RequestPasswordReset(ctx, "verified@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	expiredTok := extractToken(t, mm.Sent()[1].Body)
	clk.Set(clk.Now().Add(31 * time.Minute))
	if err := svc.ConfirmPasswordReset(ctx, expiredTok, "NextPass123"); err == nil {
		t.Fatal("expired reset token must fail")
	}
}
