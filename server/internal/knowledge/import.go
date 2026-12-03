package knowledge

import (
	"context"
	"errors"
	"net/url"
	"path"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/ingest"
	"yanzhi/server/internal/jobs"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/platform/fetch"
)

// ImportURLInput 描述网页 URL 导入请求。
type ImportURLInput struct {
	URL       string
	Title     string
	RequestID string
}

// ImportTextInput 描述手工录入文本导入请求。
type ImportTextInput struct {
	Title     string
	Text      string
	RequestID string
}

// DetectSourceType 根据扩展名映射支持的资料来源类型。
func DetectSourceType(fileName string) (string, bool) {
	ext := strings.ToLower(strings.TrimSpace(path.Ext(strings.ReplaceAll(fileName, "\\", "/"))))
	switch ext {
	case ".pdf":
		return "pdf", true
	case ".docx":
		return "docx", true
	case ".pptx":
		return "pptx", true
	case ".xlsx":
		return "xlsx", true
	case ".csv":
		return "csv", true
	case ".epub":
		return "epub", true
	case ".html", ".htm":
		return "html", true
	case ".md", ".markdown":
		return "markdown", true
	case ".txt":
		return "text", true
	case ".png", ".jpg", ".jpeg", ".webp":
		return "image", true
	case ".mp3", ".wav", ".m4a":
		return "audio", true
	default:
		return "", false
	}
}

func defaultTitleFromFile(fileName string) string {
	base := path.Base(strings.ReplaceAll(strings.TrimSpace(fileName), "\\", "/"))
	if base == "" || base == "." || base == "/" {
		return "未命名资料"
	}
	ext := path.Ext(base)
	stem := strings.TrimSpace(strings.TrimSuffix(base, ext))
	if stem != "" {
		return stem
	}
	return base
}

func defaultTitleFromURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return strings.TrimSpace(rawURL)
	}
	seg := strings.Trim(path.Base(u.Path), "/")
	if seg != "" && seg != "." {
		if len([]rune(u.Host+" - "+seg)) <= 500 {
			return u.Host + " - " + seg
		}
	}
	if u.Host != "" {
		return u.Host
	}
	return strings.TrimSpace(rawURL)
}

// ImportFile 接收多格式文件导入；PDF 沿用 Upload 的 2~7 步校验。
func (s Service) ImportFile(ctx context.Context, owner, kbID string, meta UploadMeta, data []byte) (UploadResult, error) {
	sourceType, ok := DetectSourceType(meta.FileName)
	if !ok {
		var ownerMatch string
		err := s.Pool.QueryRow(ctx, `SELECT owner_id::text FROM knowledge_bases WHERE id = $1`, db.MustUUID(kbID)).Scan(&ownerMatch)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && ownerMatch != owner) {
			return UploadResult{}, apperr.ErrNotFound
		}
		if err != nil {
			return UploadResult{}, err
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
		return s.Upload(ctx, owner, kbID, meta, data)
	}
	return s.importBinaryPG(ctx, owner, kbID, sourceType, "", meta, data)
}

