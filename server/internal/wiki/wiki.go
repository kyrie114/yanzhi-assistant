package wiki

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/prompts"
	"yanzhi/server/internal/provider"
)

const (
	OriginGenerated = "generated"
	OriginEdited    = "edited"
	OriginRestored  = "restored"

	GenRunning   = "running"
	GenSucceeded = "succeeded"
	GenFailed    = "failed"
)

var pageLinkPattern = regexp.MustCompile(`\[\[page:([^\[\]\n]+)\]\]`)

// ChunkSnapshot 描述知识库内可用于生成或校验 Wiki 出处的已就绪切块。
type ChunkSnapshot struct {
	ChunkID    string
	DocumentID string
	Title      string
	PageStart  int
	Text       string
}

// SourceInput 表示编辑 Wiki 页时客户端提交的出处切块引用。
type SourceInput struct {
	ChunkID string `json:"chunk_id"`
}

// SourceRef 表示 Wiki 版本持久化保存的切块出处快照。
type SourceRef struct {
	ChunkID       string `json:"chunk_id"`
	DocumentID    string `json:"document_id"`
	PageStart     int    `json:"page_start"`
	TitleSnapshot string `json:"title_snapshot"`
}

// LinkRef 表示出链或反向链指向的同库 Wiki 页面摘要。
type LinkRef struct {
	ID    string `json:"id"`
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

// PageSummary 表示知识库 Wiki 目录中的条目摘要。
type PageSummary struct {
	ID               string `json:"id"`
	KBID             string `json:"kb_id"`
	Slug             string `json:"slug"`
	Title            string `json:"title"`
	CurrentVersionID string `json:"current_version_id"`
	VersionNo        int    `json:"version_no"`
	SourceCount      int    `json:"source_count"`
	LinkCount        int    `json:"link_count"`
	BacklinkCount    int    `json:"backlink_count"`
	UpdatedAt        string `json:"updated_at"`
}

// PageDetail 表示单张 Wiki 页面的完整阅读视图，含当前版本正文、出处与双向链接。
type PageDetail struct {
	ID               string      `json:"id"`
	KBID             string      `json:"kb_id"`
	Slug             string      `json:"slug"`
	Title            string      `json:"title"`
	CurrentVersionID string      `json:"current_version_id"`
	VersionNo        int         `json:"version_no"`
	Body             string      `json:"body"`
	Sources          []SourceRef `json:"sources"`
	OutgoingLinks    []LinkRef   `json:"outgoing_links"`
	Backlinks        []LinkRef   `json:"backlinks"`
	CreatedAt        string      `json:"created_at"`
	UpdatedAt        string      `json:"updated_at"`
}

// PageVersion 表示 Wiki 页面的单个历史或当前版本（追加式存储，绝不覆盖历史）。
type PageVersion struct {
	ID        string      `json:"id"`
	PageID    string      `json:"page_id"`
	VersionNo int         `json:"version_no"`
	Body      string      `json:"body"`
	Sources   []SourceRef `json:"sources"`
	Origin    string      `json:"origin"`
	CreatedAt string      `json:"created_at"`
}

// Generation 表示一次知识库 Wiki 异步生成任务的状态。
type Generation struct {
	ID             string  `json:"id"`
	KBID           string  `json:"kb_id"`
	Status         string  `json:"status"`
	TotalPages     int     `json:"total_pages"`
	CompletedPages int     `json:"completed_pages"`
	ErrorMessage   *string `json:"error_message"`
	CreatedAt      string  `json:"created_at"`
	FinishedAt     *string `json:"finished_at"`
}

// UpdatePageInput 表示编辑 Wiki 页面并保存新版本的请求载荷。
type UpdatePageInput struct {
	Title         string        `json:"title"`
	Body          string        `json:"body"`
	BaseVersionID string        `json:"base_version_id"`
	Sources       []SourceInput `json:"sources"`
}

// GeneratedDraft 描述单个生成的主题页面草稿及出处列表。
type GeneratedDraft struct {
	Slug    string
	Title   string
	Body    string
	Sources []SourceRef
}

// Store 抽象知识库 Wiki 的生成任务、页面、版本与双向链接持久化层。
type Store interface {
	ReadyKBChunks(ctx context.Context, owner, kbID string) (kbName string, chunks []ChunkSnapshot, err error)
	CreateGeneration(ctx context.Context, owner, kbID string, totalPages int) (Generation, error)
	UpdateGenerationProgress(ctx context.Context, owner, genID string, completedPages int) error
	FinishGeneration(ctx context.Context, owner, genID, status string, completedPages int, errMsg string) error
	GetGeneration(ctx context.Context, owner, kbID, genID string) (Generation, error)
	SaveGeneratedPage(ctx context.Context, owner, kbID string, draft GeneratedDraft) (PageSummary, error)
	SyncKBLinks(ctx context.Context, owner, kbID string) error
	ListPages(ctx context.Context, owner, kbID string) ([]PageSummary, error)
	GetPage(ctx context.Context, owner, pageID string) (PageDetail, error)
	EditPage(ctx context.Context, owner, pageID string, in UpdatePageInput) (PageDetail, error)
	ListVersions(ctx context.Context, owner, pageID string) ([]PageVersion, error)
	RestoreVersion(ctx context.Context, owner, pageID, versionID string) (PageDetail, error)
}

// Service 实现知识库 Wiki 的生成、浏览、冲突保护编辑与版本恢复。
type Service struct {
	store  Store
	models provider.Gateway
	wg     sync.WaitGroup
}

// NewService 创建 Wiki 领域服务。
func NewService(store Store, models provider.Gateway) *Service {
	return &Service{store: store, models: models}
}

// Wait 等待所有异步生成任务结束（供测试或优雅退出使用）。
func (s *Service) Wait() {
	s.wg.Wait()
}

type topicPlan struct {
	Slug   string
	Title  string
	Chunks []ChunkSnapshot
}

// StartGeneration 校验证明存在已就绪资料后创建并异步执行 Wiki 生成任务（AC-17-01）。
func (s *Service) StartGeneration(ctx context.Context, owner, kbID string) (Generation, error) {
	kbName, chunks, err := s.store.ReadyKBChunks(ctx, owner, kbID)
	if err != nil {
		return Generation{}, err
	}
	if len(chunks) == 0 {
		return Generation{}, apperr.New("NO_READY_DOCUMENTS", "知识库暂无已完成解析的资料，无法生成 Wiki")
	}
	plans := buildTopicPlans(chunks)
	gen, err := s.store.CreateGeneration(ctx, owner, kbID, len(plans))
	if err != nil {
		return Generation{}, err
	}

	s.wg.Add(1)
	bgCtx := context.WithoutCancel(ctx)
	go func() {
		defer s.wg.Done()
		s.runGeneration(bgCtx, owner, kbID, kbName, gen.ID, plans)
	}()
	return gen, nil
}

func (s *Service) runGeneration(ctx context.Context, owner, kbID, kbName, genID string, plans []topicPlan) {
	allTitles := make([]string, 0, len(plans))
	for _, p := range plans {
		allTitles = append(allTitles, p.Title)
	}

	completed := 0
	for i, plan := range plans {
		related := relatedTopics(allTitles, i)
		body, err := s.synthesizeTopicBody(ctx, owner, kbName, plan, related)
		if err != nil {
			_ = s.store.FinishGeneration(ctx, owner, genID, GenFailed, completed, err.Error())
			return
		}
		sources := chunksToSourceRefs(plan.Chunks)
		if _, err := s.store.SaveGeneratedPage(ctx, owner, kbID, GeneratedDraft{
			Slug:    plan.Slug,
			Title:   plan.Title,
			Body:    body,
			Sources: sources,
		}); err != nil {
			_ = s.store.FinishGeneration(ctx, owner, genID, GenFailed, completed, err.Error())
			return
		}
		completed++
		_ = s.store.UpdateGenerationProgress(ctx, owner, genID, completed)
	}

	if err := s.store.SyncKBLinks(ctx, owner, kbID); err != nil {
		_ = s.store.FinishGeneration(ctx, owner, genID, GenFailed, completed, err.Error())
		return
	}
	_ = s.store.FinishGeneration(ctx, owner, genID, GenSucceeded, completed, "")
}

func (s *Service) synthesizeTopicBody(ctx context.Context, owner, kbName string, plan topicPlan, related []string) (string, error) {
	if s.models != nil {
		if mg, ok := s.models.(*provider.MemoryGateway); ok && mg.CompleteFn == nil {
			if _, err := mg.RequireModel(ctx, "chat"); err != nil {
				ae := apperr.As(err)
				if ae != nil && ae.Code == "MODEL_NOT_CONFIGURED" {
					return buildFallbackWikiBody(plan, related), nil
				}
				return "", err
			}
			return buildFallbackWikiBody(plan, related), nil
		}
		var chunkLines strings.Builder
		for idx, ch := range plan.Chunks {
			fmt.Fprintf(&chunkLines, "[c%d | 第 %d 页 | %s]\n%s\n\n", idx+1, max(1, ch.PageStart), ch.Title, strings.TrimSpace(ch.Text))
		}
		relatedLine := "无"
		if len(related) > 0 {
			tokens := make([]string, len(related))
			for i, t := range related {
				tokens[i] = fmt.Sprintf("[[page:%s]]", t)
			}
			relatedLine = strings.Join(tokens, "、")
		}
		userPrompt := prompts.Render(prompts.WikiPage, map[string]string{
			"kb_name":        kbName,
			"topic":          plan.Title,
			"related_topics": relatedLine,
			"chunks":         chunkLines.String(),
		})
		raw, err := s.models.Complete(ctx, provider.CallMeta{
			UserID: owner,
			Kind:   "chat",
		}, "你是严谨的知识库百科整理助手，只依据原文切块撰写。", userPrompt)
		if err == nil && strings.TrimSpace(raw) != "" {
			return ensurePageLinks(strings.TrimSpace(raw), related), nil
		}
		if err != nil {
			ae := apperr.As(err)
			if ae == nil || ae.Code != "MODEL_NOT_CONFIGURED" {
				return "", err
			}
		}
	}
	return buildFallbackWikiBody(plan, related), nil
}

// GetGeneration 查询指定 Wiki 生成任务的进度与状态。
func (s *Service) GetGeneration(ctx context.Context, owner, kbID, genID string) (Generation, error) {
	return s.store.GetGeneration(ctx, owner, kbID, genID)
}

// ListPages 返回知识库下全部 Wiki 页面摘要。
func (s *Service) ListPages(ctx context.Context, owner, kbID string) ([]PageSummary, error) {
	return s.store.ListPages(ctx, owner, kbID)
}

// GetPage 读取单张 Wiki 页面详情（正文、出处、出链与反向链接）。
func (s *Service) GetPage(ctx context.Context, owner, pageID string) (PageDetail, error) {
	return s.store.GetPage(ctx, owner, pageID)
}

// UpdatePage 校验标题、正文、非空同库出处与 base_version_id 后追加保存新版本（AC-17-02）。
func (s *Service) UpdatePage(ctx context.Context, owner, pageID string, in UpdatePageInput) (PageDetail, error) {
	in.Title = strings.TrimSpace(in.Title)
	in.Body = strings.TrimSpace(in.Body)
	in.BaseVersionID = strings.TrimSpace(in.BaseVersionID)

	if in.Title == "" || len([]rune(in.Title)) > 200 {
		return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "Wiki 标题需要 1 到 200 个字符", map[string]any{"field": "title"})
	}
	if in.Body == "" {
		return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "Wiki 正文不能为空", map[string]any{"field": "body"})
	}
	if in.BaseVersionID == "" {
		return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "缺少 base_version_id 并发版本号", map[string]any{"field": "base_version_id"})
	}
	if len(in.Sources) == 0 {
		return PageDetail{}, apperr.WithDetails("VALIDATION_ERROR", "至少需要保留一条原文出处引用", map[string]any{"field": "sources"})
	}
	return s.store.EditPage(ctx, owner, pageID, in)
}

