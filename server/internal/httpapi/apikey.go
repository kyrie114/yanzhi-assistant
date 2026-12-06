package httpapi

import (
	"context"
	"net/http"
	"strings"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/apikey"
)

// APIKeyBackend 抽象受信任外部检索密钥的 HTTP 服务依赖。
type APIKeyBackend interface {
	CreateKey(ctx context.Context, ownerID, name string) (apikey.CreatedKey, error)
	ListKeys(ctx context.Context, ownerID string) ([]apikey.KeyRecord, error)
	RevokeKey(ctx context.Context, ownerID, keyID string) (apikey.KeyRecord, error)
	SearchWithKey(ctx context.Context, rawKey, reqID string, in apikey.SearchInput) (apikey.SearchResponse, error)
}

var _ APIKeyBackend = (*apikey.Service)(nil)

func WithAPIKeys(a APIKeyBackend) Option {
	return func(h *handler) {
		h.apiKeys = a
	}
}

func (h *handler) registerAPIKeyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/api-keys", h.listAPIKeys)
	mux.HandleFunc("POST /api/v1/api-keys", h.createAPIKey)
	mux.HandleFunc("POST /api/v1/api-keys/{id}/revoke", h.revokeAPIKey)
	mux.HandleFunc("POST /api/v1/external/search", h.externalSearch)
}

func (h *handler) listAPIKeys(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActList)
	if !ok {
		return
	}
	if caller.User.Role == "admin" {
		writeJSON(w, http.StatusOK, map[string]any{"items": []apikey.KeyRecord{}})
		return
	}
	items, err := h.apiKeys.ListKeys(r.Context(), caller.User.ID)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) createAPIKey(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActCreate)
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	created, err := h.apiKeys.CreateKey(r.Context(), caller.User.ID, req.Name)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *handler) revokeAPIKey(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	rec, err := h.apiKeys.RevokeKey(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (h *handler) externalSearch(w http.ResponseWriter, r *http.Request) {
	rawKey := extractExternalAPIKey(r)
	var in apikey.SearchInput
	if err := decodeJSON(r, &in); err != nil {
		h.writeErr(w, r, err)
		return
	}
	res, err := h.apiKeys.SearchWithKey(r.Context(), rawKey, requestID(r), in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func extractExternalAPIKey(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		if tok := strings.TrimSpace(auth[7:]); tok != "" {
			return tok
		}
	}
	return strings.TrimSpace(r.Header.Get("X-API-Key"))
}
