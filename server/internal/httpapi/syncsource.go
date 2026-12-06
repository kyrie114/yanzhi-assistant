package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/syncsource"
)

// SyncSourceBackend 抽象来源同步（网页地址 / RSS）HTTP 服务依赖。
type SyncSourceBackend interface {
	CreateSource(ctx context.Context, ownerID, kbID string, in syncsource.CreateInput) (syncsource.Source, error)
	ListSources(ctx context.Context, ownerID, kbID string) ([]syncsource.Source, error)
	DeleteSource(ctx context.Context, ownerID, sourceID string) error
	SyncSource(ctx context.Context, ownerID, sourceID, reqID string) (syncsource.SyncResult, error)
}

var _ SyncSourceBackend = (*syncsource.Service)(nil)

func WithSyncSources(s SyncSourceBackend) Option {
	return func(h *handler) {
		h.syncSources = s
	}
}

func (h *handler) registerSyncSourceRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/kbs/{kb_id}/sync-sources", h.listSyncSources)
	mux.HandleFunc("POST /api/v1/kbs/{kb_id}/sync-sources", h.createSyncSource)
	mux.HandleFunc("POST /api/v1/sync-sources/{id}/sync", h.runSyncSource)
	mux.HandleFunc("DELETE /api/v1/sync-sources/{id}", h.deleteSyncSource)
}

func (h *handler) listSyncSources(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.syncSources.ListSources(r.Context(), caller.User.ID, r.PathValue("kb_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) createSyncSource(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var in syncsource.CreateInput
	if err := decodeJSON(r, &in); err != nil {
		h.writeErr(w, r, err)
		return
	}
	created, err := h.syncSources.CreateSource(r.Context(), caller.User.ID, r.PathValue("kb_id"), in)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

func (h *handler) runSyncSource(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	res, err := h.syncSources.SyncSource(r.Context(), caller.User.ID, r.PathValue("id"), requestID(r))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) deleteSyncSource(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	if err := h.syncSources.DeleteSource(r.Context(), caller.User.ID, r.PathValue("id")); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{})
}
