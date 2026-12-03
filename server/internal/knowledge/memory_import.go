package knowledge

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/csv"
	"encoding/xml"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/ingest"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/platform/docreader"
	"yanzhi/server/internal/platform/fetch"
)

// MemoryTableColumn 描述内存文档抽取的表格列元数据。
type MemoryTableColumn struct {
	Name         string
	InferredType string
}

// MemoryTableSchema 描述内存文档抽取的表格结构及关联切块。
type MemoryTableSchema struct {
	DocumentID string
	Title      string
	PageNo     int
	Name       string
	ChunkID    string
	Columns    []MemoryTableColumn
}

// TableSchemas 返回授权范围内内存文档的表格结构摘要。
func (m *MemoryStore) TableSchemas(owner, docID string, allowedDocIDs []string) []MemoryTableSchema {
	m.mu.RLock()
	defer m.mu.RUnlock()

	var out []MemoryTableSchema
	for _, id := range allowedDocIDs {
		if docID != "" && id != docID {
			continue
		}
		d, ok := m.docs[id]
		if !ok || d.OwnerID != owner || d.Status != "ready" {
			continue
		}
		for _, tbl := range m.docTables[id] {
			cp := tbl
			cp.Title = d.Title
			cp.Columns = slices.Clone(tbl.Columns)
			out = append(out, cp)
		}
	}
	return out
}

// ImportFile 在内存模式接收多格式资料并立即完成可检索格式的解析与切块。
func (m *MemoryStore) ImportFile(ctx context.Context, owner, kbID string, meta UploadMeta, data []byte) (UploadResult, error) {
	sourceType, ok := DetectSourceType(meta.FileName)
	if !ok {
		m.mu.RLock()
		kb, kbExists := m.kbs[kbID]
		m.mu.RUnlock()
		if !kbExists || kb.OwnerID != owner {
			return UploadResult{}, apperr.ErrNotFound
		}
		if int64(len(data)) > apperr.MaxUploadBytes {
			return UploadResult{}, apperr.ErrFileTooLarge
		}
		return UploadResult{}, apperr.ErrUnsupported
	}
	if strings.TrimSpace(meta.Title) == "" {
		meta.Title = defaultTitleFromFile(meta.FileName)
	}
	if sourceType == "pdf" {
		return m.Upload(ctx, owner, kbID, meta, data)
	}
	return m.importMemoryBinary(owner, kbID, sourceType, "", meta, data)
}

// ImportURL 在内存模式校验 SSRF 并同步抓取公开网页正文；抓取失败将文档标记为失败（0 切块）。
func (m *MemoryStore) ImportURL(ctx context.Context, owner, kbID string, in ImportURLInput) (UploadResult, error) {
	rawURL := strings.TrimSpace(in.URL)
	m.mu.RLock()
	kb, ok := m.kbs[kbID]
	m.mu.RUnlock()
	if !ok || kb.OwnerID != owner {
		return UploadResult{}, apperr.ErrNotFound
	}
	if err := fetch.CheckSubmission(ctx, rawURL); err != nil {
		return UploadResult{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defaultTitleFromURL(rawURL)
	}
	if title == "" || len([]rune(title)) > 500 {
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "题名不能为空，且不超过 500 个字符", map[string]any{"field": "title"})
	}

	now := m.clock.Now().UTC()
	id := uuid.NewString()
	phys := false
	urlCopy := rawURL
	rec := docRecord{
		ID:               id,
		OwnerID:          owner,
		KBID:             kbID,
		SourceType:       "url",
		Title:            title,
		Authors:          []string{},
		HasPhysicalPages: &phys,
		Status:           "pending",
		SkippedPages:     []int{},
		SourceURL:        &urlCopy,
		CreatedAt:        now,
		UpdatedAt:        now,
	}

	fetchCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	body, fetchErr := ingest.FetchWebPage(fetchCtx, rawURL, nil)
	if fetchErr != nil {
		reason := fetchErr.Error()
		rec.Status = "failed"
		rec.FailureReason = &reason
		m.mu.Lock()
		m.docs[id] = rec
		out := m.toDoc(rec, true)
		m.mu.Unlock()
		return UploadResult{Status: 201, Doc: out}, nil
	}

	rec.SizeBytes = int64(len(body))
	pages, tables := extractMemoryContent("html", title, body)
	m.mu.Lock()
	m.docs[id] = rec
	m.mu.Unlock()
	if err := m.finalizeMemoryExtract(owner, id, pages, tables); err != nil {
		return UploadResult{}, err
	}
	doc, err := m.GetDoc(ctx, owner, id)
	return UploadResult{Status: 201, Doc: doc}, err
}

