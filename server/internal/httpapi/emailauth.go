package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/emailauth"
)

// EmailAuthBackend exposes FR-24 verification and password reset operations to httpapi.
type EmailAuthBackend interface {
	SendVerification(ctx context.Context, userID string) (alreadyVerified bool, dispatched bool, err error)
	ConfirmVerification(ctx context.Context, rawToken string) error
	RequestPasswordReset(ctx context.Context, email string) error
	ConfirmPasswordReset(ctx context.Context, rawToken, newPassword string) error
}

var _ EmailAuthBackend = (*emailauth.Service)(nil)

func WithEmailAuth(e EmailAuthBackend) Option {
	return func(h *handler) {
		h.emailAuth = e
	}
}

func (h *handler) registerEmailAuthRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/email-verifications", h.resendEmailVerification)
	mux.HandleFunc("POST /api/v1/auth/email-verifications/confirm", h.confirmEmailVerification)
	mux.HandleFunc("POST /api/v1/auth/password-resets", h.requestPasswordReset)
	mux.HandleFunc("POST /api/v1/auth/password-resets/confirm", h.confirmPasswordReset)
}

func (h *handler) resendEmailVerification(w http.ResponseWriter, r *http.Request) {
	caller, err := h.caller(r)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	already, dispatched, err := h.emailAuth.SendVerification(r.Context(), caller.User.ID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	msg := "验证邮件已发送，请查收邮箱"
	if already {
		msg = "邮箱已完成验证"
	} else if !dispatched {
		msg = "验证邮件未发出，请稍后重试"
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"already_verified": already,
		"email_dispatched": dispatched,
		"message":          msg,
	})
}

func (h *handler) confirmEmailVerification(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	if err := h.emailAuth.ConfirmVerification(r.Context(), req.Token); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"email_verified": true,
		"message":        "邮箱验证成功",
	})
}

func (h *handler) requestPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	if err := h.emailAuth.RequestPasswordReset(r.Context(), req.Email); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "如果该邮箱已注册并完成验证，将收到重置邮件",
	})
}

func (h *handler) confirmPasswordReset(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token       string `json:"token"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	if err := h.emailAuth.ConfirmPasswordReset(r.Context(), req.Token, req.NewPassword); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"message": "密码已重置，请使用新密码登录",
	})
}

func (h *handler) writeRegisterResult(
	w http.ResponseWriter,
	r *http.Request,
	id, email, name, role string,
	emailVerified bool,
	storageBytes int64,
	fallbackBody any,
) {
	if h.emailAuth == nil {
		writeJSON(w, http.StatusCreated, fallbackBody)
		return
	}
	_, dispatched, _ := h.emailAuth.SendVerification(r.Context(), id)
	resp := map[string]any{
		"id":               id,
		"email":            email,
		"name":             name,
		"role":             role,
		"email_verified":   emailVerified,
		"storage_bytes":    storageBytes,
		"email_dispatched": dispatched,
	}
	if !dispatched {
		resp["message"] = "账号已创建，验证邮件未发出，请登录后重发"
	}
	writeJSON(w, http.StatusCreated, resp)
}
