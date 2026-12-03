package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
)

func (h *handler) importResource(w http.ResponseWriter, r *http.Request) {
	caller, err := h.caller(r)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	if !h.checkGate(w, r, caller, access.ActUpload) {
		return
	}
	kbID := r.PathValue("kb_id")
	if _, err := h.kb.GetKB(r.Context(), caller.User.ID, kbID); err != nil {
		h.writeErr(w, r, apperr.ErrNotFound)
		return
	}

	ct := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
	if strings.HasPrefix(ct, "multipart/form-data") {
		h.importMultipart(w, r, caller, kbID)
		return
	}

	var req struct {
		URL   string `json:"url"`
		Title string `json:"title"`
		Text  string `json:"text"`
	}
	if err := decodeJSON(r, &req); err != nil {
		h.writeErr(w, r, err)
		return
	}
	var res knowledge.UploadResult
	switch {
	case strings.TrimSpace(req.URL) != "":
		res, err = h.kb.ImportURL(r.Context(), caller.User.ID, kbID, knowledge.ImportURLInput{
			URL:       req.URL,
			Title:     req.Title,
			RequestID: requestID(r),
		})
	case strings.TrimSpace(req.Text) != "":
		res, err = h.kb.ImportText(r.Context(), caller.User.ID, kbID, knowledge.ImportTextInput{
			Title:     req.Title,
			Text:      req.Text,
			RequestID: requestID(r),
		})
	default:
		h.writeErr(w, r, apperr.WithDetails("VALIDATION_ERROR", "请提供上传文件、网页地址或录入正文", map[string]any{"field": "body"}))
		return
	}
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, res.Status, res.Doc)
}

func (h *handler) importMultipart(w http.ResponseWriter, r *http.Request, caller account.Caller, kbID string) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(2 * time.Minute))
	_ = rc.SetWriteDeadline(time.Now().Add(2 * time.Minute))

	mr, err := r.MultipartReader()
	if err != nil {
		h.writeErr(w, r, &account.ValidationError{Details: map[string]string{"file": "请求需要是 multipart/form-data"}})
		return
	}

	var fileData []byte
	var fileName string
	var title, venue, relPath string
	var authors []string
	var year *int

	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			h.writeErr(w, r, &account.ValidationError{Details: map[string]string{"body": "无法读取上传内容"}})
			return
		}
		formName := part.FormName()
		if formName == "file" {
			fileName = part.FileName()
			var buf bytes.Buffer
			lr := io.LimitReader(part, apperr.MaxUploadBytes+1)
			n, err := buf.ReadFrom(lr)
			if err != nil && !errors.Is(err, io.EOF) {
				h.writeErr(w, r, &account.ValidationError{Details: map[string]string{"file": "文件读取失败"}})
				return
			}
			if n > apperr.MaxUploadBytes {
				h.writeErr(w, r, apperr.ErrFileTooLarge)
				return
			}
			fileData = buf.Bytes()
		} else {
			partBytes, _ := io.ReadAll(io.LimitReader(part, 1<<20))
			val := string(partBytes)
			switch formName {
			case "title":
				title = val
			case "venue":
				venue = val
			case "relative_path":
				relPath = val
			case "authors":
				val = strings.TrimSpace(val)
				if val != "" {
					var arr []string
					if err := json.Unmarshal([]byte(val), &arr); err != nil {
						h.writeErr(w, r, apperr.WithDetails("VALIDATION_ERROR", "作者需要是 JSON 数组字符串", map[string]any{"field": "authors"}))
						return
					}
					authors = arr
				}
			case "year":
				val = strings.TrimSpace(val)
				if val != "" {
					y, err := strconv.Atoi(val)
					if err != nil || y < 0 || y > 3000 {
						h.writeErr(w, r, apperr.WithDetails("VALIDATION_ERROR", "年份不正确", map[string]any{"field": "year"}))
						return
					}
					year = &y
				}
			}
		}
	}

	if len(fileData) == 0 && fileName == "" {
		h.writeErr(w, r, &account.ValidationError{Details: map[string]string{"file": "文件不能为空"}})
		return
	}

	res, err := h.kb.ImportFile(r.Context(), caller.User.ID, kbID, knowledge.UploadMeta{
		FileName:       fileName,
		Title:          title,
		Authors:        authors,
		Year:           year,
		Venue:          venue,
		RelativePath:   relPath,
		IdempotencyKey: r.Header.Get("Idempotency-Key"),
		RequestID:      requestID(r),
	}, fileData)
	if err != nil {
		h.writeErr(w, r, err)
		return
	}
	writeJSON(w, res.Status, res.Doc)
}

func downloadMimeAndExt(sourceType string, data []byte) (string, string) {
	switch sourceType {
	case "markdown":
		return "text/markdown; charset=utf-8", ".md"
	case "text":
		return "text/plain; charset=utf-8", ".txt"
	case "html":
		return "text/html; charset=utf-8", ".html"
	case "csv":
		return "text/csv; charset=utf-8", ".csv"
	case "docx":
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", ".docx"
	case "pptx":
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation", ".pptx"
	case "xlsx":
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", ".xlsx"
	case "epub":
		return "application/epub+zip", ".epub"
	case "image":
		return http.DetectContentType(data), ""
	case "audio":
		return "application/octet-stream", ""
	default:
		return "application/octet-stream", ""
	}
}
