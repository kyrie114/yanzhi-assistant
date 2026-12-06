package qa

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

// PGStore 基于 PostgreSQL 实现 qa.Store。
type PGStore struct {
	Pool *pgxpool.Pool
}

func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{Pool: pool}
}

func (s *PGStore) CreateSession(ctx context.Context, owner, title string) (Session, error) {
	title = strings.TrimSpace(title)
	if title == "" {
		title = "新会话"
	}
	if len([]rune(title)) > 80 {
		return Session{}, apperr.WithDetails("VALIDATION_ERROR", "标题不能超过 80 个字符", map[string]any{"field": "title"})
	}
	id := db.NewID()
	now := time.Now().UTC()
	_, err := s.Pool.Exec(ctx, `
		INSERT INTO qa_sessions (id, owner_id, title, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $4)`,
		db.MustUUID(id), db.MustUUID(owner), title, now)
	if err != nil {
		return Session{}, err
	}
	ts := clock.Format(now)
	return Session{ID: id, Title: title, CreatedAt: ts, UpdatedAt: ts}, nil
}

func (s *PGStore) ListSessions(ctx context.Context, owner string, page, size int) ([]Session, int, error) {
	if page < 1 {
		page = 1
	}
	if size < 1 || size > 100 {
		size = 20
	}
	ownerUUID, ok := db.UUID(owner)
	if !ok {
		return []Session{}, 0, nil
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT id::text, title, created_at, updated_at
		FROM qa_sessions WHERE owner_id = $1
		ORDER BY updated_at DESC, id DESC LIMIT $2 OFFSET $3`, ownerUUID, size, (page-1)*size)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		var item Session
		var created, updated time.Time
		if err := rows.Scan(&item.ID, &item.Title, &created, &updated); err != nil {
			return nil, 0, err
		}
		item.CreatedAt = clock.Format(created)
		item.UpdatedAt = clock.Format(updated)
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM qa_sessions WHERE owner_id = $1`, ownerUUID).Scan(&total); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

func (s *PGStore) GetSession(ctx context.Context, owner, id string) (Session, error) {
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(id)
	if !okOwner || !okSess {
		return Session{}, apperr.ErrNotFound
	}
	var item Session
	var created, updated time.Time
	err := s.Pool.QueryRow(ctx, `
		SELECT id::text, title, created_at, updated_at
		FROM qa_sessions WHERE id = $1 AND owner_id = $2`, sessUUID, ownerUUID).
		Scan(&item.ID, &item.Title, &created, &updated)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, apperr.ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	item.CreatedAt = clock.Format(created)
	item.UpdatedAt = clock.Format(updated)

	rows, err := s.Pool.Query(ctx, `
		SELECT t.id::text, t.question, t.answer, t.answer_kind, t.rewritten, t.reranked, t.web_search, t.created_at,
		       f.rating, f.reason, f.updated_at
		FROM qa_turns t
		LEFT JOIN qa_feedback f ON f.turn_id = t.id
		WHERE t.session_id = $1
		ORDER BY t.created_at, t.id`, sessUUID)
	if err != nil {
		return Session{}, err
	}
	defer rows.Close()
	item.Turns = []Turn{}
	for rows.Next() {
		var t Turn
		var tCreated time.Time
		var fRating, fReason pgtype.Text
		var fUpdated pgtype.Timestamptz
		if err := rows.Scan(&t.ID, &t.Question, &t.Answer, &t.AnswerKind, &t.Rewritten, &t.Reranked, &t.WebSearch, &tCreated, &fRating, &fReason, &fUpdated); err != nil {
			return Session{}, err
		}
		t.CreatedAt = clock.Format(tCreated)
		if fRating.Valid {
			fb := Feedback{
				TurnID: t.ID,
				Rating: fRating.String,
				Reason: fReason.String,
			}
			if fUpdated.Valid {
				fb.UpdatedAt = clock.Format(fUpdated.Time)
			}
			t.Feedback = &fb
		}
		item.Turns = append(item.Turns, t)
	}
	if err := rows.Err(); err != nil {
		return Session{}, err
	}
	for i := range item.Turns {
		cites, ext, err := s.turnCitations(ctx, item.Turns[i].ID)
		if err != nil {
			return Session{}, err
		}
		item.Turns[i].Citations = cites
		item.Turns[i].ExternalSources = ext
	}
	return item, nil
}

func (s *PGStore) turnCitations(ctx context.Context, turnID string) ([]Citation, []ExternalSource, error) {
	rows, err := s.Pool.Query(ctx, `
		SELECT qc.chunk_id::text, c.id::text, d.id::text, qc.label, qc.origin, qc.graph_supplement, qc.external_url
		FROM qa_citations qc
		LEFT JOIN chunks c ON c.id = qc.chunk_id
		LEFT JOIN documents d ON d.id = qc.document_id
		WHERE qc.turn_id = $1
		ORDER BY qc.id`, db.MustUUID(turnID))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []Citation{}
	ext := []ExternalSource{}
	for rows.Next() {
		var c Citation
		var storedChunkID, liveChunkID, liveDocID, extURL pgtype.Text
		if err := rows.Scan(&storedChunkID, &liveChunkID, &liveDocID, &c.Label, &c.Origin, &c.GraphSupplement, &extURL); err != nil {
			return nil, nil, err
		}
		if c.Origin == "web" {
			ext = append(ext, ExternalSource{
				Title: c.Label,
				URL:   extURL.String,
			})
			continue
		}
		if c.Origin == "kb" && (!storedChunkID.Valid || !liveChunkID.Valid || !liveDocID.Valid) {
			c.ChunkID = nil
			c.DocumentID = nil
			c.Label = "来源已删除"
		} else {
			if liveChunkID.Valid {
				val := liveChunkID.String
				c.ChunkID = &val
			}
			if liveDocID.Valid {
				val := liveDocID.String
				c.DocumentID = &val
			}
		}
		out = append(out, c)
	}
	return out, ext, rows.Err()
}

func (s *PGStore) EnsureSessionOwner(ctx context.Context, owner, id string) (string, error) {
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(id)
	if !okOwner || !okSess {
		return "", apperr.ErrNotFound
	}
	var title string
	err := s.Pool.QueryRow(ctx, `SELECT title FROM qa_sessions WHERE id = $1 AND owner_id = $2`, sessUUID, ownerUUID).Scan(&title)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", apperr.ErrNotFound
	}
	return title, err
}

