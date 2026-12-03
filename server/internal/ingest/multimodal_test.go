package ingest

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/docreader"
	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/provider"
)

func TestChunkerPreservesFigureAndTranscriptKinds(t *testing.T) {
	pages := []Page{
		{
			PageNo: 1,
			Blocks: []Block{
				{Kind: "table", Text: "A | B\nTable-Cell-77 | 1"},
			},
		},
		{
			PageNo: 1,
			Blocks: []Block{
				{Kind: "figure", Text: "Figure caption description"},
			},
		},
		{
			PageNo: 1,
			Blocks: []Block{
				{Kind: "transcript", Text: "AUDIO-LINE-3 spoken text"},
			},
		},
	}
	chunks, parents := Pack(pages, Config{Min: 10, Max: 40, Overlap: 0, ParentMin: 100, ParentMax: 200})
	if len(chunks) != 3 || len(parents) == 0 {
		t.Fatalf("expected 3 distinct-kind chunks, got chunks=%+v", chunks)
	}
	if chunks[0].Kind != "table" || chunks[1].Kind != "figure" || chunks[2].Kind != "transcript" {
		t.Fatalf("unexpected chunk kinds: %+v", chunks)
	}
}

func TestRecognizeMultimodal_ScannedPDF_OCRKeepsPhysicalPages(t *testing.T) {
	parsed := docreader.Result{
		PageCount:        2,
		HasPhysicalPages: true,
		Pages: []Page{
			{PageNo: 1},
			{PageNo: 2},
		},
		PageImages: []docreader.PageImage{
			{PageNo: 1, Data: []byte("\x89PNG\r\n\x1a\npage1")},
			{PageNo: 2, Data: []byte("\x89PNG\r\n\x1a\npage2")},
		},
		Skipped: []int{1, 2},
	}
	out, err := RecognizeMultimodal(
		context.Background(),
		"pdf",
		parsed,
		func(context.Context) (provider.Remote, error) {
			return provider.Remote{Kind: "vision", Model: "vl"}, nil
		},
		func(_ context.Context, _ provider.Remote, _ string, _ string, data []byte) (string, provider.Usage, error) {
			if strings.Contains(string(data), "page1") {
				return "Page one intro", provider.Usage{Prompt: 5, Completion: 3}, nil
			}
			return "OCR-SENTENCE-42", provider.Usage{Prompt: 5, Completion: 3}, nil
		},
	)
	if err != nil {
		t.Fatalf("RecognizeMultimodal: %v", err)
	}
	if len(out.Skipped) != 0 {
		t.Fatalf("expected all scanned pages recovered, skipped=%v", out.Skipped)
	}
	if len(out.Pages[1].Blocks) != 1 || out.Pages[1].Blocks[0].Text != "OCR-SENTENCE-42" {
		t.Fatalf("expected page 2 to contain OCR-SENTENCE-42, got %+v", out.Pages[1])
	}

	// Missing vision model on empty scanned PDF fails with MsgRecognize.
	if _, err := RecognizeMultimodal(context.Background(), "pdf", parsed, func(context.Context) (provider.Remote, error) {
		return provider.Remote{}, apperr.ErrModelMissing
	}, nil); err == nil || err.Error() != apperr.MsgRecognize {
		t.Fatalf("expected MsgRecognize when vision missing, got %v", err)
	}
}

func TestRecognizeMultimodal_EmbeddedImageFailureDegradesGracefully(t *testing.T) {
	parsed := docreader.Result{
		PageCount:        1,
		HasPhysicalPages: true,
		Pages: []Page{
			{PageNo: 1, Blocks: []Block{{Kind: "paragraph", Text: "Main paper body text."}}},
		},
		Images: []docreader.ExtractedImage{
			{PageNo: 1, Index: 0, MimeType: "image/png", Data: []byte("\x89PNG\r\n\x1a\nfig1")},
		},
	}
	out, err := RecognizeMultimodal(
		context.Background(),
		"pdf",
		parsed,
		func(context.Context) (provider.Remote, error) {
			return provider.Remote{Kind: "vision", Model: "vl"}, nil
		},
		func(context.Context, provider.Remote, string, string, []byte) (string, provider.Usage, error) {
			return "", provider.Usage{}, context.DeadlineExceeded
		},
	)
	if err != nil {
		t.Fatalf("expected graceful degradation on image timeout, got err=%v", err)
	}
	if len(out.Pages[0].Blocks) != 1 || out.Pages[0].Blocks[0].Kind != "paragraph" {
		t.Fatalf("expected only original text block and zero figure blocks, got %+v", out.Pages[0].Blocks)
	}
}

