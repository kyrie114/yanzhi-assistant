package observe

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/db"
)

// PGStore 基于 PostgreSQL 查询 request_logs、model_call_logs、jobs 与 job_stages。
type PGStore struct {
	Pool *pgxpool.Pool
}

// NewPGStore 创建 PostgreSQL 运行日志与入库进度读取实现。
func NewPGStore(pool *pgxpool.Pool) PGStore {
	return PGStore{Pool: pool}
}

// QueryLogs 按筛选条件与固定分页 50 从数据库检索脱敏运行日志。
func (s PGStore) QueryLogs(ctx context.Context, q LogQuery) (LogPage, error) {
	switch q.Type {
	case TypeRequest:
		return s.queryRequestLogs(ctx, q)
	case TypeModel:
		return s.queryModelLogs(ctx, q)
	case TypeIngest:
		return s.queryJobLogs(ctx, q, []string{"ingest", "reembed"})
	case TypeGraph:
		return s.queryJobLogs(ctx, q, []string{"graph_extract"})
	case TypeResearch:
		return s.queryResearchLogs(ctx, q)
	default:
		return LogPage{}, apperr.WithDetails("VALIDATION_ERROR", "日志类型不合法", map[string]any{"field": "type"})
	}
}

func (s PGStore) queryRequestLogs(ctx context.Context, q LogQuery) (LogPage, error) {
	conds, args := buildTimeUserFilter("user_id", q)
	where := joinWhere(conds)

	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM request_logs `+where, args...).Scan(&total); err != nil {
		return LogPage{}, err
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	queryArgs := append(args, PageSize, (q.Page-1)*PageSize)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id::text, COALESCE(request_id::text, ''), COALESCE(user_id::text, ''), method, path, status, elapsed_ms, created_at
		FROM request_logs %s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d`, where, limitArg, offsetArg), queryArgs...)
	if err != nil {
		return LogPage{}, err
	}
	defer rows.Close()

	items := make([]LogItem, 0)
	for rows.Next() {
		var id, reqID, userID, method, path string
		var statusCode, elapsedMS int
		var createdAt time.Time
		if err := rows.Scan(&id, &reqID, &userID, &method, &path, &statusCode, &elapsedMS, &createdAt); err != nil {
			return LogPage{}, err
		}
		cleanPath := stripQuery(path)
		sc := statusCode
		el := elapsedMS
		items = append(items, LogItem{
			ID:         id,
			Type:       TypeRequest,
			RequestID:  reqID,
			UserID:     userID,
			Method:     method,
			Path:       cleanPath,
			Status:     strconv.Itoa(statusCode),
			StatusCode: &sc,
			ElapsedMS:  &el,
			Summary:    fmt.Sprintf("%s %s -> %d (%dms)", method, cleanPath, statusCode, elapsedMS),
			CreatedAt:  formatTime(createdAt),
		})
	}
	if err := rows.Err(); err != nil {
		return LogPage{}, err
	}
	return LogPage{Items: items, Total: total, Page: q.Page, PageSize: PageSize}, nil
}

func (s PGStore) queryModelLogs(ctx context.Context, q LogQuery) (LogPage, error) {
	conds, args := buildTimeUserFilter("user_id", q)
	where := joinWhere(conds)

	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM model_call_logs `+where, args...).Scan(&total); err != nil {
		return LogPage{}, err
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	queryArgs := append(args, PageSize, (q.Page-1)*PageSize)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id::text, COALESCE(request_id::text, ''), COALESCE(user_id::text, ''), kind, model,
		       elapsed_ms, prompt_tokens, completion_tokens, status, COALESCE(prompt_sha256, ''), created_at
		FROM model_call_logs %s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d`, where, limitArg, offsetArg), queryArgs...)
	if err != nil {
		return LogPage{}, err
	}
	defer rows.Close()

	items := make([]LogItem, 0)
	for rows.Next() {
		var id, reqID, userID, kind, model, status, promptHash string
		var elapsedMS, promptTok, compTok int
		var createdAt time.Time
		if err := rows.Scan(&id, &reqID, &userID, &kind, &model, &elapsedMS, &promptTok, &compTok, &status, &promptHash, &createdAt); err != nil {
			return LogPage{}, err
		}
		el := elapsedMS
		pt := promptTok
		ct := compTok
		items = append(items, LogItem{
			ID:               id,
			Type:             TypeModel,
			RequestID:        reqID,
			UserID:           userID,
			Kind:             kind,
			Model:            model,
			Status:           status,
			ElapsedMS:        &el,
			PromptTokens:     &pt,
			CompletionTokens: &ct,
			PromptHash:       promptHash,
			Summary:          fmt.Sprintf("%s %s -> %s (%dms, in=%d, out=%d)", kind, model, status, elapsedMS, promptTok, compTok),
			CreatedAt:        formatTime(createdAt),
		})
	}
	if err := rows.Err(); err != nil {
		return LogPage{}, err
	}
	return LogPage{Items: items, Total: total, Page: q.Page, PageSize: PageSize}, nil
}

