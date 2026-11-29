package httpapi

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"yanzhi/server/internal/account"
	"yanzhi/server/internal/citation"
	"yanzhi/server/internal/knowledge"
	"yanzhi/server/internal/platform/clock"
)

func intPtr(v int) *int { return &v }

func TestHTTPCitationExportsExtraMetaAndPermissions(t *testing.T) {
	accStore := account.NewMemoryStore()
	accSvc := account.NewService(accStore, clock.System{}, []byte("citation-http-test-secret-bytes-12345"), bcrypt.MinCost)
	kbStore := knowledge.NewMemoryStore(accStore, knowledge.NewMemoryBlobStore(), nil)
	citationSvc := citation.NewService(citation.NewMemoryStore(kbStore))

	h := NewHandler(accSvc,
		WithKnowledge(kbStore),
		WithCitations(citationSvc),
	)

	now := time.Now().UTC()
	ownerAcc, err := accSvc.Register("cit-owner@example.edu.cn", "Owner", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(ownerAcc.ID, &now)
	tokenOwner := loginSessionToken(t, h, "cit-owner@example.edu.cn", "Abc12345")

	otherAcc, err := accSvc.Register("cit-other@example.edu.cn", "Other", "Abc12345")
	if err != nil {
		t.Fatal(err)
	}
	_ = accStore.SetEmailVerified(otherAcc.ID, &now)
	tokenOther := loginSessionToken(t, h, "cit-other@example.edu.cn", "Abc12345")
	if _, err := accSvc.CreateAdmin("cit-admin@example.com", "Admin", "Abc12345"); err != nil {
		t.Fatal(err)
	}
	tokenAdmin := loginSessionToken(t, h, "cit-admin@example.com", "Abc12345")

	kbRec, err := kbStore.CreateKB(context.Background(), ownerAcc.ID, "CitKB")
	if err != nil {
		t.Fatal(err)
	}

	pdf1 := []byte("%PDF-1.4\n% 1\n1 0 obj<< /Type /Page >>endobj\ntrailer<<>>\n%%EOF")
	pdf2 := []byte("%PDF-1.4\n% 2\n1 0 obj<< /Type /Page >>endobj\ntrailer<<>>\n%%EOF")

	up1, err := kbStore.Upload(context.Background(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "full.pdf",
		Title:    "SparseLoRA Long Context",
		Authors:  []string{"Zhang, San"},
		Year:     intPtr(2025),
		Venue:    "Journal of AI",
	}, pdf1)
	if err != nil {
		t.Fatal(err)
	}
	up2, err := kbStore.Upload(context.Background(), ownerAcc.ID, kbRec.ID, knowledge.UploadMeta{
		FileName: "incomplete.pdf",
		Title:    "论文 Y",
		Authors:  []string{"李四"},
		Venue:    "软件学报",
	}, pdf2)
	if err != nil {
		t.Fatal(err)
	}

	// Patch document with extra_meta + volume/issue/pages/doi
	st, _, body := do(t, h, http.MethodPatch, "/api/v1/documents/"+up1.Doc.ID, tokenOwner, map[string]any{
		"volume": "12",
		"issue":  "4",
		"pages":  "20-35",
		"doi":    "10.1000/jai.2025",
		"extra_meta": map[string]string{
			"entry_type": "journal",
		},
	})
	if st != http.StatusOK || !strings.Contains(string(body), `"entry_type":"journal"`) {
		t.Fatalf("PATCH doc extra_meta failed: status=%d body=%s", st, body)
	}

	// Invalid extra_meta field rejected cleanly with 422
	st, _, body = do(t, h, http.MethodPatch, "/api/v1/documents/"+up1.Doc.ID, tokenOwner, map[string]any{
		"extra_meta": map[string]string{"entry_type": "unknown"},
	})
	mustError(t, st, body, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "文献类型不正确")

	// Export mixed complete + incomplete docs as BibTeX
	st, _, body = do(t, h, http.MethodPost, "/api/v1/citations/exports", tokenOwner, map[string]any{
		"document_ids": []string{up1.Doc.ID, up2.Doc.ID},
		"style":        "bibtex",
	})
	if st != http.StatusOK {
		t.Fatalf("POST citations/exports bibtex status=%d body=%s", st, body)
	}
	var res citation.ExportResult
	decode(t, body, &res)
	if res.FileName != "citations.bib" || len(res.Missing) != 1 || res.Missing[0].Title != "论文 Y" {
		t.Fatalf("unexpected export result: %+v", res)
	}
	if !strings.Contains(res.Content, "@article{zhang2025sparselora,") || strings.Contains(res.Content, "论文 Y") {
		t.Fatalf("unexpected BibTeX content:\n%s", res.Content)
	}

	// Default GB/T 7714 version is 2025, allows 2015
	st, _, body = do(t, h, http.MethodPost, "/api/v1/citations/exports", tokenOwner, map[string]any{
		"document_ids": []string{up1.Doc.ID},
		"style":        "gbt7714",
	})
	if st != http.StatusOK || !strings.Contains(string(body), "https://doi.org/10.1000/jai.2025.") {
		t.Fatalf("expected 2025 DOI URL default, got status=%d body=%s", st, body)
	}

	st, _, body = do(t, h, http.MethodPost, "/api/v1/citations/exports", tokenOwner, map[string]any{
		"document_ids": []string{up1.Doc.ID},
		"style":        "gbt7714",
		"gbt_version":  "2015",
	})
	if st != http.StatusOK || !strings.Contains(string(body), "DOI:10.1000/jai.2025.") {
		t.Fatalf("expected 2015 DOI prefix, got status=%d body=%s", st, body)
	}

	// Non-owner and admin get 404
	for _, tok := range []string{tokenOther, tokenAdmin} {
		st, _, body = do(t, h, http.MethodPost, "/api/v1/citations/exports", tok, map[string]any{
			"document_ids": []string{up1.Doc.ID},
			"style":        "bibtex",
		})
		mustError(t, st, body, http.StatusNotFound, "NOT_FOUND", "资源不存在")
	}
}
