// Command p1lab runs a zero-database Course AI TA server wired to the real
// multi-protocol provider.Client adapters (OpenAI/Anthropic/Gemini/Ollama)
// for Software Architecture P1 hot-swap and fault-isolation experiments.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/apikey"
	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/chunks"
	"yanzhi/server/internal/citation"
	"yanzhi/server/internal/faq"
	"yanzhi/server/internal/graph"
	"yanzhi/server/internal/httpapi"
	"yanzhi/server/internal/ingest"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/notes"
	"yanzhi/server/internal/observe"
	"yanzhi/server/internal/platform/applog"
	"yanzhi/server/internal/platform/docreader"
	"yanzhi/server/internal/platform/files"
	"yanzhi/server/internal/preference"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/qa"
	"yanzhi/server/internal/reading"
	"yanzhi/server/internal/research"
	"yanzhi/server/internal/retrieval"
	"yanzhi/server/internal/syncsource"
	"yanzhi/server/internal/wiki"
)

func parseRetryDelays(raw string) []time.Duration {
	if strings.TrimSpace(raw) == "" {
		return []time.Duration{1 * time.Second, 2 * time.Second}
	}
	var out []time.Duration
	for _, part := range strings.Split(raw, ",") {
		ms, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && ms >= 0 {
			out = append(out, time.Duration(ms)*time.Millisecond)
		}
	}
	return out
}

func envDurationMS(key string, fallback int) time.Duration {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return time.Duration(fallback) * time.Millisecond
	}
	if ms, err := strconv.Atoi(raw); err == nil && ms > 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return time.Duration(fallback) * time.Millisecond
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeAppErr(w http.ResponseWriter, err error) {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		status := http.StatusUnprocessableEntity
		switch ae.Code {
		case "UNAUTHENTICATED":
			status = http.StatusUnauthorized
		case "FORBIDDEN":
			status = http.StatusForbidden
		case "NOT_FOUND":
			status = http.StatusNotFound
		case "MODEL_UNAVAILABLE":
			status = http.StatusBadGateway
		case "MODEL_NOT_CONFIGURED":
			status = http.StatusServiceUnavailable
		}
		writeJSON(w, status, map[string]any{
			"code":       ae.Code,
			"message":    ae.Message,
			"request_id": "",
			"details":    ae.Details,
		})
		return
	}
	writeJSON(w, http.StatusInternalServerError, map[string]any{
		"code":    "INTERNAL",
		"message": "服务暂时不可用",
		"details": map[string]any{},
	})
}

func requireUser(acc *account.Service, r *http.Request) (account.Caller, error) {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return account.Caller{}, apperr.New("UNAUTHENTICATED", "未登录或登录已过期")
	}
	tok := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	u, err := acc.Authenticate(tok)
	if err != nil {
		return account.Caller{}, apperr.New("UNAUTHENTICATED", "未登录或登录已过期")
	}
	return u, nil
}

func sanitizeChatModel(s provider.Saved) map[string]any {
	return map[string]any{
		"id":         s.ID,
		"name":       s.Name,
		"protocol":   s.Protocol,
		"model_name": s.ModelName,
		"is_active":  s.IsActive,
	}
}

func requireAdmin(acc *account.Service, r *http.Request) error {
	auth := r.Header.Get("Authorization")
	const prefix = "Bearer "
	if !strings.HasPrefix(auth, prefix) {
		return apperr.New("UNAUTHENTICATED", "未登录或登录已过期")
	}
	tok := strings.TrimSpace(strings.TrimPrefix(auth, prefix))
	u, err := acc.Authenticate(tok)
	if err != nil {
		return apperr.New("UNAUTHENTICATED", "未登录或登录已过期")
	}
	if u.User.Role != "admin" {
		return apperr.ErrForbidden
	}
	return nil
}

type modelWriteBody struct {
	Name           string  `json:"name"`
	Protocol       string  `json:"protocol"`
	BaseURL        string  `json:"base_url"`
	ModelName      string  `json:"model_name"`
	APIKey         *string `json:"api_key"`
	Dimension      *int    `json:"dimension"`
	IsActive       *bool   `json:"is_active"`
	ConfirmReindex bool    `json:"confirm_reindex"`
}