// ImportText 在内存模式接收手工录入文本并立即切块设为已完成。
func (m *MemoryStore) ImportText(_ context.Context, owner, kbID string, in ImportTextInput) (UploadResult, error) {
	title := strings.TrimSpace(in.Title)
	if title == "" || len([]rune(title)) > 500 {
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "题名不能为空，且不超过 500 个字符", map[string]any{"field": "title"})
	}
	trimmed := strings.TrimSpace(in.Text)
	if trimmed == "" {
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "录入正文不能为空", map[string]any{"field": "text"})
	}
	data := []byte(trimmed)
	if int64(len(data)) > apperr.MaxUploadBytes {
		return UploadResult{}, apperr.ErrFileTooLarge
	}
	return m.importMemoryBinary(owner, kbID, "text", "", UploadMeta{
		FileName:  title + ".txt",
		Title:     title,
		RequestID: in.RequestID,
	}, data)
}

func (m *MemoryStore) importMemoryBinary(owner, kbID, sourceType, sourceURL string, meta UploadMeta, data []byte) (UploadResult, error) {
	m.mu.Lock()
	kb, ok := m.kbs[kbID]
	if !ok || kb.OwnerID != owner {
		m.mu.Unlock()
		return UploadResult{}, apperr.ErrNotFound
	}
	if int64(len(data)) > apperr.MaxUploadBytes {
		m.mu.Unlock()
		return UploadResult{}, apperr.ErrFileTooLarge
	}
	if len(data) == 0 {
		m.mu.Unlock()
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "文件内容不能为空", map[string]any{"field": "file"})
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" || len([]rune(title)) > 500 {
		m.mu.Unlock()
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "题名不能为空，且不超过 500 个字符", map[string]any{"field": "title"})
	}
	if meta.Authors == nil {
		meta.Authors = []string{}
	}
	sum := cryptobox.SHA256Hex(data)
	hash := cryptobox.SHA256Hex(append(append([]byte(sum), []byte(kbID+title+meta.Venue+cleanPath(meta.RelativePath))...), mustJSON(meta.Authors)...))
	if meta.IdempotencyKey != "" {
		idempKey := owner + ":" + meta.IdempotencyKey
		if rec, exists := m.idempotency[idempKey]; exists {
			if m.clock.Now().UTC().Sub(rec.CreatedAt) > 24*time.Hour {
				delete(m.idempotency, idempKey)
			} else if rec.RequestHash != hash {
				m.mu.Unlock()
				return UploadResult{}, apperr.ErrIdempotency
			} else if doc, exists := m.docs[rec.DocID]; exists && doc.OwnerID == owner {
				out := UploadResult{Status: rec.StatusCode, Doc: m.toDoc(doc, true)}
				m.mu.Unlock()
				return out, nil
			}
		}
	}
	if ownerSha, ok := m.shaIndex[owner]; ok {
		if existingID, found := ownerSha[sum]; found {
			if existingDoc, exists := m.docs[existingID]; exists && existingDoc.Status != "failed" {
				m.mu.Unlock()
				return UploadResult{}, apperr.WithDetails("DUPLICATE_DOCUMENT", "资料已存在", map[string]any{
					"document_id": existingDoc.ID,
					"kb_id":       existingDoc.KBID,
				})
			}
		}
	}
	if err := m.reserveStorage(owner, int64(len(data)), apperr.QuotaBytes); err != nil {
		m.mu.Unlock()
		return UploadResult{}, err
	}
	id := uuid.NewString()
	storageKey := owner + "/" + id
	if err := m.blobs.Put(storageKey, data); err != nil {
		_ = m.releaseStorage(owner, int64(len(data)))
		m.mu.Unlock()
		return UploadResult{}, err
	}
	now := m.clock.Now().UTC()
	phys := false
	pageCnt := 1
	rec := docRecord{
		ID:               id,
		OwnerID:          owner,
		KBID:             kbID,
		SourceType:       sourceType,
		Title:            title,
		Authors:          meta.Authors,
		Year:             meta.Year,
		Venue:            cleanStrPtr(meta.Venue),
		RelativePath:     cleanStrPtr(cleanPath(meta.RelativePath)),
		SourceURL:        cleanStrPtr(sourceURL),
		Status:           "pending",
		SHA256:           sum,
		SizeBytes:        int64(len(data)),
		StorageKey:       storageKey,
		PageCount:        &pageCnt,
		HasPhysicalPages: &phys,
		SkippedPages:     []int{},
		CreatedAt:        now,
		UpdatedAt:        now,
	}
	m.docs[id] = rec
	if m.shaIndex[owner] == nil {
		m.shaIndex[owner] = make(map[string]string)
	}
	m.shaIndex[owner][sum] = id
	if meta.IdempotencyKey != "" {
		m.idempotency[owner+":"+meta.IdempotencyKey] = idempotencyRecord{
			ID:          uuid.NewString(),
			UserID:      owner,
			Key:         meta.IdempotencyKey,
			RequestHash: hash,
			DocID:       id,
			StatusCode:  201,
			CreatedAt:   now,
		}
	}
	m.mu.Unlock()

	if sourceType != "image" && sourceType != "audio" {
		pages, tables := extractMemoryContent(sourceType, meta.FileName, data)
		if err := m.finalizeMemoryExtract(owner, id, pages, tables); err != nil {
			return UploadResult{}, err
		}
	}
	doc, err := m.GetDoc(context.Background(), owner, id)
	return UploadResult{Status: 201, Doc: doc}, err
}

