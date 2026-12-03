package research

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/retrieval"
)

type memTask struct {
	owner         string
	task          Task
	stopRequested bool
	createdAt     time.Time
}

// MemoryStore 是单机内存模式与无数据库测试用的深度查阅状态存储。
type MemoryStore struct {
	mu    sync.RWMutex
	tasks map[string]*memTask
	steps map[string]string // stepID -> taskID
}

// NewMemoryStore 创建内存深度查阅存储。
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		tasks: make(map[string]*memTask),
		steps: make(map[string]string),
	}
}

func (m *MemoryStore) CreateTask(_ context.Context, owner, question string, scope knowledge.ScopeInput, stepLimit int, _ string) (Task, error) {
	now := time.Now().UTC()
	id := uuid.NewString()
	t := Task{
		ID:          id,
		Question:    question,
		Scope:       scope,
		Status:      StatusRunning,
		StatusLabel: StatusLabel(StatusRunning),
		StepLimit:   stepLimit,
		Citations:   []Citation{},
		Steps:       []Step{},
		CreatedAt:   clock.Format(now),
	}
	m.mu.Lock()
	m.tasks[id] = &memTask{owner: owner, task: cloneTask(t), createdAt: now}
	m.mu.Unlock()
	return t, nil
}

func (m *MemoryStore) GetTask(_ context.Context, owner, taskID string) (Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.tasks[taskID]
	if !ok || rec.owner != owner {
		return Task{}, apperr.ErrNotFound
	}
	return cloneTask(rec.task), nil
}

func (m *MemoryStore) ListTasks(_ context.Context, owner string, limit int) ([]Task, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if limit <= 0 {
		limit = 20
	}
	var recs []*memTask
	for _, rec := range m.tasks {
		if rec.owner == owner {
			recs = append(recs, rec)
		}
	}
	sort.Slice(recs, func(i, j int) bool {
		if !recs[i].createdAt.Equal(recs[j].createdAt) {
			return recs[i].createdAt.After(recs[j].createdAt)
		}
		return recs[i].task.ID > recs[j].task.ID
	})
	if len(recs) > limit {
		recs = recs[:limit]
	}
	out := make([]Task, len(recs))
	for i, r := range recs {
		out[i] = cloneTask(r.task)
	}
	return out, nil
}

