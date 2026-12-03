package emailauth

import (
	"context"
	"time"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/identity"
)

const (
	PurposeVerify = "verify"
	PurposeReset  = "reset"
)

// AccountInfo describes minimal account metadata required by verification and reset flows.
type AccountInfo struct {
	ID            string
	Email         string
	Name          string
	EmailVerified bool
}

// AccountPort abstracts memory account.Service and PostgreSQL identity.Service.
type AccountPort interface {
	FindByEmail(ctx context.Context, email string) (AccountInfo, bool, error)
	FindByID(ctx context.Context, userID string) (AccountInfo, bool, error)
	MarkEmailVerified(ctx context.Context, userID string, at time.Time) error
	ResetPasswordByID(ctx context.Context, userID, newPassword string) error
}

// TokenRecord stores a hashed single-use email token.
type TokenRecord struct {
	ID        string
	UserID    string
	Purpose   string
	TokenHash string
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// Store persists and atomically consumes single-use verification and reset tokens.
type Store interface {
	SaveToken(ctx context.Context, rec TokenRecord) error
	ConsumeToken(ctx context.Context, tokenHash, purpose string, now time.Time) (userID string, err error)
}

// AccountAdapter adapts *account.Service to AccountPort.
type AccountAdapter struct {
	Svc *account.Service
}

func NewAccountAdapter(svc *account.Service) *AccountAdapter {
	return &AccountAdapter{Svc: svc}
}

func (a *AccountAdapter) FindByEmail(_ context.Context, email string) (AccountInfo, bool, error) {
	u, ok := a.Svc.FindUserByEmail(email)
	if !ok {
		return AccountInfo{}, false, nil
	}
	return AccountInfo{
		ID:            u.ID,
		Email:         u.Email,
		Name:          u.Name,
		EmailVerified: u.EmailVerifiedAt != nil,
	}, true, nil
}

func (a *AccountAdapter) FindByID(_ context.Context, userID string) (AccountInfo, bool, error) {
	u, ok := a.Svc.FindUserByID(userID)
	if !ok {
		return AccountInfo{}, false, nil
	}
	return AccountInfo{
		ID:            u.ID,
		Email:         u.Email,
		Name:          u.Name,
		EmailVerified: u.EmailVerifiedAt != nil,
	}, true, nil
}

func (a *AccountAdapter) MarkEmailVerified(_ context.Context, userID string, at time.Time) error {
	return a.Svc.MarkEmailVerified(userID, at)
}

func (a *AccountAdapter) ResetPasswordByID(_ context.Context, userID, newPassword string) error {
	return a.Svc.ResetPasswordByID(userID, newPassword)
}

// IdentityAdapter adapts *identity.Service to AccountPort.
type IdentityAdapter struct {
	Svc *identity.Service
}

func NewIdentityAdapter(svc *identity.Service) *IdentityAdapter {
	return &IdentityAdapter{Svc: svc}
}

func (a *IdentityAdapter) FindByEmail(ctx context.Context, email string) (AccountInfo, bool, error) {
	u, ok, err := a.Svc.FindByEmail(ctx, email)
	if err != nil || !ok {
		return AccountInfo{}, ok, err
	}
	return AccountInfo{
		ID:            u.ID,
		Email:         u.Email,
		Name:          u.Name,
		EmailVerified: u.Verified,
	}, true, nil
}

func (a *IdentityAdapter) FindByID(ctx context.Context, userID string) (AccountInfo, bool, error) {
	u, ok, err := a.Svc.FindByID(ctx, userID)
	if err != nil || !ok {
		return AccountInfo{}, ok, err
	}
	return AccountInfo{
		ID:            u.ID,
		Email:         u.Email,
		Name:          u.Name,
		EmailVerified: u.Verified,
	}, true, nil
}

func (a *IdentityAdapter) MarkEmailVerified(ctx context.Context, userID string, at time.Time) error {
	return a.Svc.MarkEmailVerified(ctx, userID, at)
}

func (a *IdentityAdapter) ResetPasswordByID(ctx context.Context, userID, newPassword string) error {
	return a.Svc.ResetPasswordByID(ctx, userID, newPassword)
}
