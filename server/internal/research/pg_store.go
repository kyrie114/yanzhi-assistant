package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/retrieval"
)

// PGStore 基于 PostgreSQL research_tasks / research_steps / research_citations 实现持久化存储。
type PGStore struct {
	pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL 深度查阅存储。
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

func (s *PGStore) CreateTask(ctx context.Context, owner, question string, scope knowledge.ScopeInput, stepLimit int, requestID string) (Task, error) {
	ownerUUID, okOwner := db.UUID(owner)
	if !okOwner {
		return Task{}, apperr.ErrNotFound
	}
	reqUUID, okReq := db.UUID(requestID)
	if !okReq {
		reqUUID = db.MustUUID(uuid.NewString())
	}
	scopeJSON, err := json.Marshal(scope)
	if err != nil {
		return Task{}, err
	}
	id := uuid.NewString()
	var createdAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO research_tasks (id, owner_id, question, scope, status, step_limit, stop_requested, request_id, created_at)
		VALUES ($1, $2, $3, $4::jsonb, 'running', $5, false, $6, now())
		RETURNING created_at`,
		db.MustUUID(id), ownerUUID, question, scopeJSON, stepLimit, reqUUID).Scan(&createdAt)
	if err != nil {
		return Task{}, err
	}
	return Task{
		ID:          id,
		Question:    question,
		Scope:       scope,
		Status:      StatusRunning,
		StatusLabel: StatusLabel(StatusRunning),
		StepLimit:   stepLimit,
		Citations:   []Citation{},
		Steps:       []Step{},
		CreatedAt:   clock.Format(createdAt),
	}, nil
}

func (s *PGStore) GetTask(ctx context.Context, owner, taskID string) (Task, error) {
	ownerUUID, okOwner := db.UUID(owner)
	taskUUID, okTask := db.UUID(taskID)
	if !okOwner || !okTask {
		return Task{}, apperr.ErrNotFound
	}

	var t Task
	var rawScope []byte
	var answer *string
	var createdAt time.Time
	var finishedAt *time.Time
	err := s.pool.QueryRow(ctx, `
		SELECT id::text, question, scope, status, step_limit, failed_step, answer, created_at, finished_at
		FROM research_tasks
		WHERE id = $1 AND owner_id = $2`,
		taskUUID, ownerUUID).Scan(
		&t.ID, &t.Question, &rawScope, &t.Status, &t.StepLimit, &t.FailedStep, &answer, &createdAt, &finishedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Task{}, apperr.ErrNotFound
	}
	if err != nil {
		return Task{}, err
	}
	_ = json.Unmarshal(rawScope, &t.Scope)
	t.StatusLabel = StatusLabel(t.Status)
	if answer != nil {
		t.Answer = *answer
	}
	t.CreatedAt = clock.Format(createdAt)
	if finishedAt != nil {
		formatted := clock.Format(*finishedAt)
		t.FinishedAt = &formatted
	}

	stepRows, err := s.pool.Query(ctx, `
		SELECT id::text, task_id::text, position, action, params_summary, result_refs, status, started_at, elapsed_ms
		FROM research_steps
		WHERE task_id = $1
		ORDER BY position ASC`, taskUUID)
	if err != nil {
		return Task{}, err
	}
	t.Steps = []Step{}
	for stepRows.Next() {
		var st Step
		var rawParams, rawRefs []byte
		var startedAt time.Time
		if err := stepRows.Scan(&st.ID, &st.TaskID, &st.Position, &st.Action, &rawParams, &rawRefs, &st.Status, &startedAt, &st.ElapsedMS); err != nil {
			stepRows.Close()
			return Task{}, err
		}
		st.ActionLabel = ActionLabel(st.Action)
		st.StartedAt = clock.Format(startedAt)
		_ = json.Unmarshal(rawParams, &st.ParamsSummary)
		if st.ParamsSummary == nil {
			st.ParamsSummary = map[string]any{}
		}
		_ = json.Unmarshal(rawRefs, &st.ResultRefs)
		if st.ResultRefs == nil {
			st.ResultRefs = []StepRef{}
		}
		t.Steps = append(t.Steps, st)
	}
	stepRows.Close()
	if err := stepRows.Err(); err != nil {
		return Task{}, err
	}

	citRows, err := s.pool.Query(ctx, `
		SELECT id::text, COALESCE(chunk_id::text, ''), COALESCE(document_id::text, ''), title_snapshot, COALESCE(page_start, 1), label
		FROM research_citations
		WHERE task_id = $1
		ORDER BY id ASC`, taskUUID)
	if err != nil {
		return Task{}, err
	}
	t.Citations = []Citation{}
	for citRows.Next() {
		var c Citation
		if err := citRows.Scan(&c.ID, &c.ChunkID, &c.DocumentID, &c.TitleSnapshot, &c.PageStart, &c.Label); err != nil {
			citRows.Close()
			return Task{}, err
		}
		t.Citations = append(t.Citations, c)
	}
	citRows.Close()
	return t, citRows.Err()
}

func (s *PGStore) ListTasks(ctx context.Context, owner string, limit int) ([]Task, error) {
	ownerUUID, okOwner := db.UUID(owner)
	if !okOwner {
		return []Task{}, nil
	}
	if limit <= 0 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id::text, question, scope, status, step_limit, failed_step, COALESCE(answer, ''), created_at, finished_at
		FROM research_tasks
		WHERE owner_id = $1
		ORDER BY created_at DESC
		LIMIT $2`, ownerUUID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []Task{}
	for rows.Next() {
		var t Task
		var rawScope []byte
		var createdAt time.Time
		var finishedAt *time.Time
		if err := rows.Scan(&t.ID, &t.Question, &rawScope, &t.Status, &t.StepLimit, &t.FailedStep, &t.Answer, &createdAt, &finishedAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(rawScope, &t.Scope)
		t.StatusLabel = StatusLabel(t.Status)
		t.CreatedAt = clock.Format(createdAt)
		if finishedAt != nil {
			formatted := clock.Format(*finishedAt)
			t.FinishedAt = &formatted
		}
		t.Citations = []Citation{}
		t.Steps = []Step{}
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *PGStore) AppendStep(ctx context.Context, taskID string, position int, action string, paramsSummary map[string]any) (Step, error) {
	if paramsSummary == nil {
		paramsSummary = map[string]any{}
	}
	paramsJSON, err := json.Marshal(paramsSummary)
	if err != nil {
		return Step{}, err
	}
	id := uuid.NewString()
	var startedAt time.Time
	err = s.pool.QueryRow(ctx, `
		INSERT INTO research_steps (id, task_id, position, action, params_summary, result_refs, status, started_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, '[]'::jsonb, 'running', now())
		RETURNING started_at`,
		db.MustUUID(id), db.MustUUID(taskID), position, action, paramsJSON).Scan(&startedAt)
	if err != nil {
		return Step{}, err
	}
	return Step{
		ID:            id,
		TaskID:        taskID,
		Position:      position,
		Action:        action,
		ActionLabel:   ActionLabel(action),
		ParamsSummary: paramsSummary,
		ResultRefs:    []StepRef{},
		Status:        StepRunning,
		StartedAt:     clock.Format(startedAt),
	}, nil
}

func (s *PGStore) CompleteStep(ctx context.Context, stepID, status string, refs []StepRef, elapsedMS int) (Step, error) {
	refs = nonNilRefs(refs)
	refsJSON, err := json.Marshal(refs)
	if err != nil {
		return Step{}, err
	}
	var st Step
	var rawParams []byte
	var startedAt time.Time
	err = s.pool.QueryRow(ctx, `
		UPDATE research_steps
		SET status = $2, result_refs = $3::jsonb, elapsed_ms = $4
		WHERE id = $1
		RETURNING id::text, task_id::text, position, action, params_summary, status, started_at, elapsed_ms`,
		db.MustUUID(stepID), status, refsJSON, elapsedMS).Scan(
		&st.ID, &st.TaskID, &st.Position, &st.Action, &rawParams, &st.Status, &startedAt, &st.ElapsedMS)
	if err != nil {
		return Step{}, err
	}
	st.ActionLabel = ActionLabel(st.Action)
	st.StartedAt = clock.Format(startedAt)
	st.ResultRefs = refs
	_ = json.Unmarshal(rawParams, &st.ParamsSummary)
	if st.ParamsSummary == nil {
		st.ParamsSummary = map[string]any{}
	}
	return st, nil
}

func (s *PGStore) FinishTask(ctx context.Context, taskID, status string, failedStep *int, answer string, citations []Citation) (Task, error) {
	taskUUID := db.MustUUID(taskID)
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Task{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var ownerID string
	err = tx.QueryRow(ctx, `
		UPDATE research_tasks
		SET status = $2, failed_step = $3, answer = $4, finished_at = now()
		WHERE id = $1
		RETURNING owner_id::text`,
		taskUUID, status, failedStep, answer).Scan(&ownerID)
	if err != nil {
		return Task{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM research_citations WHERE task_id = $1`, taskUUID); err != nil {
		return Task{}, err
	}
	for _, c := range citations {
		cid := c.ID
		if cid == "" {
			cid = uuid.NewString()
		}
		var chunkVal, docVal any
		if u, ok := db.UUID(c.ChunkID); ok {
			chunkVal = u
		}
		if u, ok := db.UUID(c.DocumentID); ok {
			docVal = u
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO research_citations (id, task_id, chunk_id, document_id, title_snapshot, page_start, label)
			VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			db.MustUUID(cid), taskUUID, chunkVal, docVal, c.TitleSnapshot, max(1, c.PageStart), c.Label); err != nil {
			return Task{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return Task{}, err
	}
	return s.GetTask(ctx, ownerID, taskID)
}

func (s *PGStore) MarkStopRequested(ctx context.Context, owner, taskID string) (bool, error) {
	ownerUUID, okOwner := db.UUID(owner)
	taskUUID, okTask := db.UUID(taskID)
	if !okOwner || !okTask {
		return false, apperr.ErrNotFound
	}
	var currentStatus string
	err := s.pool.QueryRow(ctx, `
		UPDATE research_tasks
		SET stop_requested = true
		WHERE id = $1 AND owner_id = $2
		RETURNING status`, taskUUID, ownerUUID).Scan(&currentStatus)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, apperr.ErrNotFound
	}
	if err != nil {
		return false, err
	}
	return currentStatus == StatusRunning, nil
}

func (s *PGStore) IsStopRequested(ctx context.Context, taskID string) (bool, error) {
	taskUUID, ok := db.UUID(taskID)
	if !ok {
		return false, nil
	}
	var stop bool
	err := s.pool.QueryRow(ctx, `SELECT stop_requested FROM research_tasks WHERE id = $1`, taskUUID).Scan(&stop)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return stop, err
}

// PGDocTool 提供 PostgreSQL 下受 owner_id + allowedDocIDs 双重收紧的文档工具。
type PGDocTool struct {
	Pool *pgxpool.Pool
}

func (t PGDocTool) ListReadyDocs(ctx context.Context, owner string, allowedDocIDs []string) ([]knowledge.Doc, error) {
	ownerUUID, okOwner := db.UUID(owner)
	docUUIDs, okDocs := db.UUIDs(allowedDocIDs)
	if !okOwner || !okDocs || len(docUUIDs) == 0 {
		return []knowledge.Doc{}, nil
	}
	rows, err := t.Pool.Query(ctx, `
		SELECT id::text, kb_id::text, title, year
		FROM documents
		WHERE owner_id = $1 AND id = ANY($2::uuid[]) AND status = 'ready'
		ORDER BY created_at ASC, id ASC`, ownerUUID, docUUIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := []knowledge.Doc{}
	for rows.Next() {
		var d knowledge.Doc
		if err := rows.Scan(&d.ID, &d.KBID, &d.Title, &d.Year); err != nil {
			return nil, err
		}
		d.Status = "ready"
		out = append(out, d)
	}
	return out, rows.Err()
}

func (t PGDocTool) ReadDocChunks(ctx context.Context, owner, docID string, allowedDocIDs []string, limit int) ([]retrieval.Hit, error) {
	if !slices.Contains(allowedDocIDs, docID) {
		return []retrieval.Hit{}, nil
	}
	ownerUUID, okOwner := db.UUID(owner)
	docUUID, okDoc := db.UUID(docID)
	if !okOwner || !okDoc {
		return []retrieval.Hit{}, nil
	}
	if limit <= 0 {
		limit = maxStepChunks
	}
	rows, err := t.Pool.Query(ctx, `
		SELECT c.id::text, d.id::text, d.title, c.page_start, c.text, COALESCE(p.text, '')
		FROM chunks c
		JOIN documents d ON d.id = c.document_id
		LEFT JOIN parent_chunks p ON p.id = c.parent_id
		WHERE d.id = $1 AND d.owner_id = $2 AND d.status = 'ready'
		ORDER BY c.paragraph_index ASC, c.id ASC
		LIMIT $3`, docUUID, ownerUUID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []retrieval.Hit
	for rows.Next() {
		var h retrieval.Hit
		if err := rows.Scan(&h.ChunkID, &h.DocumentID, &h.Title, &h.PageStart, &h.Text, &h.ParentText); err != nil {
			return nil, err
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func (t PGDocTool) TableColumns(ctx context.Context, owner, docID string, allowedDocIDs []string) ([]TableColumnRef, error) {
	var exists *string
	if err := t.Pool.QueryRow(ctx, `SELECT to_regclass('public.document_tables')::text`).Scan(&exists); err != nil || exists == nil {
		return []TableColumnRef{}, nil
	}
	ownerUUID, okOwner := db.UUID(owner)
	docUUIDs, okDocs := db.UUIDs(allowedDocIDs)
	if !okOwner || !okDocs || len(docUUIDs) == 0 {
		return []TableColumnRef{}, nil
	}
	rows, err := t.Pool.Query(ctx, `
		SELECT d.id::text, d.title, dt.name, dt.columns, COALESCE(dt.chunk_id::text, ''), COALESCE(c.page_start, dt.page_no, 1)
		FROM document_tables dt
		JOIN documents d ON d.id = dt.document_id
		LEFT JOIN chunks c ON c.id = dt.chunk_id
		WHERE d.owner_id = $1 AND d.id = ANY($2::uuid[])
		ORDER BY dt.page_no ASC, dt.name ASC
		LIMIT 10`, ownerUUID, docUUIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []TableColumnRef
	for rows.Next() {
		var ref TableColumnRef
		var rawCols []byte
		if err := rows.Scan(&ref.DocumentID, &ref.Title, &ref.TableName, &rawCols, &ref.ChunkID, &ref.PageStart); err != nil {
			return nil, err
		}
		if docID != "" && ref.DocumentID != docID {
			continue
		}
		var cols []struct {
			Name         string `json:"name"`
			InferredType string `json:"inferred_type"`
		}
		_ = json.Unmarshal(rawCols, &cols)
		var parts []string
		for _, c := range cols {
			parts = append(parts, fmt.Sprintf("%s(%s)", c.Name, c.InferredType))
		}
		ref.Summary = strings.Join(parts, ", ")
		out = append(out, ref)
	}
	return out, rows.Err()
}
