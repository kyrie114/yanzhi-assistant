package research

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/prompts"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/retrieval"
)

const (
	maxPlanRetries   = 2
	maxStepChunks    = 4
	maxExcerptRunes  = 240
	maxQuestionRunes = 1000
	stepLimitNote    = "本次已达最大查阅步数上限，请在回答最后自然说明「本次深度查阅已达最大步数上限并结束」。"
	normalAnswerNote = "请综合以上证据给出清晰、有条理的回答。"
	limitSuffix      = "\n\n（本次深度查阅已达最大步数上限并结束。）"
)

// Option 配置深度查阅服务的可选参数。
type Option func(*Service)

// WithStepLimit 自定义深度查阅的最大步数（含最终整理回答，默认 8）。
func WithStepLimit(limit int) Option {
	return func(s *Service) {
		if limit >= 2 && limit <= 20 {
			s.stepLimit = limit
		}
	}
}

// WithGraphTool 挂载图谱查询动作实现。
func WithGraphTool(g GraphTool) Option {
	return func(s *Service) {
		s.graph = g
	}
}

// WithWikiTool 挂载 Wiki 检索动作实现。
func WithWikiTool(w WikiTool) Option {
	return func(s *Service) {
		s.wiki = w
	}
}

// WithDocTool 挂载文档/切块/表格列动作实现。
func WithDocTool(d DocTool) Option {
	return func(s *Service) {
		s.docs = d
	}
}

// StreamSubscription 表示单个 SSE 客户端订阅。
type StreamSubscription struct {
	ch     chan Event
	done   chan struct{}
	cancel func()
	once   sync.Once
}

// Next 阻塞等待下一个 SSE 事件，或流结束/客户端断开。
func (sub *StreamSubscription) Next(ctx context.Context) (Event, bool) {
	select {
	case evt, ok := <-sub.ch:
		return evt, ok
	case <-ctx.Done():
		return Event{}, false
	}
}

// Close 取消订阅并释放资源。
func (sub *StreamSubscription) Close() {
	sub.once.Do(func() {
		if sub.cancel != nil {
			sub.cancel()
		}
		close(sub.done)
	})
}

type broker struct {
	mu          sync.Mutex
	closed      bool
	seq         int64
	subscribers map[*StreamSubscription]struct{}
}

func newBroker() *broker {
	return &broker{subscribers: make(map[*StreamSubscription]struct{})}
}

func (b *broker) add(initial []Event) *StreamSubscription {
	sub := &StreamSubscription{
		ch:   make(chan Event, 64),
		done: make(chan struct{}),
	}
	b.mu.Lock()
	for _, evt := range initial {
		b.seq++
		evt.Seq = b.seq
		select {
		case sub.ch <- evt:
		default:
		}
	}
	if b.closed {
		close(sub.ch)
		b.mu.Unlock()
		return sub
	}
	b.subscribers[sub] = struct{}{}
	sub.cancel = func() {
		b.mu.Lock()
		delete(b.subscribers, sub)
		b.mu.Unlock()
	}
	b.mu.Unlock()
	return sub
}

func (b *broker) publish(name string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return
	}
	b.seq++
	evt := Event{Seq: b.seq, Name: name, Data: string(raw)}
	for sub := range b.subscribers {
		select {
		case sub.ch <- evt:
		case <-sub.done:
		default:
		}
	}
	b.mu.Unlock()
}

func (b *broker) close() {
	b.mu.Lock()
	if !b.closed {
		b.closed = true
		for sub := range b.subscribers {
			close(sub.ch)
		}
		b.subscribers = nil
	}
	b.mu.Unlock()
}

// Service 编排深度查阅的多步动作循环、出处解码与停止控制（FR-14）。
type Service struct {
	appCtx    context.Context
	store     Store
	scopes    knowledge.ScopeResolver
	models    provider.Gateway
	search    SearchPort
	docs      DocTool
	graph     GraphTool
	wiki      WikiTool
	stepLimit int

	wg sync.WaitGroup

	mu      sync.Mutex
	cancels map[string]context.CancelFunc
	brokers map[string]*broker
}

