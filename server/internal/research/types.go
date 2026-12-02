package research

import (
	"context"

	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/retrieval"
	"yanzhi/server/internal/wiki"
)

const (
	DefaultStepLimit = 8

	StatusRunning   = "running"
	StatusStopped   = "stopped"
	StatusFailed    = "failed"
	StatusCompleted = "completed"

	StepRunning   = "running"
	StepSucceeded = "succeeded"
	StepFailed    = "failed"

	ActionSearchKB      = "search_kb"
	ActionReadChunks    = "read_chunks"
	ActionListDocuments = "list_documents"
	ActionQueryGraph    = "query_graph"
	ActionSearchWiki    = "search_wiki"
	ActionTableColumns  = "table_columns"
	ActionAnswer        = "answer"
)

// ActionLabel 返回深度查阅动作的中文展示名称。
func ActionLabel(action string) string {
	switch action {
	case ActionSearchKB:
		return "检索资料"
	case ActionReadChunks:
		return "阅读片段"
	case ActionListDocuments:
		return "列出资料"
	case ActionQueryGraph:
		return "查看图谱"
	case ActionSearchWiki:
		return "查看主题页"
	case ActionTableColumns:
		return "查看表格列说明"
	case ActionAnswer:
		return "整理回答"
	default:
		return action
	}
}

// StatusLabel 返回深度查阅状态的中文名称。
func StatusLabel(status string) string {
	switch status {
	case StatusRunning:
		return "进行中"
	case StatusStopped:
		return "已停止"
	case StatusFailed:
		return "失败"
	case StatusCompleted:
		return "已完成"
	default:
		return status
	}
}

// StepRef 描述单步查阅命中的元数据引用（不含切块正文，防止元数据泄漏）。
type StepRef struct {
	Alias      string `json:"alias,omitempty"`
	ChunkID    string `json:"chunk_id,omitempty"`
	DocumentID string `json:"document_id,omitempty"`
	PageID     string `json:"page_id,omitempty"`
	Title      string `json:"title"`
	PageStart  int    `json:"page_start,omitempty"`
	Kind       string `json:"kind"` // "chunk" | "document" | "graph" | "wiki" | "table"
}

// Step 表示一次深度查阅中的一个执行步骤及其元数据结果。
type Step struct {
	ID            string         `json:"id"`
	TaskID        string         `json:"task_id"`
	Position      int            `json:"position"`
	Action        string         `json:"action"`
	ActionLabel   string         `json:"action_label"`
	ParamsSummary map[string]any `json:"params_summary"`
	ResultRefs    []StepRef      `json:"result_refs"`
	Status        string         `json:"status"`
	StartedAt     string         `json:"started_at"`
	ElapsedMS     *int           `json:"elapsed_ms"`
}

// Citation 保存最终回答对应的原文出处快照。
type Citation struct {
	ID            string `json:"id"`
	ChunkID       string `json:"chunk_id"`
	DocumentID    string `json:"document_id"`
	TitleSnapshot string `json:"title_snapshot"`
	PageStart     int    `json:"page_start"`
	Label         string `json:"label"`
}

// Task 表示一次深度查阅任务的完整状态、步骤列表与最终回答。
type Task struct {
	ID          string               `json:"id"`
	Question    string               `json:"question"`
	Scope       knowledge.ScopeInput `json:"scope"`
	Status      string               `json:"status"`
	StatusLabel string               `json:"status_label"`
	StepLimit   int                  `json:"step_limit"`
	FailedStep  *int                 `json:"failed_step"`
	Answer      string               `json:"answer"`
	Citations   []Citation           `json:"citations"`
	Steps       []Step               `json:"steps"`
	CreatedAt   string               `json:"created_at"`
	FinishedAt  *string              `json:"finished_at"`
}

// StartInput 为 POST /api/v1/research-tasks 请求体。
type StartInput struct {
	Question string               `json:"question"`
	Scope    knowledge.ScopeInput `json:"scope"`
}

// Event 为 SSE 流推送的单个事件（step / answer / done）。
type Event struct {
	Seq  int64
	Name string
	Data string
}

// SearchPort 抽象混合检索入口，与 retrieval.Engine 一致。
type SearchPort interface {
	Search(ctx context.Context, reqID string, scope retrieval.Scope, query string) (retrieval.SearchResult, error)
}

// DocTool 提供按所有权和任务范围收紧后的文档列表、片段读取与表格列读取。
type DocTool interface {
	ListReadyDocs(ctx context.Context, owner string, allowedDocIDs []string) ([]knowledge.Doc, error)
	ReadDocChunks(ctx context.Context, owner, docID string, allowedDocIDs []string, limit int) ([]retrieval.Hit, error)
	TableColumns(ctx context.Context, owner, docID string, allowedDocIDs []string) ([]TableColumnRef, error)
}

// TableColumnRef 表示已导入表格文档的列说明及其锚定切块。
type TableColumnRef struct {
	DocumentID string
	Title      string
	TableName  string
	Summary    string
	ChunkID    string
	PageStart  int
}

// GraphTool 提供本人知识图谱查询能力。
type GraphTool interface {
	Subgraph(ctx context.Context, owner string, f graph.LibraryFilter) (graph.View, error)
	Neighbors(ctx context.Context, owner, documentID string) (graph.View, error)
}

// WikiTool 提供同知识库或全部本人知识库 Wiki 主题页读取能力。
type WikiTool interface {
	ListPages(ctx context.Context, owner, kbID string) ([]wiki.PageSummary, error)
	GetPage(ctx context.Context, owner, pageID string) (wiki.PageDetail, error)
}

// Store 定义深度查阅任务、步骤与出处的持久化接口。
type Store interface {
	CreateTask(ctx context.Context, owner, question string, scope knowledge.ScopeInput, stepLimit int, requestID string) (Task, error)
	GetTask(ctx context.Context, owner, taskID string) (Task, error)
	ListTasks(ctx context.Context, owner string, limit int) ([]Task, error)
	AppendStep(ctx context.Context, taskID string, position int, action string, paramsSummary map[string]any) (Step, error)
	CompleteStep(ctx context.Context, stepID, status string, refs []StepRef, elapsedMS int) (Step, error)
	FinishTask(ctx context.Context, taskID, status string, failedStep *int, answer string, citations []Citation) (Task, error)
	MarkStopRequested(ctx context.Context, owner, taskID string) (bool, error)
	IsStopRequested(ctx context.Context, taskID string) (bool, error)
}
