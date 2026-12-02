package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/research"
)

// ResearchBackend 定义深度查阅 HTTP 与 SSE 接口契约。
type ResearchBackend interface {
	StartTask(ctx context.Context, owner, reqID string, in research.StartInput) (research.Task, error)
	GetTask(ctx context.Context, owner, taskID string) (research.Task, error)
	ListTasks(ctx context.Context, owner string, limit int) ([]research.Task, error)
	StopTask(ctx context.Context, owner, taskID string) error
	SubscribeEvents(ctx context.Context, owner, taskID string) (*research.StreamSubscription, error)
}

var _ ResearchBackend = (*research.Service)(nil)

// WithResearch 注入深度查阅服务依赖（FR-14）。
func WithResearch(r ResearchBackend) Option {
	return func(h *handler) {
		h.research = r
	}
}

func (h *handler) registerResearchRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/research-tasks", h.startResearchTask)
	mux.HandleFunc("GET /api/v1/research-tasks", h.listResearchTasks)
	mux.HandleFunc("GET /api/v1/research-tasks/{id}", h.getResearchTask)
	mux.HandleFunc("GET /api/v1/research-tasks/{id}/events", h.streamResearchEvents)
	mux.HandleFunc("POST /api/v1/research-tasks/{id}/stop", h.stopResearchTask)
}

func (h *handler) startResearchTask(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActAsk)
	if !ok {
		return
	}
	var req research.StartInput
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	task, err := h.research.StartTask(r.Context(), caller.User.ID, requestID(r), req)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, task)
}

func (h *handler) listResearchTasks(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActList)
	if !ok {
		return
	}
	items, err := h.research.ListTasks(r.Context(), caller.User.ID, 20)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if items == nil {
		items = []research.Task{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

func (h *handler) getResearchTask(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	task, err := h.research.GetTask(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *handler) stopResearchTask(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	if err := h.research.StopTask(r.Context(), caller.User.ID, r.PathValue("id")); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"stopped": true})
}

func (h *handler) streamResearchEvents(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	sub, err := h.research.SubscribeEvents(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeResearchSSE(w, r, sub)
}

func writeResearchSSE(w http.ResponseWriter, r *http.Request, sub *research.StreamSubscription) {
	_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	if f, ok := w.(http.Flusher); ok {
		f.Flush()
	}

	defer sub.Close()
	for {
		evt, ok := sub.Next(r.Context())
		if !ok {
			return
		}
		_, _ = fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", evt.Seq, evt.Name, evt.Data)
		if f, ok := w.(http.Flusher); ok {
			f.Flush()
		}
	}
}