// ListVersions 返回 Wiki 页面的全量版本历史（按版本号降序）。
func (s *Service) ListVersions(ctx context.Context, owner, pageID string) ([]PageVersion, error) {
	return s.store.ListVersions(ctx, owner, pageID)
}

// RestoreVersion 复制指定历史版本的正文与出处生成新版本（origin=restored），不删除原有历史（AC-17-03）。
func (s *Service) RestoreVersion(ctx context.Context, owner, pageID, versionID string) (PageDetail, error) {
	if strings.TrimSpace(versionID) == "" {
		return PageDetail{}, apperr.ErrNotFound
	}
	return s.store.RestoreVersion(ctx, owner, pageID, versionID)
}

// ExtractPageTargets 解析正文中的 [[page:主题名]] 互链目标（保持首次出现顺序且去重）。
func ExtractPageTargets(body string) []string {
	matches := pageLinkPattern.FindAllStringSubmatch(body, -1)
	seen := make(map[string]struct{}, len(matches))
	out := make([]string, 0, len(matches))
	for _, m := range matches {
		if len(m) < 2 {
			continue
		}
		target := strings.TrimSpace(m[1])
		if target == "" {
			continue
		}
		key := strings.ToLower(target)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, target)
	}
	return out
}

func buildTopicPlans(chunks []ChunkSnapshot) []topicPlan {
	byDoc := make(map[string]*topicPlan)
	var docOrder []string
	for _, ch := range chunks {
		p, ok := byDoc[ch.DocumentID]
		if !ok {
			title := strings.TrimSpace(ch.Title)
			if title == "" {
				title = "知识主题"
			}
			p = &topicPlan{Title: title}
			byDoc[ch.DocumentID] = p
			docOrder = append(docOrder, ch.DocumentID)
		}
		p.Chunks = append(p.Chunks, ch)
	}

	usedSlugs := make(map[string]int, len(docOrder))
	plans := make([]topicPlan, 0, len(docOrder))
	for i, docID := range docOrder {
		p := byDoc[docID]
		base := slugifyTopic(p.Title, i+1)
		count := usedSlugs[base]
		usedSlugs[base] = count + 1
		slug := base
		if count > 0 {
			slug = fmt.Sprintf("%s-%d", base, count+1)
			p.Title = fmt.Sprintf("%s（%d）", p.Title, count+1)
		}
		p.Slug = slug
		plans = append(plans, *p)
	}
	return plans
}

