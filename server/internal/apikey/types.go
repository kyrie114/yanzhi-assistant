package apikey

import (
	"context"
	"time"
)

const (
	KeyPrefixToken = "yzk_"
	StatusActive   = "active"
	StatusRevoked  = "revoked"
	defaultTopK    = 5
	maxTopK        = 20
)

// KeyRecord 描述展示与审计用的外部检索密钥元信息（不含明文密钥）。
type KeyRecord struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Prefix     string  `json:"prefix"`
	Status     string  `json:"status"`
	CreatedAt  string  `json:"created_at"`
	LastUsedAt *string `json:"last_used_at,omitempty"`
	RevokedAt  *string `json:"revoked_at,omitempty"`
}

// CreatedKey 仅在创建成功时返回一次明文 api_key，后续列表不再返回。
type CreatedKey struct {
	KeyRecord
	APIKey string `json:"api_key"`
}

// SearchInput 定义受信任外部检索接口的查询请求。
type SearchInput struct {
	Query string `json:"query"`
	KBID  string `json:"kb_id,omitempty"`
	TopK  int    `json:"top_k,omitempty"`
}

// SearchHit 表示外部检索返回的单个授权就绪切块摘要。
type SearchHit struct {
	ChunkID    string `json:"chunk_id"`
	DocumentID string `json:"document_id"`
	Title      string `json:"title"`
	PageStart  int    `json:"page_start"`
	Text       string `json:"text"`
	ParentText string `json:"parent_text,omitempty"`
}

// SearchResponse 为外部检索接口的响应信封。
type SearchResponse struct {
	Items    []SearchHit `json:"items"`
	Reranked bool        `json:"reranked"`
}

type storedKey struct {
	ID         string
	OwnerID    string
	Name       string
	Prefix     string
	Hash       string
	CreatedAt  time.Time
	LastUsedAt *time.Time
	RevokedAt  *time.Time
}

// Store 抽象外部检索密钥的持久化存储（MemoryStore 与 PGStore）。
type Store interface {
	Create(ctx context.Context, ownerID, name, prefix, keyHash string) (KeyRecord, error)
	List(ctx context.Context, ownerID string) ([]KeyRecord, error)
	Revoke(ctx context.Context, ownerID, keyID string) (KeyRecord, error)
	ResolveActiveByHash(ctx context.Context, keyHash string) (ownerID string, keyID string, ok bool, err error)
}