func (b modelWriteBody) toInput() provider.PutInput {
	return provider.PutInput{
		Name:           b.Name,
		Protocol:       b.Protocol,
		BaseURL:        b.BaseURL,
		ModelName:      b.ModelName,
		APIKey:         b.APIKey,
		Dimension:      b.Dimension,
		IsActive:       b.IsActive,
		ConfirmReindex: b.ConfirmReindex,
	}
}

func main() {
	addr := os.Getenv("HTTP_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8080"
	}
	secret := os.Getenv("JWT_SECRET")
	if len(secret) < 32 {
		secret = "p1-lab-default-jwt-secret-must-exceed-32-bytes"
	}
	cost := bcrypt.MinCost
	if raw := os.Getenv("BCRYPT_COST"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= bcrypt.MinCost && n <= bcrypt.MaxCost {
			cost = n
		}
	}
	timeout := envDurationMS("P1_MODEL_TIMEOUT_MS", 15000)
	retries := parseRetryDelays(os.Getenv("P1_RETRY_DELAYS_MS"))
	adminEmail := os.Getenv("P1_ADMIN_EMAIL")
	if adminEmail == "" {
		adminEmail = "admin@course.edu.cn"
	}
	adminPass := os.Getenv("P1_ADMIN_PASS")
	if adminPass == "" {
		adminPass = "AdminPass123"
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, nil, []byte(secret), cost)
	if _, err := accSvc.CreateAdmin(adminEmail, "课程助教管理员", adminPass); err != nil {
		log.Fatalf("seed admin: %v", err)
	}

	var blobStore knowledge.BlobStore
	if filesRoot := strings.TrimSpace(os.Getenv("FILES_ROOT")); filesRoot != "" {
		blobStore = files.Store{Root: filesRoot}
	} else {
		blobStore = knowledge.NewMemoryBlobStore()
	}
	kbStore := knowledge.NewMemoryStore(accStore, blobStore, nil)

	logger := applog.New(os.Stdout)
	aiClient := provider.Client{
		HTTP: &http.Client{
			Transport: &http.Transport{
				ResponseHeaderTimeout: timeout,
			},
		},
	}
	gw := NewDynamicGateway(aiClient, retries, logger)

	memCorpus := retrieval.NewMemoryCorpus(qa.MemoryChunkSource(kbStore))
	ret := retrieval.NewEngine(
		memCorpus,
		gw,
		retrieval.DefaultSearchConfig(),
		retrieval.WithQuestionRecaller(memCorpus),
	)
	graphMem := graph.NewMemoryStore()
	graphBrowse := NewMemoryGraphBrowse(kbStore, graphMem)
	faqSvc := faq.NewService(faq.NewMemoryStore(kbStore), gw)
	prefSvc := preference.NewService(preference.NewMemoryStore())
	qaStore := qa.NewMemoryStore(qa.WithAliveCheck(qa.MemoryAliveChecker(kbStore)))
	qaSvc := qa.NewService(
		ctx,
		qaStore,
		kbStore,
		gw,
		ret,
		graphMem,
		qa.WithFAQMatcher(faqSvc),
		qa.WithPreferences(prefSvc),
		qa.WithPreferenceObserver(prefSvc),
	)
	readingMem := reading.NewMemoryStore(kbStore)
	readingSvc := reading.NewService(readingMem, gw)
	chunkSvc := chunks.NewService(chunks.NewMemoryStore(kbStore, graphMem, readingMem), gw)
	noteSvc := notes.NewService(notes.NewMemoryStore(kbStore), gw)
	citationSvc := citation.NewService(citation.NewMemoryStore(kbStore))
	obsMem := observe.NewMemoryStore(kbStore, gw)
	obsSvc := observe.NewService(obsMem)
	wikiSvc := wiki.NewService(wiki.NewMemoryStore(kbStore), gw)
	researchSvc := research.NewService(
		ctx,
		research.NewMemoryStore(),
		kbStore,
		gw,
		ret,
		research.WithDocTool(research.MemoryDocTool{KB: kbStore}),
		research.WithGraphTool(graphBrowse),
		research.WithWikiTool(wikiSvc),
	)
	apikeySvc := apikey.NewService(apikey.NewMemoryStore(), kbStore, ret)
	syncSvc := syncsource.NewService(syncsource.NewMemoryStore(), kbStore)

	base := httpapi.NewHandler(
		accSvc,
		httpapi.WithKnowledge(kbStore),
		httpapi.WithQA(qaSvc),
		httpapi.WithReading(readingSvc),
		httpapi.WithChunks(chunkSvc),
		httpapi.WithNotes(noteSvc),
		httpapi.WithFAQ(faqSvc),
		httpapi.WithCitations(citationSvc),
		httpapi.WithObserve(obsSvc),
		httpapi.WithWiki(wikiSvc),
		httpapi.WithGraph(graphBrowse),
		httpapi.WithGraphRetry(graphBrowse),
		httpapi.WithResearch(researchSvc),
		httpapi.WithAPIKeys(apikeySvc),
		httpapi.WithSyncSources(syncSvc),
		httpapi.WithPreferences(prefSvc),
		httpapi.WithLogger(logger),
		httpapi.WithRequestLogSink(obsMem),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/admin/model-configs", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": gw.List()})
	})
	mux.HandleFunc("POST /api/v1/admin/model-configs/{kind}", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		var body modelWriteBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "请求体不是合法的 JSON"))
			return
		}
		saved, err := gw.Create(r.PathValue("kind"), body.toInput())
		if err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, saved)
	})
	mux.HandleFunc("PUT /api/v1/admin/model-configs/items/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		var body modelWriteBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "请求体不是合法的 JSON"))
			return
		}
		saved, err := gw.Update(r.PathValue("id"), body.toInput())
		if err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})
	mux.HandleFunc("POST /api/v1/admin/model-configs/items/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		saved, err := gw.Activate(r.PathValue("id"))
		if err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})
	mux.HandleFunc("DELETE /api/v1/admin/model-configs/items/{id}", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		if err := gw.Delete(r.PathValue("id")); err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	mux.HandleFunc("PUT /api/v1/admin/model-configs/{kind}", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		var body modelWriteBody
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "请求体不是合法的 JSON"))
			return
		}
		saved, err := gw.Put(r.PathValue("kind"), body.toInput())
		if err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})
	mux.HandleFunc("POST /api/v1/admin/model-configs/{kind}/connection-tests", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		var req struct {
			ConfigID  string `json:"config_id"`
			Protocol  string `json:"protocol"`
			BaseURL   string `json:"base_url"`
			ModelName string `json:"model_name"`
			APIKey    string `json:"api_key"`
			Dimension int    `json:"dimension"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "请求体不是合法的 JSON"))
			return
		}
		remote, err := gw.ResolveKey(r.PathValue("kind"), req.Protocol, req.ConfigID, req.BaseURL, req.ModelName, &req.APIKey, &req.Dimension)
		if err != nil {
			writeAppErr(w, err)
			return
		}
		probe := gw.Probe(r.Context(), remote)
		writeJSON(w, http.StatusOK, map[string]any{
			"result":     probe.Result,
			"message":    probe.Message,
			"elapsed_ms": probe.ElapsedMS,
		})
	})
	mux.HandleFunc("GET /api/v1/p1/metrics", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": gw.Records()})
	})
	mux.HandleFunc("DELETE /api/v1/p1/metrics", func(w http.ResponseWriter, r *http.Request) {
		if err := requireAdmin(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		gw.ClearRecords()
		writeJSON(w, http.StatusOK, map[string]any{})
	})
	mux.HandleFunc("GET /api/v1/qa/models", func(w http.ResponseWriter, r *http.Request) {
		if _, err := requireUser(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		all := gw.List()
		chat := make([]provider.Saved, 0, len(all))
		for _, item := range all {
			if item.Kind == "chat" {
				chat = append(chat, item)
			}
		}
		sort.Slice(chat, func(i, j int) bool {
			return chat[i].ID < chat[j].ID
		})
		out := make([]map[string]any, 0, len(chat))
		for _, item := range chat {
			out = append(out, sanitizeChatModel(item))
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": out})
	})
	mux.HandleFunc("POST /api/v1/qa/models/{id}/activate", func(w http.ResponseWriter, r *http.Request) {
		if _, err := requireUser(accSvc, r); err != nil {
			writeAppErr(w, err)
			return
		}
		targetID := r.PathValue("id")
		foundChat := false
		for _, item := range gw.List() {
			if item.ID == targetID && item.Kind == "chat" {
				foundChat = true
				break
			}
		}
		if !foundChat {
			writeAppErr(w, apperr.ErrNotFound)
			return
		}
		saved, err := gw.Activate(targetID)
		if err != nil {
			writeAppErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, sanitizeChatModel(saved))
	})
	mux.HandleFunc("POST /api/v1/p1/documents/{id}/seed-pages", func(w http.ResponseWriter, r *http.Request) {
		auth := r.Header.Get("Authorization")
		const prefix = "Bearer "
		if !strings.HasPrefix(auth, prefix) {
			writeAppErr(w, apperr.New("UNAUTHENTICATED", "未登录或登录已过期"))
			return
		}
		caller, err := accSvc.Authenticate(strings.TrimSpace(strings.TrimPrefix(auth, prefix)))
		if err != nil {
			writeAppErr(w, apperr.New("UNAUTHENTICATED", "未登录或登录已过期"))
			return
		}
		docID := r.PathValue("id")
		doc, err := kbStore.GetDoc(r.Context(), caller.User.ID, docID)
		if err != nil {
			writeAppErr(w, err)
			return
		}
		var req struct {
			Pages []struct {
				PageNo int    `json:"page_no"`
				Text   string `json:"text"`
			} `json:"pages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil || len(req.Pages) == 0 {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "请提供非空的解析页列表"))
			return
		}
		drPages := make([]docreader.Page, 0, len(req.Pages))
		for idx, p := range req.Pages {
			pno := p.PageNo
			if pno <= 0 {
				pno = idx + 1
			}
			txt := strings.TrimSpace(p.Text)
			if txt == "" {
				continue
			}
			drPages = append(drPages, docreader.Page{
				PageNo: pno,
				Blocks: []docreader.Block{{Kind: "paragraph", Text: txt}},
			})
		}
		packedChunks, packedParents := ingest.Pack(drPages, ingest.DefaultConfig())
		if len(packedChunks) == 0 {
			writeAppErr(w, apperr.New("VALIDATION_ERROR", "未从解析页切分出有效文本块"))
			return
		}
		memParents := make([]knowledge.MemoryParentChunk, len(packedParents))
		parentIDs := make([]string, len(packedParents))
		for i, p := range packedParents {
			parentIDs[i] = uuid.NewString()
			memParents[i] = knowledge.MemoryParentChunk{
				ID:        parentIDs[i],
				PageStart: p.PageStart,
				Text:      p.Text,
			}
		}
		memChunks := make([]knowledge.MemoryChunkInput, len(packedChunks))
		texts := make([]string, len(packedChunks))
		for i, c := range packedChunks {
			pid := parentIDs[0]
			if c.ParentIndex >= 0 && c.ParentIndex < len(parentIDs) {
				pid = parentIDs[c.ParentIndex]
			}
			memChunks[i] = knowledge.MemoryChunkInput{
				ID:             uuid.NewString(),
				ParentID:       pid,
				Kind:           c.Kind,
				PageStart:      c.PageStart,
				ParagraphIndex: c.ParagraphIndex,
				Text:           c.Text,
				VersionNo:      1,
			}
			texts[i] = c.Text
		}
		// Compute embeddings in batches when an embedding model is active (graceful lexical fallback otherwise).
		const batchSize = 32
		for start := 0; start < len(texts); start += batchSize {
			end := min(len(texts), start+batchSize)
			vecs, embErr := gw.Embed(r.Context(), provider.CallMeta{
				RequestID: "seed-" + docID,
				UserID:    caller.User.ID,
			}, texts[start:end])
			if embErr == nil && len(vecs) == end-start {
				for j, v := range vecs {
					memChunks[start+j].Embedding = v
				}
			}
		}
		gen, _ := gw.ActiveGeneration(r.Context())
		if gen <= 0 {
			gen = 1
		}
		if err := kbStore.SeedChunks(caller.User.ID, docID, gen, memParents, memChunks); err != nil {
			writeAppErr(w, err)
			return
		}
		if err := kbStore.SetDocStatus(caller.User.ID, docID, "ready"); err != nil {
			writeAppErr(w, err)
			return
		}
		entCnt, edgeCnt := graphBrowse.IndexDocument(caller.User.ID, doc.KBID, docID, doc.Title, memChunks)
		writeJSON(w, http.StatusOK, map[string]any{
			"document_id":  docID,
			"chunk_count":  len(memChunks),
			"parent_count": len(memParents),
			"graph_nodes":  entCnt,
			"graph_edges":  edgeCnt,
		})
	})
	mux.Handle("/", base)

	srv := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	listener, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("listen: %v", err)
	}
	log.Printf("p1lab API listening on %s (timeout=%s, retries=%v, admin=%s)", listener.Addr(), timeout, retries, adminEmail)

	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	case <-ctx.Done():
		shutCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutCtx)
	}
}
