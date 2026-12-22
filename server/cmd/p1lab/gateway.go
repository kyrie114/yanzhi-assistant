package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/provider"
)

// CallRecord captures sanitized per-call telemetry for P1 architecture experiments.
// Prompts, answers, and plaintext API keys are never stored.
type CallRecord struct {
	Seq        int64  `json:"seq"`
	RequestID  string `json:"request_id"`
	UserID     string `json:"user_id"`
	Kind       string `json:"kind"`
	Protocol   string `json:"protocol"`
	Model      string `json:"model"`
	ElapsedMS  int    `json:"elapsed_ms"`
	Attempts   int    `json:"attempts"`
	Status     string `json:"status"`
	PromptHash string `json:"prompt_hash,omitempty"`
	Timestamp  string `json:"timestamp"`
}

var errNoRetry = errors.New("no retry after stream delta")

// DynamicGateway implements provider.Gateway backed by an in-memory multi-protocol
// model registry and the real provider.Client HTTP adapters (OpenAI/Anthropic/Gemini/Ollama).
type DynamicGateway struct {
	mu           sync.RWMutex
	seq          int
	generation   int64
	items        map[string]provider.Remote
	activeByKind map[string]string

	client      provider.Client
	retryDelays []time.Duration
	logger      *slog.Logger

	logMu   sync.Mutex
	logSeq  atomic.Int64
	records []CallRecord
}

func NewDynamicGateway(client provider.Client, retryDelays []time.Duration, logger *slog.Logger) *DynamicGateway {
	if retryDelays == nil {
		retryDelays = []time.Duration{1 * time.Second, 2 * time.Second}
	}
	return &DynamicGateway{
		generation:   1,
		items:        make(map[string]provider.Remote),
		activeByKind: make(map[string]string),
		client:       client,
		retryDelays:  append([]time.Duration(nil), retryDelays...),
		logger:       logger,
	}
}

func toSaved(r provider.Remote, active bool) provider.Saved {
	var dim *int
	if r.Kind == "embedding" {
		d := r.Dimension
		dim = &d
	}
	masked := ""
	hasKey := strings.TrimSpace(r.APIKey) != ""
	if hasKey {
		masked = cryptobox.Mask(cryptobox.Last4(r.APIKey))
	}
	return provider.Saved{
		ID:        r.ID,
		Kind:      r.Kind,
		Name:      r.Name,
		Protocol:  provider.NormalizeProtocol(r.Protocol),
		BaseURL:   r.BaseURL,
		ModelName: r.Model,
		APIKey:    masked,
		HasAPIKey: hasKey,
		Dimension: dim,
		IsActive:  active,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

func (g *DynamicGateway) List() []provider.Saved {
	g.mu.RLock()
	defer g.mu.RUnlock()
	out := make([]provider.Saved, 0, len(g.items))
	for _, r := range g.items {
		out = append(out, toSaved(r, g.activeByKind[r.Kind] == r.ID))
	}
	return out
}

func (g *DynamicGateway) Create(kind string, in provider.PutInput) (provider.Saved, error) {
	if err := provider.ValidateKindProtocol(kind, in.Protocol); err != nil {
		return provider.Saved{}, err
	}
	proto := provider.NormalizeProtocol(in.Protocol)
	base := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	model := strings.TrimSpace(in.ModelName)
	if base == "" || model == "" {
		return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写接口地址与模型名称", map[string]any{"field": "base_url"})
	}
	key := ""
	if in.APIKey != nil {
		key = strings.TrimSpace(*in.APIKey)
	}
	if key == "" && provider.RequiresAPIKey(proto) {
		return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写 API 密钥", map[string]any{"field": "api_key"})
	}
	dim := 0
	if kind == "embedding" {
		if in.Dimension == nil || *in.Dimension < 1 || *in.Dimension > 4096 {
			return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "向量维度需要在 1 到 4096 之间", map[string]any{"field": "dimension"})
		}
		dim = *in.Dimension
	}

	g.mu.Lock()
	defer g.mu.Unlock()
	g.seq++
	id := fmt.Sprintf("p1-cfg-%d", g.seq)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = model
	}
	r := provider.Remote{
		ID:        id,
		Kind:      kind,
		Name:      name,
		Protocol:  proto,
		BaseURL:   base,
		Model:     model,
		APIKey:    key,
		Dimension: dim,
	}
	g.items[id] = r
	activate := (in.IsActive != nil && *in.IsActive) || g.activeByKind[kind] == ""
	if activate {
		g.activeByKind[kind] = id
	}
	return toSaved(r, g.activeByKind[kind] == id), nil
}

