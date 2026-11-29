package citation_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/citation"
	"yanzhi/server/internal/knowledge"
)

type stubStore struct {
	records map[string]citation.Record
	owner   string
}

func (s *stubStore) LoadRecords(_ context.Context, owner string, docIDs []string) ([]citation.Record, error) {
	if owner != s.owner {
		return nil, apperr.ErrNotFound
	}
	out := make([]citation.Record, 0, len(docIDs))
	for _, id := range docIDs {
		rec, ok := s.records[id]
		if !ok {
			return nil, apperr.ErrNotFound
		}
		out = append(out, rec)
	}
	return out, nil
}

func intPtr(v int) *int { return &v }

func TestAC2001_JournalBibTeX(t *testing.T) {
	owner := uuid.NewString()
	docID := uuid.NewString()
	svc := citation.NewService(&stubStore{
		owner: owner,
		records: map[string]citation.Record{
			docID: {
				DocumentID: docID,
				Title:      "A Sparse Attention Architecture",
				Authors:    []string{"Ashish Vaswani", "Noam Shazeer"},
				Year:       intPtr(2024),
				Venue:      "Journal of Machine Learning Research",
				Volume:     "25",
				Issue:      "3",
				Pages:      "101-128",
				DOI:        "10.5555/jmlr.2024.001",
			},
		},
	})

	res, err := svc.Export(context.Background(), citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: []string{docID},
		Style:       "bibtex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 0 || res.FileName != "citations.bib" {
		t.Fatalf("unexpected metadata: missing=%+v file=%q", res.Missing, res.FileName)
	}
	want := strings.Join([]string{
		"@article{vaswani2024sparse,",
		"  author = {Ashish Vaswani and Noam Shazeer},",
		"  title = {A Sparse Attention Architecture},",
		"  journal = {Journal of Machine Learning Research},",
		"  year = {2024},",
		"  volume = {25},",
		"  number = {3},",
		"  pages = {101-128},",
		"  doi = {10.5555/jmlr.2024.001}",
		"}",
	}, "\n")
	if res.Content != want {
		t.Fatalf("BibTeX mismatch:\ngot:\n%s\nwant:\n%s", res.Content, want)
	}
}

func TestAC2002_GBT7714FiveTypesAndVersionSwitch(t *testing.T) {
	owner := uuid.NewString()
	records := []citation.Record{
		{
			DocumentID: "doc-journal",
			Title:      "深度检索综述",
			Authors:    []string{"张三", "李四"},
			Year:       intPtr(2024),
			Venue:      "计算机学报",
			Volume:     "47",
			Issue:      "2",
			Pages:      "10-25",
			DOI:        "10.11897/sp.j.2024.001",
			ExtraMeta:  map[string]string{"entry_type": "journal"},
		},
		{
			DocumentID: "doc-conf",
			Title:      "Retrieval-Augmented Generation at Scale",
			Authors:    []string{"Alice Smith", "Bob Jones", "Carol Lee", "Dan Wu"},
			Year:       intPtr(2023),
			Venue:      "Proceedings of ACL 2023",
			Pages:      "45-58",
			ExtraMeta:  map[string]string{"entry_type": "conference", "city": "Toronto", "publisher": "ACL"},
		},
		{
			DocumentID: "doc-thesis",
			Title:      "面向科研文献的知识图谱构建研究",
			Authors:    []string{"王五"},
			Year:       intPtr(2025),
			ExtraMeta:  map[string]string{"entry_type": "thesis", "city": "北京", "institution": "清华大学", "degree": "doctor"},
		},
		{
			DocumentID: "doc-book",
			Title:      "Information Retrieval Systems",
			Authors:    []string{"Christopher Manning"},
			Year:       intPtr(2022),
			Pages:      "120-150",
			ExtraMeta:  map[string]string{"entry_type": "book", "city": "Cambridge", "publisher": "MIT Press", "edition": "2nd ed"},
		},
		{
			DocumentID: "doc-preprint",
			Title:      "SparseLoRA for Long Context",
			Authors:    []string{"Wei Chen"},
			Year:       intPtr(2026),
			ExtraMeta:  map[string]string{"entry_type": "preprint", "arxiv_id": "2601.01234"},
		},
	}

	store := &stubStore{owner: owner, records: map[string]citation.Record{}}
	ids := make([]string, len(records))
	for i, r := range records {
		store.records[r.DocumentID] = r
		ids[i] = r.DocumentID
	}
	svc := citation.NewService(store)

	res2025, err := svc.Export(context.Background(), citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: ids,
		Style:       "gbt7714",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res2025.FileName != "citations.txt" || len(res2025.Missing) != 0 {
		t.Fatalf("unexpected gbt2025 result: file=%q missing=%+v", res2025.FileName, res2025.Missing)
	}
	want2025 := strings.Join([]string{
		"张三, 李四. 深度检索综述[J]. 计算机学报, 2024, 47(2): 10-25. https://doi.org/10.11897/sp.j.2024.001.",
		"Alice Smith, Bob Jones, Carol Lee, et al. Retrieval-Augmented Generation at Scale[C]//Proceedings of ACL 2023. Toronto: ACL, 2023: 45-58.",
		"王五. 面向科研文献的知识图谱构建研究[D]. 北京: 清华大学, 2025.",
		"Christopher Manning. Information Retrieval Systems[M]. 2nd ed. Cambridge: MIT Press, 2022: 120-150.",
		"Wei Chen. SparseLoRA for Long Context[EB/OL]. (2026). https://arxiv.org/abs/2601.01234.",
	}, "\n\n")
	if res2025.Content != want2025 {
		t.Fatalf("GB/T 7714-2025 mismatch:\ngot:\n%s\nwant:\n%s", res2025.Content, want2025)
	}

	// Switch template explicitly to 2015
	res2015, err := svc.Export(context.Background(), citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: []string{"doc-journal"},
		Style:       "gbt7714",
		GBTVersion:  "2015",
	})
	if err != nil {
		t.Fatal(err)
	}
	want2015 := "张三, 李四. 深度检索综述[J]. 计算机学报, 2024, 47(2): 10-25. DOI:10.11897/sp.j.2024.001."
	if res2015.Content != want2015 {
		t.Fatalf("GB/T 7714-2015 mismatch:\ngot:  %s\nwant: %s", res2015.Content, want2015)
	}
}

