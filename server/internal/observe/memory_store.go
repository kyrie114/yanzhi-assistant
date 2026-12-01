package observe

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"sync"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/applog"
	"yanzhi/server/internal/provider"
)

// DocLookup 读取文档状态与人工重试次数并校验文档所有权。
type DocLookup interface {
	GetDoc(ctx context.Context, owner, id string) (knowledge.Doc, error)
}

// ModelCallSource 提供内存态脱敏模型调用记录。
type ModelCallSource interface {
	Calls() []provider.CallMeta
}

// MemoryJobRecord 描述单条后台任务日志（ingest/graph/research）。
type MemoryJobRecord struct {
	ID        string
	Type      string // "ingest" | "graph" | "research"
	Kind      string // "ingest" | "reembed" | "graph_extract" | "research"
	UserID    string
	TargetID  string
	RequestID string
	Status    string
	Attempt   int
	CreatedAt time.Time
}

// MemoryIngestRecord 描述某篇文档显式记录的内存入库阶段状态。
type MemoryIngestRecord struct {
	DocumentID  string
	OwnerID     string
	Attempt     int
	HeartbeatAt *time.Time
	Stages      []StageInfo
}

type memoryReqEntry struct {
	id    string
	entry applog.RequestLogEntry
}

// MemoryStore 是单机内存模式下的运行日志与入库进度存储实现，同时实现 applog.RequestLogSink。
type MemoryStore struct {
	docs   DocLookup
	models ModelCallSource

	mu     sync.RWMutex
	seq    int
	reqs   []memoryReqEntry
	jobs   []MemoryJobRecord
	ingest map[string]MemoryIngestRecord
}

// NewMemoryStore 创建内存日志与入库进度存储。
func NewMemoryStore(docs DocLookup, models ModelCallSource) *MemoryStore {
	return &MemoryStore{
		docs:   docs,
		models: models,
		ingest: make(map[string]MemoryIngestRecord),
	}
}

// RecordRequest 实现 applog.RequestLogSink，记录单次 HTTP 请求脱敏元数据。
func (m *MemoryStore) RecordRequest(_ context.Context, entry applog.RequestLogEntry) {
	if entry.CreatedAt.IsZero() {
		entry.CreatedAt = time.Now().UTC()
	}
	entry.Path = stripQuery(entry.Path)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	id := fmt.Sprintf("req-log-%d", m.seq)
	m.reqs = append(m.reqs, memoryReqEntry{id: id, entry: entry})
}

