package wiki

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL wiki_* 表实现持久化知识库 Wiki 存储。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL Wiki 存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) ReadyKBChunks(ctx context.Context, owner, kbID string) (string, []ChunkSnapshot, error) {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return "", nil, apperr.ErrNotFound
	}
	var kbName string
	err := s.pool.QueryRow(ctx, `
		SELECT name FROM knowledge_bases WHERE id = $1 AND owner_id = $2`, kbUUID, ownerUUID).Scan(&kbName)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil, apperr.ErrNotFound
	}
	if err != nil {
		return "", nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text, d.id::text, d.title, c.page_start, c.text
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE d.kb_id = $1 AND d.owner_id = $2 AND d.status = 'ready'
		ORDER BY d.created_at ASC, d.id ASC, c.paragraph_index ASC, c.id ASC`,
		kbUUID, ownerUUID)
	if err != nil {
		return "", nil, err
	}
	defer rows.Close()

	var chunks []ChunkSnapshot
	for rows.Next() {
		var ch ChunkSnapshot
		if err := rows.Scan(&ch.ChunkID, &ch.DocumentID, &ch.Title, &ch.PageStart, &ch.Text); err != nil {
			return "", nil, err
		}
		chunks = append(chunks, ch)
	}
	return kbName, chunks, rows.Err()
}

func (s *PGStore) CreateGeneration(ctx context.Context, owner, kbID string, totalPages int) (Generation, error) {
	ownerUUID := db.MustUUID(owner)
	kbUUID := db.MustUUID(kbID)
	id := db.NewID()
	var createdAt time.Time
	err := s.pool.QueryRow(ctx, `
		INSERT INTO wiki_generations (id, kb_id, owner_id, status, total_pages, completed_pages, created_at)
		VALUES ($1, $2, $3, 'running', $4, 0, now())
		RETURNING created_at`, db.MustUUID(id), kbUUID, ownerUUID, totalPages).Scan(&createdAt)
	if err != nil {
		return Generation{}, err
	}
	return Generation{
		ID:         id,
		KBID:       kbID,
		Status:     GenRunning,
		TotalPages: totalPages,
		CreatedAt:  clock.Format(createdAt),
	}, nil
}

func (s *PGStore) UpdateGenerationProgress(ctx context.Context, owner, genID string, completedPages int) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE wiki_generations SET completed_pages = $3
		WHERE id = $1 AND owner_id = $2`, db.MustUUID(genID), db.MustUUID(owner), completedPages)
	return err
}

func (s *PGStore) FinishGeneration(ctx context.Context, owner, genID, status string, completedPages int, errMsg string) error {
	var msgPtr *string
	if errMsg != "" {
		msgPtr = &errMsg
	}
	_, err := s.pool.Exec(ctx, `
		UPDATE wiki_generations
		SET status = $3, completed_pages = $4, error_message = $5, finished_at = now()
		WHERE id = $1 AND owner_id = $2`,
		db.MustUUID(genID), db.MustUUID(owner), status, completedPages, msgPtr)
	return err
}

