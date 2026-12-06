package httpapi

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/identity"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/provider"
)

type memoryModelProfileStore struct {
	mu          sync.Mutex
	http        provider.Client
	seq         int
	items       map[string]provider.Remote
	activeByKind map[string]string
	embedVecs   int64
}

func newMemoryModelProfileStore(client provider.Client) *memoryModelProfileStore {
	return &memoryModelProfileStore{
		http:         client,
		items:        make(map[string]provider.Remote),
		activeByKind: make(map[string]string),
	}
}

func toSavedModel(r provider.Remote, active bool) provider.Saved {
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
	}
}

func (m *memoryModelProfileStore) List(context.Context) ([]provider.Saved, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]provider.Saved, 0, len(m.items))
	for _, r := range m.items {
		out = append(out, toSavedModel(r, m.activeByKind[r.Kind] == r.ID))
	}
	return out, nil
}

func (m *memoryModelProfileStore) Create(_ context.Context, kind string, in provider.PutInput) (provider.Saved, error) {
	if err := provider.ValidateKindProtocol(kind, in.Protocol); err != nil {
		return provider.Saved{}, err
	}
	proto := provider.NormalizeProtocol(in.Protocol)
	key := ""
	if in.APIKey != nil {
		key = strings.TrimSpace(*in.APIKey)
	}
	if key == "" && provider.RequiresAPIKey(proto) {
		return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写 API 密钥", map[string]any{"field": "api_key"})
	}
	if kind == "embedding" && (in.Dimension == nil || *in.Dimension < 1 || *in.Dimension > 4096) {
		return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "向量维度需要在 1 到 4096 之间", map[string]any{"field": "dimension"})
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.seq++
	id := fmt.Sprintf("cfg-%d", m.seq)
	name := strings.TrimSpace(in.Name)
	if name == "" {
		name = in.ModelName
	}
	dim := 0
	if in.Dimension != nil {
		dim = *in.Dimension
	}
	r := provider.Remote{
		ID:        id,
		Kind:      kind,
		Name:      name,
		Protocol:  proto,
		BaseURL:   strings.TrimRight(strings.TrimSpace(in.BaseURL), "/"),
		Model:     strings.TrimSpace(in.ModelName),
		APIKey:    key,
		Dimension: dim,
	}
	wantActive := m.activeByKind[kind] == "" || (in.IsActive != nil && *in.IsActive)
	if kind == "embedding" && wantActive && m.activeByKind[kind] != "" && m.embedVecs > 0 && !in.ConfirmReindex {
		return provider.Saved{}, apperr.ErrReindexConfirm
	}
	m.items[id] = r
	if wantActive {
		m.activeByKind[kind] = id
	}
	return toSavedModel(r, wantActive), nil
}

func (m *memoryModelProfileStore) Update(_ context.Context, id string, in provider.PutInput) (provider.Saved, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.items[id]
	if !ok {
		return provider.Saved{}, apperr.ErrNotFound
	}
	proto := in.Protocol
	if strings.TrimSpace(proto) == "" {
		proto = r.Protocol
	}
	if err := provider.ValidateKindProtocol(r.Kind, proto); err != nil {
		return provider.Saved{}, err
	}
	r.Protocol = provider.NormalizeProtocol(proto)
	if strings.TrimSpace(in.Name) != "" {
		r.Name = strings.TrimSpace(in.Name)
	}
	r.BaseURL = strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	r.Model = strings.TrimSpace(in.ModelName)
	if in.APIKey != nil && strings.TrimSpace(*in.APIKey) != "" {
		r.APIKey = strings.TrimSpace(*in.APIKey)
	}
	if r.APIKey == "" && provider.RequiresAPIKey(r.Protocol) {
		return provider.Saved{}, apperr.WithDetails("VALIDATION_ERROR", "请填写 API 密钥", map[string]any{"field": "api_key"})
	}
	if r.Kind == "embedding" && in.Dimension != nil {
		r.Dimension = *in.Dimension
	}
	m.items[id] = r
	return toSavedModel(r, m.activeByKind[r.Kind] == id), nil
}