func (g *DynamicGateway) Update(id string, in provider.PutInput) (provider.Saved, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	cur, ok := g.items[id]
	if !ok {
		return provider.Saved{}, apperr.ErrNotFound
	}
	proto := cur.Protocol
	if strings.TrimSpace(in.Protocol) != "" {
		if err := provider.ValidateKindProtocol(cur.Kind, in.Protocol); err != nil {
			return provider.Saved{}, err
		}
		proto = provider.NormalizeProtocol(in.Protocol)
	}
	cur.Protocol = proto
	if name := strings.TrimSpace(in.Name); name != "" {
		cur.Name = name
	}
	if base := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"); base != "" {
		cur.BaseURL = base
	}
	if model := strings.TrimSpace(in.ModelName); model != "" {
		cur.Model = model
	}
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		cur.APIKey = strings.TrimSpace(*in.APIKey)
	}
	if cur.Kind == "embedding" && in.Dimension != nil {
		if *in.Dimension < 1 || *in.Dimension > 4096 {
			return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "向量维度需要在 1 到 4096 之间", map[string]any{"field": "dimension"})
		}
		cur.Dimension = *in.Dimension
	}
	g.items[id] = cur
	if in.IsActive != nil && *in.IsActive {
		g.activeByKind[cur.Kind] = id
	}
	return toSaved(cur, g.activeByKind[cur.Kind] == id), nil
}

func (g *DynamicGateway) Put(kind string, in provider.PutInput) (provider.Saved, error) {
	g.mu.RLock()
	activeID := g.activeByKind[kind]
	g.mu.RUnlock()
	if activeID != "" {
		return g.Update(activeID, in)
	}
	active := true
	in.IsActive = &active
	return g.Create(kind, in)
}

func (g *DynamicGateway) Activate(id string) (provider.Saved, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.items[id]
	if !ok {
		return provider.Saved{}, apperr.ErrNotFound
	}
	prevID := g.activeByKind[r.Kind]
	g.activeByKind[r.Kind] = id
	if r.Kind == "embedding" && prevID != "" && prevID != id {
		g.generation++
	}
	return toSaved(r, true), nil
}

func (g *DynamicGateway) Delete(id string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	r, ok := g.items[id]
	if !ok {
		return apperr.ErrNotFound
	}
	delete(g.items, id)
	if g.activeByKind[r.Kind] == id {
		delete(g.activeByKind, r.Kind)
	}
	return nil
}

func (g *DynamicGateway) ResolveKey(kind, protocol, configID, base, model string, key *string, dim *int) (provider.Remote, error) {
	if err := provider.ValidateKindProtocol(kind, protocol); err != nil {
		return provider.Remote{}, err
	}
	proto := provider.NormalizeProtocol(protocol)
	r := provider.Remote{
		ID:       strings.TrimSpace(configID),
		Kind:     kind,
		Protocol: proto,
		BaseURL:  strings.TrimRight(strings.TrimSpace(base), "/"),
		Model:    strings.TrimSpace(model),
	}
	if dim != nil {
		r.Dimension = *dim
	}
	if key != nil && strings.TrimSpace(*key) != "" {
		r.APIKey = strings.TrimSpace(*key)
		return r, nil
	}
	g.mu.RLock()
	defer g.mu.RUnlock()
	var saved provider.Remote
	var ok bool
	if r.ID != "" {
		saved, ok = g.items[r.ID]
	} else if actID := g.activeByKind[kind]; actID != "" {
		saved, ok = g.items[actID]
	}
	if ok {
		if r.BaseURL == "" {
			r.BaseURL = saved.BaseURL
		}
		if r.Model == "" {
			r.Model = saved.Model
		}
		if strings.TrimSpace(protocol) == "" {
			r.Protocol = saved.Protocol
		}
		if r.APIKey == "" {
			r.APIKey = saved.APIKey
		}
		if r.Dimension == 0 {
			r.Dimension = saved.Dimension
		}
	}
	return r, nil
}