func (s *PGStore) GetGeneration(ctx context.Context, owner, kbID, genID string) (Generation, error) {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	genUUID, okGen := db.UUID(genID)
	if !okOwner || !okKB || !okGen {
		return Generation{}, apperr.ErrNotFound
	}
	var g Generation
	var errMsg *string
	var createdAt time.Time
	var finishedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT g.id::text, g.kb_id::text, g.status, g.total_pages, g.completed_pages, g.error_message, g.created_at, g.finished_at
		FROM wiki_generations g
		JOIN knowledge_bases kb ON kb.id = g.kb_id
		WHERE g.id = $1 AND g.kb_id = $2 AND kb.owner_id = $3`,
		genUUID, kbUUID, ownerUUID).Scan(
		&g.ID, &g.KBID, &g.Status, &g.TotalPages, &g.CompletedPages, &errMsg, &createdAt, &finishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Generation{}, apperr.ErrNotFound
	}
	if err != nil {
		return Generation{}, err
	}
	g.ErrorMessage = errMsg
	g.CreatedAt = clock.Format(createdAt)
	if finishedAt != nil {
		s := clock.Format(*finishedAt)
		g.FinishedAt = &s
	}
	return g, nil
}

func (s *PGStore) SaveGeneratedPage(ctx context.Context, owner, kbID string, draft GeneratedDraft) (PageSummary, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PageSummary{}, err
	}
	defer tx.Rollback(ctx)

	ownerUUID := db.MustUUID(owner)
	kbUUID := db.MustUUID(kbID)
	var pageID string
	err = tx.QueryRow(ctx, `
		SELECT id::text FROM wiki_pages WHERE kb_id = $1 AND slug = $2 FOR UPDATE`,
		kbUUID, draft.Slug).Scan(&pageID)
	if errors.Is(err, pgx.ErrNoRows) {
		pageID = db.NewID()
		if _, err := tx.Exec(ctx, `
			INSERT INTO wiki_pages (id, kb_id, owner_id, slug, title, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, now(), now())`,
			db.MustUUID(pageID), kbUUID, ownerUUID, draft.Slug, draft.Title); err != nil {
			return PageSummary{}, err
		}
	} else if err != nil {
		return PageSummary{}, err
	}

	var maxVer int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_no), 0) FROM wiki_page_versions WHERE page_id = $1`, db.MustUUID(pageID)).Scan(&maxVer); err != nil {
		return PageSummary{}, err
	}
	verID := db.NewID()
	verNo := maxVer + 1
	sourcesJSON, err := json.Marshal(draft.Sources)
	if err != nil {
		return PageSummary{}, err
	}
	var updatedAt time.Time
	if _, err := tx.Exec(ctx, `
		INSERT INTO wiki_page_versions (id, page_id, version_no, body, sources, origin, created_at)
		VALUES ($1, $2, $3, $4, $5, 'generated', now())`,
		db.MustUUID(verID), db.MustUUID(pageID), verNo, draft.Body, sourcesJSON); err != nil {
		return PageSummary{}, err
	}
	if err := tx.QueryRow(ctx, `
		UPDATE wiki_pages SET title = $2, current_version_id = $3, updated_at = now()
		WHERE id = $1 RETURNING updated_at`,
		db.MustUUID(pageID), draft.Title, db.MustUUID(verID)).Scan(&updatedAt); err != nil {
		return PageSummary{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PageSummary{}, err
	}
	return PageSummary{
		ID:               pageID,
		KBID:             kbID,
		Slug:             draft.Slug,
		Title:            draft.Title,
		CurrentVersionID: verID,
		VersionNo:        verNo,
		SourceCount:      len(draft.Sources),
		UpdatedAt:        clock.Format(updatedAt),
	}, nil
}