func TestRecognizeMultimodal_StandaloneImage(t *testing.T) {
	parsed := docreader.Result{
		PageCount:        1,
		HasPhysicalPages: false,
		Pages:            []Page{{PageNo: 1}},
		Images: []docreader.ExtractedImage{
			{PageNo: 1, Index: 0, MimeType: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff, 0xe0}},
		},
	}
	out, err := RecognizeMultimodal(
		context.Background(),
		"image",
		parsed,
		func(context.Context) (provider.Remote, error) {
			return provider.Remote{Kind: "vision", Model: "vl"}, nil
		},
		func(context.Context, provider.Remote, string, string, []byte) (string, provider.Usage, error) {
			return "Architecture diagram with retriever and generator", provider.Usage{}, nil
		},
	)
	if err != nil {
		t.Fatalf("RecognizeMultimodal image: %v", err)
	}
	if len(out.Pages[0].Blocks) != 1 || out.Pages[0].Blocks[0].Kind != "figure" {
		t.Fatalf("expected figure block, got %+v", out.Pages[0].Blocks)
	}

	if _, err := RecognizeMultimodal(context.Background(), "image", parsed, func(context.Context) (provider.Remote, error) {
		return provider.Remote{Kind: "vision"}, nil
	}, func(context.Context, provider.Remote, string, string, []byte) (string, provider.Usage, error) {
		return "", provider.Usage{}, errors.New("vision failed")
	}); err == nil {
		t.Fatal("expected standalone image to fail when vision errors")
	}
}

type stubRoundTripper func(*http.Request) (*http.Response, error)

func (f stubRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestFetchWebPage_ValidationAndFailures(t *testing.T) {
	if _, err := FetchWebPage(context.Background(), "http://127.0.0.1/secret", nil); err == nil || !strings.Contains(err.Error(), apperr.MsgWebFetchFailed) {
		t.Fatalf("expected SSRF failure with MsgWebFetchFailed, got %v", err)
	}

	checker := &fetch.Checker{
		LookupIP: func(_ context.Context, _ string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("93.184.216.34")}, nil
		},
	}
	respWith := func(code int, body string) *http.Response {
		return &http.Response{
			StatusCode: code,
			Body:       io.NopCloser(strings.NewReader(body)),
		}
	}

	okClient := &http.Client{Transport: stubRoundTripper(func(*http.Request) (*http.Response, error) {
		return respWith(http.StatusOK, "<html><body>clean paper</body></html>"), nil
	})}
	got, err := fetchWebPageWithChecker(context.Background(), "https://public.example/paper", okClient, checker)
	if err != nil || !strings.Contains(string(got), "clean paper") {
		t.Fatalf("expected clean web body, got %q err=%v", string(got), err)
	}

	for _, tc := range []struct {
		code int
		body string
	}{
		{http.StatusUnauthorized, ""},
		{http.StatusForbidden, ""},
		{http.StatusInternalServerError, "oops"},
		{http.StatusOK, ""},
		{http.StatusOK, string(bytes.Repeat([]byte("a"), maxWebFetchBytes+5))},
	} {
		cl := &http.Client{Transport: stubRoundTripper(func(*http.Request) (*http.Response, error) {
			return respWith(tc.code, tc.body), nil
		})}
		if _, err := fetchWebPageWithChecker(context.Background(), "https://public.example/paper", cl, checker); err == nil || !strings.Contains(err.Error(), apperr.MsgWebFetchFailed) {
			t.Fatalf("expected MsgWebFetchFailed for status=%d len=%d, got err=%v", tc.code, len(tc.body), err)
		}
	}

	if sniffImageContentType([]byte("\x89PNG\r\n\x1a\n")) != "image/png" ||
		sniffImageContentType([]byte{0xff, 0xd8, 0xff}) != "image/jpeg" ||
		sniffImageContentType([]byte("RIFF\x00\x00\x00\x00WEBP")) != "image/webp" {
		t.Fatal("unexpected sniffImageContentType result")
	}
	if reasonForParse("TRANSCRIBE_FAILED") != apperr.MsgTranscribeFailed {
		t.Fatal("expected MsgTranscribeFailed")
	}
	if reasonForParse("UNSUPPORTED_FORMAT") != apperr.ErrUnsupported.Message {
		t.Fatal("expected ErrUnsupported.Message")
	}
}
