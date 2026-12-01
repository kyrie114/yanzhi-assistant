package observe

import (
	"context"
	"fmt"
	"strings"
	"time"

	"yanzhi/server/internal/access"
	"yanzhi/server/internal/apperr"
)

const (
	// PageSize 是管理端运行日志列表的固定分页大小（api-design.md: page_size=50）。
	PageSize = 50

	TypeRequest  = "request"
	TypeIngest   = "ingest"
	TypeGraph    = "graph"
	TypeResearch = "research"
	TypeModel    = "model"
)

// StageOrder 定义入库流水线五个固定阶段的展示顺序。
var StageOrder = []string{"fetch", "parse", "recognize", "chunk", "embed"}

var shanghaiLoc = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}()

// LogQuery 描述管理端日志查询的筛选与分页参数。
type LogQuery struct {
	Type   string
	UserID string
	From   *time.Time
	To     *time.Time
	Page   int
}

// LogItem 是脱敏后的单条运维日志摘要，不包含提示词、回答、文档全文、邮箱或明文密钥（AC-24-03）。
type LogItem struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	RequestID        string `json:"request_id,omitempty"`
	UserID           string `json:"user_id,omitempty"`
	Method           string `json:"method,omitempty"`
	Path             string `json:"path,omitempty"`
	Kind             string `json:"kind,omitempty"`
	TargetID         string `json:"target_id,omitempty"`
	Model            string `json:"model,omitempty"`
	Status           string `json:"status"`
	StatusCode       *int   `json:"status_code,omitempty"`
	ElapsedMS        *int   `json:"elapsed_ms,omitempty"`
	Attempt          *int   `json:"attempt,omitempty"`
	PromptTokens     *int   `json:"prompt_tokens,omitempty"`
	CompletionTokens *int   `json:"completion_tokens,omitempty"`
	PromptHash       string `json:"prompt_hash,omitempty"`
	Summary          string `json:"summary"`
	CreatedAt        string `json:"created_at"`
}

// LogPage 是固定 50 条分页的日志响应。
type LogPage struct {
	Items    []LogItem `json:"items"`
	Total    int       `json:"total"`
	Page     int       `json:"page"`
	PageSize int       `json:"page_size"`
}

// StageInfo 描述单篇文档入库流水线中某个阶段的状态与起止时间。
type StageInfo struct {
	Name       string  `json:"name"`
	Status     string  `json:"status"`
	StartedAt  *string `json:"started_at"`
	FinishedAt *string `json:"finished_at"`
}

// IngestProgress 描述文档当前入库尝试、人工重试次数与五阶段状态。
type IngestProgress struct {
	DocumentID       string      `json:"document_id"`
	DocumentStatus   string      `json:"document_status"`
	Attempt          int         `json:"attempt"`
	ManualRetryCount int         `json:"manual_retry_count"`
	HeartbeatAt      *string     `json:"heartbeat_at"`
	Stages           []StageInfo `json:"stages"`
}

// Store 抽象运行日志查询与入库进度读取后端。
type Store interface {
	QueryLogs(ctx context.Context, q LogQuery) (LogPage, error)
	IngestProgress(ctx context.Context, owner, docID string) (IngestProgress, error)
}

// Service 提供管理端日志筛选与用户文档入库进度查询。
type Service struct {
	store Store
}