func TestAC2003_MissingFieldsAndPartialExport(t *testing.T) {
	owner := uuid.NewString()
	store := &stubStore{
		owner: owner,
		records: map[string]citation.Record{
			"ok": {
				DocumentID: "ok",
				Title:      "Complete Paper",
				Authors:    []string{"Jane Doe"},
				Year:       intPtr(2024),
				Venue:      "NeurIPS",
			},
			"no-year": {
				DocumentID: "no-year",
				Title:      "论文 Y",
				Authors:    []string{"王二"},
				Year:       nil,
				Venue:      "软件学报",
			},
		},
	}
	svc := citation.NewService(store)

	res, err := svc.Export(context.Background(), citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: []string{"ok", "no-year"},
		Style:       "bibtex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 1 || res.Missing[0].DocumentID != "no-year" || res.Missing[0].Title != "论文 Y" {
		t.Fatalf("unexpected missing slice: %+v", res.Missing)
	}
	if len(res.Missing[0].Fields) != 1 || res.Missing[0].Fields[0] != "年份" {
		t.Fatalf("expected 缺少年份, got %+v", res.Missing[0].Fields)
	}
	if !strings.Contains(res.Content, "@article{doe2024complete,") || strings.Contains(res.Content, "论文 Y") {
		t.Fatalf("incomplete paper leaked or complete paper omitted:\n%s", res.Content)
	}
}