func (g *DynamicGateway) Probe(ctx context.Context, remote provider.Remote) provider.Probe {
	return g.client.Probe(ctx, remote)
}

func (g *DynamicGateway) RequireModel(_ context.Context, kind string) (provider.Remote, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	id := g.activeByKind[kind]
	if id == "" {
		return provider.Remote{}, apperr.ErrModelMissing
	}
	r, ok := g.items[id]
	if !ok {
		return provider.Remote{}, apperr.ErrModelMissing
	}
	return r, nil
}

func (g *DynamicGateway) ActiveGeneration(_ context.Context) (int64, error) {
	g.mu.RLock()
	defer g.mu.RUnlock()
	if g.generation <= 0 {
		return 1, nil
	}
	return g.generation, nil
}

func (g *DynamicGateway) Embed(ctx context.Context, meta provider.CallMeta, inputs []string) ([][]float32, error) {
	meta.Kind = "embedding"
	remote, err := g.RequireModel(ctx, "embedding")
	if err != nil {
		g.record(meta, "", "", 0, "error")
		return nil, err
	}
	start := time.Now()
	var (
		vecs     [][]float32
		attempts int
	)
	err = g.withRetries(ctx, func() error {
		attempts++
		var callErr error
		vecs, _, callErr = g.client.Embed(ctx, remote, inputs)
		return callErr
	})
	elapsed := int(time.Since(start).Milliseconds())
	if err != nil {
		g.record(meta, remote.Protocol, remote.Model, elapsed, errorStatus(ctx, err), attempts)
		return nil, err
	}
	g.record(meta, remote.Protocol, remote.Model, elapsed, "ok", attempts)
	return vecs, nil
}

func (g *DynamicGateway) Rerank(ctx context.Context, meta provider.CallMeta, query string, docs []string) ([]int, string) {
	meta.Kind = "rerank"
	if len(docs) == 0 {
		g.record(meta, "", "", 0, "skipped", 0)
		return nil, "skipped"
	}
	remote, err := g.RequireModel(ctx, "rerank")
	if err != nil {
		g.record(meta, "", "", 0, "skipped", 0)
		return nil, "skipped"
	}
	start := time.Now()
	var (
		results  []provider.RerankResult
		attempts int
	)
	err = g.withRetries(ctx, func() error {
		attempts++
		var callErr error
		results, _, callErr = g.client.Rerank(ctx, remote, query, docs)
		return callErr
	})
	elapsed := int(time.Since(start).Milliseconds())
	if err != nil || len(results) == 0 {
		g.record(meta, remote.Protocol, remote.Model, elapsed, "error", attempts)
		return nil, "error"
	}
	g.record(meta, remote.Protocol, remote.Model, elapsed, "ok", attempts)
	out := make([]int, 0, len(results))
	for _, r := range results {
		out = append(out, r.Index)
	}
	return out, "ok"
}

func (g *DynamicGateway) Complete(ctx context.Context, meta provider.CallMeta, system, user string) (string, error) {
	meta.Kind = "chat"
	meta.PromptHash = provider.PromptSHA256(system, "\n", user)
	remote, err := g.RequireModel(ctx, "chat")
	if err != nil {
		g.record(meta, "", "", 0, "error", 0)
		return "", err
	}
	start := time.Now()
	var (
		out      string
		attempts int
	)
	err = g.withRetries(ctx, func() error {
		attempts++
		var callErr error
		out, _, callErr = g.client.Complete(ctx, remote, system, user)
		return callErr
	})
	elapsed := int(time.Since(start).Milliseconds())
	if err != nil {
		g.record(meta, remote.Protocol, remote.Model, elapsed, errorStatus(ctx, err), attempts)
		return "", err
	}
	g.record(meta, remote.Protocol, remote.Model, elapsed, "ok", attempts)
	return out, nil
}

