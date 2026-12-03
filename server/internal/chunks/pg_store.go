package chunks

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/jobs"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/textutil"
)

// PGStore 基于 PostgreSQL 实现切块列表、修订事务及检索/图谱/译文缓存联动。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL 切块存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) List(ctx context.Context, owner, docID string, page, size int) ([]ChunkItem, int, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return nil, 0, apperr.ErrNotFound
	}
	var exists int
	err := s.pool.QueryRow(ctx, `SELECT 1 FROM documents WHERE id = $1 AND owner_id = $2`, docUUID, ownerUUID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, apperr.ErrNotFound
	}
	if err != nil {
		return nil, 0, err
	}
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, text, page_start, kind, version_no, paragraph_index
		FROM chunks
		WHERE document_id = $1
		ORDER BY paragraph_index ASC, id ASC
		LIMIT $2 OFFSET $3`,
		docUUID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]ChunkItem, 0)
	for rows.Next() {
		var it ChunkItem
		if err := rows.Scan(&it.ID, &it.Text, &it.PageStart, &it.Kind, &it.VersionNo, &it.ParagraphIndex); err != nil {
			return nil, 0, err
		}
		items = append(items, it)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	err = s.pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE document_id = $1`, docUUID).Scan(&total)
	return items, total, err
}

func (s *PGStore) GetForUpdate(ctx context.Context, owner, docID, chunkID string) (ChunkSnapshot, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	chunkUUID, okChunk := db.UUID(chunkID)
	if !okOwner || !okDoc || !okChunk {
		return ChunkSnapshot{}, apperr.ErrNotFound
	}
	var status string
	var it ChunkItem
	err := s.pool.QueryRow(ctx, `
		SELECT d.status, c.id::text, c.text, c.page_start, c.kind, c.version_no, c.paragraph_index
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE c.id = $1 AND d.id = $2 AND d.owner_id = $3`,
		chunkUUID, docUUID, ownerUUID).Scan(
		&status, &it.ID, &it.Text, &it.PageStart, &it.Kind, &it.VersionNo, &it.ParagraphIndex,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChunkSnapshot{}, apperr.ErrNotFound
	}
	if err != nil {
		return ChunkSnapshot{}, err
	}
	if status != "ready" {
		return ChunkSnapshot{}, apperr.ErrNotReady
	}
	return ChunkSnapshot{Item: it}, nil
}

