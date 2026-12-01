package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/wiki"
)

// WikiBackend 定义知识库 Wiki 模块所需的 HTTP 服务契约。
type WikiBackend interface {
	StartGeneration(ctx context.Context, owner, kbID string) (wiki.Generation, error)
	GetGeneration(ctx context.Context, owner, kbID, genID string) (wiki.Generation, error)
	ListPages(ctx context.Context, owner, kbID string) ([]wiki.PageSummary, error)
	GetPage(ctx context.Context, owner, pageID string) (wiki.PageDetail, error)
	UpdatePage(ctx context.Context, owner, pageID string, in wiki.UpdatePageInput) (wiki.PageDetail, error)
	ListVersions(ctx context.Context, owner, pageID string) ([]wiki.PageVersion, error)
	RestoreVersion(ctx context.Context, owner, pageID, versionID string) (wiki.PageDetail, error)
}

// WithWiki 注入知识库 Wiki 服务依赖（FR-16）。
func WithWiki(w WikiBackend) Option {
	return func(h *handler) {
		h.wiki = w
	}
}

func (h *handler) registerWikiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/kbs/{kb_id}/wiki/generations", h.startWikiGeneration)
	mux.HandleFunc("GET /api/v1/kbs/{kb_id}/wiki/generations/{id}", h.getWikiGeneration)
	mux.HandleFunc("GET /api/v1/kbs/{kb_id}/wiki/pages", h.listWikiPages)
	mux.HandleFunc("GET /api/v1/wiki/pages/{id}", h.getWikiPage)
	mux.HandleFunc("PUT /api/v1/wiki/pages/{id}", h.putWikiPage)
	mux.HandleFunc("GET /api/v1/wiki/pages/{id}/versions", h.listWikiVersions)
	mux.HandleFunc("POST /api/v1/wiki/pages/{id}/versions/{version_id}/restore", h.restoreWikiVersion)
}

func (h *handler) startWikiGeneration(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	gen, err := h.wiki.StartGeneration(r.Context(), caller.User.ID, r.PathValue("kb_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, gen)
}

func (h *handler) getWikiGeneration(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	gen, err := h.wiki.GetGeneration(r.Context(), caller.User.ID, r.PathValue("kb_id"), r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, gen)
}

func (h *handler) listWikiPages(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.wiki.ListPages(r.Context(), caller.User.ID, r.PathValue("kb_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) getWikiPage(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	page, err := h.wiki.GetPage(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *handler) putWikiPage(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req wiki.UpdatePageInput
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	page, err := h.wiki.UpdatePage(r.Context(), caller.User.ID, r.PathValue("id"), req)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (h *handler) listWikiVersions(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.wiki.ListVersions(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) restoreWikiVersion(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	page, err := h.wiki.RestoreVersion(r.Context(), caller.User.ID, r.PathValue("id"), r.PathValue("version_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}
