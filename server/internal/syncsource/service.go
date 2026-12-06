package syncsource

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/platform/fetch"
)

const (
	maxFetchBytes      = 10 << 20
	maxRSSEntriesSync  = 10
	defaultFetchWait   = 15 * time.Second
	defaultCheckPeriod = time.Hour
)

var errLoginRequired = errors.New(LoginRequiredMessage)

// Importer 复用 FR-21 的知识库权限检查与网页内容入库解析流程。
type Importer interface {
	GetKB(ctx context.Context, owner, id string) (knowledge.KB, error)
	ImportFile(ctx context.Context, owner, kbID string, meta knowledge.UploadMeta, data []byte) (knowledge.UploadResult, error)
}

// Option 配置 syncsource.Service 的测试替身或调度时钟。
type Option func(*Service)

func WithHTTPClient(c *http.Client) Option {
	return func(s *Service) {
		if c != nil {
			s.httpClient = c
		}
	}
}

func WithURLChecker(c *fetch.Checker) Option {
	return func(s *Service) {
		if c != nil {
			s.checker = c
		}
	}
}

func WithNowFunc(fn func() time.Time) Option {
	return func(s *Service) {
		if fn != nil {
			s.nowFn = fn
		}
	}
}

// Service 协调来源同步规则管理、每日限频去重、登录页拦截以及 FR-21 入库。
type Service struct {
	store      Store
	kb         Importer
	checker    *fetch.Checker
	httpClient *http.Client
	nowFn      func() time.Time
}

func NewService(store Store, kb Importer, opts ...Option) *Service {
	s := &Service{
		store:   store,
		kb:      kb,
		checker: fetch.DefaultChecker,
		nowFn:   func() time.Time { return time.Now().UTC() },
	}
	for _, opt := range opts {
		if opt != nil {
			opt(s)
		}
	}
	if s.httpClient == nil {
		s.httpClient = fetch.SafeHTTPClient(defaultFetchWait, s.checker)
	}
	return s
}

func formatSource(rec storedSource) Source {
	out := Source{
		ID:        rec.ID,
		KBID:      rec.KBID,
		Kind:      rec.Kind,
		URL:       rec.URL,
		Title:     rec.Title,
		Status:    rec.Status,
		LastError: rec.LastError,
		CreatedAt: clock.Format(rec.CreatedAt),
		UpdatedAt: clock.Format(rec.UpdatedAt),
	}
	if rec.LastSyncedAt != nil {
		formatted := clock.Format(*rec.LastSyncedAt)
		out.LastSyncedAt = &formatted
	}
	if rec.LastSyncedDay != nil {
		d := *rec.LastSyncedDay
		out.LastSyncedDay = &d
	}
	if rec.LastSyncedDay != nil && rec.Status == StatusOK && rec.LastSyncedAt == nil {
		out.LastSyncedDay = rec.LastSyncedDay
	}
	return out
}

func (s *Service) todayDay() string {
	return s.nowFn().In(clock.Shanghai).Format("2006-01-02")
}

// CreateSource 校验目标知识库归属与提交 URL 的 SSRF 安全后创建来源同步配置。
func (s *Service) CreateSource(ctx context.Context, ownerID, kbID string, in CreateInput) (Source, error) {
	if _, err := s.kb.GetKB(ctx, ownerID, kbID); err != nil {
		return Source{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(in.Kind))
	if kind != KindWebpage && kind != KindRSS {
		return Source{}, apperr.WithDetails("VALIDATION_ERROR", "同步类型仅支持 webpage 或 rss", map[string]any{"field": "kind"})
	}
	rawURL := strings.TrimSpace(in.URL)
	if err := s.checker.CheckSubmission(ctx, rawURL); err != nil {
		return Source{}, err
	}
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = defaultTitleForURL(rawURL)
	}
	if len([]rune(title)) > 120 {
		return Source{}, apperr.WithDetails("VALIDATION_ERROR", "标题不能超过 120 个字符", map[string]any{"field": "title"})
	}
	return s.store.CreateSource(ctx, ownerID, kbID, kind, rawURL, title)
}

func defaultTitleForURL(rawURL string) string {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err == nil && u.Host != "" {
		return u.Host
	}
	return "订阅来源"
}

// ListSources 按归属校验后返回知识库下的所有来源同步配置。
func (s *Service) ListSources(ctx context.Context, ownerID, kbID string) ([]Source, error) {
	if _, err := s.kb.GetKB(ctx, ownerID, kbID); err != nil {
		return nil, err
	}
	return s.store.ListSources(ctx, ownerID, kbID)
}

// DeleteSource 删除当前用户拥有的来源同步配置；非所有者返回 ErrNotFound。
func (s *Service) DeleteSource(ctx context.Context, ownerID, sourceID string) error {
	return s.store.DeleteSource(ctx, ownerID, sourceID)
}

// SyncSource 对指定来源执行一次同步；同一北京自然日已成功同步过则跳过而不重复拉取。
func (s *Service) SyncSource(ctx context.Context, ownerID, sourceID, reqID string) (SyncResult, error) {
	src, err := s.store.GetSource(ctx, ownerID, sourceID)
	if err != nil {
		return SyncResult{}, err
	}
	return s.syncStored(ctx, src, reqID)
}

// RunDueOnce 检查当日尚未成功同步的所有来源并依次执行同步，适合每日定时调度调用。
func (s *Service) RunDueOnce(ctx context.Context) error {
	due, err := s.store.ListDueSources(ctx, s.todayDay())
	if err != nil {
		return err
	}
	for _, src := range due {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_, _ = s.syncStored(ctx, src, "")
	}
	return nil
}