// NewService 构造深度查阅服务。
func NewService(
	appCtx context.Context,
	store Store,
	scopes knowledge.ScopeResolver,
	models provider.Gateway,
	search SearchPort,
	opts ...Option,
) *Service {
	if appCtx == nil {
		appCtx = context.Background()
	}
	s := &Service{
		appCtx:    appCtx,
		store:     store,
		scopes:    scopes,
		models:    models,
		search:    search,
		stepLimit: DefaultStepLimit,
		cancels:   make(map[string]context.CancelFunc),
		brokers:   make(map[string]*broker),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	return s
}

// Wait 等待所有后台查阅协程退出（供测试与优雅停机使用）。
func (s *Service) Wait() {
	s.wg.Wait()
}

// StartTask 校验问题、模型可用性与资料范围后创建任务并在独立协程运行动作循环。
func (s *Service) StartTask(ctx context.Context, owner, reqID string, in StartInput) (Task, error) {
	question := strings.TrimSpace(in.Question)
	if question == "" || len([]rune(question)) > maxQuestionRunes {
		return Task{}, apperr.WithDetails("VALIDATION_ERROR", "查阅问题需要 1 到 1000 个字符", map[string]any{"field": "question"})
	}
	if _, err := s.models.RequireModel(ctx, "chat"); err != nil {
		return Task{}, apperr.ErrModelMissing
	}
	resolved, err := s.scopes.ResolveScope(ctx, owner, in.Scope)
	if err != nil {
		return Task{}, err
	}
	if len(resolved.DocIDs()) == 0 {
		return Task{}, apperr.New("NO_READY_DOCUMENTS", "所选范围内暂无已完成解析的资料，无法发起深度查阅")
	}
	if reqID == "" {
		reqID = uuid.NewString()
	}

	task, err := s.store.CreateTask(ctx, owner, question, in.Scope, s.stepLimit, reqID)
	if err != nil {
		return Task{}, err
	}

	taskCtx, cancel := context.WithCancel(s.appCtx)
	brk := newBroker()
	s.mu.Lock()
	s.cancels[task.ID] = cancel
	s.brokers[task.ID] = brk
	s.mu.Unlock()

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		defer cancel()
		defer func() {
			s.mu.Lock()
			delete(s.cancels, task.ID)
			s.mu.Unlock()
		}()
		s.runLoop(taskCtx, owner, reqID, task, resolved, brk)
	}()

	return task, nil
}

// GetTask 返回任务当前状态、已完成步骤和出处（非所有者返回 404）。
func (s *Service) GetTask(ctx context.Context, owner, taskID string) (Task, error) {
	return s.store.GetTask(ctx, owner, taskID)
}

// ListTasks 列出调用者自己的历史深度查阅任务。
func (s *Service) ListTasks(ctx context.Context, owner string, limit int) ([]Task, error) {
	return s.store.ListTasks(ctx, owner, limit)
}

// StopTask 幂等标记任务停止并取消在途模型请求。
func (s *Service) StopTask(ctx context.Context, owner, taskID string) error {
	wasRunning, err := s.store.MarkStopRequested(ctx, owner, taskID)
	if err != nil {
		return err
	}
	if !wasRunning {
		return nil
	}
	s.mu.Lock()
	cancel := s.cancels[taskID]
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	return nil
}

// SubscribeEvents 按所有权先重放已持久化步骤，若任务仍在运行则继续订阅后续事件。
func (s *Service) SubscribeEvents(ctx context.Context, owner, taskID string) (*StreamSubscription, error) {
	task, err := s.store.GetTask(ctx, owner, taskID)
	if err != nil {
		return nil, err
	}

	var initial []Event
	for _, st := range task.Steps {
		if b, err := json.Marshal(st); err == nil {
			initial = append(initial, Event{Name: "step", Data: string(b)})
		}
	}
	if task.Status != StatusRunning {
		if task.Answer != "" {
			if b, err := json.Marshal(map[string]any{
				"answer":    task.Answer,
				"citations": task.Citations,
			}); err == nil {
				initial = append(initial, Event{Name: "answer", Data: string(b)})
			}
		}
		if b, err := json.Marshal(map[string]any{
			"status":      task.Status,
			"failed_step": task.FailedStep,
		}); err == nil {
			initial = append(initial, Event{Name: "done", Data: string(b)})
		}
		brk := newBroker()
		brk.close()
		return brk.add(initial), nil
	}

	s.mu.Lock()
	brk := s.brokers[taskID]
	s.mu.Unlock()
	if brk == nil {
		tmp := newBroker()
		tmp.close()
		return tmp.add(initial), nil
	}
	return brk.add(initial), nil
}

