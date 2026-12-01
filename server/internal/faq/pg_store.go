package faq

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/pgvector/pgvector-go"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL faqs 与 faq_variants 表实现持久层。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL FAQ 存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) ListByKB(ctx context.Context, owner, kbID string) ([]Item, error) {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return nil, apperr.ErrNotFound
	}
	var owns int
	if err := s.pool.QueryRow(ctx, `SELECT 1 FROM knowledge_bases WHERE id = $1 AND owner_id = $2`, kbUUID, ownerUUID).Scan(&owns); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, apperr.ErrNotFound
		}
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		SELECT id::text, kb_id::text, question, answer, created_at, updated_at
		FROM faqs
		WHERE owner_id = $1 AND kb_id = $2
		ORDER BY updated_at DESC, id DESC`,
		ownerUUID, kbUUID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := []Item{}
	indexByID := make(map[string]int)
	var faqUUIDs []pgtype.UUID
	for rows.Next() {
		var it Item
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&it.ID, &it.KBID, &it.Question, &it.Answer, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		it.Similar = []string{}
		it.Negative = []string{}
		it.CreatedAt = clock.Format(createdAt)
		it.UpdatedAt = clock.Format(updatedAt)
		indexByID[it.ID] = len(items)
		items = append(items, it)
		faqUUIDs = append(faqUUIDs, db.MustUUID(it.ID))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(faqUUIDs) == 0 {
		return items, nil
	}

	vRows, err := s.pool.Query(ctx, `
		SELECT faq_id::text, kind, text
		FROM faq_variants
		WHERE faq_id = ANY($1::uuid[])
		ORDER BY id ASC`,
		faqUUIDs)
	if err != nil {
		return nil, err
	}
	defer vRows.Close()

	for vRows.Next() {
		var fid, kind, txt string
		if err := vRows.Scan(&fid, &kind, &txt); err != nil {
			return nil, err
		}
		idx, ok := indexByID[fid]
		if !ok {
			continue
		}
		if kind == "similar" {
			items[idx].Similar = append(items[idx].Similar, txt)
		} else if kind == "negative" {
			items[idx].Negative = append(items[idx].Negative, txt)
		}
	}
	return items, vRows.Err()
}

func (s *PGStore) Create(ctx context.Context, owner, kbID string, rec Record) (Item, error) {
	ownerUUID, okOwner := db.UUID(owner)
	kbUUID, okKB := db.UUID(kbID)
	if !okOwner || !okKB {
		return Item{}, apperr.ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Item{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var owns int
	if err := tx.QueryRow(ctx, `SELECT 1 FROM knowledge_bases WHERE id = $1 AND owner_id = $2`, kbUUID, ownerUUID).Scan(&owns); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Item{}, apperr.ErrNotFound
		}
		return Item{}, err
	}

	faqID := uuid.NewString()
	faqUUID := db.MustUUID(faqID)
	var kbIDText string
	var createdAt, updatedAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO faqs (id, owner_id, kb_id, question, answer, question_embedding, embedding_generation, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, now(), now())
		RETURNING kb_id::text, created_at, updated_at`,
		faqUUID, ownerUUID, kbUUID, rec.Question, rec.Answer, nullableVector(rec.QuestionEmbedding), rec.Generation).
		Scan(&kbIDText, &createdAt, &updatedAt)
	if err != nil {
		return Item{}, err
	}

	for _, v := range rec.Variants {
		_, err = tx.Exec(ctx, `
			INSERT INTO faq_variants (id, faq_id, kind, text, embedding)
			VALUES ($1, $2, $3, $4, $5)`,
			db.MustUUID(uuid.NewString()), faqUUID, v.Kind, v.Text, nullableVector(v.Embedding))
		if err != nil {
			return Item{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Item{}, err
	}
	return Item{
		ID:        faqID,
		KBID:      kbIDText,
		Question:  rec.Question,
		Answer:    rec.Answer,
		Similar:   nonEmptySlice(rec.Similar),
		Negative:  nonEmptySlice(rec.Negative),
		CreatedAt: clock.Format(createdAt),
		UpdatedAt: clock.Format(updatedAt),
	}, nil
}

func (s *PGStore) Update(ctx context.Context, owner, faqID string, rec Record) (Item, error) {
	ownerUUID, okOwner := db.UUID(owner)
	faqUUID, okFAQ := db.UUID(faqID)
	if !okOwner || !okFAQ {
		return Item{}, apperr.ErrNotFound
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Item{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var kbIDText string
	var createdAt, updatedAt time.Time
	err = tx.QueryRow(ctx, `
		UPDATE faqs
		SET question = $1, answer = $2, question_embedding = $3, embedding_generation = $4, updated_at = now()
		WHERE id = $5 AND owner_id = $6
		RETURNING kb_id::text, created_at, updated_at`,
		rec.Question, rec.Answer, nullableVector(rec.QuestionEmbedding), rec.Generation, faqUUID, ownerUUID).
		Scan(&kbIDText, &createdAt, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Item{}, apperr.ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM faq_variants WHERE faq_id = $1`, faqUUID); err != nil {
		return Item{}, err
	}
	for _, v := range rec.Variants {
		_, err = tx.Exec(ctx, `
			INSERT INTO faq_variants (id, faq_id, kind, text, embedding)
			VALUES ($1, $2, $3, $4, $5)`,
			db.MustUUID(uuid.NewString()), faqUUID, v.Kind, v.Text, nullableVector(v.Embedding))
		if err != nil {
			return Item{}, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Item{}, err
	}
	return Item{
		ID:        faqID,
		KBID:      kbIDText,
		Question:  rec.Question,
		Answer:    rec.Answer,
		Similar:   nonEmptySlice(rec.Similar),
		Negative:  nonEmptySlice(rec.Negative),
		CreatedAt: clock.Format(createdAt),
		UpdatedAt: clock.Format(updatedAt),
	}, nil
}

func (s *PGStore) Delete(ctx context.Context, owner, faqID string) error {
	ownerUUID, okOwner := db.UUID(owner)
	faqUUID, okFAQ := db.UUID(faqID)
	if !okOwner || !okFAQ {
		return apperr.ErrNotFound
	}
	tag, err := s.pool.Exec(ctx, `DELETE FROM faqs WHERE id = $1 AND owner_id = $2`, faqUUID, ownerUUID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *PGStore) MatchCandidates(ctx context.Context, owner string, kbIDs []string) ([]Record, error) {
	ownerUUID, okOwner := db.UUID(owner)
	if !okOwner {
		return nil, nil
	}
	var rows pgx.Rows
	var err error
	if kbIDs == nil {
		rows, err = s.pool.Query(ctx, `
			SELECT id::text, owner_id::text, kb_id::text, question, answer, question_embedding::text, embedding_generation, created_at, updated_at
			FROM faqs
			WHERE owner_id = $1`,
			ownerUUID)
	} else {
		kbUUIDs, ok := db.UUIDs(kbIDs)
		if !ok || len(kbUUIDs) == 0 {
			return nil, nil
		}
		rows, err = s.pool.Query(ctx, `
			SELECT id::text, owner_id::text, kb_id::text, question, answer, question_embedding::text, embedding_generation, created_at, updated_at
			FROM faqs
			WHERE owner_id = $1 AND kb_id = ANY($2::uuid[])`,
			ownerUUID, kbUUIDs)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []Record
	indexByID := make(map[string]int)
	var faqUUIDs []pgtype.UUID
	for rows.Next() {
		var rec Record
		var qVecText *string
		var createdAt, updatedAt time.Time
		if err := rows.Scan(&rec.ID, &rec.OwnerID, &rec.KBID, &rec.Question, &rec.Answer, &qVecText, &rec.Generation, &createdAt, &updatedAt); err != nil {
			return nil, err
		}
		rec.QuestionEmbedding, err = parseNullableVector(qVecText)
		if err != nil {
			return nil, err
		}
		rec.Similar = []string{}
		rec.Negative = []string{}
		rec.CreatedAt = clock.Format(createdAt)
		rec.UpdatedAt = clock.Format(updatedAt)
		indexByID[rec.ID] = len(out)
		out = append(out, rec)
		faqUUIDs = append(faqUUIDs, db.MustUUID(rec.ID))
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(faqUUIDs) == 0 {
		return out, nil
	}

	vRows, err := s.pool.Query(ctx, `
		SELECT faq_id::text, kind, text, embedding::text
		FROM faq_variants
		WHERE faq_id = ANY($1::uuid[])
		ORDER BY id ASC`,
		faqUUIDs)
	if err != nil {
		return nil, err
	}
	defer vRows.Close()

	for vRows.Next() {
		var fid, kind, txt string
		var embText *string
		if err := vRows.Scan(&fid, &kind, &txt, &embText); err != nil {
			return nil, err
		}
		idx, ok := indexByID[fid]
		if !ok {
			continue
		}
		embSlice, err := parseNullableVector(embText)
		if err != nil {
			return nil, err
		}
		out[idx].Variants = append(out[idx].Variants, VariantRecord{
			Kind:      kind,
			Text:      txt,
			Embedding: embSlice,
		})
		if kind == "similar" {
			out[idx].Similar = append(out[idx].Similar, txt)
		} else if kind == "negative" {
			out[idx].Negative = append(out[idx].Negative, txt)
		}
	}
	return out, vRows.Err()
}

func (s *PGStore) KBIDsForDocs(ctx context.Context, owner string, docIDs []string) ([]string, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUIDs, okDocs := db.UUIDs(docIDs)
	if !okOwner || !okDocs || len(docUUIDs) == 0 {
		return nil, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT kb_id::text
		FROM documents
		WHERE owner_id = $1 AND id = ANY($2::uuid[])`,
		ownerUUID, docUUIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []string
	for rows.Next() {
		var kbID string
		if err := rows.Scan(&kbID); err != nil {
			return nil, err
		}
		out = append(out, kbID)
	}
	return out, rows.Err()
}

func nullableVector(v []float32) any {
	if len(v) == 0 {
		return nil
	}
	return pgvector.NewVector(v)
}

func parseNullableVector(raw *string) ([]float32, error) {
	if raw == nil || *raw == "" {
		return nil, nil
	}
	var vec pgvector.Vector
	if err := vec.Parse(*raw); err != nil {
		return nil, err
	}
	return vec.Slice(), nil
}
