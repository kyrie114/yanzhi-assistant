package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/faq"
)

// FAQBackend 定义单库 FAQ 列表、新增、替换与删除所需的 HTTP 后端契约。
type FAQBackend interface {
	ListByKB(ctx context.Context, owner, kbID string) ([]faq.Item, error)
	Create(ctx context.Context, owner, kbID string, in faq.Input) (faq.Item, error)
	Update(ctx context.Context, owner, faqID string, in faq.Input) (faq.Item, error)
	Delete(ctx context.Context, owner, faqID string) error
}

// WithFAQ 为 httpapi 装配 FAQ 维护接口。
func WithFAQ(f FAQBackend) Option {
	return func(h *handler) {
		h.faq = f
	}
}

func (h *handler) registerFAQRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/kbs/{kb_id}/faqs", h.listKBFAQs)
	mux.HandleFunc("POST /api/v1/kbs/{kb_id}/faqs", h.createKBFAQ)
	mux.HandleFunc("PUT /api/v1/faqs/{id}", h.updateFAQ)
	mux.HandleFunc("DELETE /api/v1/faqs/{id}", h.deleteFAQ)
}

func (h *handler) listKBFAQs(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.faq.ListByKB(r.Context(), caller.User.ID, r.PathValue("kb_id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if items == nil {
		items = []faq.Item{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (h *handler) createKBFAQ(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req faq.Input
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	item, err := h.faq.Create(r.Context(), caller.User.ID, r.PathValue("kb_id"), req)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (h *handler) updateFAQ(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req faq.Input
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	item, err := h.faq.Update(r.Context(), caller.User.ID, r.PathValue("id"), req)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (h *handler) deleteFAQ(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	if err := h.faq.Delete(r.Context(), caller.User.ID, r.PathValue("id")); err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{
		"deleted": true,
	})
}
