package httpapi

import (
	"context"
	"net/http"
	"time"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/notes"
)

// NoteBackend 定义单篇阅读要点生成、保存与历史版本查询所需的 HTTP 后端契约。
type NoteBackend interface {
	GenerateDraft(ctx context.Context, owner, docID, requestID string) (notes.Draft, error)
	SaveNote(ctx context.Context, owner, docID string, sections []notes.Section) (notes.Note, error)
	GetNote(ctx context.Context, owner, docID string) (*notes.Note, error)
	ListVersions(ctx context.Context, owner, noteID string) ([]notes.Version, error)
}

// WithNotes 为 httpapi 装配阅读要点接口。
func WithNotes(n NoteBackend) Option {
	return func(h *handler) {
		h.notes = n
	}
}

func (h *handler) registerNoteRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/documents/{id}/notes/drafts", h.draftDocumentNotes)
	mux.HandleFunc("POST /api/v1/documents/{id}/notes", h.saveDocumentNotes)
	mux.HandleFunc("GET /api/v1/documents/{id}/notes", h.getDocumentNotes)
	mux.HandleFunc("GET /api/v1/notes/{id}/versions", h.listNoteVersions)
}

func (h *handler) draftDocumentNotes(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(5 * time.Minute))
	draft, err := h.notes.GenerateDraft(r.Context(), caller.User.ID, r.PathValue("id"), requestID(r))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (h *handler) saveDocumentNotes(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req struct {
		Sections []notes.Section `json:"sections"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	saved, err := h.notes.SaveNote(r.Context(), caller.User.ID, r.PathValue("id"), req.Sections)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (h *handler) getDocumentNotes(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	note, err := h.notes.GetNote(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"note": note,
	})
}

func (h *handler) listNoteVersions(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	items, err := h.notes.ListVersions(r.Context(), caller.User.ID, r.PathValue("id"))
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if items == nil {
		items = []notes.Version{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}