type runState struct {
	owner         string
	reqID         string
	task          Task
	scope         retrieval.Scope
	resolved      knowledge.ResolvedScope
	allowedDocs   map[string]struct{}
	allowedDocIDs []string
	aliases       []qa.Alias
	aliasByChunk  map[string]string
	history       []string
	brk           *broker
}

type planDecision struct {
	Action     string `json:"action"`
	Query      string `json:"query"`
	DocumentID string `json:"document_id"`
	Entity     string `json:"entity"`
	KBID       string `json:"kb_id"`
}

func (s *Service) runLoop(ctx context.Context, owner, reqID string, task Task, resolved knowledge.ResolvedScope, brk *broker) {
	defer brk.close()

	docIDs := slices.Clone(resolved.DocIDs())
	allow := make(map[string]struct{}, len(docIDs))
	for _, id := range docIDs {
		allow[id] = struct{}{}
	}
	st := &runState{
		owner:         owner,
		reqID:         reqID,
		task:          task,
		scope:         resolved,
		resolved:      resolved,
		allowedDocs:   allow,
		allowedDocIDs: docIDs,
		aliasByChunk:  make(map[string]string),
		brk:           brk,
	}

	for pos := 1; pos <= task.StepLimit; pos++ {
		if s.shouldStop(ctx, task.ID) {
			s.finishStopped(task.ID, brk)
			return
		}

		// 硬上限保护：达到 step_limit 的那一步强制转为整理回答，绝不发起第 9 步（AC-15-03）。
		if pos == task.StepLimit {
			s.executeAnswerStep(ctx, st, pos, true)
			return
		}

		decision, err := s.planStepWithRetry(ctx, st, pos)
		if err != nil {
			if s.shouldStop(ctx, task.ID) || errors.Is(err, context.Canceled) {
				s.finishStopped(task.ID, brk)
				return
			}
			s.recordFailedPlanningStep(ctx, st, pos, err)
			return
		}

		if decision.Action == ActionAnswer {
			s.executeAnswerStep(ctx, st, pos, false)
			return
		}

		if s.shouldStop(ctx, task.ID) {
			s.finishStopped(task.ID, brk)
			return
		}

		if !s.executeToolStep(ctx, st, pos, decision) {
			if s.shouldStop(ctx, task.ID) {
				s.finishStopped(task.ID, brk)
			}
			return
		}
	}
}

func (s *Service) shouldStop(ctx context.Context, taskID string) bool {
	if ctx.Err() != nil {
		return true
	}
	stop, _ := s.store.IsStopRequested(context.Background(), taskID)
	return stop
}

func (s *Service) finishStopped(taskID string, brk *broker) {
	_, _ = s.store.FinishTask(context.Background(), taskID, StatusStopped, nil, "", nil)
	brk.publish("done", map[string]any{"status": StatusStopped})
}

func (s *Service) recordFailedPlanningStep(ctx context.Context, st *runState, pos int, err error) {
	start := time.Now()
	step, appendErr := s.store.AppendStep(context.Background(), st.task.ID, pos, ActionSearchKB, map[string]any{
		"stage": "plan",
	})
	if appendErr == nil {
		doneStep, _ := s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, int(time.Since(start).Milliseconds()))
		st.brk.publish("step", doneStep)
	}
	fp := pos
	_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusFailed, &fp, "", nil)
	st.brk.publish("done", map[string]any{"status": StatusFailed, "failed_step": pos, "error": err.Error()})
}

func (s *Service) planStepWithRetry(ctx context.Context, st *runState, pos int) (planDecision, error) {
	var lastErr error
	for attempt := 0; attempt <= maxPlanRetries; attempt++ {
		if s.shouldStop(ctx, st.task.ID) {
			return planDecision{}, context.Canceled
		}
		d, err := s.planNextAction(ctx, st, pos)
		if err == nil {
			return d, nil
		}
		lastErr = err
		if s.shouldStop(ctx, st.task.ID) || errors.Is(err, context.Canceled) {
			return planDecision{}, err
		}
	}
	return planDecision{}, lastErr
}