// RecordJob 记录后台任务摘要事件。
func (m *MemoryStore) RecordJob(rec MemoryJobRecord) {
	if rec.CreatedAt.IsZero() {
		rec.CreatedAt = time.Now().UTC()
	}
	if rec.Attempt < 1 {
		rec.Attempt = 1
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec.ID == "" {
		m.seq++
		rec.ID = fmt.Sprintf("job-log-%d", m.seq)
	}
	m.jobs = append(m.jobs, rec)
}

// RecordIngest 记录某篇文档显式的五阶段进度（主要用于测试与阶段驱动验证）。
func (m *MemoryStore) RecordIngest(rec MemoryIngestRecord) {
	byName := make(map[string]StageInfo, len(rec.Stages))
	for _, st := range rec.Stages {
		byName[st.Name] = st
	}
	rec.Stages = normalizeStages(byName)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ingest[rec.DocumentID] = rec
}

// QueryLogs 按筛选条件与固定分页大小 50 返回脱敏日志。
func (m *MemoryStore) QueryLogs(_ context.Context, q LogQuery) (LogPage, error) {
	switch q.Type {
	case TypeRequest:
		return m.queryRequests(q), nil
	case TypeModel:
		return m.queryModelCalls(q), nil
	case TypeIngest, TypeGraph, TypeResearch:
		return m.queryJobs(q), nil
	default:
		return LogPage{}, apperr.WithDetails("VALIDATION_ERROR", "日志类型不合法", map[string]any{"field": "type"})
	}
}

func (m *MemoryStore) queryRequests(q LogQuery) LogPage {
	m.mu.RLock()
	snapshot := slices.Clone(m.reqs)
	m.mu.RUnlock()

	sort.SliceStable(snapshot, func(i, j int) bool {
		if !snapshot[i].entry.CreatedAt.Equal(snapshot[j].entry.CreatedAt) {
			return snapshot[i].entry.CreatedAt.After(snapshot[j].entry.CreatedAt)
		}
		return i > j
	})

	items := make([]LogItem, 0, len(snapshot))
	for _, rec := range snapshot {
		e := rec.entry
		if q.UserID != "" && e.UserID != q.UserID {
			continue
		}
		if !inRange(e.CreatedAt, q.From, q.To) {
			continue
		}
		path := stripQuery(e.Path)
		statusCode := e.Status
		elapsed := e.ElapsedMS
		items = append(items, LogItem{
			ID:         rec.id,
			Type:       TypeRequest,
			RequestID:  e.RequestID,
			UserID:     e.UserID,
			Method:     e.Method,
			Path:       path,
			Status:     strconv.Itoa(e.Status),
			StatusCode: &statusCode,
			ElapsedMS:  &elapsed,
			Summary:    fmt.Sprintf("%s %s -> %d (%dms)", e.Method, path, e.Status, e.ElapsedMS),
			CreatedAt:  formatTime(e.CreatedAt),
		})
	}
	return paginateItems(items, q.Page)
}

func (m *MemoryStore) queryModelCalls(q LogQuery) LogPage {
	if m.models == nil {
		return paginateItems(nil, q.Page)
	}
	calls := m.models.Calls()
	now := time.Now().UTC()
	items := make([]LogItem, 0, len(calls))
	for i := len(calls) - 1; i >= 0; i-- {
		c := calls[i]
		if q.UserID != "" && c.UserID != q.UserID {
			continue
		}
		if !inRange(now, q.From, q.To) {
			continue
		}
		elapsed := c.ElapsedMS
		pt := c.Usage.Prompt
		ct := c.Usage.Completion
		items = append(items, LogItem{
			ID:               fmt.Sprintf("model-call-%d", i+1),
			Type:             TypeModel,
			RequestID:        c.RequestID,
			UserID:           c.UserID,
			Kind:             c.Kind,
			Model:            c.Model,
			Status:           c.Status,
			ElapsedMS:        &elapsed,
			PromptTokens:     &pt,
			CompletionTokens: &ct,
			PromptHash:       c.PromptHash,
			Summary:          fmt.Sprintf("%s %s -> %s (%dms, in=%d, out=%d)", c.Kind, c.Model, c.Status, c.ElapsedMS, c.Usage.Prompt, c.Usage.Completion),
			CreatedAt:        formatTime(now),
		})
	}
	return paginateItems(items, q.Page)
}

func (m *MemoryStore) queryJobs(q LogQuery) LogPage {
	m.mu.RLock()
	snapshot := slices.Clone(m.jobs)
	m.mu.RUnlock()

	sort.SliceStable(snapshot, func(i, j int) bool {
		if !snapshot[i].CreatedAt.Equal(snapshot[j].CreatedAt) {
			return snapshot[i].CreatedAt.After(snapshot[j].CreatedAt)
		}
		return i > j
	})

	items := make([]LogItem, 0, len(snapshot))
	for _, rec := range snapshot {
		if rec.Type != q.Type {
			continue
		}
		if q.UserID != "" && rec.UserID != q.UserID {
			continue
		}
		if !inRange(rec.CreatedAt, q.From, q.To) {
			continue
		}
		attempt := rec.Attempt
		items = append(items, LogItem{
			ID:        rec.ID,
			Type:      rec.Type,
			RequestID: rec.RequestID,
			UserID:    rec.UserID,
			Kind:      rec.Kind,
			TargetID:  rec.TargetID,
			Status:    rec.Status,
			Attempt:   &attempt,
			Summary:   fmt.Sprintf("%s target=%s attempt=%d -> %s", rec.Kind, rec.TargetID, rec.Attempt, rec.Status),
			CreatedAt: formatTime(rec.CreatedAt),
		})
	}
	return paginateItems(items, q.Page)
}

// IngestProgress 返回文档的当前入库尝试、人工重试次数与五阶段状态。
func (m *MemoryStore) IngestProgress(ctx context.Context, owner, docID string) (IngestProgress, error) {
	if m.docs == nil {
		return IngestProgress{}, apperr.ErrNotFound
	}
	doc, err := m.docs.GetDoc(ctx, owner, docID)
	if err != nil {
		return IngestProgress{}, err
	}
	manualRetries := 0
	if doc.ManualRetryCount != nil {
		manualRetries = *doc.ManualRetryCount
	}

	m.mu.RLock()
	rec, ok := m.ingest[docID]
	m.mu.RUnlock()

	if ok && (rec.OwnerID == "" || rec.OwnerID == owner) {
		var hb *string
		if rec.HeartbeatAt != nil {
			s := formatTime(*rec.HeartbeatAt)
			hb = &s
		}
		return IngestProgress{
			DocumentID:       doc.ID,
			DocumentStatus:   doc.Status,
			Attempt:          rec.Attempt,
			ManualRetryCount: manualRetries,
			HeartbeatAt:      hb,
			Stages:           slices.Clone(rec.Stages),
		}, nil
	}

	return synthesizeIngestProgress(doc, manualRetries), nil
}

func synthesizeIngestProgress(doc knowledge.Doc, manualRetries int) IngestProgress {
	var heartbeat *string
	if doc.CreatedAt != "" {
		s := doc.CreatedAt
		heartbeat = &s
	}
	attempt := 1
	byName := make(map[string]StageInfo, len(StageOrder))
	switch doc.Status {
	case "ready", "已完成":
		for _, name := range StageOrder {
			byName[name] = StageInfo{Name: name, Status: "succeeded"}
		}
	case "embedding", "向量化中":
		for _, name := range StageOrder[:4] {
			byName[name] = StageInfo{Name: name, Status: "succeeded"}
		}
		byName["embed"] = StageInfo{Name: "embed", Status: "running"}
	case "parsing", "解析中":
		byName["fetch"] = StageInfo{Name: "fetch", Status: "succeeded"}
		byName["parse"] = StageInfo{Name: "parse", Status: "running"}
	case "failed", "失败":
		byName["fetch"] = StageInfo{Name: "fetch", Status: "succeeded"}
		byName["parse"] = StageInfo{Name: "parse", Status: "failed"}
	case "uploaded", "pending", "待处理":
		attempt = 0
	}
	return IngestProgress{
		DocumentID:       doc.ID,
		DocumentStatus:   doc.Status,
		Attempt:          attempt,
		ManualRetryCount: manualRetries,
		HeartbeatAt:      heartbeat,
		Stages:           normalizeStages(byName),
	}
}

func inRange(ts time.Time, from, to *time.Time) bool {
	if from != nil && ts.Before(*from) {
		return false
	}
	if to != nil && ts.After(*to) {
		return false
	}
	return true
}
