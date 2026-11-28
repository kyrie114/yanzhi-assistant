package httpapi

import (
	"context"
	"net/http"
	"strconv"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/chunks"
)

// ChunkBackend 定义切块列表、修订保存与修订历史读取所需的 HTTP 后端契约。
type ChunkBackend interface {
	List(ctx context.Context, owner, docID string, page, size int) ([]chunks.ChunkItem, int, error)
	Update(ctx context.Context, req chunks.UpdateRequest) (chunks.ChunkItem, error)
	ListRevisions(ctx context.Context, owner, docID, chunkID string) ([]chunks.Revision, error)
}

// WithChunks 为 httpapi 装配切块列表与修订接口。
func WithChunks(c ChunkBackend) Option {
	return func(h *handler) {
		h.chunks = c
	}
}

func (h *handler) registerChunkRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/documents/{id}/chunks", h.listDocumentChunks)
	mux.HandleFunc("PATCH /api/v1/documents/{id}/chunks/{chunk_id}", h.patchDocumentChunk)
	mux.HandleFunc("GET /api/v1/documents/{id}/chunks/{chunk_id}/revisions", h.listChunkRevisions)
}

func (h *handler) listDocumentChunks(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	page := 1
	if p, err := strconv.Atoi(r.URL.Query().Get("page")); err == nil && p > 0 {
		page = p
	}
	pageSize := 20
	if s, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && s > 0 && s <= 100 {
		pageSize = s
	}
	items, total, err := h.chunks.List(r.Context(), caller.User.ID, r.PathValue("id"), page, pageSize)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if items == nil {
		items = []chunks.ChunkItem{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items":     items,
		"page":      page,
		"page_size": pageSize,
		"total":     total,
	})
}

func (h *handler) patchDocumentChunk(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req struct {
		Text string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	updated, err := h.chunks.Update(r.Context(), chunks.UpdateRequest{
		Owner:     caller.User.ID,
		DocID:     r.PathValue("id"),
		ChunkID:   r.PathValue("chunk_id"),
		Text:      req.Text,
		RequestID: requestID(r),
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *handler) listChunkRevisions(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.chunks.ListRevisions(r.Context(), caller.User.ID, r.PathValue("id"), r.PathValue("chunk_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if items == nil {
		items = []chunks.Revision{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}