func (m *memoryModelProfileStore) Put(ctx context.Context, kind string, in provider.PutInput) (provider.Saved, error) {
	m.mu.Lock()
	activeID := m.activeByKind[kind]
	m.mu.Unlock()
	if activeID != "" {
		return m.Update(ctx, activeID, in)
	}
	active := true
	in.IsActive = &active
	return m.Create(ctx, kind, in)
}

func (m *memoryModelProfileStore) Activate(_ context.Context, id string, confirmReindex bool) (provider.Saved, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.items[id]
	if !ok {
		return provider.Saved{}, apperr.ErrNotFound
	}
	if m.activeByKind[r.Kind] == id {
		return toSavedModel(r, true), nil
	}
	if r.Kind == "embedding" && m.embedVecs > 0 && !confirmReindex {
		return provider.Saved{}, apperr.ErrReindexConfirm
	}
	m.activeByKind[r.Kind] = id
	return toSavedModel(r, true), nil
}

func (m *memoryModelProfileStore) Delete(_ context.Context, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.items[id]
	if !ok {
		return apperr.ErrNotFound
	}
	delete(m.items, id)
	if m.activeByKind[r.Kind] == id {
		delete(m.activeByKind, r.Kind)
	}
	return nil
}

func (m *memoryModelProfileStore) ResolveKey(_ context.Context, kind, protocol, configID, base, model string, key *string, dim *int) (provider.Remote, error) {
	if err := provider.ValidateKindProtocol(kind, protocol); err != nil {
		return provider.Remote{}, err
	}
	remote := provider.Remote{
		ID:       configID,
		Kind:     kind,
		Protocol: provider.NormalizeProtocol(protocol),
		BaseURL:  strings.TrimRight(strings.TrimSpace(base), "/"),
		Model:    strings.TrimSpace(model),
	}
	if dim != nil {
		remote.Dimension = *dim
	}
	if key != nil && strings.TrimSpace(*key) != "" {
		remote.APIKey = strings.TrimSpace(*key)
		return remote, nil
	}
	if !provider.RequiresAPIKey(remote.Protocol) && configID == "" {
		return remote, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if configID != "" {
		if saved, ok := m.items[configID]; ok {
			remote.APIKey = saved.APIKey
			if remote.BaseURL == "" {
				remote.BaseURL = saved.BaseURL
			}
			if remote.Model == "" {
				remote.Model = saved.Model
			}
		}
	} else if activeID := m.activeByKind[kind]; activeID != "" {
		if saved := m.items[activeID]; saved.Protocol == remote.Protocol {
			remote.APIKey = saved.APIKey
		}
	}
	return remote, nil
}

func (m *memoryModelProfileStore) Probe(ctx context.Context, remote provider.Remote) provider.Probe {
	return m.http.Probe(ctx, remote)
}

func TestMultiProfileModelConfigRoutesAndProtocols(t *testing.T) {
	var (
		mu       sync.Mutex
		seenAuth []string
		seenPath []string
	)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seenPath = append(seenPath, r.URL.Path)
		seenAuth = append(seenAuth, r.Header.Get("x-api-key")+"|"+r.Header.Get("x-goog-api-key")+"|"+r.Header.Get("Authorization"))
		mu.Unlock()
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()

	store := newMemoryModelProfileStore(provider.Client{HTTP: upstream.Client()})
	store.embedVecs = 12
	role := "admin"
	lh := &libraryHandler{
		models: store,
		domain: &handler{},
		authFn: func(*http.Request) (identity.Principal, error) {
			return identity.Principal{UserID: "u-admin", Role: role}, nil
		},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/model-configs", lh.listModels)
	mux.HandleFunc("POST /api/v1/admin/model-configs/{kind}", lh.createModel)
	mux.HandleFunc("PUT /api/v1/admin/model-configs/items/{id}", lh.updateModel)
	mux.HandleFunc("POST /api/v1/admin/model-configs/items/{id}/activate", lh.activateModel)
	mux.HandleFunc("DELETE /api/v1/admin/model-configs/items/{id}", lh.deleteModel)
	mux.HandleFunc("PUT /api/v1/admin/model-configs/{kind}", lh.putModel)
	mux.HandleFunc("POST /api/v1/admin/model-configs/{kind}/connection-tests", lh.probeModel)
	h := withRequestID(mux)

	// 1. Create first chat profile (OpenAI) -> auto-activated.
	rec := jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat", "", map[string]any{
		"name": "DeepSeek V3", "protocol": "openai", "base_url": upstream.URL + "/v1", "model_name": "deepseek-chat", "api_key": "sk-ds-1234",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chat 1: %d %s", rec.Code, rec.Body.Bytes())
	}
	var c1 provider.Saved
	decode(t, rec.Body.Bytes(), &c1)
	if !c1.IsActive || c1.Protocol != "openai" || c1.APIKey != "****1234" || !c1.HasAPIKey {
		t.Fatalf("unexpected c1: %+v", c1)
	}

	// 2. Create second chat profile (Anthropic) -> saved inactive by default.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat", "", map[string]any{
		"name": "Claude Sonnet", "protocol": "anthropic", "base_url": upstream.URL, "model_name": "claude-3-7-sonnet", "api_key": "sk-ant-9876",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create chat 2: %d %s", rec.Code, rec.Body.Bytes())
	}
	var c2 provider.Saved
	decode(t, rec.Body.Bytes(), &c2)
	if c2.IsActive || c2.Protocol != "anthropic" || c2.APIKey != "****9876" {
		t.Fatalf("unexpected c2: %+v", c2)
	}

	// 3. Create keyless Ollama chat profile.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat", "", map[string]any{
		"name": "Local Ollama", "protocol": "ollama", "base_url": upstream.URL, "model_name": "qwen2.5:7b",
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create ollama: %d %s", rec.Code, rec.Body.Bytes())
	}
	var c3 provider.Saved
	decode(t, rec.Body.Bytes(), &c3)
	if c3.HasAPIKey || c3.APIKey != "" {
		t.Fatalf("expected keyless ollama, got %+v", c3)
	}

	// 4. Probe inactive Anthropic profile by config_id without re-sending API key.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat/connection-tests", "", map[string]any{
		"config_id": c2.ID, "protocol": "anthropic", "base_url": upstream.URL, "model_name": "claude-3-7-sonnet", "api_key": "",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("probe c2: %d %s", rec.Code, rec.Body.Bytes())
	}

	// 5. Probe Gemini & Ollama.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat/connection-tests", "", map[string]any{
		"protocol": "gemini", "base_url": upstream.URL, "model_name": "gemini-2.5-flash", "api_key": "gem-secret",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("probe gemini: %d %s", rec.Code, rec.Body.Bytes())
	}
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/chat/connection-tests", "", map[string]any{
		"protocol": "ollama", "base_url": upstream.URL, "model_name": "qwen2.5:7b", "api_key": "",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("probe ollama: %d %s", rec.Code, rec.Body.Bytes())
	}

	// 6. Activate Anthropic profile -> c1 becomes inactive, c2 active.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/items/"+c2.ID+"/activate", "", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("activate c2: %d %s", rec.Code, rec.Body.Bytes())
	}
	rec = jsonRequest(t, h, http.MethodGet, "/api/v1/admin/model-configs", "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body.Bytes())
	}
	var listed struct {
		Items []provider.Saved `json:"items"`
	}
	decode(t, rec.Body.Bytes(), &listed)
	var activeCount int
	for _, item := range listed.Items {
		if item.Kind == "chat" && item.IsActive {
			activeCount++
			if item.ID != c2.ID {
				t.Fatalf("expected active c2, got %+v", item)
			}
		}
	}
	if activeCount != 1 {
		t.Fatalf("expected 1 active chat config, got %d", activeCount)
	}

	// 7. Embedding activation triggers 409 REINDEX_CONFIRMATION_REQUIRED when vectors exist unless confirmed.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/embedding", "", map[string]any{
		"name": "BGE-M3", "protocol": "openai", "base_url": upstream.URL, "model_name": "bge-m3", "api_key": "sk-1", "dimension": 1024,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create emb 1: %d", rec.Code)
	}
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/embedding", "", map[string]any{
		"name": "Gemini Embed", "protocol": "gemini", "base_url": upstream.URL, "model_name": "text-embedding-004", "api_key": "gem-1", "dimension": 768,
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create emb 2: %d", rec.Code)
	}
	var emb2 provider.Saved
	decode(t, rec.Body.Bytes(), &emb2)
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/items/"+emb2.ID+"/activate", "", map[string]any{})
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on unconfirmed reindex activation, got %d %s", rec.Code, rec.Body.Bytes())
	}
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/items/"+emb2.ID+"/activate", "", map[string]any{"confirm_reindex": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 on confirmed reindex activation, got %d %s", rec.Code, rec.Body.Bytes())
	}

	// 8. Delete inactive profile.
	rec = jsonRequest(t, h, http.MethodDelete, "/api/v1/admin/model-configs/items/"+c3.ID, "", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("delete c3: %d", rec.Code)
	}

	// 9. Reject unsupported (kind, protocol) combination.
	rec = jsonRequest(t, h, http.MethodPost, "/api/v1/admin/model-configs/rerank", "", map[string]any{
		"name": "Bad Rerank", "protocol": "anthropic", "base_url": upstream.URL, "model_name": "claude", "api_key": "sk-1",
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for unsupported kind/protocol, got %d %s", rec.Code, rec.Body.Bytes())
	}

	// 10. Non-admin gets 403 on all profile routes.
	role = "user"
	for _, tc := range []struct{ method, path string }{
		{http.MethodPost, "/api/v1/admin/model-configs/chat"},
		{http.MethodPut, "/api/v1/admin/model-configs/items/" + c1.ID},
		{http.MethodPost, "/api/v1/admin/model-configs/items/" + c1.ID + "/activate"},
		{http.MethodDelete, "/api/v1/admin/model-configs/items/" + c1.ID},
	} {
		rec = jsonRequest(t, h, tc.method, tc.path, "", map[string]any{})
		if rec.Code != http.StatusForbidden {
			t.Fatalf("non-admin %s %s expected 403, got %d", tc.method, tc.path, rec.Code)
		}
	}

	mu.Lock()
	defer mu.Unlock()
	if len(seenPath) != 3 || seenPath[0] != "/v1/messages" || !strings.HasSuffix(seenPath[1], ":generateContent") || seenPath[2] != "/api/chat" {
		t.Fatalf("unexpected upstream paths: %v", seenPath)
	}
	if seenAuth[0] != "sk-ant-9876||" || seenAuth[1] != "|gem-secret|" || seenAuth[2] != "||" {
		t.Fatalf("unexpected upstream auth headers: %v", seenAuth)
	}
}