func (s PGStore) queryJobLogs(ctx context.Context, q LogQuery, kinds []string) (LogPage, error) {
	conds := []string{"kind = ANY($1::text[])"}
	args := []any{kinds}
	extraConds, extraArgs := buildTimeUserFilterOffset("owner_id", q, len(args))
	conds = append(conds, extraConds...)
	args = append(args, extraArgs...)
	where := joinWhere(conds)

	var total int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM jobs `+where, args...).Scan(&total); err != nil {
		return LogPage{}, err
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	queryArgs := append(args, PageSize, (q.Page-1)*PageSize)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT id::text, kind, COALESCE(owner_id::text, ''), target_id::text, COALESCE(request_id::text, ''), attempt, status, created_at
		FROM jobs %s
		ORDER BY created_at DESC, id DESC
		LIMIT $%d OFFSET $%d`, where, limitArg, offsetArg), queryArgs...)
	if err != nil {
		return LogPage{}, err
	}
	defer rows.Close()

	items := make([]LogItem, 0)
	for rows.Next() {
		var id, kind, userID, targetID, reqID, status string
		var attempt int
		var createdAt time.Time
		if err := rows.Scan(&id, &kind, &userID, &targetID, &reqID, &attempt, &status, &createdAt); err != nil {
			return LogPage{}, err
		}
		att := attempt
		items = append(items, LogItem{
			ID:        id,
			Type:      q.Type,
			RequestID: reqID,
			UserID:    userID,
			Kind:      kind,
			TargetID:  targetID,
			Status:    status,
			Attempt:   &att,
			Summary:   fmt.Sprintf("%s target=%s attempt=%d -> %s", kind, targetID, attempt, status),
			CreatedAt: formatTime(createdAt),
		})
	}
	if err := rows.Err(); err != nil {
		return LogPage{}, err
	}
	return LogPage{Items: items, Total: total, Page: q.Page, PageSize: PageSize}, nil
}

func (s PGStore) queryResearchLogs(ctx context.Context, q LogQuery) (LogPage, error) {
	var conds []string
	var args []any
	next := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}
	if q.UserID != "" {
		conds = append(conds, fmt.Sprintf("t.owner_id::text = %s", next(q.UserID)))
	}
	if q.From != nil {
		conds = append(conds, fmt.Sprintf("s.started_at >= %s", next(*q.From)))
	}
	if q.To != nil {
		conds = append(conds, fmt.Sprintf("s.started_at <= %s", next(*q.To)))
	}
	where := joinWhere(conds)

	var total int
	if err := s.Pool.QueryRow(ctx, `
		SELECT count(*)
		FROM research_steps s
		JOIN research_tasks t ON t.id = s.task_id `+where, args...).Scan(&total); err != nil {
		return LogPage{}, err
	}

	limitArg := len(args) + 1
	offsetArg := len(args) + 2
	queryArgs := append(args, PageSize, (q.Page-1)*PageSize)
	rows, err := s.Pool.Query(ctx, fmt.Sprintf(`
		SELECT s.id::text, s.action, t.owner_id::text, t.id::text, COALESCE(t.request_id::text, ''),
		       s.position, s.status, s.started_at, COALESCE(s.elapsed_ms, 0)
		FROM research_steps s
		JOIN research_tasks t ON t.id = s.task_id
		%s
		ORDER BY s.started_at DESC, s.id DESC
		LIMIT $%d OFFSET $%d`, where, limitArg, offsetArg), queryArgs...)
	if err != nil {
		return LogPage{}, err
	}
	defer rows.Close()

	items := make([]LogItem, 0)
	for rows.Next() {
		var id, action, userID, taskID, reqID, status string
		var pos, elapsedMS int
		var startedAt time.Time
		if err := rows.Scan(&id, &action, &userID, &taskID, &reqID, &pos, &status, &startedAt, &elapsedMS); err != nil {
			return LogPage{}, err
		}
		att := pos
		el := elapsedMS
		items = append(items, LogItem{
			ID:        id,
			Type:      TypeResearch,
			RequestID: reqID,
			UserID:    userID,
			Kind:      action,
			TargetID:  taskID,
			Status:    status,
			Attempt:   &att,
			ElapsedMS: &el,
			Summary:   fmt.Sprintf("step=%d %s task=%s -> %s (%dms)", pos, action, taskID, status, elapsedMS),
			CreatedAt: formatTime(startedAt),
		})
	}
	if err := rows.Err(); err != nil {
		return LogPage{}, err
	}
	return LogPage{Items: items, Total: total, Page: q.Page, PageSize: PageSize}, nil
}