// StartScheduler 按固定周期后台巡检待同步来源（每天每条至多成功执行一次）。
func (s *Service) StartScheduler(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = defaultCheckPeriod
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			_ = s.RunDueOnce(ctx)
		}
	}
}

func (s *Service) syncStored(ctx context.Context, src storedSource, reqID string) (SyncResult, error) {
	today := s.todayDay()
	if src.Status == StatusOK && src.LastSyncedDay != nil && *src.LastSyncedDay == today {
		return SyncResult{
			Source:      formatSource(src),
			DocumentIDs: []string{},
			Skipped:     true,
			Message:     "今日已同步过，每天最多同步一次",
		}, nil
	}

	now := s.nowFn().UTC()
	var (
		createdIDs   = []string{}
		skippedCount int
		syncErr      error
	)

	switch src.Kind {
	case KindRSS:
		createdIDs, skippedCount, syncErr = s.syncRSS(ctx, src, reqID)
	default:
		createdIDs, skippedCount, syncErr = s.syncWebpage(ctx, src, reqID)
	}

	if syncErr != nil {
		errMsg := syncErr.Error()
		updated, err := s.store.MarkResult(ctx, src.ID, StatusFailed, &errMsg, now, src.LastSyncedDay)
		if err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Source:       updated,
			CreatedCount: len(createdIDs),
			SkippedCount: skippedCount,
			DocumentIDs:  createdIDs,
			Message:      errMsg,
		}, nil
	}

	updated, err := s.store.MarkResult(ctx, src.ID, StatusOK, nil, now, &today)
	if err != nil {
		return SyncResult{}, err
	}
	return SyncResult{
		Source:       updated,
		CreatedCount: len(createdIDs),
		SkippedCount: skippedCount,
		DocumentIDs:  createdIDs,
	}, nil
}

func (s *Service) syncWebpage(ctx context.Context, src storedSource, reqID string) ([]string, int, error) {
	body, _, err := s.fetchPublicPage(ctx, src.URL)
	if err != nil {
		return nil, 0, err
	}
	sum := sha256.Sum256(body)
	itemKey := src.URL + "#" + hex.EncodeToString(sum[:])
	seen, err := s.store.HasItem(ctx, src.ID, itemKey)
	if err != nil {
		return nil, 0, err
	}
	if seen {
		return []string{}, 1, nil
	}
	title := ExtractHTMLTitle(body)
	if title == "" {
		title = src.Title
	}
	docID, err := s.ingestHTML(ctx, src, title, body, reqID)
	if err != nil {
		return nil, 0, err
	}
	if err := s.store.RecordItem(ctx, src.ID, itemKey, docID); err != nil {
		return nil, 0, err
	}
	return []string{docID}, 0, nil
}

func (s *Service) syncRSS(ctx context.Context, src storedSource, reqID string) ([]string, int, error) {
	feedBody, _, err := s.fetchPublicPage(ctx, src.URL)
	if err != nil {
		return nil, 0, err
	}
	entries, err := ParseFeed(src.URL, feedBody)
	if err != nil {
		return nil, 0, fmt.Errorf("解析 RSS/Atom 失败: %w", err)
	}
	if len(entries) > maxRSSEntriesSync {
		entries = entries[:maxRSSEntriesSync]
	}

	created := []string{}
	skipped := 0
	for _, entry := range entries {
		seen, err := s.store.HasItem(ctx, src.ID, entry.Key)
		if err != nil {
			return created, skipped, err
		}
		if seen {
			skipped++
			continue
		}
		pageBody, _, err := s.fetchPublicPage(ctx, entry.Link)
		if err != nil {
			return created, skipped, err
		}
		title := entry.Title
		if title == "" {
			title = ExtractHTMLTitle(pageBody)
		}
		if title == "" {
			title = entry.Link
		}
		docID, err := s.ingestHTML(ctx, src, title, pageBody, reqID)
		if err != nil {
			return created, skipped, err
		}
		if err := s.store.RecordItem(ctx, src.ID, entry.Key, docID); err != nil {
			return created, skipped, err
		}
		created = append(created, docID)
	}
	return created, skipped, nil
}

func (s *Service) ingestHTML(ctx context.Context, src storedSource, title string, body []byte, reqID string) (string, error) {
	if len([]rune(title)) > 480 {
		title = string([]rune(title)[:480])
	}
	res, err := s.kb.ImportFile(ctx, src.OwnerID, src.KBID, knowledge.UploadMeta{
		FileName:  safeHTMLFilename(title),
		Title:     title,
		RequestID: reqID,
	}, body)
	if err != nil {
		return "", err
	}
	return res.Doc.ID, nil
}

func safeHTMLFilename(title string) string {
	clean := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return '-'
		default:
			return r
		}
	}, strings.TrimSpace(title))
	if clean == "" {
		clean = "synced-page"
	}
	return clean + ".html"
}

func (s *Service) fetchPublicPage(ctx context.Context, rawURL string) ([]byte, string, error) {
	if err := s.checker.Check(ctx, rawURL); err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", "YanZhi-Assistant-Sync/1.0")
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("抓取来源失败: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized ||
		resp.StatusCode == http.StatusForbidden ||
		resp.StatusCode == http.StatusProxyAuthRequired {
		return nil, "", errLoginRequired
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("抓取失败: HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxFetchBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("读取网页内容失败: %w", err)
	}
	if len(body) > maxFetchBytes {
		return nil, "", errors.New("抓取内容超过 10 MB 限制")
	}
	finalURL := rawURL
	if resp.Request != nil && resp.Request.URL != nil {
		finalURL = resp.Request.URL.String()
	}
	if LooksLikeLoginPage(finalURL, body) {
		return nil, "", errLoginRequired
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil, "", errors.New("抓取内容为空")
	}
	return body, finalURL, nil
}