func (s *PGStore) SyncKBLinks(ctx context.Context, owner, kbID string) error {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return apperr.ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	rows, err := tx.Query(ctx, `
		SELECT p.id::text, p.slug, p.title, v.body
		FROM wiki_pages p
		JOIN wiki_page_versions v ON v.id = p.current_version_id
		WHERE p.kb_id = $1 AND p.owner_id = $2`, kbUUID, ownerUUID)
	if err != nil {
		return err
	}
	type pageRow struct{ id, slug, title, body string }
	var pages []pageRow
	byKey := make(map[string]string)
	for rows.Next() {
		var r pageRow
		if err := rows.Scan(&r.id, &r.slug, &r.title, &r.body); err != nil {
			rows.Close()
			return err
		}
		pages = append(pages, r)
		byKey[strings.ToLower(r.title)] = r.id
		byKey[strings.ToLower(r.slug)] = r.id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	for _, p := range pages {
		if err := s.replacePageLinksTx(ctx, tx, p.id, p.body, byKey); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

func (s *PGStore) ListPages(ctx context.Context, owner, kbID string) ([]PageSummary, error) {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return nil, apperr.ErrNotFound
	}
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT true FROM knowledge_bases WHERE id = $1 AND owner_id = $2`, kbUUID, ownerUUID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT p.id::text, p.kb_id::text, p.slug, p.title, p.current_version_id::text, v.version_no,
		       jsonb_array_length(v.sources),
		       (SELECT count(*) FROM wiki_links wl WHERE wl.from_page_id = p.id),
		       (SELECT count(*) FROM wiki_links wl WHERE wl.to_page_id = p.id),
		       p.updated_at
		FROM wiki_pages p
		JOIN wiki_page_versions v ON v.id = p.current_version_id
		WHERE p.kb_id = $1 AND p.owner_id = $2
		ORDER BY p.title ASC, p.id ASC`, kbUUID, ownerUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PageSummary, 0)
	for rows.Next() {
		var p PageSummary
		var updatedAt time.Time
		if err := rows.Scan(&p.ID, &p.KBID, &p.Slug, &p.Title, &p.CurrentVersionID, &p.VersionNo, &p.SourceCount, &p.LinkCount, &p.BacklinkCount, &updatedAt); err != nil {
			return nil, err
		}
		p.UpdatedAt = clock.Format(updatedAt)
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *PGStore) GetPage(ctx context.Context, owner, pageID string) (PageDetail, error) {
	return s.loadPageDetail(ctx, s.pool, owner, pageID)
}

func (s *PGStore) EditPage(ctx context.Context, owner, pageID string, in UpdatePageInput) (PageDetail, error) {
	ownerUUID, okOwner := db.UUID(owner)
	pageUUID, okPage := db.UUID(pageID)
	if !okOwner || !okPage {
		return PageDetail{}, apperr.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PageDetail{}, err
	}
	defer tx.Rollback(ctx)

	var kbID, curVerID string
	err = tx.QueryRow(ctx, `
		SELECT kb_id::text, COALESCE(current_version_id::text, '')
		FROM wiki_pages
		WHERE id = $1 AND owner_id = $2 FOR UPDATE`, pageUUID, ownerUUID).Scan(&kbID, &curVerID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PageDetail{}, apperr.ErrNotFound
	}
	if err != nil {
		return PageDetail{}, err
	}
	if curVerID != in.BaseVersionID {
		return PageDetail{}, apperr.WithDetails("VERSION_CONFLICT", "Wiki 页面已被更新，请刷新后再试", map[string]any{
			"current_version_id": curVerID,
		})
	}

	sources, err := s.resolveSourcesTx(ctx, tx, ownerUUID, db.MustUUID(kbID), in.Sources)
	if err != nil {
		return PageDetail{}, err
	}
	var maxVer int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_no), 0) FROM wiki_page_versions WHERE page_id = $1`, pageUUID).Scan(&maxVer); err != nil {
		return PageDetail{}, err
	}
	verID := db.NewID()
	sourcesJSON, err := json.Marshal(sources)
	if err != nil {
		return PageDetail{}, err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO wiki_page_versions (id, page_id, version_no, body, sources, origin, created_at)
		VALUES ($1, $2, $3, $4, $5, 'edited', now())`,
		db.MustUUID(verID), pageUUID, maxVer+1, in.Body, sourcesJSON); err != nil {
		return PageDetail{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE wiki_pages SET title = $2, current_version_id = $3, updated_at = now()
		WHERE id = $1`, pageUUID, in.Title, db.MustUUID(verID)); err != nil {
		return PageDetail{}, err
	}
	if err := s.syncSinglePageLinksTx(ctx, tx, ownerUUID, db.MustUUID(kbID), pageID, in.Body); err != nil {
		return PageDetail{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PageDetail{}, err
	}
	return s.GetPage(ctx, owner, pageID)
}

func (s *PGStore) ListVersions(ctx context.Context, owner, pageID string) ([]PageVersion, error) {
	ownerUUID, okOwner := db.UUID(owner)
	pageUUID, okPage := db.UUID(pageID)
	if !okOwner || !okPage {
		return nil, apperr.ErrNotFound
	}
	var exists bool
	err := s.pool.QueryRow(ctx, `SELECT true FROM wiki_pages WHERE id = $1 AND owner_id = $2`, pageUUID, ownerUUID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, page_id::text, version_no, body, sources, origin, created_at
		FROM wiki_page_versions
		WHERE page_id = $1
		ORDER BY version_no DESC`, pageUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []PageVersion
	for rows.Next() {
		var v PageVersion
		var rawSources []byte
		var createdAt time.Time
		if err := rows.Scan(&v.ID, &v.PageID, &v.VersionNo, &v.Body, &rawSources, &v.Origin, &createdAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawSources, &v.Sources); err != nil {
			return nil, err
		}
		v.CreatedAt = clock.Format(createdAt)
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *PGStore) RestoreVersion(ctx context.Context, owner, pageID, versionID string) (PageDetail, error) {
	ownerUUID, okOwner := db.UUID(owner)
	pageUUID, okPage := db.UUID(pageID)
	verUUID, okVer := db.UUID(versionID)
	if !okOwner || !okPage || !okVer {
		return PageDetail{}, apperr.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return PageDetail{}, err
	}
	defer tx.Rollback(ctx)

	var kbID string
	err = tx.QueryRow(ctx, `SELECT kb_id::text FROM wiki_pages WHERE id = $1 AND owner_id = $2 FOR UPDATE`, pageUUID, ownerUUID).Scan(&kbID)
	if errors.Is(err, pgx.ErrNoRows) {
		return PageDetail{}, apperr.ErrNotFound
	}
	if err != nil {
		return PageDetail{}, err
	}

	var body string
	var rawSources []byte
	err = tx.QueryRow(ctx, `
		SELECT body, sources FROM wiki_page_versions WHERE id = $1 AND page_id = $2`,
		verUUID, pageUUID).Scan(&body, &rawSources)
	if errors.Is(err, pgx.ErrNoRows) {
		return PageDetail{}, apperr.ErrNotFound
	}
	if err != nil {
		return PageDetail{}, err
	}

	var maxVer int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(version_no), 0) FROM wiki_page_versions WHERE page_id = $1`, pageUUID).Scan(&maxVer); err != nil {
		return PageDetail{}, err
	}
	newVerID := db.NewID()
	if _, err := tx.Exec(ctx, `
		INSERT INTO wiki_page_versions (id, page_id, version_no, body, sources, origin, created_at)
		VALUES ($1, $2, $3, $4, $5, 'restored', now())`,
		db.MustUUID(newVerID), pageUUID, maxVer+1, body, rawSources); err != nil {
		return PageDetail{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE wiki_pages SET current_version_id = $2, updated_at = now() WHERE id = $1`,
		pageUUID, db.MustUUID(newVerID)); err != nil {
		return PageDetail{}, err
	}
	if err := s.syncSinglePageLinksTx(ctx, tx, ownerUUID, db.MustUUID(kbID), pageID, body); err != nil {
		return PageDetail{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return PageDetail{}, err
	}
	return s.GetPage(ctx, owner, pageID)
}

type rowQuerier interface {
	Query(ctx context.Context, sql string, arguments ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, arguments ...any) pgx.Row
}

func (s *PGStore) loadPageDetail(ctx context.Context, q rowQuerier, owner, pageID string) (PageDetail, error) {
	ownerUUID, okOwner := db.UUID(owner)
	pageUUID, okPage := db.UUID(pageID)
	if !okOwner || !okPage {
		return PageDetail{}, apperr.ErrNotFound
	}
	var d PageDetail
	var rawSources []byte
	var createdAt, updatedAt time.Time
	err := q.QueryRow(ctx, `
		SELECT p.id::text, p.kb_id::text, p.slug, p.title, p.current_version_id::text,
		       v.version_no, v.body, v.sources, p.created_at, p.updated_at
		FROM wiki_pages p
		JOIN wiki_page_versions v ON v.id = p.current_version_id
		WHERE p.id = $1 AND p.owner_id = $2`,
		pageUUID, ownerUUID).Scan(
		&d.ID, &d.KBID, &d.Slug, &d.Title, &d.CurrentVersionID,
		&d.VersionNo, &d.Body, &rawSources, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return PageDetail{}, apperr.ErrNotFound
	}
	if err != nil {
		return PageDetail{}, err
	}
	if err := json.Unmarshal(rawSources, &d.Sources); err != nil {
		return PageDetail{}, err
	}
	if d.Sources == nil {
		d.Sources = []SourceRef{}
	}
	d.CreatedAt = clock.Format(createdAt)
	d.UpdatedAt = clock.Format(updatedAt)

	outRows, err := q.Query(ctx, `
		SELECT p.id::text, p.slug, p.title
		FROM wiki_links wl
		JOIN wiki_pages p ON p.id = wl.to_page_id
		WHERE wl.from_page_id = $1
		ORDER BY p.title ASC`, pageUUID)
	if err != nil {
		return PageDetail{}, err
	}
	d.OutgoingLinks = []LinkRef{}
	for outRows.Next() {
		var l LinkRef
		if err := outRows.Scan(&l.ID, &l.Slug, &l.Title); err != nil {
			outRows.Close()
			return PageDetail{}, err
		}
		d.OutgoingLinks = append(d.OutgoingLinks, l)
	}
	outRows.Close()

	backRows, err := q.Query(ctx, `
		SELECT p.id::text, p.slug, p.title
		FROM wiki_links wl
		JOIN wiki_pages p ON p.id = wl.from_page_id
		WHERE wl.to_page_id = $1
		ORDER BY p.title ASC`, pageUUID)
	if err != nil {
		return PageDetail{}, err
	}
	d.Backlinks = []LinkRef{}
	for backRows.Next() {
		var l LinkRef
		if err := backRows.Scan(&l.ID, &l.Slug, &l.Title); err != nil {
			backRows.Close()
			return PageDetail{}, err
		}
		d.Backlinks = append(d.Backlinks, l)
	}
	backRows.Close()
	return d, nil
}

func (s *PGStore) resolveSourcesTx(ctx context.Context, tx pgx.Tx, ownerUUID, kbUUID pgtype.UUID, inputs []SourceInput) ([]SourceRef, error) {
	var unique []string
	var uuids []pgtype.UUID
	seen := make(map[string]struct{}, len(inputs))
	for _, in := range inputs {
		cid := strings.TrimSpace(in.ChunkID)
		parsed, ok := db.UUID(cid)
		if !ok {
			return nil, apperr.WithDetails("VALIDATION_ERROR", "出处切块 ID 不合法", map[string]any{"field": "sources"})
		}
		if _, dup := seen[cid]; dup {
			continue
		}
		seen[cid] = struct{}{}
		unique = append(unique, cid)
		uuids = append(uuids, parsed)
	}
	rows, err := tx.Query(ctx, `
		SELECT c.id::text, d.id::text, c.page_start, d.title
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE c.id = ANY($1::uuid[]) AND d.owner_id = $2 AND d.kb_id = $3`,
		uuids, ownerUUID, kbUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := make(map[string]SourceRef, len(unique))
	for rows.Next() {
		var ref SourceRef
		if err := rows.Scan(&ref.ChunkID, &ref.DocumentID, &ref.PageStart, &ref.TitleSnapshot); err != nil {
			return nil, err
		}
		byID[ref.ChunkID] = ref
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]SourceRef, 0, len(unique))
	for _, cid := range unique {
		ref, ok := byID[cid]
		if !ok {
			return nil, apperr.WithDetails("VALIDATION_ERROR", "包含不存在或不属于当前知识库的出处切块", map[string]any{"field": "sources"})
		}
		out = append(out, ref)
	}
	return out, nil
}

func (s *PGStore) syncSinglePageLinksTx(ctx context.Context, tx pgx.Tx, ownerUUID, kbUUID pgtype.UUID, pageID, body string) error {
	rows, err := tx.Query(ctx, `
		SELECT id::text, slug, title FROM wiki_pages WHERE kb_id = $1 AND owner_id = $2`,
		kbUUID, ownerUUID)
	if err != nil {
		return err
	}
	byKey := make(map[string]string)
	for rows.Next() {
		var id, slug, title string
		if err := rows.Scan(&id, &slug, &title); err != nil {
			rows.Close()
			return err
		}
		byKey[strings.ToLower(title)] = id
		byKey[strings.ToLower(slug)] = id
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	return s.replacePageLinksTx(ctx, tx, pageID, body, byKey)
}

func (s *PGStore) replacePageLinksTx(ctx context.Context, tx pgx.Tx, fromPageID, body string, byKey map[string]string) error {
	fromUUID := db.MustUUID(fromPageID)
	if _, err := tx.Exec(ctx, `DELETE FROM wiki_links WHERE from_page_id = $1`, fromUUID); err != nil {
		return err
	}
	targets := ExtractPageTargets(body)
	seen := make(map[string]struct{}, len(targets))
	for _, t := range targets {
		toID, ok := byKey[strings.ToLower(t)]
		if !ok || toID == fromPageID {
			continue
		}
		if _, dup := seen[toID]; dup {
			continue
		}
		seen[toID] = struct{}{}
		if _, err := tx.Exec(ctx, `
			INSERT INTO wiki_links (from_page_id, to_page_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			fromUUID, db.MustUUID(toID)); err != nil {
			return err
		}
	}
	return nil
}
