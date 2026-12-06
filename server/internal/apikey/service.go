package apikey

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
	"yanzhi/server/internal/retrieval"
)

// Retriever 抽象向量/关键词混合检索引擎，默认由 *retrieval.Engine 实现。
type Retriever interface {
	Search(ctx context.Context, reqID string, scope retrieval.Scope, query string) (retrieval.SearchResult, error)
}

// Service 管理受信任外部检索密钥的创建、列出、作废与所有者隔离检索。
type Service struct {
	store Store
	scope knowledge.ScopeResolver
	ret   Retriever
}

// NewService 创建外部检索密钥领域服务。
func NewService(store Store, scope knowledge.ScopeResolver, ret Retriever) *Service {
	return &Service{
		store: store,
		scope: scope,
		ret:   ret,
	}
}

// GenerateKey 生成带 yzk_ 前缀的随机检索密钥、展示前缀与 SHA-256 哈希。
func GenerateKey() (raw, prefix, hashHex string, err error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", "", "", err
	}
	raw = KeyPrefixToken + base64.RawURLEncoding.EncodeToString(buf[:])
	prefix = displayPrefix(raw)
	hashHex = HashKey(raw)
	return raw, prefix, hashHex, nil
}

// HashKey 计算原始 API 密钥的 SHA-256 十六进制摘要。
func HashKey(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func displayPrefix(raw string) string {
	if len(raw) <= 12 {
		return raw + "..."
	}
	return raw[:12] + "..."
}

func formatRecord(rec storedKey) KeyRecord {
	status := StatusActive
	if rec.RevokedAt != nil {
		status = StatusRevoked
	}
	out := KeyRecord{
		ID:        rec.ID,
		Name:      rec.Name,
		Prefix:    rec.Prefix,
		Status:    status,
		CreatedAt: clock.Format(rec.CreatedAt),
	}
	if rec.LastUsedAt != nil {
		formatted := clock.Format(*rec.LastUsedAt)
		out.LastUsedAt = &formatted
	}
	if rec.RevokedAt != nil {
		formatted := clock.Format(*rec.RevokedAt)
		out.RevokedAt = &formatted
	}
	return out
}

// CreateKey 为调用者生成一把新的受信任外部检索密钥（明文仅此次返回）。
func (s *Service) CreateKey(ctx context.Context, ownerID, rawName string) (CreatedKey, error) {
	name := strings.TrimSpace(rawName)
	if rs := []rune(name); len(rs) == 0 || len(rs) > 60 {
		return CreatedKey{}, apperr.WithDetails("VALIDATION_ERROR", "密钥名称需要 1 到 60 个字符", map[string]any{"field": "name"})
	}
	raw, prefix, keyHash, err := GenerateKey()
	if err != nil {
		return CreatedKey{}, err
	}
	rec, err := s.store.Create(ctx, ownerID, name, prefix, keyHash)
	if err != nil {
		return CreatedKey{}, err
	}
	return CreatedKey{
		KeyRecord: rec,
		APIKey:    raw,
	}, nil
}

// ListKeys 返回当前用户的密钥元信息列表（不含明文与哈希）。
func (s *Service) ListKeys(ctx context.Context, ownerID string) ([]KeyRecord, error) {
	return s.store.List(ctx, ownerID)
}

// RevokeKey 幂等作废用户自己的检索密钥；非所有者或不存在返回 ErrNotFound。
func (s *Service) RevokeKey(ctx context.Context, ownerID, keyID string) (KeyRecord, error) {
	return s.store.Revoke(ctx, ownerID, keyID)
}

// SearchWithKey 验证外部检索密钥并在密钥所属用户的已完成资料范围内执行混合检索。
func (s *Service) SearchWithKey(ctx context.Context, rawKey, reqID string, in SearchInput) (SearchResponse, error) {
	rawKey = strings.TrimSpace(rawKey)
	if rawKey == "" || !strings.HasPrefix(rawKey, KeyPrefixToken) {
		return SearchResponse{}, apperr.ErrUnauthenticated
	}
	ownerID, _, ok, err := s.store.ResolveActiveByHash(ctx, HashKey(rawKey))
	if err != nil {
		return SearchResponse{}, err
	}
	if !ok || strings.TrimSpace(ownerID) == "" {
		return SearchResponse{}, apperr.ErrUnauthenticated
	}

	query := strings.TrimSpace(in.Query)
	if rs := []rune(query); len(rs) == 0 || len(rs) > 2000 {
		return SearchResponse{}, apperr.WithDetails("VALIDATION_ERROR", "检索 query 需要 1 到 2000 个字符", map[string]any{"field": "query"})
	}

	topK := in.TopK
	if topK <= 0 {
		topK = defaultTopK
	}
	if topK > maxTopK {
		topK = maxTopK
	}

	scopeIn := knowledge.ScopeInput{Type: "all"}
	if kbID := strings.TrimSpace(in.KBID); kbID != "" {
		scopeIn = knowledge.ScopeInput{Type: "kb", KBID: kbID}
	}
	resolved, err := s.scope.ResolveScope(ctx, ownerID, scopeIn)
	if err != nil {
		if errors.Is(err, apperr.ErrNoReadyDocs) {
			return SearchResponse{Items: []SearchHit{}, Reranked: false}, nil
		}
		return SearchResponse{}, err
	}

	if s.ret == nil {
		return SearchResponse{Items: []SearchHit{}, Reranked: false}, nil
	}
	res, err := s.ret.Search(ctx, reqID, resolved, query)
	if err != nil {
		return SearchResponse{}, err
	}
	hits := res.Hits
	if len(hits) > topK {
		hits = hits[:topK]
	}
	items := make([]SearchHit, 0, len(hits))
	for _, h := range hits {
		items = append(items, SearchHit{
			ChunkID:    h.ChunkID,
			DocumentID: h.DocumentID,
			Title:      h.Title,
			PageStart:  h.PageStart,
			Text:       h.Text,
			ParentText: h.ParentText,
		})
	}
	return SearchResponse{
		Items:    items,
		Reranked: res.Reranked,
	}, nil
}

// Keep unused time import check clean across build tags if needed.
var _ = time.UTC