func slugifyTopic(title string, index int) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(title)) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			b.WriteRune(r)
			prevDash = false
		case r > 127:
			b.WriteRune(r)
			prevDash = false
		case !prevDash && b.Len() > 0:
			b.WriteByte('-')
			prevDash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return fmt.Sprintf("topic-%d", index)
	}
	return s
}

func relatedTopics(all []string, selfIdx int) []string {
	var out []string
	for i, title := range all {
		if i == selfIdx {
			continue
		}
		out = append(out, title)
		if len(out) >= 3 {
			break
		}
	}
	return out
}

func ensurePageLinks(body string, related []string) string {
	if len(related) == 0 || len(ExtractPageTargets(body)) > 0 {
		return body
	}
	links := make([]string, len(related))
	for i, t := range related {
		links[i] = fmt.Sprintf("[[page:%s]]", t)
	}
	return body + "\n\n## 相关主题\n" + strings.Join(links, " · ")
}

func buildFallbackWikiBody(plan topicPlan, related []string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "## 核心综述\n以下内容基于「%s」的原文切块整理：\n\n", plan.Title)
	limit := min(len(plan.Chunks), 6)
	for i := range limit {
		ch := plan.Chunks[i]
		excerpt := strings.TrimSpace(ch.Text)
		if len([]rune(excerpt)) > 160 {
			excerpt = string([]rune(excerpt)[:160]) + "…"
		}
		fmt.Fprintf(&b, "- %s [c%d]\n", excerpt, i+1)
	}
	if len(related) > 0 {
		b.WriteString("\n## 相关主题\n")
		for i, t := range related {
			if i > 0 {
				b.WriteString(" · ")
			}
			fmt.Fprintf(&b, "[[page:%s]]", t)
		}
		b.WriteByte('\n')
	}
	return strings.TrimSpace(b.String())
}

func chunksToSourceRefs(chunks []ChunkSnapshot) []SourceRef {
	seen := make(map[string]struct{}, len(chunks))
	out := make([]SourceRef, 0, len(chunks))
	for _, ch := range chunks {
		if _, dup := seen[ch.ChunkID]; dup {
			continue
		}
		seen[ch.ChunkID] = struct{}{}
		out = append(out, SourceRef{
			ChunkID:       ch.ChunkID,
			DocumentID:    ch.DocumentID,
			PageStart:     ch.PageStart,
			TitleSnapshot: ch.Title,
		})
	}
	return out
}

func cloneSourceRefs(in []SourceRef) []SourceRef {
	return slices.Clone(in)
}