func (s *Service) planNextAction(ctx context.Context, st *runState, pos int) (planDecision, error) {
	if mg, ok := s.models.(*provider.MemoryGateway); ok && mg.CompleteFn == nil {
		return s.defaultMemoryPlan(st, pos), nil
	}
	histText := "暂无前置步骤"
	if len(st.history) > 0 {
		histText = strings.Join(st.history, "\n")
	}
	userPrompt := prompts.Render(prompts.ResearchPlan, map[string]string{
		"step_pos":   fmt.Sprintf("%d", pos),
		"step_limit": fmt.Sprintf("%d", st.task.StepLimit),
		"question":   st.task.Question,
		"history":    histText,
	})
	raw, err := s.models.Complete(ctx, provider.CallMeta{
		RequestID: st.reqID,
		UserID:    st.owner,
		Kind:      "research",
	}, "你是深度查阅规划器，只输出合法 JSON。", userPrompt)
	if err != nil {
		return planDecision{}, err
	}
	return parsePlanDecision(raw, st.task.Question), nil
}

func (s *Service) defaultMemoryPlan(st *runState, pos int) planDecision {
	switch {
	case pos == 1 && s.docs != nil:
		return planDecision{Action: ActionListDocuments}
	case pos <= 2 && len(st.aliases) == 0:
		return planDecision{Action: ActionSearchKB, Query: st.task.Question}
	default:
		return planDecision{Action: ActionAnswer}
	}
}

func parsePlanDecision(raw, fallbackQuery string) planDecision {
	cleaned := strings.TrimSpace(raw)
	if i := strings.IndexByte(cleaned, '{'); i >= 0 {
		if j := strings.LastIndexByte(cleaned, '}'); j > i {
			cleaned = cleaned[i : j+1]
		}
	}
	var d planDecision
	if err := json.Unmarshal([]byte(cleaned), &d); err != nil {
		return planDecision{Action: ActionSearchKB, Query: fallbackQuery}
	}
	d.Action = strings.TrimSpace(d.Action)
	switch d.Action {
	case ActionSearchKB, ActionReadChunks, ActionListDocuments, ActionQueryGraph, ActionSearchWiki, ActionTableColumns, ActionAnswer:
	default:
		d.Action = ActionSearchKB
	}
	if d.Action == ActionSearchKB && strings.TrimSpace(d.Query) == "" {
		d.Query = fallbackQuery
	}
	return d
}

func (s *Service) executeToolStep(ctx context.Context, st *runState, pos int, d planDecision) bool {
	paramsSummary := buildParamsSummary(d)
	started := time.Now()
	step, err := s.store.AppendStep(context.Background(), st.task.ID, pos, d.Action, paramsSummary)
	if err != nil {
		fp := pos
		_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusFailed, &fp, "", nil)
		st.brk.publish("done", map[string]any{"status": StatusFailed, "failed_step": pos})
		return false
	}
	st.brk.publish("step", step)

	var refs []StepRef
	var summaryLine string
	var runErr error
	for attempt := 0; attempt <= maxPlanRetries; attempt++ {
		if s.shouldStop(ctx, st.task.ID) {
			_, _ = s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, int(time.Since(started).Milliseconds()))
			return false
		}
		refs, summaryLine, runErr = s.runToolAction(ctx, st, d)
		if runErr == nil {
			break
		}
		if s.shouldStop(ctx, st.task.ID) {
			_, _ = s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, int(time.Since(started).Milliseconds()))
			return false
		}
	}
	elapsed := int(time.Since(started).Milliseconds())
	if runErr != nil {
		failedStep, _ := s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, elapsed)
		st.brk.publish("step", failedStep)
		fp := pos
		_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusFailed, &fp, "", nil)
		st.brk.publish("done", map[string]any{"status": StatusFailed, "failed_step": pos, "error": runErr.Error()})
		return false
	}

	doneStep, _ := s.store.CompleteStep(context.Background(), step.ID, StepSucceeded, refs, elapsed)
	st.brk.publish("step", doneStep)
	st.history = append(st.history, fmt.Sprintf("第 %d 步 [%s]：%s", pos, ActionLabel(d.Action), summaryLine))
	return true
}

