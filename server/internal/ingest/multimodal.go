package ingest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"yanzhi/server/internal/apperr"
	"yanzhi/server/internal/platform/docreader"
	"yanzhi/server/internal/platform/fetch"
	"yanzhi/server/internal/prompts"
	"yanzhi/server/internal/provider"
	"yanzhi/server/internal/textutil"
)

const (
	maxWebFetchBytes     = 20 << 20
	maxEmbeddedImagesOCR = 20
)

// DocumentParser abstracts docreader.Client.Parse for testing without gRPC.
type DocumentParser interface {
	Parse(ctx context.Context, in docreader.ParseInput) (docreader.Result, error)
}

// VisionDescribeFn invokes the configured vision model on an image buffer.
type VisionDescribeFn func(ctx context.Context, remote provider.Remote, prompt, mimeType string, data []byte) (string, provider.Usage, error)

// LoadVisionFn loads the configured "vision" model remote.
type LoadVisionFn func(ctx context.Context) (provider.Remote, error)

// FetchWebPage downloads a public HTTP(S) page using SSRF protections and a 20 MB cap.
func FetchWebPage(ctx context.Context, rawURL string, client *http.Client) ([]byte, error) {
	return fetchWebPageWithChecker(ctx, rawURL, client, fetch.DefaultChecker)
}

func fetchWebPageWithChecker(ctx context.Context, rawURL string, client *http.Client, checker *fetch.Checker) ([]byte, error) {
	if checker == nil {
		checker = fetch.DefaultChecker
	}
	if err := checker.Check(ctx, rawURL); err != nil {
		return nil, fmt.Errorf("%s: %w", apperr.MsgWebFetchFailed, err)
	}
	if client == nil {
		client = fetch.SafeHTTPClient(15*time.Second, checker)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", apperr.MsgWebFetchFailed, err)
	}
	req.Header.Set("User-Agent", "YanZhi-Assistant/1.0")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", apperr.MsgWebFetchFailed, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusProxyAuthRequired {
		return nil, fmt.Errorf("%s: 目标网页需要登录或拒绝访问", apperr.MsgWebFetchFailed)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("%s: HTTP %d", apperr.MsgWebFetchFailed, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxWebFetchBytes+1))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", apperr.MsgWebFetchFailed, err)
	}
	if len(body) > maxWebFetchBytes {
		return nil, fmt.Errorf("%s: 网页内容超过 20 MB 限制", apperr.MsgWebFetchFailed)
	}
	if len(body) == 0 {
		return nil, fmt.Errorf("%s: 网页返回内容为空", apperr.MsgWebFetchFailed)
	}
	return body, nil
}

// RecognizeMultimodal runs OCR for scanned PDF pages without text, describes standalone images,
// and best-effort describes embedded images without failing text documents on timeout/error.
func RecognizeMultimodal(
	ctx context.Context,
	sourceType string,
	parsed docreader.Result,
	loadVision LoadVisionFn,
	describe VisionDescribeFn,
) (docreader.Result, error) {
	out := parsed
	out.Pages = slices.Clone(parsed.Pages)
	out.Skipped = slices.Clone(parsed.Skipped)

	var cachedVision *provider.Remote
	loadOnce := func() (provider.Remote, error) {
		if cachedVision != nil {
			return *cachedVision, nil
		}
		if loadVision == nil {
			return provider.Remote{}, apperr.ErrModelMissing
		}
		rem, err := loadVision(ctx)
		if err != nil {
			return provider.Remote{}, err
		}
		cachedVision = &rem
		return rem, nil
	}

	alreadyHasText := hasText(out.Pages)

	// 1. Scanned PDF pages without text layers -> OCR with vision model, keeping physical page_no.
	if len(out.PageImages) > 0 {
		vision, err := loadOnce()
		if err != nil {
			if !alreadyHasText {
				return out, apperr.New("RECOGNIZE_FAILED", apperr.MsgRecognize)
			}
		} else if describe != nil {
			for _, pi := range out.PageImages {
				if len(pi.Data) == 0 {
					continue
				}
				mime := sniffImageContentType(pi.Data)
				text, _, descErr := describe(ctx, vision, prompts.VisionOCR, mime, pi.Data)
				cleaned := trimSpace(text)
				if descErr != nil || cleaned == "" {
					continue
				}
				injectBlock(&out.Pages, pi.PageNo, Block{Kind: "paragraph", Text: cleaned})
				out.Skipped = removePage(out.Skipped, pi.PageNo)
			}
		}
	}

	// 2. Standalone uploaded image -> must produce a non-empty description.
	if strings.EqualFold(sourceType, "image") {
		if len(out.Images) == 0 || describe == nil {
			return out, apperr.New("RECOGNIZE_FAILED", apperr.MsgRecognize)
		}
		vision, err := loadOnce()
		if err != nil {
			return out, apperr.New("RECOGNIZE_FAILED", apperr.MsgRecognize)
		}
		img := out.Images[0]
		text, _, err := describe(ctx, vision, prompts.VisionDescribe, img.MimeType, img.Data)
		cleaned := trimSpace(text)
		if err != nil || cleaned == "" {
			return out, apperr.New("RECOGNIZE_FAILED", apperr.MsgRecognize)
		}
		injectBlock(&out.Pages, img.PageNo, Block{Kind: "figure", Text: cleaned})
		out.Skipped = removePage(out.Skipped, img.PageNo)
		return out, nil
	}

	// 3. Embedded images in multi-modal documents -> best-effort description; timeouts degrade gracefully.
	if len(out.Images) > 0 && describe != nil {
		if vision, err := loadOnce(); err == nil {
			limit := min(len(out.Images), maxEmbeddedImagesOCR)
			for _, img := range out.Images[:limit] {
				if len(img.Data) == 0 {
					continue
				}
				text, _, descErr := describe(ctx, vision, prompts.VisionDescribe, img.MimeType, img.Data)
				cleaned := trimSpace(text)
				if descErr != nil || cleaned == "" {
					continue
				}
				injectBlock(&out.Pages, img.PageNo, Block{Kind: "figure", Text: cleaned})
				out.Skipped = removePage(out.Skipped, img.PageNo)
			}
		}
	}

	if !hasText(out.Pages) {
		return out, apperr.New("RECOGNIZE_FAILED", apperr.MsgRecognize)
	}
	return out, nil
}

func injectBlock(pages *[]Page, pageNo int, block Block) {
	if pageNo < 1 {
		pageNo = 1
	}
	for i := range *pages {
		if (*pages)[i].PageNo == pageNo {
			(*pages)[i].Blocks = append((*pages)[i].Blocks, block)
			return
		}
	}
	*pages = append(*pages, Page{PageNo: pageNo, Blocks: []Block{block}})
}

func removePage(skipped []int, target int) []int {
	if len(skipped) == 0 {
		return skipped
	}
	out := make([]int, 0, len(skipped))
	for _, n := range skipped {
		if n != target {
			out = append(out, n)
		}
	}
	return out
}

func sniffImageContentType(data []byte) string {
	if len(data) >= 8 && string(data[:8]) == "\x89PNG\r\n\x1a\n" {
		return "image/png"
	}
	if len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff {
		return "image/jpeg"
	}
	if len(data) >= 12 && string(data[:4]) == "RIFF" && string(data[8:12]) == "WEBP" {
		return "image/webp"
	}
	if textutil.RuneCount(string(data)) > 0 {
		return "image/png"
	}
	return "image/png"
}
