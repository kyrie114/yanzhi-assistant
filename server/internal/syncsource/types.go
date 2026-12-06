package syncsource

import (
	"context"
	"time"
)

const (
	KindWebpage = "webpage"
	KindRSS     = "rss"

	StatusIdle   = "idle"
	StatusOK     = "ok"
	StatusFailed = "failed"

	LoginRequiredMessage = "需要登录才能访问该地址"
)

// Source 表示用户配置的一条来源同步规则（网页地址或 RSS 订阅）。
type Source struct {
	ID            string  `json:"id"`
	KBID          string  `json:"kb_id"`
	Kind          string  `json:"kind"`
	URL           string  `json:"url"`
	Title         string  `json:"title"`
	Status        string  `json:"status"`
	LastError     *string `json:"last_error,omitempty"`
	LastSyncedAt  *string `json:"last_synced_at,omitempty"`
	LastSyncedDay *string `json:"last_synced_day,omitempty"`
	CreatedAt     string  `json:"created_at"`
	UpdatedAt     string  `json:"updated_at"`
}

// CreateInput 为添加来源同步的请求参数。
type CreateInput struct {
	Kind  string `json:"kind"`
	URL   string `json:"url"`
	Title string `json:"title"`
}

// SyncResult 返回单次手动同步的执行摘要。
type SyncResult struct {
	Source       Source   `json:"source"`
	CreatedCount int      `json:"created_count"`
	SkippedCount int      `json:"skipped_count"`
	DocumentIDs  []string `json:"document_ids"`
	Skipped      bool     `json:"skipped"`
	Message      string   `json:"message,omitempty"`
}

type storedSource struct {
	ID            string
	OwnerID       string
	KBID          string
	Kind          string
	URL           string
	Title         string
	Status        string
	LastError     *string
	LastSyncedAt  *time.Time
	LastSyncedDay *string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

type recordedItem struct {
	SourceID   string
	ItemKey    string
	DocumentID string
}

// Store 抽象来源同步规则与已同步条目的持久化存储。
type Store interface {
	CreateSource(ctx context.Context, ownerID, kbID, kind, rawURL, title string) (Source, error)
	ListSources(ctx context.Context, ownerID, kbID string) ([]Source, error)
	GetSource(ctx context.Context, ownerID, sourceID string) (storedSource, error)
	DeleteSource(ctx context.Context, ownerID, sourceID string) error
	HasItem(ctx context.Context, sourceID, itemKey string) (bool, error)
	RecordItem(ctx context.Context, sourceID, itemKey, docID string) error
	MarkResult(ctx context.Context, sourceID, status string, lastError *string, syncedAt time.Time, syncedDay *string) (Source, error)
	ListDueSources(ctx context.Context, todayDay string) ([]storedSource, error)
}