func (m *MemoryStore) finalizeMemoryExtract(owner, docID string, pages []docreader.Page, tables []MemoryTableSchema) error {
	chunks, parents := ingest.Pack(pages, ingest.DefaultConfig())
	if len(chunks) == 0 {
		reason := apperr.MsgRecognize
		return m.SetDocStatusForTest(owner, docID, "failed", &reason)
	}
	memParents := make([]MemoryParentChunk, len(parents))
	parentIDs := make([]string, len(parents))
	for i, p := range parents {
		parentIDs[i] = uuid.NewString()
		memParents[i] = MemoryParentChunk{
			ID:        parentIDs[i],
			PageStart: p.PageStart,
			Text:      p.Text,
		}
	}
	memChunks := make([]MemoryChunkInput, len(chunks))
	for i, c := range chunks {
		pid := parentIDs[0]
		if c.ParentIndex >= 0 && c.ParentIndex < len(parentIDs) {
			pid = parentIDs[c.ParentIndex]
		}
		memChunks[i] = MemoryChunkInput{
			ID:             uuid.NewString(),
			ParentID:       pid,
			Kind:           c.Kind,
			PageStart:      c.PageStart,
			ParagraphIndex: c.ParagraphIndex,
			Text:           c.Text,
			VersionNo:      1,
		}
	}
	if err := m.SeedChunks(owner, docID, 1, memParents, memChunks); err != nil {
		return err
	}
	if len(tables) > 0 {
		m.mu.Lock()
		for i := range tables {
			tables[i].DocumentID = docID
			for j, ch := range memChunks {
				if ch.PageStart == tables[i].PageNo && ch.Kind == "table" {
					tables[i].ChunkID = memChunks[j].ID
					break
				}
			}
			if tables[i].ChunkID == "" && len(memChunks) > 0 {
				tables[i].ChunkID = memChunks[0].ID
			}
		}
		m.docTables[docID] = tables
		m.mu.Unlock()
	}
	return m.SetDocStatus(owner, docID, "ready")
}

var (
	skipHTMLBlockRes = []*regexp.Regexp{
		regexp.MustCompile(`(?is)<script[^>]*>.*?</script>`),
		regexp.MustCompile(`(?is)<style[^>]*>.*?</style>`),
		regexp.MustCompile(`(?is)<noscript[^>]*>.*?</noscript>`),
		regexp.MustCompile(`(?is)<iframe[^>]*>.*?</iframe>`),
		regexp.MustCompile(`(?is)<svg[^>]*>.*?</svg>`),
	}
	htmlTagRe = regexp.MustCompile(`(?s)<[^>]+>`)
)

func stripHTMLScripts(raw string) string {
	out := raw
	for _, re := range skipHTMLBlockRes {
		out = re.ReplaceAllString(out, " ")
	}
	return out
}

func extractMemoryContent(sourceType, fileName string, data []byte) ([]docreader.Page, []MemoryTableSchema) {
	switch sourceType {
	case "markdown", "text":
		text := strings.TrimSpace(strings.ReplaceAll(string(data), "\r\n", "\n"))
		if text == "" {
			return nil, nil
		}
		parts := strings.Split(text, "\n\n")
		var blocks []docreader.Block
		for _, part := range parts {
			p := strings.TrimSpace(part)
			if p != "" {
				blocks = append(blocks, docreader.Block{Kind: "paragraph", Text: p})
			}
		}
		return []docreader.Page{{PageNo: 1, Blocks: blocks}}, nil
	case "html":
		cleaned := stripHTMLScripts(string(data))
		cleaned = strings.ReplaceAll(cleaned, "</p>", "\n\n")
		cleaned = strings.ReplaceAll(cleaned, "</tr>", "\n")
		cleaned = htmlTagRe.ReplaceAllString(cleaned, " ")
		text := strings.TrimSpace(cleaned)
		if text == "" {
			return nil, nil
		}
		return []docreader.Page{{PageNo: 1, Blocks: []docreader.Block{{Kind: "paragraph", Text: text}}}}, nil
	case "csv":
		r := csv.NewReader(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
		rows, _ := r.ReadAll()
		return rowsToMemoryPage(rows, strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName)))
	case "xlsx":
		return extractZipXLSX(data, strings.TrimSuffix(filepath.Base(fileName), filepath.Ext(fileName)))
	case "docx", "pptx", "epub":
		return extractZipText(data)
	default:
		return nil, nil
	}
}

