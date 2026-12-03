package emailauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/platform/mailer"
)

const (
	VerifyTTL      = 24 * time.Hour
	ResetTTL       = 30 * time.Minute
	asyncTimeout   = 10 * time.Second
	defaultBaseURL = "http://localhost:5173"
)

// Option configures optional behavior on Service.
type Option func(*Service)

// WithSyncDispatch runs Step 2 of RequestPasswordReset synchronously instead of spawning a background goroutine.
func WithSyncDispatch(sync bool) Option {
	return func(s *Service) {
		s.syncDispatch = sync
	}
}

// Service implements FR-24 email verification and password reset workflows.
type Service struct {
	store        Store
	accounts     AccountPort
	mailer       mailer.Mailer
	clock        clock.Clock
	baseURL      string
	logger       *slog.Logger
	syncDispatch bool
}

func NewService(
	store Store,
	accounts AccountPort,
	mail mailer.Mailer,
	clk clock.Clock,
	baseURL string,
	logger *slog.Logger,
	opts ...Option,
) *Service {
	if clk == nil {
		clk = clock.System{}
	}
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = defaultBaseURL
	}
	s := &Service{
		store:    store,
		accounts: accounts,
		mailer:   mail,
		clock:    clk,
		baseURL:  baseURL,
		logger:   logger,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// SendVerification generates a 24h single-use token and dispatches the verification email.
// Mail delivery failure degrades cleanly (dispatched=false, err=nil) so registration or resend never deletes/blocks an account.
func (s *Service) SendVerification(ctx context.Context, userID string) (alreadyVerified bool, dispatched bool, err error) {
	u, ok, err := s.accounts.FindByID(ctx, userID)
	if err != nil {
		return false, false, err
	}
	if !ok {
		return false, false, apperr.ErrUnauthenticated
	}
	if u.EmailVerified {
		return true, false, nil
	}
	if s.mailer == nil {
		return false, false, nil
	}
	rawToken, tokenHash, err := generateToken()
	if err != nil {
		return false, false, err
	}
	now := s.clock.Now().UTC()
	if err := s.store.SaveToken(ctx, TokenRecord{
		ID:        db.NewID(),
		UserID:    u.ID,
		Purpose:   PurposeVerify,
		TokenHash: tokenHash,
		ExpiresAt: now.Add(VerifyTTL),
	}); err != nil {
		return false, false, err
	}
	link := fmt.Sprintf("%s/verify-email?token=%s", s.baseURL, url.QueryEscape(rawToken))
	body := fmt.Sprintf("您好 %s：\n\n请打开以下链接验证您的研智助手邮箱（24 小时内有效，仅限使用一次）：\n%s\n", u.Name, link)
	if sendErr := s.mailer.Send(ctx, mailer.Message{
		To:      u.Email,
		Subject: "研智助手邮箱验证",
		Body:    body,
	}); sendErr != nil {
		s.logWarn("verification email dispatch failed", "user_id", u.ID, "error", sendErr.Error())
		return false, false, nil
	}
	return false, true, nil
}

// ConfirmVerification validates and consumes a one-time 24h verify token and marks the user's email verified.
func (s *Service) ConfirmVerification(ctx context.Context, rawToken string) error {
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return apperr.WithDetails("VALIDATION_ERROR", invalidTokenMessage(PurposeVerify), map[string]any{"field": "token"})
	}
	userID, err := s.store.ConsumeToken(ctx, hashToken(trimmed), PurposeVerify, s.clock.Now().UTC())
	if err != nil {
		return err
	}
	return s.accounts.MarkEmailVerified(ctx, userID, s.clock.Now().UTC())
}

// RequestPasswordReset enforces the 2-step anti-enumeration contract:
// Step 1 probes SMTP transport and returns 503 MAIL_UNAVAILABLE before querying users.
// Step 2 dispatches a 30m reset link only if the account exists and has a verified email.
func (s *Service) RequestPasswordReset(ctx context.Context, rawEmail string) error {
	email := strings.ToLower(strings.TrimSpace(rawEmail))
	if !validEmailFormat(email) {
		return apperr.WithDetails("VALIDATION_ERROR", "邮箱格式不正确", map[string]any{"field": "email"})
	}
	if s.mailer == nil {
		return apperr.ErrMailDown
	}
	if err := s.mailer.Probe(ctx); err != nil {
		return apperr.ErrMailDown
	}
	if s.syncDispatch {
		s.dispatchReset(context.WithoutCancel(ctx), email)
		return nil
	}
	bgCtx := context.WithoutCancel(ctx)
	go s.dispatchReset(bgCtx, email)
	return nil
}

func (s *Service) dispatchReset(parentCtx context.Context, email string) {
	ctx, cancel := context.WithTimeout(parentCtx, asyncTimeout)
	defer cancel()

	u, ok, err := s.accounts.FindByEmail(ctx, email)
	if err != nil || !ok || !u.EmailVerified {
		return
	}
	rawToken, tokenHash, err := generateToken()
	if err != nil {
		return
	}
	now := s.clock.Now().UTC()
	if err := s.store.SaveToken(ctx, TokenRecord{
		ID:        db.NewID(),
		UserID:    u.ID,
		Purpose:   PurposeReset,
		TokenHash: tokenHash,
		ExpiresAt: now.Add(ResetTTL),
	}); err != nil {
		s.logWarn("save password reset token failed", "user_id", u.ID, "error", err.Error())
		return
	}
	link := fmt.Sprintf("%s/reset-password?token=%s", s.baseURL, url.QueryEscape(rawToken))
	body := fmt.Sprintf("您好 %s：\n\n请打开以下链接重置您的研智助手密码（30 分钟内有效，仅限使用一次）：\n%s\n", u.Name, link)
	if sendErr := s.mailer.Send(ctx, mailer.Message{
		To:      u.Email,
		Subject: "研智助手重置密码",
		Body:    body,
	}); sendErr != nil {
		s.logWarn("password reset email dispatch failed", "user_id", u.ID, "error", sendErr.Error())
	}
}

// ConfirmPasswordReset checks new password strength before consuming the one-time reset token and invalidating old JWTs.
func (s *Service) ConfirmPasswordReset(ctx context.Context, rawToken, newPassword string) error {
	if !account.ValidPassword(newPassword) {
		return apperr.ErrPasswordWeak
	}
	trimmed := strings.TrimSpace(rawToken)
	if trimmed == "" {
		return apperr.WithDetails("VALIDATION_ERROR", invalidTokenMessage(PurposeReset), map[string]any{"field": "token"})
	}
	userID, err := s.store.ConsumeToken(ctx, hashToken(trimmed), PurposeReset, s.clock.Now().UTC())
	if err != nil {
		return err
	}
	return s.accounts.ResetPasswordByID(ctx, userID, newPassword)
}

func (s *Service) logWarn(msg string, args ...any) {
	if s.logger != nil {
		s.logger.Warn(msg, args...)
	}
}

func generateToken() (raw string, hashHex string, err error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", "", err
	}
	raw = base64.RawURLEncoding.EncodeToString(b[:])
	return raw, hashToken(raw), nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func invalidTokenMessage(purpose string) string {
	if purpose == PurposeReset {
		return "重置链接无效或已过期"
	}
	return "验证链接无效或已过期"
}

func validEmailFormat(email string) bool {
	local, domain, ok := strings.Cut(email, "@")
	return ok && local != "" && domain != "" && strings.Contains(domain, ".") && !strings.ContainsAny(email, " \t")
}