// ImportURL 对公开 http(s) 地址做提交期 SSRF 检查并入库异步抓取任务。
func (s Service) ImportURL(ctx context.Context, owner, kbID string, in ImportURLInput) (UploadResult, error) {
	var ownerMatch string
	err := s.Pool.QueryRow(ctx, `SELECT owner_id::text FROM knowledge_bases WHERE id = $1`, db.MustUUID(kbID)).Scan(&ownerMatch)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && ownerMatch != owner) {
		return UploadResult{}, apperr.ErrNotFound
	}
	if err != nil {
		return UploadResult{}, err
	}
	rawURL := strings.TrimSpace(in.URL)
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
	req := in.RequestID
	if _, ok := db.UUID(req); !ok {
		req = db.NewID()
	}
	id := db.NewID()
	var gen int64
	_ = s.Pool.QueryRow(ctx, `SELECT id FROM embedding_generations WHERE active LIMIT 1`).Scan(&gen)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return UploadResult{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO documents (
			id, owner_id, kb_id, source_type, title, authors, status, has_physical_pages, source_url,
			embedding_generation, created_at, updated_at
		) VALUES (
			$1, $2, $3, 'url', $4, '[]'::jsonb, 'pending', false, $5, $6, now(), now()
		)`, db.MustUUID(id), db.MustUUID(owner), db.MustUUID(kbID), title, rawURL, gen)
	if err != nil {
		return UploadResult{}, err
	}
	if err := jobs.InsertTx(ctx, tx, "ingest", owner, id, req, 10, 1); err != nil {
		return UploadResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return UploadResult{}, err
	}
	doc, err := s.GetDoc(ctx, owner, id)
	return UploadResult{Status: 201, Doc: doc}, err
}

// ImportText 将用户手工录入的文本保存为独立资料并进入切块索引队列。
func (s Service) ImportText(ctx context.Context, owner, kbID string, in ImportTextInput) (UploadResult, error) {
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
	return s.importBinaryPG(ctx, owner, kbID, "text", "", UploadMeta{
		FileName:  title + ".txt",
		Title:     title,
		RequestID: in.RequestID,
	}, data)
}

func (s Service) importBinaryPG(ctx context.Context, owner, kbID, sourceType, sourceURL string, meta UploadMeta, data []byte) (UploadResult, error) {
	var ownerMatch string
	err := s.Pool.QueryRow(ctx, `SELECT owner_id::text FROM knowledge_bases WHERE id = $1`, db.MustUUID(kbID)).Scan(&ownerMatch)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && ownerMatch != owner) {
		return UploadResult{}, apperr.ErrNotFound
	}
	if err != nil {
		return UploadResult{}, err
	}
	if int64(len(data)) > apperr.MaxUploadBytes {
		return UploadResult{}, apperr.ErrFileTooLarge
	}
	if len(data) == 0 {
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "文件内容不能为空", map[string]any{"field": "file"})
	}
	title := strings.TrimSpace(meta.Title)
	if title == "" || len([]rune(title)) > 500 {
		return UploadResult{}, apperr.WithDetails("VALIDATION_ERROR", "题名不能为空，且不超过 500 个字符", map[string]any{"field": "title"})
	}
	if meta.Authors == nil {
		meta.Authors = []string{}
	}
	var storage int64
	if err := s.Pool.QueryRow(ctx, `SELECT storage_bytes FROM users WHERE id = $1`, db.MustUUID(owner)).Scan(&storage); err != nil {
		return UploadResult{}, err
	}
	if storage+int64(len(data)) > apperr.QuotaBytes {
		return UploadResult{}, apperr.Quota(storage)
	}
	sum := cryptobox.SHA256Hex(data)
	var existing Existing
	var existingKey string
	err = s.Pool.QueryRow(ctx, `
		SELECT id::text, kb_id::text, status, COALESCE(storage_key, '')
		FROM documents WHERE owner_id = $1 AND sha256 = $2`, db.MustUUID(owner), sum).Scan(&existing.ID, &existing.KBID, &existing.Status, &existingKey)
	hasExisting := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return UploadResult{}, err
	}
	if hasExisting && existing.Status != "failed" {
		return UploadResult{}, apperr.WithDetails("DUPLICATE_DOCUMENT", "资料已存在", map[string]any{
			"document_id": existing.ID,
			"kb_id":       existing.KBID,
		})
	}
	hash := cryptobox.SHA256Hex(append(append([]byte(sum), []byte(kbID+title+meta.Venue+meta.RelativePath)...), mustJSON(meta.Authors)...))
	if meta.IdempotencyKey != "" {
		if replay, ok, err := s.replay(ctx, owner, meta.IdempotencyKey, hash); err != nil || ok {
			return replay, err
		}
	}
	req := meta.RequestID
	if _, ok := db.UUID(req); !ok {
		req = db.NewID()
	}
	if hasExisting && existing.Status == "failed" {
		if existingKey == "" {
			existingKey = owner + "/" + existing.ID
		}
		if err := s.Files.Put(existingKey, data); err != nil {
			return UploadResult{}, err
		}
		tx, err := s.Pool.Begin(ctx)
		if err != nil {
			return UploadResult{}, err
		}
		defer tx.Rollback(ctx)
		if err := ingest.DeleteDerived(ctx, tx, owner, existing.ID); err != nil {
			return UploadResult{}, err
		}
		tag, err := tx.Exec(ctx, `
			UPDATE documents SET status = 'pending', failure_reason = NULL, kb_id = $2, source_type = $3, title = $4,
				authors = $5, year = $6, venue = NULLIF($7, ''), relative_path = NULLIF($8, ''), source_url = NULLIF($9, ''),
				storage_key = $10, size_bytes = $11, has_physical_pages = false, cancel_requested = false, graph_status = NULL,
				graph_failure_reason = NULL, page_count = NULL, skipped_pages = '{}', updated_at = now()
			WHERE id = $1 AND owner_id = $12 AND status = 'failed'`,
			db.MustUUID(existing.ID), db.MustUUID(kbID), sourceType, title, mustJSON(meta.Authors), meta.Year, meta.Venue,
			cleanPath(meta.RelativePath), sourceURL, existingKey, len(data), db.MustUUID(owner))
		if err != nil {
			return UploadResult{}, err
		}
		if tag.RowsAffected() == 0 {
			return UploadResult{}, apperr.ErrDuplicateDoc
		}
		if err := jobs.InsertTx(ctx, tx, "ingest", owner, existing.ID, req, 10, 1); err != nil {
			return UploadResult{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return UploadResult{}, err
		}
		if err := s.remember(ctx, owner, meta.IdempotencyKey, hash, existing.ID, 200); err != nil {
			return UploadResult{}, err
		}
		doc, err := s.GetDoc(ctx, owner, existing.ID)
		return UploadResult{Status: 200, Doc: doc}, err
	}

	id := db.NewID()
	storageKey := owner + "/" + id
	if err := s.Files.Put(storageKey, data); err != nil {
		return UploadResult{}, err
	}
	var gen int64
	_ = s.Pool.QueryRow(ctx, `SELECT id FROM embedding_generations WHERE active LIMIT 1`).Scan(&gen)
	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		_ = s.Files.Delete(storageKey)
		return UploadResult{}, err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		INSERT INTO documents (
			id, owner_id, kb_id, source_type, title, authors, year, venue, relative_path, source_url,
			has_physical_pages, status, sha256, size_bytes, storage_key, embedding_generation, created_at, updated_at
		) VALUES (
			$1, $2, $3, $4, $5, $6, $7, NULLIF($8,''), NULLIF($9,''), NULLIF($10,''),
			false, 'pending', $11, $12, $13, $14, now(), now()
		)`,
		db.MustUUID(id), db.MustUUID(owner), db.MustUUID(kbID), sourceType, title, mustJSON(meta.Authors),
		meta.Year, meta.Venue, cleanPath(meta.RelativePath), sourceURL, sum, len(data), storageKey, gen)
	if err != nil {
		_ = s.Files.Delete(storageKey)
		var pe *pgconn.PgError
		if errors.As(err, &pe) && pe.Code == "23505" {
			return UploadResult{}, apperr.ErrDuplicateDoc
		}
		return UploadResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET storage_bytes = storage_bytes + $2 WHERE id = $1`, db.MustUUID(owner), len(data)); err != nil {
		_ = s.Files.Delete(storageKey)
		return UploadResult{}, err
	}
	if err := jobs.InsertTx(ctx, tx, "ingest", owner, id, req, 10, 1); err != nil {
		_ = s.Files.Delete(storageKey)
		return UploadResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		_ = s.Files.Delete(storageKey)
		return UploadResult{}, err
	}
	if err := s.remember(ctx, owner, meta.IdempotencyKey, hash, id, 201); err != nil {
		return UploadResult{}, err
	}
	doc, err := s.GetDoc(ctx, owner, id)
	return UploadResult{Status: 201, Doc: doc}, err
}