func (g *DynamicGateway) Stream(ctx context.Context, meta provider.CallMeta, system, user string, onDelta func(string) error) error {
	meta.Kind = "chat"
	meta.PromptHash = provider.PromptSHA256(system, "\n", user)
	remote, err := g.RequireModel(ctx, "chat")
	if err != nil {
		g.record(meta, "", "", 0, "error", 0)
		return err
	}
	start := time.Now()
	var (
		emitted  bool
		attempts int
	)
	err = g.withRetries(ctx, func() error {
		if emitted {
			return errNoRetry
		}
		attempts++
		_, callErr := g.client.Stream(ctx, remote, system, user, func(delta string) error {
			if delta != "" {
				emitted = true
			}
			return onDelta(delta)
		})
		return callErr
	})
	elapsed := int(time.Since(start).Milliseconds())
	if err != nil {
		g.record(meta, remote.Protocol, remote.Model, elapsed, errorStatus(ctx, err), attempts)
		return err
	}
	g.record(meta, remote.Protocol, remote.Model, elapsed, "ok", attempts)
	return nil
}

func (g *DynamicGateway) withRetries(ctx context.Context, fn func() error) error {
	var lastErr error
	for attempt := 0; attempt <= len(g.retryDelays); attempt++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		err := fn()
		if err == nil {
			return nil
		}
		if errors.Is(err, errNoRetry) {
			return lastErr
		}
		lastErr = err
		if errors.Is(err, context.Canceled) || ctx.Err() != nil || attempt == len(g.retryDelays) {
			return err
		}
		timer := time.NewTimer(g.retryDelays[attempt])
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
	return lastErr
}

func errorStatus(ctx context.Context, err error) string {
	if errors.Is(err, context.Canceled) || errors.Is(ctx.Err(), context.Canceled) {
		return "cancelled"
	}
	return "error"
}

func (g *DynamicGateway) record(meta provider.CallMeta, protocol, model string, elapsedMS int, status string, attemptsOpt ...int) {
	attempts := 0
	if len(attemptsOpt) > 0 {
		attempts = attemptsOpt[0]
	}
	rec := CallRecord{
		Seq:        g.logSeq.Add(1),
		RequestID:  meta.RequestID,
		UserID:     meta.UserID,
		Kind:       meta.Kind,
		Protocol:   protocol,
		Model:      model,
		ElapsedMS:  elapsedMS,
		Attempts:   attempts,
		Status:     status,
		PromptHash: meta.PromptHash,
		Timestamp:  time.Now().UTC().Format(time.RFC3339Nano),
	}
	if g.logger != nil {
		g.logger.Info("p1_model_call",
			"request_id", rec.RequestID,
			"kind", rec.Kind,
			"protocol", rec.Protocol,
			"model", rec.Model,
			"elapsed_ms", rec.ElapsedMS,
			"attempts", rec.Attempts,
			"status", rec.Status,
		)
	}
	g.logMu.Lock()
	g.records = append(g.records, rec)
	if len(g.records) > 500 {
		g.records = append([]CallRecord(nil), g.records[len(g.records)-500:]...)
	}
	g.logMu.Unlock()
}

func (g *DynamicGateway) Records() []CallRecord {
	g.logMu.Lock()
	defer g.logMu.Unlock()
	out := make([]CallRecord, len(g.records))
	copy(out, g.records)
	return out
}

// Calls satisfies observe.ModelCallSource with sanitized metadata.
func (g *DynamicGateway) Calls() []provider.CallMeta {
	g.logMu.Lock()
	defer g.logMu.Unlock()
	out := make([]provider.CallMeta, 0, len(g.records))
	for _, r := range g.records {
		out = append(out, provider.CallMeta{
			RequestID:  r.RequestID,
			UserID:     r.UserID,
			Kind:       r.Kind,
			Model:      r.Model,
			ElapsedMS:  r.ElapsedMS,
			Status:     r.Status,
			PromptHash: r.PromptHash,
		})
	}
	return out
}

func (g *DynamicGateway) ClearRecords() {
	g.logMu.Lock()
	defer g.logMu.Unlock()
	g.records = nil
}
