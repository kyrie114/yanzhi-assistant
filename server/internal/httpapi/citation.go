package httpapi

import (
	"context"
	"net/http"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/citation"
)

// CitationBackend 定义参考文献导出路由所需的后端接口。
type CitationBackend interface {
	Export(ctx context.Context, req citation.ExportRequest) (citation.ExportResult, error)
}

// WithCitations 为 httpapi 挂载参考文献批量导出能力。
func WithCitations(c CitationBackend) Option {
	return func(h *handler) {
		h.citations = c
	}
}

func (h *handler) registerCitationRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/citations/exports", h.exportCitations)
}

func (h *handler) exportCitations(w http.ResponseWriter, r *http.Request) {
	caller, ok := h.authorize(w, r, access.ActOpen)
	if !ok {
		return
	}
	var req struct {
		DocumentIDs []string `json:"document_ids"`
		Style       string   `json:"style"`
		GBTVersion  string   `json:"gbt_version"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	res, err := h.citations.Export(r.Context(), citation.ExportRequest{
		Owner:       caller.User.ID,
		DocumentIDs: req.DocumentIDs,
		Style:       req.Style,
		GBTVersion:  req.GBTVersion,
	})
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
