package httpapi

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/observe"
)

// ObserveBackend 定义运行日志与文档入库进度的 HTTP 接口依赖。
type ObserveBackend interface {
	QueryLogs(ctx context.Context, role string, q observe.LogQuery) (observe.LogPage, error)
	GetIngestProgress(ctx context.Context, caller, docID string) (observe.IngestProgress, error)
}

// WithObserve 注入可观测性服务依赖（FR-23）。
func WithObserve(obs ObserveBackend) Option {
	return func(h *handler) {
		h.observe = obs
	}
}

func (h *handler) registerObserveRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/logs", h.adminLogs)
	mux.HandleFunc("GET /api/v1/documents/{id}/ingest", h.getDocumentIngest)
}

func (h *handler) adminLogs(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActAdmin)
	if !ok {
		return
	}
	qv := r.URL.Query()
	page := 1
	if rawPage := strings.TrimSpace(qv.Get("page")); rawPage != "" {
		parsed, err := strconv.Atoi(rawPage)
		if err != nil || parsed < 1 {
			h.writeErr(w, r, apperr.WithDetails("VALIDATION_ERROR", "页码格式不正确", map[string]any{"field": "page"}))
			return
		}
		page = parsed
	}
	q, err := observe.ParseLogQuery(qv.Get("type"), qv.Get("user_id"), qv.Get("from"), qv.Get("to"), page)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	res, err := h.observe.QueryLogs(r.Context(), caller.User.Role, q)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *handler) getDocumentIngest(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	prog, err := h.observe.GetIngestProgress(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, prog)
}
