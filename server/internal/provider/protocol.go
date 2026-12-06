package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
)

const (
	ProtocolOpenAI    = "openai"
	ProtocolAnthropic = "anthropic"
	ProtocolGemini    = "gemini"
	ProtocolOllama    = "ollama"
)

var kindProtocols = map[string][]string{
	"chat":      {ProtocolOpenAI, ProtocolAnthropic, ProtocolGemini, ProtocolOllama},
	"vision":    {ProtocolOpenAI, ProtocolAnthropic, ProtocolGemini, ProtocolOllama},
	"embedding": {ProtocolOpenAI, ProtocolGemini, ProtocolOllama},
	"rerank":    {ProtocolOpenAI},
}

// NormalizeProtocol 将空协议折叠为 openai，并统一小写与去空白。
func NormalizeProtocol(p string) string {
	norm := strings.ToLower(strings.TrimSpace(p))
	if norm == "" {
		return ProtocolOpenAI
	}
	return norm
}

// ValidProtocol 报告协议标识是否为系统支持的厂商协议。
func ValidProtocol(p string) bool {
	switch strings.ToLower(strings.TrimSpace(p)) {
	case ProtocolOpenAI, ProtocolAnthropic, ProtocolGemini, ProtocolOllama:
		return true
	default:
		return false
	}
}

// SupportedProtocols 返回指定模型用途支持的协议列表副本。
func SupportedProtocols(kind string) []string {
	return slices.Clone(kindProtocols[kind])
}

// SupportsProtocol 报告指定用途是否支持该协议。
func SupportsProtocol(kind, protocol string) bool {
	return slices.Contains(kindProtocols[kind], NormalizeProtocol(protocol))
}

// RequiresAPIKey 报告指定协议在配置与探测时是否强制要求 API Key（本地 Ollama 可免密钥）。
func RequiresAPIKey(protocol string) bool {
	return NormalizeProtocol(protocol) != ProtocolOllama
}

// ValidateKindProtocol 在边界处校验模型用途与协议组合合法性。
func ValidateKindProtocol(kind, protocol string) error {
	if !validKind(kind) {
		return apperr.WithDetails("VALIDATION_ERROR", "模型类型不正确", map[string]any{"field": "kind"})
	}
	norm := NormalizeProtocol(protocol)
	if !ValidProtocol(norm) {
		return apperr.WithDetails("VALIDATION_ERROR", "不支持的模型协议类型", map[string]any{"field": "protocol"})
	}
	if !SupportsProtocol(kind, norm) {
		return apperr.WithDetails("VALIDATION_ERROR", "该模型类型不支持所选协议", map[string]any{"field": "protocol"})
	}
	return nil
}

type protocolAdapter interface {
	Complete(ctx context.Context, c Client, remote Remote, system, user string) (string, Usage, error)
	Stream(ctx context.Context, c Client, remote Remote, system, user string, onDelta func(string) error) (Usage, error)
	Embed(ctx context.Context, c Client, remote Remote, texts []string) ([][]float32, Usage, error)
	DescribeImage(ctx context.Context, c Client, remote Remote, system, prompt, mimeType string, imageBytes []byte) (string, Usage, error)
	Rerank(ctx context.Context, c Client, remote Remote, query string, docs []string) ([]RerankResult, Usage, error)
	Probe(ctx context.Context, c Client, remote Remote) Probe
}

var protocolRegistry = map[string]protocolAdapter{
	ProtocolOpenAI:    openaiAdapter{},
	ProtocolAnthropic: anthropicAdapter{},
	ProtocolGemini:    geminiAdapter{},
	ProtocolOllama:    ollamaAdapter{},
}

func (c Client) adapterFor(remote Remote) (protocolAdapter, bool) {
	adapter, ok := protocolRegistry[NormalizeProtocol(remote.Protocol)]
	return adapter, ok
}

func (c Client) doJSON(ctx context.Context, targetURL string, headers map[string]string, body []byte, dest any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return apperr.ErrModelDown
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.http().Do(req)
	if err != nil {
		return apperr.ErrModelDown
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return apperr.ErrModelDown
	}
	if err := json.Unmarshal(raw, dest); err != nil {
		return apperr.ErrModelDown
	}
	return nil
}

func (c Client) probeRequest(ctx context.Context, targetURL string, headers map[string]string, body []byte, extraUnauthorized func(int, []byte) bool) Probe {
	start := time.Now()
	probeCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(probeCtx, http.MethodPost, targetURL, bytes.NewReader(body))
	if err != nil {
		return Probe{Result: "unreachable", Message: "网络不可达", ElapsedMS: ms(start)}
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := c.http().Do(req)
	elapsed := ms(start)
	if err != nil {
		return Probe{Result: "unreachable", Message: "网络不可达", ElapsedMS: elapsed}
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || (extraUnauthorized != nil && extraUnauthorized(resp.StatusCode, raw)) {
		return Probe{Result: "unauthorized", Message: "鉴权失败", ElapsedMS: elapsed}
	}
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return Probe{Result: "ok", Message: "连接成功", ElapsedMS: elapsed}
	}
	return Probe{Result: "unreachable", Message: "网络不可达", ElapsedMS: elapsed}
}