func buildParamsSummary(d planDecision) map[string]any {
	out := map[string]any{}
	if q := strings.TrimSpace(d.Query); q != "" {
		out["query"] = q
	}
	if d.DocumentID != "" {
		out["document_id"] = d.DocumentID
	}
	if d.Entity != "" {
		out["entity"] = d.Entity
	}
	if d.KBID != "" {
		out["kb_id"] = d.KBID
	}
	return out
}

func (s *Service) runToolAction(ctx context.Context, st *runState, d planDecision) ([]StepRef, string, error) {
	switch d.Action {
	case ActionListDocuments:
		if s.docs == nil {
			return nil, "列出 0 份资料", nil
		}
		docs, err := s.docs.ListReadyDocs(ctx, st.owner, st.allowedDocIDs)
		if err != nil {
			return nil, "", err
		}
		refs := make([]StepRef, 0, len(docs))
		var titles []string
		for _, doc := range docs {
			refs = append(refs, StepRef{DocumentID: doc.ID, Title: doc.Title, Kind: "document"})
			titles = append(titles, fmt.Sprintf("%s(%s)", doc.Title, doc.ID))
		}
		return refs, fmt.Sprintf("共列出 %d 份资料：%s", len(refs), strings.Join(titles, "、")), nil

	case ActionReadChunks:
		docID := strings.TrimSpace(d.DocumentID)
		if _, ok := st.allowedDocs[docID]; !ok {
			// 越权或范围外资料 ID 被硬边界静默拦截（AC-15-04）。
			return []StepRef{}, "所选文档不在当前允许范围内", nil
		}
		if s.docs == nil {
			return []StepRef{}, "无可读切块", nil
		}
		hits, err := s.docs.ReadDocChunks(ctx, st.owner, docID, st.allowedDocIDs, maxStepChunks)
		if err != nil {
			return nil, "", err
		}
		refs := s.registerHits(hits, st)
		return refs, fmt.Sprintf("读取 %d 条切块片段", len(refs)), nil

	case ActionQueryGraph:
		if s.graph == nil {
			return []StepRef{}, "图谱服务未挂载", nil
		}
		var view graph.View
		var err error
		if docID := strings.TrimSpace(d.DocumentID); docID != "" {
			if _, ok := st.allowedDocs[docID]; !ok {
				return []StepRef{}, "所选文档不在当前允许范围内", nil
			}
			view, err = s.graph.Neighbors(ctx, st.owner, docID)
		} else {
			kbID := st.resolved.WireScope().KBID
			tagIDs := st.resolved.WireScope().TagIDs
			view, err = s.graph.Subgraph(ctx, st.owner, graph.LibraryFilter{KBID: kbID, TagIDs: tagIDs})
		}
		if err != nil {
			return nil, "", err
		}
		var refs []StepRef
		var names []string
		for i, n := range view.Nodes {
			if i >= 6 {
				break
			}
			refs = append(refs, StepRef{DocumentID: "", Title: n.Name, Kind: "graph"})
			names = append(names, n.Name)
		}
		return refs, fmt.Sprintf("命中 %d 个图谱节点：%s", len(refs), strings.Join(names, "、")), nil

	case ActionSearchWiki:
		if s.wiki == nil {
			return []StepRef{}, "Wiki 服务未挂载", nil
		}
		kbID := strings.TrimSpace(d.KBID)
		if kbID == "" {
			kbID = st.resolved.WireScope().KBID
		}
		if kbID == "" {
			return []StepRef{}, "当前范围未指定单一知识库，跳过 Wiki 检索", nil
		}
		pages, err := s.wiki.ListPages(ctx, st.owner, kbID)
		if err != nil {
			if errors.Is(err, apperr.ErrNotFound) {
				return []StepRef{}, "目标知识库不存在或无权访问", nil
			}
			return nil, "", err
		}
		var refs []StepRef
		for i, p := range pages {
			if i >= 3 {
				break
			}
			detail, getErr := s.wiki.GetPage(ctx, st.owner, p.ID)
			if getErr != nil {
				continue
			}
			refs = append(refs, StepRef{PageID: p.ID, Title: detail.Title, Kind: "wiki"})
			for _, src := range detail.Sources {
				if _, ok := st.allowedDocs[src.DocumentID]; !ok {
					continue
				}
				refs = append(refs, s.registerHits([]retrieval.Hit{{
					ChunkID:    src.ChunkID,
					DocumentID: src.DocumentID,
					Title:      src.TitleSnapshot,
					PageStart:  src.PageStart,
					Text:       detail.Body,
				}}, st)...)
			}
		}
		return refs, fmt.Sprintf("阅读 %d 张 Wiki 主题页", len(pages)), nil

	case ActionTableColumns:
		if s.docs == nil {
			return []StepRef{}, "无可用表格列信息", nil
		}
		cols, err := s.docs.TableColumns(ctx, st.owner, strings.TrimSpace(d.DocumentID), st.allowedDocIDs)
		if err != nil {
			return nil, "", err
		}
		var refs []StepRef
		for _, c := range cols {
			if _, ok := st.allowedDocs[c.DocumentID]; !ok {
				continue
			}
			refs = append(refs, s.registerHits([]retrieval.Hit{{
				ChunkID:    c.ChunkID,
				DocumentID: c.DocumentID,
				Title:      c.Title,
				PageStart:  c.PageStart,
				Text:       c.TableName + ": " + c.Summary,
			}}, st)...)
		}
		return refs, fmt.Sprintf("读取 %d 张表格列说明", len(cols)), nil

	default: // ActionSearchKB
		query := strings.TrimSpace(d.Query)
		if query == "" {
			query = st.task.Question
		}
		if s.search == nil {
			return []StepRef{}, "检索引擎未挂载", nil
		}
		res, err := s.search.Search(ctx, st.reqID, st.scope, query)
		if err != nil {
			return nil, "", err
		}
		// 服务端二次兜底过滤，绝不允许非本任务范围内资料进入别名表。
		filtered := make([]retrieval.Hit, 0, len(res.Hits))
		for _, h := range res.Hits {
			if _, ok := st.allowedDocs[h.DocumentID]; ok {
				filtered = append(filtered, h)
			}
		}
		refs := s.registerHits(filtered, st)
		return refs, fmt.Sprintf("检索命中 %d 条切块证据", len(refs)), nil
	}
}