func TestAC2004_BatchTenEntriesUniqueCiteKeysAndPermissions(t *testing.T) {
	ctx := context.Background()
	kbStore := knowledge.NewMemoryStore(nil, nil, nil)
	owner := uuid.NewString()
	other := uuid.NewString()
	kbRec, err := kbStore.CreateKB(ctx, owner, "BatchKB")
	if err != nil {
		t.Fatal(err)
	}

	var docIDs []string
	for i := 0; i < 10; i++ {
		// Deliberately give first 3 identical surname/year/title-first-word to test key deduplication!
		title := fmt.Sprintf("Transformer Optimization Study Part %d", i+1)
		if i < 3 {
			title = "Transformer Scaling Analysis"
		}
		uniquePDF := []byte(fmt.Sprintf("%%PDF-1.4\n%% doc %d\n1 0 obj<< /Type /Page >>endobj\ntrailer<<>>\n%%%%EOF", i))
		up, err := kbStore.Upload(ctx, owner, kbRec.ID, knowledge.UploadMeta{
			FileName: fmt.Sprintf("p%d.pdf", i),
			Title:    title,
			Authors:  []string{"Li, Wei"},
			Year:     intPtr(2025),
			Venue:    "ICML",
		}, uniquePDF)
		if err != nil {
			t.Fatal(err)
		}
		docIDs = append(docIDs, up.Doc.ID)
	}

	svc := citation.NewService(citation.NewMemoryStore(kbStore))

	// Other user gets 404
	if _, err := svc.Export(ctx, citation.ExportRequest{Owner: other, DocumentIDs: docIDs, Style: "bibtex"}); !errors.Is(err, apperr.ErrNotFound) {
		t.Fatalf("expected ErrNotFound for non-owner, got %v", err)
	}
	// Validation checks
	if _, err := svc.Export(ctx, citation.ExportRequest{Owner: owner, DocumentIDs: nil, Style: "bibtex"}); err == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected validation error for empty doc list, got %v", err)
	}
	if _, err := svc.Export(ctx, citation.ExportRequest{Owner: owner, DocumentIDs: docIDs, Style: "ris"}); err == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected validation error for bad style, got %v", err)
	}

	res, err := svc.Export(ctx, citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: docIDs,
		Style:       "bibtex",
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Missing) != 0 {
		t.Fatalf("expected 0 missing items, got %+v", res.Missing)
	}
	entries := strings.Split(res.Content, "\n\n")
	if len(entries) != 10 {
		t.Fatalf("expected 10 entries, got %d:\n%s", len(entries), res.Content)
	}
	keys := make(map[string]struct{}, 10)
	for _, entry := range entries {
		if !strings.HasPrefix(entry, "@article{") || !strings.HasSuffix(entry, "}") {
			t.Fatalf("malformed BibTeX entry:\n%s", entry)
		}
		open := strings.Index(entry, "{")
		comma := strings.Index(entry, ",")
		key := entry[open+1 : comma]
		if _, dup := keys[key]; dup {
			t.Fatalf("duplicate BibTeX cite key %q", key)
		}
		keys[key] = struct{}{}
	}
	for _, wantKey := range []string{"li2025transformer", "li2025transformerb", "li2025transformerc"} {
		if _, ok := keys[wantKey]; !ok {
			t.Fatalf("expected deduplicated key %q in %+v", wantKey, keys)
		}
	}
}

func TestBibTeXAllEntryTypesAndMissingFieldCoverage(t *testing.T) {
	owner := uuid.NewString()
	store := &stubStore{
		owner: owner,
		records: map[string]citation.Record{
			"conf": {
				DocumentID: "conf", Title: "Conf Paper", Authors: []string{"A. Author"}, Year: intPtr(2024),
				Venue: "ICLR", Pages: "1-10", ExtraMeta: map[string]string{"entry_type": "conference", "city": "Vienna", "publisher": "OpenReview"},
			},
			"thesis": {
				DocumentID: "thesis", Title: "Master Thesis", Authors: []string{"B. Student"}, Year: intPtr(2023),
				ExtraMeta: map[string]string{"entry_type": "thesis", "institution": "PKU", "degree": "master", "city": "Beijing"},
			},
			"book": {
				DocumentID: "book", Title: "Deep Learning Book", Authors: []string{"I. Goodfellow"}, Year: intPtr(2016),
				Pages: "1-800", ExtraMeta: map[string]string{"entry_type": "book", "publisher": "MIT Press", "edition": "1st", "city": "Cambridge"},
			},
			"pre": {
				DocumentID: "pre", Title: "ArXiv Preprint", Authors: []string{"C. Researcher"}, Year: intPtr(2025),
				ExtraMeta: map[string]string{"entry_type": "preprint", "arxiv_id": "2501.00001"},
			},
		},
	}
	svc := citation.NewService(store)
	res, err := svc.Export(context.Background(), citation.ExportRequest{
		Owner:       owner,
		DocumentIDs: []string{"conf", "thesis", "book", "pre"},
		Style:       "bibtex",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, needle := range []string{"@inproceedings{", "@mastersthesis{", "@book{", "@misc{", "archiveprefix = {arXiv}"} {
		if !strings.Contains(res.Content, needle) {
			t.Fatalf("expected %q in BibTeX output:\n%s", needle, res.Content)
		}
	}

	if got := citation.MissingFields(citation.Record{ExtraMeta: map[string]string{"entry_type": "preprint"}}); len(got) != 4 {
		t.Fatalf("expected 4 missing preprint fields, got %v", got)
	}
	if _, err := svc.Export(context.Background(), citation.ExportRequest{Owner: owner, DocumentIDs: []string{"conf"}, Style: "gbt7714", GBTVersion: "1987"}); err == nil || apperr.As(err).Code != "VALIDATION_ERROR" {
		t.Fatalf("expected 422 for unsupported GBT version, got %v", err)
	}
}