func (s *PGStore) PatchSession(ctx context.Context, owner, id, title string) (Session, error) {
	title = strings.TrimSpace(title)
	if title == "" || len([]rune(title)) > 80 {
		return Session{}, apperr.WithDetails("VALIDATION_ERROR", "标题需要 1 到 80 个字符", map[string]any{"field": "title"})
	}
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(id)
	if !okOwner || !okSess {
		return Session{}, apperr.ErrNotFound
	}
	tag, err := s.Pool.Exec(ctx, `UPDATE qa_sessions SET title = $3, updated_at = now() WHERE id = $1 AND owner_id = $2`, sessUUID, ownerUUID, title)
	if err != nil {
		return Session{}, err
	}
	if tag.RowsAffected() == 0 {
		return Session{}, apperr.ErrNotFound
	}
	return s.GetSession(ctx, owner, id)
}

func (s *PGStore) DeleteSession(ctx context.Context, owner, id string) error {
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(id)
	if !okOwner || !okSess {
		return apperr.ErrNotFound
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM qa_sessions WHERE id = $1 AND owner_id = $2`, sessUUID, ownerUUID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apperr.ErrNotFound
	}
	return nil
}

func (s *PGStore) RecentHistory(ctx context.Context, owner, sessionID string, limit int) ([]HistoryTurn, error) {
	if limit <= 0 {
		limit = 5
	}
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(sessionID)
	if !okOwner || !okSess {
		return nil, apperr.ErrNotFound
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT t.question, t.answer
		FROM qa_turns t
		JOIN qa_sessions s ON s.id = t.session_id
		WHERE t.session_id = $1 AND s.owner_id = $2
		ORDER BY t.created_at DESC, t.id DESC
		LIMIT $3`, sessUUID, ownerUUID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var desc []HistoryTurn
	for rows.Next() {
		var h HistoryTurn
		if err := rows.Scan(&h.Question, &h.Answer); err != nil {
			return nil, err
		}
		desc = append(desc, h)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(desc)-1; i < j; i, j = i+1, j-1 {
		desc[i], desc[j] = desc[j], desc[i]
	}
	return desc, nil
}

func (s *PGStore) SaveTurn(ctx context.Context, currentTitle string, turn PersistTurn) error {
	scopeBytes, _ := json.Marshal(turn.Scope)
	candUUIDs := uuidSliceOrEmpty(turn.CandidateIDs)
	extraUUIDs := uuidSliceOrEmpty(turn.GraphExtraIDs)

	tx, err := s.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	_, err = tx.Exec(ctx, `
		INSERT INTO qa_turns (
			id, session_id, question, answer, answer_kind, rewritten, reranked, web_search,
			scope, candidate_ids, graph_extra_ids, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`,
		db.MustUUID(turn.ID), db.MustUUID(turn.SessionID), turn.Question, turn.Answer,
		turn.AnswerKind, turn.Rewritten, turn.Reranked, turn.WebSearch,
		scopeBytes, candUUIDs, extraUUIDs, turn.CreatedAt.UTC())
	if err != nil {
		return err
	}
	for _, c := range turn.Citations {
		_, err = tx.Exec(ctx, `
			INSERT INTO qa_citations (
				id, turn_id, chunk_id, document_id, title_snapshot, page_start, origin, graph_supplement, label, external_url
			) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`,
			db.MustUUID(db.NewID()), db.MustUUID(turn.ID),
			nullableUUID(c.ChunkID), nullableUUID(c.DocumentID),
			c.TitleSnapshot, nullablePageStart(c.PageStart), c.Origin, c.GraphSupplement, c.Label, nullableText(c.ExternalURL))
		if err != nil {
			return err
		}
	}
	nextTitle := autoSessionTitle(currentTitle, turn.Question)
	if _, err := tx.Exec(ctx, `UPDATE qa_sessions SET title = $2, updated_at = $3 WHERE id = $1`,
		db.MustUUID(turn.SessionID), nextTitle, turn.CreatedAt.UTC()); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *PGStore) TurnExists(ctx context.Context, owner, sessionID, turnID string) (bool, error) {
	ownerUUID, okOwner := db.UUID(owner)
	sessUUID, okSess := db.UUID(sessionID)
	turnUUID, okTurn := db.UUID(turnID)
	if !okOwner || !okSess || !okTurn {
		return false, nil
	}
	var exists bool
	err := s.Pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM qa_turns t
			JOIN qa_sessions s ON s.id = t.session_id
			WHERE t.id = $1 AND t.session_id = $2 AND s.owner_id = $3
		)`, turnUUID, sessUUID, ownerUUID).Scan(&exists)
	return exists, err
}

func (s *PGStore) PutFeedback(ctx context.Context, owner, turnID, rating, reason string) (Feedback, error) {
	ownerUUID, okOwner := db.UUID(owner)
	turnUUID, okTurn := db.UUID(turnID)
	if !okOwner || !okTurn {
		return Feedback{}, apperr.ErrNotFound
	}
	var out Feedback
	var outReason pgtype.Text
	var updatedAt time.Time
	err := s.Pool.QueryRow(ctx, `
		INSERT INTO qa_feedback (turn_id, owner_id, rating, reason)
		SELECT t.id, s.owner_id, $3, $4
		FROM qa_turns t
		JOIN qa_sessions s ON s.id = t.session_id
		WHERE t.id = $1 AND s.owner_id = $2
		ON CONFLICT (turn_id) DO UPDATE
		SET rating = EXCLUDED.rating,
		    reason = EXCLUDED.reason,
		    updated_at = now()
		RETURNING turn_id::text, rating, reason, updated_at`,
		turnUUID, ownerUUID, rating, nullableText(reason)).
		Scan(&out.TurnID, &out.Rating, &outReason, &updatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Feedback{}, apperr.ErrNotFound
	}
	if err != nil {
		return Feedback{}, err
	}
	out.Reason = outReason.String
	out.UpdatedAt = clock.Format(updatedAt)
	return out, nil
}

func (s *PGStore) ExportDailyFeedbackSummary(ctx context.Context, from, to *time.Time) ([]FeedbackDailySummary, error) {
	var fromArg, toArg any
	if from != nil {
		fromArg = from.UTC()
	}
	if to != nil {
		toArg = to.UTC()
	}
	rows, err := s.Pool.Query(ctx, `
		SELECT
			to_char(updated_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD') AS day,
			COUNT(*) FILTER (WHERE rating = 'up')::int AS up_count,
			COUNT(*) FILTER (WHERE rating = 'down')::int AS down_count,
			COUNT(*)::int AS total,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason = 'wrong_citation')::int AS wrong_citation,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason = 'off_topic')::int AS off_topic,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason = 'incomplete')::int AS incomplete,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason = 'wrong_relation')::int AS wrong_relation,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason = 'other')::int AS other,
			COUNT(*) FILTER (WHERE rating = 'down' AND reason IS NULL)::int AS unspecified
		FROM qa_feedback
		WHERE ($1::timestamptz IS NULL OR updated_at >= $1)
		  AND ($2::timestamptz IS NULL OR updated_at <= $2)
		GROUP BY day
		ORDER BY day DESC`, fromArg, toArg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []FeedbackDailySummary{}
	for rows.Next() {
		var item FeedbackDailySummary
		if err := rows.Scan(
			&item.Date,
			&item.UpCount,
			&item.DownCount,
			&item.Total,
			&item.Reasons.WrongCitation,
			&item.Reasons.OffTopic,
			&item.Reasons.Incomplete,
			&item.Reasons.WrongRelation,
			&item.Reasons.Other,
			&item.Reasons.Unspecified,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func uuidSliceOrEmpty(ids []string) []pgtype.UUID {
	out, ok := db.UUIDs(ids)
	if !ok || out == nil {
		return []pgtype.UUID{}
	}
	return out
}

func nullableUUID(s string) any {
	if u, ok := db.UUID(s); ok {
		return u
	}
	return nil
}

func nullablePageStart(p int) any {
	if p > 0 {
		return p
	}
	return nil
}

func nullableText(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func autoSessionTitle(current, question string) string {
	if current != "新会话" {
		return current
	}
	rs := []rune(strings.TrimSpace(question))
	if len(rs) > 40 {
		return string(rs[:40])
	}
	if len(rs) == 0 {
		return current
	}
	return string(rs)
}