func (s *Service) registerHits(hits []retrieval.Hit, st *runState) []StepRef {
	refs := make([]StepRef, 0, len(hits))
	for _, h := range hits {
		aliasName, exists := st.aliasByChunk[h.ChunkID]
		if !exists {
			aliasName = fmt.Sprintf("c%d", len(st.aliases)+1)
			st.aliasByChunk[h.ChunkID] = aliasName
			page := h.PageStart
			if page <= 0 {
				page = 1
			}
			st.aliases = append(st.aliases, qa.Alias{
				Name:    aliasName,
				ChunkID: h.ChunkID,
				DocID:   h.DocumentID,
				Title:   h.Title,
				Page:    page,
				Parent:  h.ParentText,
				Text:    h.Text,
			})
		}
		refs = append(refs, StepRef{
			Alias:      aliasName,
			ChunkID:    h.ChunkID,
			DocumentID: h.DocumentID,
			Title:      h.Title,
			PageStart:  max(1, h.PageStart),
			Kind:       "chunk",
		})
	}
	return refs
}

func (s *Service) executeAnswerStep(ctx context.Context, st *runState, pos int, reachedLimit bool) {
	started := time.Now()
	step, err := s.store.AppendStep(context.Background(), st.task.ID, pos, ActionAnswer, map[string]any{
		"reached_limit":  reachedLimit,
		"evidence_count": len(st.aliases),
	})
	if err != nil {
		fp := pos
		_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusFailed, &fp, "", nil)
		st.brk.publish("done", map[string]any{"status": StatusFailed, "failed_step": pos})
		return
	}
	st.brk.publish("step", step)

	var answerText string
	var used []qa.Alias
	if len(st.aliases) == 0 {
		answerText = qa.Refusal
	} else {
		raw, genErr := s.synthesizeAnswer(ctx, st, reachedLimit)
		if genErr != nil {
			if s.shouldStop(ctx, st.task.ID) || errors.Is(genErr, context.Canceled) {
				_, _ = s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, int(time.Since(started).Milliseconds()))
				s.finishStopped(st.task.ID, st.brk)
				return
			}
			failedStep, _ := s.store.CompleteStep(context.Background(), step.ID, StepFailed, nil, int(time.Since(started).Milliseconds()))
			st.brk.publish("step", failedStep)
			fp := pos
			_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusFailed, &fp, "", nil)
			st.brk.publish("done", map[string]any{"status": StatusFailed, "failed_step": pos, "error": genErr.Error()})
			return
		}
		dec := qa.NewDecoder(st.aliases)
		visible := dec.Push(raw) + dec.Flush()
		finalText, usedAliases, kind := qa.Finalize(visible, dec.Used(), dec.Refuse)
		if reachedLimit && kind != "refused" && !strings.Contains(finalText, "上限") {
			finalText += limitSuffix
		}
		answerText = finalText
		used = usedAliases
	}

	citations := make([]Citation, 0, len(used))
	refs := make([]StepRef, 0, len(used))
	for _, a := range used {
		citations = append(citations, Citation{
			ID:            uuid.NewString(),
			ChunkID:       a.ChunkID,
			DocumentID:    a.DocID,
			TitleSnapshot: a.Title,
			PageStart:     a.Page,
			Label:         qa.Label(a.Title, a.Page),
		})
		refs = append(refs, StepRef{
			Alias:      a.Name,
			ChunkID:    a.ChunkID,
			DocumentID: a.DocID,
			Title:      a.Title,
			PageStart:  a.Page,
			Kind:       "chunk",
		})
	}

	elapsed := int(time.Since(started).Milliseconds())
	doneStep, _ := s.store.CompleteStep(context.Background(), step.ID, StepSucceeded, refs, elapsed)
	st.brk.publish("step", doneStep)
	_, _ = s.store.FinishTask(context.Background(), st.task.ID, StatusCompleted, nil, answerText, citations)
	st.brk.publish("answer", map[string]any{
		"answer":    answerText,
		"citations": citations,
	})
	st.brk.publish("done", map[string]any{"status": StatusCompleted})
}

