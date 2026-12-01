package notes

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL notes 和 note_versions 表实现持久化存储。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL 阅读要点存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) GetDocMeta(ctx context.Context, owner, docID string) (DocMeta, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return DocMeta{}, apperr.ErrNotFound
	}
	var out DocMeta
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, owner_id::text, title, status, has_physical_pages
		FROM documents
		WHERE id = $1 AND owner_id = $2`,
		docUUID, ownerUUID).Scan(
		&out.ID, &out.OwnerID, &out.Title, &out.Status, &out.HasPhysicalPages,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return DocMeta{}, apperr.ErrNotFound
	}
	if err != nil {
		return DocMeta{}, err
	}
	return out, nil
}

func (s *PGStore) ListDocChunks(ctx context.Context, owner, docID string) ([]ChunkSource, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return nil, apperr.ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `
		SELECT c.id::text, c.page_start, c.paragraph_index, c.text
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		WHERE d.id = $1 AND d.owner_id = $2
		ORDER BY c.paragraph_index ASC, c.id ASC`,
		docUUID, ownerUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chunks []ChunkSource
	for rows.Next() {
		var ch ChunkSource
		if err := rows.Scan(&ch.ID, &ch.PageStart, &ch.ParagraphIndex, &ch.Text); err != nil {
			return nil, err
		}
		chunks = append(chunks, ch)
	}
	return chunks, rows.Err()
}

func (s *PGStore) GetNote(ctx context.Context, owner, docID string) (*Note, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return nil, apperr.ErrNotFound
	}
	var note Note
	var rawBody []byte
	var createdAt, updatedAt time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT n.id::text, n.document_id::text, COALESCE(n.current_version_id::text, ''),
		       nv.version_no, nv.body, n.created_at, n.updated_at
		FROM notes n
		JOIN documents d ON d.id = n.document_id
		JOIN note_versions nv ON nv.id = n.current_version_id
		WHERE n.document_id = $1 AND d.owner_id = $2`,
		docUUID, ownerUUID).Scan(
		&note.ID, &note.DocumentID, &note.CurrentVersionID,
		&note.VersionNo, &rawBody, &createdAt, &updatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(rawBody, &note.Sections); err != nil {
		return nil, err
	}
	note.CreatedAt = clock.Format(createdAt)
	note.UpdatedAt = clock.Format(updatedAt)
	return &note, nil
}

func (s *PGStore) SaveVersion(ctx context.Context, owner, docID string, sections []Section) (Note, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return Note{}, apperr.ErrNotFound
	}
	bodyBytes, err := json.Marshal(sections)
	if err != nil {
		return Note{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Note{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 确保资料存在且属于当前用户
	var existingDocID string
	if err := tx.QueryRow(ctx, `SELECT id::text FROM documents WHERE id = $1 AND owner_id = $2`, docUUID, ownerUUID).Scan(&existingDocID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Note{}, apperr.ErrNotFound
		}
		return Note{}, err
	}

	newNoteID := db.MustUUID(uuid.NewString())
	var noteIDText string
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO notes (id, document_id, owner_id, current_version_id, created_at, updated_at)
		VALUES ($1, $2, $3, NULL, now(), now())
		ON CONFLICT (document_id) DO UPDATE SET updated_at = now()
		RETURNING id::text, created_at`,
		newNoteID, docUUID, ownerUUID).Scan(&noteIDText, &createdAt)
	if err != nil {
		return Note{}, err
	}

	noteUUID := db.MustUUID(noteIDText)
	var nextVer int
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(MAX(version_no), 0) + 1
		FROM note_versions
		WHERE note_id = $1`,
		noteUUID).Scan(&nextVer)
	if err != nil {
		return Note{}, err
	}

	verID := uuid.NewString()
	verUUID := db.MustUUID(verID)
	var updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO note_versions (id, note_id, version_no, body, created_at)
		VALUES ($1, $2, $3, $4::jsonb, now())
		RETURNING created_at`,
		verUUID, noteUUID, nextVer, bodyBytes).Scan(&updatedAt)
	if err != nil {
		return Note{}, err
	}

	_, err = tx.Exec(ctx, `
		UPDATE notes
		SET current_version_id = $1, updated_at = $2
		WHERE id = $3`,
		verUUID, updatedAt, noteUUID)
	if err != nil {
		return Note{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Note{}, err
	}

	return Note{
		ID:               noteIDText,
		DocumentID:       docID,
		CurrentVersionID: verID,
		VersionNo:        nextVer,
		Sections:         CloneSections(sections),
		CreatedAt:        clock.Format(createdAt),
		UpdatedAt:        clock.Format(updatedAt),
	}, nil
}

func (s *PGStore) ListVersions(ctx context.Context, owner, noteID string) ([]Version, error) {
	ownerUUID, okOwner := db.UUID(owner)
	noteUUID, okNote := db.UUID(noteID)
	if !okOwner || !okNote {
		return nil, apperr.ErrNotFound
	}

	var checkID string
	err := s.pool.QueryRow(ctx, `
		SELECT n.id::text
		FROM notes n
		JOIN documents d ON d.id = n.document_id
		WHERE n.id = $1 AND d.owner_id = $2`,
		noteUUID, ownerUUID).Scan(&checkID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, apperr.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, note_id::text, version_no, body, created_at
		FROM note_versions
		WHERE note_id = $1
		ORDER BY version_no DESC`,
		noteUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var versions []Version
	for rows.Next() {
		var v Version
		var rawBody []byte
		var createdAt time.Time
		if err := rows.Scan(&v.ID, &v.NoteID, &v.VersionNo, &rawBody, &createdAt); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(rawBody, &v.Sections); err != nil {
			return nil, err
		}
		v.CreatedAt = clock.Format(createdAt)
		versions = append(versions, v)
	}
	return versions, rows.Err()
}
