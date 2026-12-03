package ingest

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/jobs"
	"yanzhi/server/internal/platform/cryptobox"
	"yanzhi/server/internal/platform/db"
	"yanzhi/server/internal/platform/docreader"
	"yanzhi/server/internal/platform/files"
	"yanzhi/server/internal/provider"
)

type stubDocParser struct {
	fn func(ctx context.Context, in docreader.ParseInput) (docreader.Result, error)
}

func (s stubDocParser) Parse(ctx context.Context, in docreader.ParseInput) (docreader.Result, error) {
	return s.fn(ctx, in)
}

func TestMultimodalIngestPG_ScannedPDF_Table_ImageTimeout_And_Audio(t *testing.T) {
	pool := openIngestPG(t)
	ctx := context.Background()
	store := files.Store{Root: t.TempDir()}

	var embedDim = 4
	embedSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Input []string `json:"input"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		type item struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		}
		items := make([]item, len(req.Input))
		for i := range req.Input {
			items[i] = item{Index: i, Embedding: []float32{0.5, 0.5, 0.5, 0.5}}
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{"data": items, "usage": map[string]int{"prompt_tokens": len(req.Input) * 2}})
	}))
	defer embedSrv.Close()

	var visionMode = "ok"
	var visionCalls atomic.Int32
	visionSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if visionMode == "fail" {
			w.WriteHeader(http.StatusGatewayTimeout)
			return
		}
		n := visionCalls.Add(1)
		content := strings.Repeat("A", 40)
		if n == 2 {
			content = "OCR-SENTENCE-42"
		}
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]string{"content": content}}},
			"usage":   map[string]int{"prompt_tokens": 12, "completion_tokens": 6},
		})
	}))
	defer visionSrv.Close()

	aesKey := make([]byte, 32)
	models := provider.Store{Pool: pool, Key: aesKey}
	if _, err := models.Put(ctx, "embedding", provider.PutInput{
		BaseURL: embedSrv.URL, ModelName: "embed-test", APIKey: strPtr("sk-embed"), Dimension: &embedDim, ConfirmReindex: true,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := models.Put(ctx, "vision", provider.PutInput{
		BaseURL: visionSrv.URL, ModelName: "vision-test", APIKey: strPtr("sk-vision"),
	}); err != nil {
		t.Fatal(err)
	}

	owner := uuid.NewString()
	kbID := uuid.NewString()
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM model_call_logs WHERE user_id = $1::uuid`, db.MustUUID(owner))
		_, _ = pool.Exec(bg, `DELETE FROM jobs WHERE owner_id = $1::uuid`, db.MustUUID(owner))
		_, _ = pool.Exec(bg, `DELETE FROM documents WHERE owner_id = $1::uuid`, db.MustUUID(owner))
		_, _ = pool.Exec(bg, `DELETE FROM knowledge_bases WHERE owner_id = $1::uuid`, db.MustUUID(owner))
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1::uuid`, db.MustUUID(owner))
	})

	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, name, password_hash, role, created_at) VALUES ($1::uuid, $2, 'mm', 'x', 'user', now())`,
		db.MustUUID(owner), owner+"@example.edu.cn"); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO knowledge_bases (id, owner_id, name, graph_enabled, created_at, updated_at) VALUES ($1::uuid, $2::uuid, 'mm-kb', true, now(), now())`,
		db.MustUUID(kbID), db.MustUUID(owner)); err != nil {
		t.Fatal(err)
	}

	insertDoc := func(sourceType, title, content string) (string, string) {
		docID := uuid.NewString()
		key := filepath.Join(owner, docID)
		if sourceType != "url" {
			if err := store.Put(key, []byte(content)); err != nil {
				t.Fatal(err)
			}
		} else {
			key = ""
		}
		var sourceURL any
		if sourceType == "url" {
			sourceURL = content
		}
		hasPhys := sourceType == "pdf"
		if _, err := pool.Exec(ctx, `
			INSERT INTO documents (id, owner_id, kb_id, source_type, title, storage_key, source_url, has_physical_pages, status, created_at, updated_at)
			VALUES ($1::uuid, $2::uuid, $3::uuid, $4, $5, NULLIF($6,''), $7, $8, 'pending', now(), now())`,
			db.MustUUID(docID), db.MustUUID(owner), db.MustUUID(kbID), sourceType, title, key, sourceURL, hasPhys); err != nil {
			t.Fatal(err)
		}
		jobID := db.NewID()
		if _, err := pool.Exec(ctx, `
			INSERT INTO jobs (id, kind, owner_id, target_id, request_id, priority, attempt, status, created_at)
			VALUES ($1::uuid, 'ingest', $2::uuid, $3::uuid, $4::uuid, 10, 1, 'pending', now())`,
			db.MustUUID(jobID), db.MustUUID(owner), db.MustUUID(docID), db.MustUUID(db.NewID())); err != nil {
			t.Fatal(err)
		}
		return docID, jobID
	}

	runner := Runner{
		Pool:   pool,
		Files:  store,
		Models: models,
		AI:     provider.Client{HTTP: &http.Client{Timeout: 2 * time.Second}},
		Chunk:  Config{Min: 10, Max: 40, Overlap: 0, ParentMin: 100, ParentMax: 200},
		Parser: stubDocParser{fn: func(_ context.Context, in docreader.ParseInput) (docreader.Result, error) {
			switch in.SourceType {
			case "pdf":
				return docreader.Result{
					PageCount:        2,
					HasPhysicalPages: true,
					Pages:            []Page{{PageNo: 1}, {PageNo: 2}},
					PageImages: []docreader.PageImage{
						{PageNo: 1, Data: []byte("\x89PNG\r\n\x1a\np1")},
						{PageNo: 2, Data: []byte("\x89PNG\r\n\x1a\np2")},
					},
					Skipped: []int{1, 2},
				}, nil
			case "csv":
				return docreader.Result{
					PageCount:        1,
					HasPhysicalPages: false,
					Pages: []Page{{
						PageNo: 1,
						Blocks: []Block{{Kind: "table", Text: "Name | Value\nTable-Cell-77 | 12"}},
					}},
					Tables: []docreader.TableSchema{{
						PageNo: 1,
						Name:   "metrics",
						Columns: []docreader.TableColumn{
							{Name: "Name", InferredType: "text"},
							{Name: "Value", InferredType: "number"},
						},
					}},
				}, nil
			case "markdown":
				return docreader.Result{
					PageCount:        1,
					HasPhysicalPages: false,
					Pages:            []Page{{PageNo: 1, Blocks: []Block{{Kind: "paragraph", Text: "Keep body text"}}}},
					Images:           []docreader.ExtractedImage{{PageNo: 1, Index: 0, MimeType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfig")}},
				}, nil
			case "audio":
				if strings.Contains(in.FileName, "fail") {
					return docreader.Result{ErrCode: "TRANSCRIBE_FAILED"}, nil
				}
				return docreader.Result{
					PageCount:        1,
					HasPhysicalPages: false,
					Pages:            []Page{{PageNo: 1, Blocks: []Block{{Kind: "transcript", Text: "AUDIO-LINE-3"}}}},
				}, nil
			default:
				return docreader.Result{}, nil
			}
		}},
		Timeout: 2 * time.Second,
	}

	// AC-23-01: scanned PDF OCR
	scannedID, scannedJob := insertDoc("pdf", "scanned.pdf", "%PDF-1.4")
	if err := runner.Run(ctx, jobs.Job{ID: scannedJob, OwnerID: owner, TargetID: scannedID, RequestID: db.NewID()}); err != nil {
		t.Fatalf("scanned pdf run: %v", err)
	}
	var status, graphStatus, chunkText string
	var pageStart int
	_ = pool.QueryRow(ctx, `SELECT status, graph_status FROM documents WHERE id = $1::uuid`, db.MustUUID(scannedID)).Scan(&status, &graphStatus)
	_ = pool.QueryRow(ctx, `SELECT text, page_start FROM chunks WHERE document_id = $1::uuid ORDER BY page_start DESC LIMIT 1`, db.MustUUID(scannedID)).Scan(&chunkText, &pageStart)
	if status != "ready" || graphStatus != "pending" || !strings.Contains(chunkText, "OCR-SENTENCE-42") || pageStart != 2 {
		t.Fatalf("unexpected scanned pdf result: status=%s graph=%s page=%d text=%q", status, graphStatus, pageStart, chunkText)
	}
	var visionLogs int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM model_call_logs WHERE user_id = $1::uuid AND kind = 'vision' AND status = 'ok'`, db.MustUUID(owner)).Scan(&visionLogs)
	if visionLogs != 2 {
		t.Fatalf("expected 2 vision call logs, got %d", visionLogs)
	}

	// AC-23-02: CSV table + document_tables row linked to table chunk
	csvID, csvJob := insertDoc("csv", "metrics.csv", "Name,Value\nTable-Cell-77,12\n")
	if err := runner.Run(ctx, jobs.Job{ID: csvJob, OwnerID: owner, TargetID: csvID, RequestID: db.NewID()}); err != nil {
		t.Fatalf("csv run: %v", err)
	}
	var tblName, tblChunkKind string
	err := pool.QueryRow(ctx, `
		SELECT dt.name, c.kind
		FROM document_tables dt
		JOIN chunks c ON c.id = dt.chunk_id
		WHERE dt.document_id = $1::uuid`, db.MustUUID(csvID)).Scan(&tblName, &tblChunkKind)
	if err != nil || tblName != "metrics" || tblChunkKind != "table" {
		t.Fatalf("expected document_tables row linked to table chunk: name=%q kind=%q err=%v", tblName, tblChunkKind, err)
	}

	// AC-23-03: embedded image timeout -> document still ready, text chunk exists, zero figure chunk
	visionMode = "fail"
	mdID, mdJob := insertDoc("markdown", "mixed.md", "Keep body text")
	if err := runner.Run(ctx, jobs.Job{ID: mdJob, OwnerID: owner, TargetID: mdID, RequestID: db.NewID()}); err != nil {
		t.Fatalf("markdown timeout degradation run: %v", err)
	}
	var mdStatus string
	var figureCount, textCount int
	_ = pool.QueryRow(ctx, `SELECT status FROM documents WHERE id = $1::uuid`, db.MustUUID(mdID)).Scan(&mdStatus)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE document_id = $1::uuid AND kind = 'figure'`, db.MustUUID(mdID)).Scan(&figureCount)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE document_id = $1::uuid`, db.MustUUID(mdID)).Scan(&textCount)
	if mdStatus != "ready" || figureCount != 0 || textCount == 0 {
		t.Fatalf("expected graceful degradation: status=%s figures=%d texts=%d", mdStatus, figureCount, textCount)
	}

	// AC-23-04: audio success + failed audio isolated
	audOK, audOKJob := insertDoc("audio", "ok.wav", "RIFF")
	if err := runner.Run(ctx, jobs.Job{ID: audOKJob, OwnerID: owner, TargetID: audOK, RequestID: db.NewID()}); err != nil {
		t.Fatalf("audio ok run: %v", err)
	}
	var audFailStatus string
	var audFailReason *string
	audBad, audBadJob := insertDoc("audio", "fail.wav", "RIFF")
	if err := runner.Run(ctx, jobs.Job{ID: audBadJob, OwnerID: owner, TargetID: audBad, RequestID: db.NewID()}); err == nil {
		t.Fatal("expected failed audio to return error")
	}
	_ = pool.QueryRow(ctx, `SELECT status, failure_reason FROM documents WHERE id = $1::uuid`, db.MustUUID(audBad)).Scan(&audFailStatus, &audFailReason)
	if audFailStatus != "failed" || audFailReason == nil || !strings.Contains(*audFailReason, apperr.MsgTranscribeFailed) {
		t.Fatalf("unexpected failed audio status=%s reason=%v", audFailStatus, audFailReason)
	}
	var okStatus string
	_ = pool.QueryRow(ctx, `SELECT status FROM documents WHERE id = $1::uuid`, db.MustUUID(audOK)).Scan(&okStatus)
	if okStatus != "ready" {
		t.Fatalf("expected ok audio to stay ready, got %s", okStatus)
	}

	// AC-22-02: failing URL ingest writes failure_reason containing MsgWebFetchFailed & 0 chunks
	urlID, urlJob := insertDoc("url", "bad-web", "http://127.0.0.1/blocked")
	if err := runner.Run(ctx, jobs.Job{ID: urlJob, OwnerID: owner, TargetID: urlID, RequestID: db.NewID()}); err == nil {
		t.Fatal("expected blocked url fetch to fail")
	}
	var urlReason *string
	var urlChunks int
	_ = pool.QueryRow(ctx, `SELECT failure_reason FROM documents WHERE id = $1::uuid`, db.MustUUID(urlID)).Scan(&urlReason)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM chunks WHERE document_id = $1::uuid`, db.MustUUID(urlID)).Scan(&urlChunks)
	if urlReason == nil || !strings.Contains(*urlReason, apperr.MsgWebFetchFailed) || urlChunks != 0 {
		t.Fatalf("expected web fetch failure with 0 chunks, reason=%v chunks=%d", urlReason, urlChunks)
	}
	_ = cryptobox.SHA256Hex([]byte("ok"))
}

func strPtr(s string) *string { return &s }