func (s *Service) synthesizeAnswer(ctx context.Context, st *runState, reachedLimit bool) (string, error) {
	if mg, ok := s.models.(*provider.MemoryGateway); ok && mg.CompleteFn == nil {
		return buildMemoryFallbackAnswer(st.aliases, reachedLimit), nil
	}
	var ev strings.Builder
	for _, a := range st.aliases {
		excerpt := strings.TrimSpace(a.Text)
		if len([]rune(excerpt)) > maxExcerptRunes {
			excerpt = string([]rune(excerpt)[:maxExcerptRunes]) + "…"
		}
		fmt.Fprintf(&ev, "[[%s]] 《%s》 第 %d 页：%s\n", a.Name, a.Title, a.Page, excerpt)
	}
	limitNote := normalAnswerNote
	if reachedLimit {
		limitNote = stepLimitNote
	}
	prompt := prompts.Render(prompts.ResearchAnswer, map[string]string{
		"limit_note": limitNote,
		"question":   st.task.Question,
		"evidence":   ev.String(),
	})
	return s.models.Complete(ctx, provider.CallMeta{
		RequestID: st.reqID,
		UserID:    st.owner,
		Kind:      "research",
	}, "你是严谨的科研深度查阅助手，所有事实结论必须绑定 [[cN]]。", prompt)
}

func buildMemoryFallbackAnswer(aliases []qa.Alias, reachedLimit bool) string {
	var b strings.Builder
	b.WriteString("根据深度查阅获取的原文片段整理如下：\n")
	limit := min(len(aliases), 4)
	for i := range limit {
		a := aliases[i]
		excerpt := strings.TrimSpace(a.Text)
		if len([]rune(excerpt)) > 120 {
			excerpt = string([]rune(excerpt)[:120]) + "…"
		}
		fmt.Fprintf(&b, "- 《%s》（第 %d 页）：%s [[%s]]\n", a.Title, a.Page, excerpt, a.Name)
	}
	if reachedLimit {
		b.WriteString("\n（本次深度查阅已达最大步数上限并结束。）")
	}
	return strings.TrimSpace(b.String())
}