func rowsToMemoryPage(rows [][]string, name string) ([]docreader.Page, []MemoryTableSchema) {
	if len(rows) == 0 {
		return nil, nil
	}
	var lines []string
	for _, r := range rows {
		var cells []string
		for _, c := range r {
			cells = append(cells, strings.TrimSpace(c))
		}
		lines = append(lines, strings.Join(cells, " | "))
	}
	text := strings.TrimSpace(strings.Join(lines, "\n"))
	if text == "" {
		return nil, nil
	}
	if strings.TrimSpace(name) == "" {
		name = "table"
	}
	var cols []MemoryTableColumn
	for idx, header := range rows[0] {
		h := strings.TrimSpace(header)
		if h == "" {
			h = fmt.Sprintf("col_%d", idx+1)
		}
		cols = append(cols, MemoryTableColumn{Name: h, InferredType: "text"})
	}
	return []docreader.Page{{PageNo: 1, Blocks: []docreader.Block{{Kind: "table", Text: text}}}},
		[]MemoryTableSchema{{PageNo: 1, Name: name, Columns: cols}}
}

func extractZipXLSX(data []byte, name string) ([]docreader.Page, []MemoryTableSchema) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(rc)
		rc.Close()
		files[f.Name] = b
	}
	var shared []string
	if rawSS, ok := files["xl/sharedStrings.xml"]; ok {
		dec := xml.NewDecoder(bytes.NewReader(rawSS))
		var cur strings.Builder
		inT := false
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if t.Name.Local == "si" {
					cur.Reset()
				} else if t.Name.Local == "t" {
					inT = true
				}
			case xml.EndElement:
				if t.Name.Local == "t" {
					inT = false
				} else if t.Name.Local == "si" {
					shared = append(shared, cur.String())
				}
			case xml.CharData:
				if inT {
					cur.Write(t)
				}
			}
		}
	}
	var sheets []string
	for k := range files {
		if strings.HasPrefix(k, "xl/worksheets/sheet") && strings.HasSuffix(k, ".xml") {
			sheets = append(sheets, k)
		}
	}
	sort.Strings(sheets)
	var rows [][]string
	for _, sName := range sheets {
		dec := xml.NewDecoder(bytes.NewReader(files[sName]))
		var curRow []string
		var cType, val string
		inV, inT := false, false
		for {
			tok, err := dec.Token()
			if err != nil {
				break
			}
			switch t := tok.(type) {
			case xml.StartElement:
				switch t.Name.Local {
				case "row":
					curRow = nil
				case "c":
					cType = ""
					val = ""
					for _, a := range t.Attr {
						if a.Name.Local == "t" {
							cType = a.Value
						}
					}
				case "v":
					inV = true
				case "t":
					inT = true
				}
			case xml.EndElement:
				switch t.Name.Local {
				case "v":
					inV = false
				case "t":
					inT = false
				case "c":
					if cType == "s" {
						var idx int
						_, _ = fmt.Sscanf(val, "%d", &idx)
						if idx >= 0 && idx < len(shared) {
							val = shared[idx]
						}
					}
					curRow = append(curRow, val)
				case "row":
					if len(curRow) > 0 {
						rows = append(rows, curRow)
					}
				}
			case xml.CharData:
				if inV || inT {
					val += string(t)
				}
			}
		}
	}
	return rowsToMemoryPage(rows, name)
}

func extractZipText(data []byte) ([]docreader.Page, []MemoryTableSchema) {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, nil
	}
	var out []string
	for _, f := range zr.File {
		lower := strings.ToLower(f.Name)
		if !strings.HasSuffix(lower, ".xml") && !strings.HasSuffix(lower, ".xhtml") && !strings.HasSuffix(lower, ".html") {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(rc, 2<<20))
		rc.Close()
		txt := strings.TrimSpace(htmlTagRe.ReplaceAllString(stripHTMLScripts(string(b)), " "))
		if txt != "" {
			out = append(out, txt)
		}
	}
	joined := strings.TrimSpace(strings.Join(out, "\n\n"))
	if joined == "" {
		return nil, nil
	}
	return []docreader.Page{{PageNo: 1, Blocks: []docreader.Block{{Kind: "paragraph", Text: joined}}}}, nil
}