func TestPGModelConfigProfilesIfDatabaseConfigured(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	migrations := filepath.Join("..", "..", "migrations")
	if err := db.Migrate(ctx, dsn, migrations); err != nil {
		t.Fatal(err)
	}
	pool, err := db.Connect(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()

	store := provider.Store{Pool: pool, Key: []byte("0123456789abcdef0123456789abcdef")}
	key1 := "sk-pg-alpha-1111"
	s1, err := store.Create(ctx, "chat", provider.PutInput{
		Name: "OpenAI Alpha", Protocol: "openai", BaseURL: "https://api.example.com/v1", ModelName: "gpt-4o", APIKey: &key1,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Delete(ctx, s1.ID) }()

	key2 := "sk-pg-beta-2222"
	s2, err := store.Create(ctx, "chat", provider.PutInput{
		Name: "Claude Beta", Protocol: "anthropic", BaseURL: "https://api.anthropic.com", ModelName: "claude-3-7-sonnet", APIKey: &key2,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = store.Delete(ctx, s2.ID) }()

	if _, err := store.Activate(ctx, s2.ID, false); err != nil {
		t.Fatal(err)
	}
	active, err := store.Load(ctx, "chat")
	if err != nil {
		t.Fatal(err)
	}
	if active.ID != s2.ID || active.Protocol != "anthropic" || active.APIKey != key2 {
		t.Fatalf("unexpected active loaded remote: %+v", active)
	}
}