// NewService 创建可观测性查询服务。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// ParseLogQuery 解析并校验管理端日志筛选参数。
func ParseLogQuery(rawType, rawUserID, rawFrom, rawTo string, rawPage int) (LogQuery, error) {
	t := strings.TrimSpace(strings.ToLower(rawType))
	if t == "" {
		t = TypeRequest
	}
	switch t {
	case TypeRequest, TypeIngest, TypeGraph, TypeResearch, TypeModel:
	default:
		return LogQuery{}, apperr.WithDetails("VALIDATION_ERROR", "日志类型不合法", map[string]any{"field": "type"})
	}

	var fromPtr, toPtr *time.Time
	if s := strings.TrimSpace(rawFrom); s != "" {
		tm, err := parseTimeBound(s, false)
		if err != nil {
			return LogQuery{}, apperr.WithDetails("VALIDATION_ERROR", "起始时间格式不正确", map[string]any{"field": "from"})
		}
		fromPtr = &tm
	}
	if s := strings.TrimSpace(rawTo); s != "" {
		tm, err := parseTimeBound(s, true)
		if err != nil {
			return LogQuery{}, apperr.WithDetails("VALIDATION_ERROR", "结束时间格式不正确", map[string]any{"field": "to"})
		}
		toPtr = &tm
	}
	if fromPtr != nil && toPtr != nil && fromPtr.After(*toPtr) {
		return LogQuery{}, apperr.WithDetails("VALIDATION_ERROR", "起始时间不能晚于结束时间", map[string]any{"field": "from"})
	}

	page := rawPage
	if page < 1 {
		page = 1
	}
	return LogQuery{
		Type:   t,
		UserID: strings.TrimSpace(rawUserID),
		From:   fromPtr,
		To:     toPtr,
		Page:   page,
	}, nil
}

// QueryLogs 以管理员身份按类型、用户和时间范围查询运行日志（固定每页 50 条）。
func (s *Service) QueryLogs(ctx context.Context, role string, q LogQuery) (LogPage, error) {
	switch access.Gate(&access.Principal{Role: role, Verified: true}, access.ActAdmin, false) {
	case access.Allow:
	case access.Unauthenticated:
		return LogPage{}, apperr.ErrUnauthenticated
	default:
		return LogPage{}, apperr.ErrForbidden
	}
	if q.Type == "" {
		q.Type = TypeRequest
	}
	if q.Page < 1 {
		q.Page = 1
	}
	return s.store.QueryLogs(ctx, q)
}

// GetIngestProgress 按所有权查询文档当前入库阶段拆解与心跳时间。
func (s *Service) GetIngestProgress(ctx context.Context, caller, docID string) (IngestProgress, error) {
	if strings.TrimSpace(docID) == "" {
		return IngestProgress{}, apperr.ErrNotFound
	}
	return s.store.IngestProgress(ctx, caller, docID)
}

func parseTimeBound(raw string, endOfDay bool) (time.Time, error) {
	if tm, err := time.Parse(time.RFC3339Nano, raw); err == nil {
		return tm.UTC(), nil
	}
	if tm, err := time.Parse(time.RFC3339, raw); err == nil {
		return tm.UTC(), nil
	}
	if tm, err := time.ParseInLocation("2006-01-02", raw, shanghaiLoc); err == nil {
		if endOfDay {
			tm = tm.Add(24*time.Hour - time.Nanosecond)
		}
		return tm.UTC(), nil
	}
	return time.Time{}, fmt.Errorf("invalid time %q", raw)
}

func formatTime(t time.Time) string {
	return t.In(shanghaiLoc).Format(time.RFC3339)
}

func stripQuery(path string) string {
	if i := strings.IndexByte(path, '?'); i >= 0 {
		return path[:i]
	}
	return path
}

func paginateItems(all []LogItem, page int) LogPage {
	total := len(all)
	if page < 1 {
		page = 1
	}
	offset := (page - 1) * PageSize
	if offset >= total {
		return LogPage{
			Items:    []LogItem{},
			Total:    total,
			Page:     page,
			PageSize: PageSize,
		}
	}
	end := offset + PageSize
	if end > total {
		end = total
	}
	out := make([]LogItem, end-offset)
	copy(out, all[offset:end])
	return LogPage{
		Items:    out,
		Total:    total,
		Page:     page,
		PageSize: PageSize,
	}
}

func normalizeStages(byName map[string]StageInfo) []StageInfo {
	out := make([]StageInfo, 0, len(StageOrder))
	for _, name := range StageOrder {
		if st, ok := byName[name]; ok {
			out = append(out, st)
			continue
		}
		out = append(out, StageInfo{Name: name, Status: "pending"})
	}
	return out
}
