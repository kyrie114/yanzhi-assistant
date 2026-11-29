package citation

import (
	"context"
	"encoding/json"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL 读取所有者文档的结构化书目列。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL 引用导出只读存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) LoadRecords(ctx context.Context, owner string, docIDs []string) ([]Record, error) {
	ownerUUID, okOwner := db.UUID(owner)
	if !okOwner || len(docIDs) == 0 {
		return nil, apperr.ErrNotFound
	}
	docUUIDs, okDocs := db.UUIDs(docIDs)
	if !okDocs {
		return nil, apperr.ErrNotFound
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, title, authors, year,
		       COALESCE(venue, ''), COALESCE(volume, ''), COALESCE(issue, ''),
		       COALESCE(pages, ''), COALESCE(doi, ''), COALESCE(source_url, ''),
		       extra_meta
		FROM documents
		WHERE owner_id = $1 AND id = ANY($2::uuid[])`,
		ownerUUID, docUUIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byID := make(map[string]Record, len(docIDs))
	for rows.Next() {
		var rec Record
		var authorsJSON, extraJSON []byte
		var year pgtype.Int4
		if err := rows.Scan(
			&rec.DocumentID, &rec.Title, &authorsJSON, &year,
			&rec.Venue, &rec.Volume, &rec.Issue, &rec.Pages, &rec.DOI, &rec.SourceURL, &extraJSON,
		); err != nil {
			return nil, err
		}
		if year.Valid {
			y := int(year.Int32)
			rec.Year = &y
		}
		_ = json.Unmarshal(authorsJSON, &rec.Authors)
		if len(extraJSON) > 0 {
			_ = json.Unmarshal(extraJSON, &rec.ExtraMeta)
		}
		byID[rec.DocumentID] = rec
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ordered := make([]Record, 0, len(docIDs))
	for _, id := range docIDs {
		rec, ok := byID[id]
		if !ok {
			return nil, apperr.ErrNotFound
		}
		ordered = append(ordered, rec)
	}
	return ordered, nil
}