func (s *PGStore) ApplyRevision(ctx context.Context, in ApplyRevisionInput) (ChunkItem, error) {
	ownerUUID, okOwner := db.UUID(in.Owner)
	docUUID, okDoc := db.UUID(in.DocID)
	chunkUUID, okChunk := db.UUID(in.ChunkID)
	if !okOwner || !okDoc || !okChunk {
		return ChunkItem{}, apperr.ErrNotFound
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ChunkItem{}, err
	}
	defer tx.Rollback(ctx)

	var status string
	var graphEnabled bool
	var cur ChunkItem
	err = tx.QueryRow(ctx, `
		SELECT d.status, k.graph_enabled, c.id::text, c.text, c.page_start, c.kind, c.version_no, c.paragraph_index
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		JOIN knowledge_bases k ON k.id = d.kb_id
		WHERE c.id = $1 AND d.id = $2 AND d.owner_id = $3
		FOR UPDATE OF c`,
		chunkUUID, docUUID, ownerUUID).Scan(
		&status, &graphEnabled, &cur.ID, &cur.Text, &cur.PageStart, &cur.Kind, &cur.VersionNo, &cur.ParagraphIndex,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ChunkItem{}, apperr.ErrNotFound
	}
	if err != nil {
		return ChunkItem{}, err
	}
	if status != "ready" {
		return ChunkItem{}, apperr.ErrNotReady
	}
	if cur.Text == in.NewText {
		return cur, tx.Commit(ctx)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO chunk_revisions (id, chunk_id, version_no, text, created_at)
		VALUES ($1, $2, $3, $4, now())`,
		db.MustUUID(uuid.NewString()), chunkUUID, cur.VersionNo, cur.Text); err != nil {
		return ChunkItem{}, err
	}

	// 扣减旧词条文档频率并清零该切块旧正文倒排。
	if _, err := tx.Exec(ctx, `
		UPDATE term_stats ts
		SET df = GREATEST(ts.df - 1, 0)
		FROM chunk_postings p
		WHERE p.chunk_id = $1 AND p.field = 'text'
		  AND ts.owner_id = $2 AND ts.term = p.term`,
		chunkUUID, ownerUUID); err != nil {
		return ChunkItem{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM term_stats WHERE owner_id = $1 AND df <= 0`, ownerUUID); err != nil {
		return ChunkItem{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chunk_postings WHERE chunk_id = $1 AND field = 'text'`, chunkUUID); err != nil {
		return ChunkItem{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chunk_postings WHERE chunk_id = $1 AND field = 'question'`, chunkUUID); err != nil {
		return ChunkItem{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM chunk_questions WHERE chunk_id = $1`, chunkUUID); err != nil {
		return ChunkItem{}, err
	}

	terms := textutil.Terms(in.NewText)
	tf := make(map[string]int, len(terms))
	for _, term := range terms {
		tf[term]++
	}
	for term, count := range tf {
		if _, err := tx.Exec(ctx, `
			INSERT INTO chunk_postings (chunk_id, term, field, tf)
			VALUES ($1, $2, 'text', $3)`,
			chunkUUID, term, count); err != nil {
			return ChunkItem{}, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO term_stats (owner_id, term, df) VALUES ($1, $2, 1)
			ON CONFLICT (owner_id, term) DO UPDATE SET df = term_stats.df + 1`,
			ownerUUID, term); err != nil {
			return ChunkItem{}, err
		}
	}

	nextVersion := cur.VersionNo + 1
	charCount := textutil.RuneCount(in.NewText)
	termCount := len(terms)
	if len(in.Embedding) > 0 {
		gen := in.Generation
		if gen <= 0 {
			gen = 1
		}
		_, err = tx.Exec(ctx, `
			UPDATE chunks
			SET text = $2,
			    version_no = $3,
			    overlap_prefix = 0,
			    char_count = $4,
			    term_count = $5,
			    embedding = $6,
			    embedding_generation = $7,
			    updated_at = now()
			WHERE id = $1`,
			chunkUUID, in.NewText, nextVersion, charCount, termCount, pgvector.NewVector(in.Embedding), gen)
	} else {
		_, err = tx.Exec(ctx, `
			UPDATE chunks
			SET text = $2,
			    version_no = $3,
			    overlap_prefix = 0,
			    char_count = $4,
			    term_count = $5,
			    updated_at = now()
			WHERE id = $1`,
			chunkUUID, in.NewText, nextVersion, charCount, termCount)
	}
	if err != nil {
		return ChunkItem{}, err
	}

	// 使同物理页译文缓存失效（AC-30-04）。
	if _, err := tx.Exec(ctx, `
		DELETE FROM page_translations WHERE document_id = $1 AND page_no = $2`,
		docUUID, cur.PageStart); err != nil {
		return ChunkItem{}, err
	}

	// 立即挂起以本切块为证据的旧图谱关系（AC-19-03）。
	if _, err := tx.Exec(ctx, `
		UPDATE kg_relations
		SET suspended = true
		WHERE owner_id = $1
		  AND id IN (SELECT relation_id FROM kg_evidence WHERE chunk_id = $2)`,
		ownerUUID, chunkUUID); err != nil {
		return ChunkItem{}, err
	}

	if graphEnabled {
		if _, err := tx.Exec(ctx, `
			UPDATE documents
			SET graph_status = 'pending', graph_failure_reason = NULL, updated_at = now()
			WHERE id = $1`,
			docUUID); err != nil {
			return ChunkItem{}, err
		}
		reqID := in.RequestID
		if _, ok := db.UUID(reqID); !ok {
			reqID = db.NewID()
		}
		if err := jobs.InsertTx(ctx, tx, "graph_extract", in.Owner, in.DocID, reqID, 80, 1); err != nil {
			return ChunkItem{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return ChunkItem{}, err
	}
	cur.Text = in.NewText
	cur.VersionNo = nextVersion
	return cur, nil
}

func (s *PGStore) ListRevisions(ctx context.Context, owner, docID, chunkID string) ([]Revision, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	chunkUUID, okChunk := db.UUID(chunkID)
	if !okOwner || !okDoc || !okChunk {
		return nil, apperr.ErrNotFound
	}
	var exists int
	err := s.pool.QueryRow(ctx, `
		SELECT 1
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE c.id = $1 AND d.id = $2 AND d.owner_id = $3`,
		chunkUUID, docUUID, ownerUUID).Scan(&exists)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, version_no, text, created_at
		FROM chunk_revisions
		WHERE chunk_id = $1
		ORDER BY version_no DESC`, chunkUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	revs := make([]Revision, 0)
	for rows.Next() {
		var r Revision
		var createdAt time.Time
		if err := rows.Scan(&r.ID, &r.VersionNo, &r.Text, &createdAt); err != nil {
			return nil, err
		}
		r.CreatedAt = clock.Format(createdAt)
		revs = append(revs, r)
	}
	return revs, rows.Err()
}