func (m *MemoryStore) AppendStep(_ context.Context, taskID string, position int, action string, paramsSummary map[string]any) (Step, error) {
	now := time.Now().UTC()
	step := Step{
		ID:            uuid.NewString(),
		TaskID:        taskID,
		Position:      position,
		Action:        action,
		ActionLabel:   ActionLabel(action),
		ParamsSummary: maps.Clone(paramsSummary),
		ResultRefs:    []StepRef{},
		Status:        StepRunning,
		StartedAt:     clock.Format(now),
	}
	if step.ParamsSummary == nil {
		step.ParamsSummary = map[string]any{}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.tasks[taskID]
	if !ok {
		return Step{}, apperr.ErrNotFound
	}
	rec.task.Steps = append(rec.task.Steps, cloneStep(step))
	m.steps[step.ID] = taskID
	return step, nil
}

func (m *MemoryStore) CompleteStep(_ context.Context, stepID, status string, refs []StepRef, elapsedMS int) (Step, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	taskID, ok := m.steps[stepID]
	if !ok {
		return Step{}, apperr.ErrNotFound
	}
	rec, ok := m.tasks[taskID]
	if !ok {
		return Step{}, apperr.ErrNotFound
	}
	for i := range rec.task.Steps {
		if rec.task.Steps[i].ID == stepID {
			el := elapsedMS
			rec.task.Steps[i].Status = status
			rec.task.Steps[i].ElapsedMS = &el
			rec.task.Steps[i].ResultRefs = nonNilRefs(refs)
			return cloneStep(rec.task.Steps[i]), nil
		}
	}
	return Step{}, apperr.ErrNotFound
}

func (m *MemoryStore) FinishTask(_ context.Context, taskID, status string, failedStep *int, answer string, citations []Citation) (Task, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.tasks[taskID]
	if !ok {
		return Task{}, apperr.ErrNotFound
	}
	now := clock.Format(time.Now().UTC())
	rec.task.Status = status
	rec.task.StatusLabel = StatusLabel(status)
	rec.task.FailedStep = failedStep
	rec.task.Answer = answer
	if citations != nil {
		rec.task.Citations = slices.Clone(citations)
	} else {
		rec.task.Citations = []Citation{}
	}
	rec.task.FinishedAt = &now
	return cloneTask(rec.task), nil
}

func (m *MemoryStore) MarkStopRequested(_ context.Context, owner, taskID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.tasks[taskID]
	if !ok || rec.owner != owner {
		return false, apperr.ErrNotFound
	}
	rec.stopRequested = true
	return rec.task.Status == StatusRunning, nil
}

func (m *MemoryStore) IsStopRequested(_ context.Context, taskID string) (bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, ok := m.tasks[taskID]
	if !ok {
		return false, nil
	}
	return rec.stopRequested, nil
}

// MemoryDocTool 将 *knowledge.MemoryStore 适配为研究动作使用的只读作用域工具。
type MemoryDocTool struct {
	KB *knowledge.MemoryStore
}

func (t MemoryDocTool) ListReadyDocs(_ context.Context, owner string, allowedDocIDs []string) ([]knowledge.Doc, error) {
	if t.KB == nil {
		return []knowledge.Doc{}, nil
	}
	return t.KB.ScopedReadyDocs(owner, allowedDocIDs), nil
}

func (t MemoryDocTool) ReadDocChunks(_ context.Context, owner, docID string, allowedDocIDs []string, limit int) ([]retrieval.Hit, error) {
	if t.KB == nil || !slices.Contains(allowedDocIDs, docID) {
		return []retrieval.Hit{}, nil
	}
	snaps := t.KB.ReadDocChunks(owner, docID, limit)
	hits := make([]retrieval.Hit, len(snaps))
	for i, sn := range snaps {
		hits[i] = retrieval.Hit{
			ChunkID:    sn.ChunkID,
			DocumentID: sn.DocumentID,
			Title:      sn.Title,
			PageStart:  sn.PageStart,
			Text:       sn.Text,
			ParentText: sn.ParentText,
		}
	}
	return hits, nil
}

func (t MemoryDocTool) TableColumns(_ context.Context, owner, docID string, allowedDocIDs []string) ([]TableColumnRef, error) {
	if t.KB == nil {
		return []TableColumnRef{}, nil
	}
	schemas := t.KB.TableSchemas(owner, docID, allowedDocIDs)
	out := make([]TableColumnRef, 0, len(schemas))
	for _, s := range schemas {
		parts := make([]string, 0, len(s.Columns))
		for _, c := range s.Columns {
			parts = append(parts, fmt.Sprintf("%s(%s)", c.Name, c.InferredType))
		}
		out = append(out, TableColumnRef{
			DocumentID: s.DocumentID,
			Title:      s.Title,
			TableName:  s.Name,
			ChunkID:    s.ChunkID,
			PageStart:  s.PageNo,
			Summary:    strings.Join(parts, ", "),
		})
	}
	return out, nil
}

func nonNilRefs(in []StepRef) []StepRef {
	if len(in) == 0 {
		return []StepRef{}
	}
	return slices.Clone(in)
}

func cloneStep(st Step) Step {
	cp := st
	cp.ParamsSummary = maps.Clone(st.ParamsSummary)
	if cp.ParamsSummary == nil {
		cp.ParamsSummary = map[string]any{}
	}
	cp.ResultRefs = nonNilRefs(st.ResultRefs)
	return cp
}

func cloneTask(t Task) Task {
	cp := t
	cp.Citations = slices.Clone(t.Citations)
	if cp.Citations == nil {
		cp.Citations = []Citation{}
	}
	cp.Steps = make([]Step, len(t.Steps))
	for i, s := range t.Steps {
		cp.Steps[i] = cloneStep(s)
	}
	return cp
}
