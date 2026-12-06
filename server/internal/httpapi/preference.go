package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/preference"
)

// PreferenceBackend 抽象使用偏好的列出、提出、确认与删除 HTTP 服务依赖。
type PreferenceBackend interface {
	List(ctx context.Context, ownerID string) ([]preference.Preference, error)
	CreateCandidate(ctx context.Context, ownerID string, in preference.CreateInput) (preference.Preference, error)
	Confirm(ctx context.Context, ownerID, id string) (preference.Preference, error)
	Delete(ctx context.Context, ownerID, id string) error
}

var _ PreferenceBackend = (*preference.Service)(nil)

func WithPreferences(p PreferenceBackend) Option {
	return func(h *handler) {
		h.prefs = p
	}
}

func (h *handler) registerPreferenceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/preferences", h.listPreferences)
	mux.HandleFunc("POST /api/v1/preferences", h.createPreference)
	mux.HandleFunc("POST /api/v1/preferences/{id}/confirm", h.confirmPreference)
	mux.HandleFunc("DELETE /api/v1/preferences/{id}", h.deletePreference)
}

func (h *handler) listPreferences(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActList)
	if !ok {
		return
	}
	if caller.User.Role == "admin" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []preference.Preference{}})
		return
	}
	items, err := h.prefs.List(r.Context(), caller.User.ID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) createPreference(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActCreate)
	if !ok {
		return
	}
	var in preference.CreateInput
	if err := decodeJSON(r, &in); err != nil {
		h.writeErr(w, r, err)
		return
	}
	created, err := h.prefs.CreateCandidate(r.Context(), caller.User.ID, in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *handler) confirmPreference(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	confirmed, err := h.prefs.Confirm(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, confirmed)
}

func (h *handler) deletePreference(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	if err := h.prefs.Delete(r.Context(), caller.User.ID, r.PathValue("id")); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