// IngestProgress 读取文档所属权与最新入库任务五阶段拆解状态。
func (s PGStore) IngestProgress(ctx context.Context, owner, docID string) (IngestProgress, error) {
	docUUID, ok := db.UUID(docID)
	if !ok {
		return IngestProgress{}, apperr.ErrNotFound
	}
	ownerUUID, ok := db.UUID(owner)
	if !ok {
		return IngestProgress{}, apperr.ErrNotFound
	}

	var docStatus string
	var manualRetry int
	err := s.Pool.QueryRow(ctx, `
		SELECT status, manual_retry_count
		FROM documents
		WHERE id = $1 AND owner_id = $2`, docUUID, ownerUUID).Scan(&docStatus, &manualRetry)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestProgress{}, apperr.ErrNotFound
	}
	if err != nil {
		return IngestProgress{}, err
	}

	var jobID string
	var attempt int
	var hbAt *time.Time
	err = s.Pool.QueryRow(ctx, `
		SELECT id::text, attempt, heartbeat_at
		FROM jobs
		WHERE target_id = $1 AND kind IN ('ingest', 'reembed')
		ORDER BY created_at DESC, id DESC
		LIMIT 1`, docUUID).Scan(&jobID, &attempt, &hbAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return IngestProgress{
			DocumentID:       docID,
			DocumentStatus:   docStatus,
			Attempt:          0,
			ManualRetryCount: manualRetry,
			HeartbeatAt:      nil,
			Stages:           normalizeStages(nil),
		}, nil
	}
	if err != nil {
		return IngestProgress{}, err
	}

	var hbStr *string
	if hbAt != nil {
		formatted := formatTime(*hbAt)
		hbStr = &formatted
	}

	rows, err := s.Pool.Query(ctx, `
		SELECT name, status, started_at, finished_at
		FROM job_stages
		WHERE job_id = $1`, db.MustUUID(jobID))
	if err != nil {
		return IngestProgress{}, err
	}
	defer rows.Close()

	byName := make(map[string]StageInfo, len(StageOrder))
	for rows.Next() {
		var name, status string
		var startedAt, finishedAt *time.Time
		if err := rows.Scan(&name, &status, &startedAt, &finishedAt); err != nil {
			return IngestProgress{}, err
		}
		var startStr, finishStr *string
		if startedAt != nil {
			v := formatTime(*startedAt)
			startStr = &v
		}
		if finishedAt != nil {
			v := formatTime(*finishedAt)
			finishStr = &v
		}
		byName[name] = StageInfo{
			Name:       name,
			Status:     status,
			StartedAt:  startStr,
			FinishedAt: finishStr,
		}
	}
	if err := rows.Err(); err != nil {
		return IngestProgress{}, err
	}

	return IngestProgress{
		DocumentID:       docID,
		DocumentStatus:   docStatus,
		Attempt:          attempt,
		ManualRetryCount: manualRetry,
		HeartbeatAt:      hbStr,
		Stages:           normalizeStages(byName),
	}, nil
}

func buildTimeUserFilter(userCol string, q LogQuery) ([]string, []any) {
	return buildTimeUserFilterOffset(userCol, q, 0)
}

func buildTimeUserFilterOffset(userCol string, q LogQuery, offset int) ([]string, []any) {
	var conds []string
	var args []any
	next := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", offset+len(args))
	}
	if q.UserID != "" {
		conds = append(conds, fmt.Sprintf("COALESCE(%s::text, '') = %s", userCol, next(q.UserID)))
	}
	if q.From != nil {
		conds = append(conds, fmt.Sprintf("created_at >= %s", next(*q.From)))
	}
	if q.To != nil {
		conds = append(conds, fmt.Sprintf("created_at <= %s", next(*q.To)))
	}
	return conds, args
}

func joinWhere(conds []string) string {
	if len(conds) == 0 {
		return ""
	}
	return "WHERE " + strings.Join(conds, " AND ")
}
