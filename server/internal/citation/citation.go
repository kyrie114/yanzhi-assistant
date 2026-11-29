package citation

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"yanzhi/server/internal/apperr"
)

const maxBatchDocs = 100

// Record 保存生成一条参考文献条目所需的全部结构化书目字段。
type Record struct {
	DocumentID string
	Title      string
	Authors    []string
	Year       *int
	Venue      string
	Volume     string
	Issue      string
	Pages      string
	DOI        string
	SourceURL  string
	ExtraMeta  map[string]string
}

// MissingItem 描述因缺必需字段而未能导出的资料及其缺失字段中文名。
type MissingItem struct {
	DocumentID string   `json:"document_id"`
	Title      string   `json:"title"`
	Fields     []string `json:"fields"`
}

// ExportRequest 描述一次批量或单篇引用导出请求。
type ExportRequest struct {
	Owner       string
	DocumentIDs []string
	Style       string
	GBTVersion  string
}

// ExportResult 返回成功渲染的条目内容、建议文件名以及缺字段提示列表。
type ExportResult struct {
	Missing  []MissingItem `json:"missing"`
	FileName string        `json:"file_name"`
	Content  string        `json:"content"`
}

// Store 定义读取当前用户所选资料书目的只读接口。
type Store interface {
	LoadRecords(ctx context.Context, owner string, docIDs []string) ([]Record, error)
}

type gbtFormatter func(rec Record) string

var gbtTemplates = map[string]gbtFormatter{
	"2025": formatGBT2025,
	"2015": formatGBT2015,
}

// Service 提供确定性的 BibTeX 与 GB/T 7714 参考文献导出，不调用外部模型。
type Service struct {
	store Store
}

// NewService 构造参考文献导出领域服务。
func NewService(store Store) *Service {
	return &Service{store: store}
}

// Export 校验导出参数与资料所有权后，渲染完整条目并列出缺字段条目，绝不猜测补全。
func (s *Service) Export(ctx context.Context, req ExportRequest) (ExportResult, error) {
	style := strings.ToLower(strings.TrimSpace(req.Style))
	if style != "bibtex" && style != "gbt7714" {
		return ExportResult{}, apperr.WithDetails(
			"VALIDATION_ERROR",
			"导出格式必须为 bibtex 或 gbt7714",
			map[string]any{"field": "style"},
		)
	}
	gbtVersion := strings.TrimSpace(req.GBTVersion)
	if gbtVersion == "" {
		gbtVersion = "2025"
	}
	if style == "gbt7714" {
		if _, ok := gbtTemplates[gbtVersion]; !ok {
			return ExportResult{}, apperr.WithDetails(
				"VALIDATION_ERROR",
				"GB/T 7714 版本仅支持 2025 或 2015",
				map[string]any{"field": "gbt_version"},
			)
		}
	}

	docIDs := cleanUniqueIDs(req.DocumentIDs)
	if len(docIDs) == 0 || len(docIDs) > maxBatchDocs {
		return ExportResult{}, apperr.WithDetails(
			"VALIDATION_ERROR",
			"请选择 1 到 100 篇资料进行导出",
			map[string]any{"field": "document_ids"},
		)
	}

	records, err := s.store.LoadRecords(ctx, req.Owner, docIDs)
	if err != nil {
		return ExportResult{}, err
	}

	missing := make([]MissingItem, 0)
	entries := make([]string, 0, len(records))
	usedKeys := make(map[string]int, len(records))

	for _, rec := range records {
		miss := MissingFields(rec)
		if len(miss) > 0 {
			missing = append(missing, MissingItem{
				DocumentID: rec.DocumentID,
				Title:      rec.Title,
				Fields:     miss,
			})
			continue
		}
		if style == "bibtex" {
			key := AssignUniqueKey(BaseCiteKey(rec), usedKeys)
			entry, m := RenderBibTeX(rec, key)
			if len(m) > 0 {
				missing = append(missing, MissingItem{
					DocumentID: rec.DocumentID,
					Title:      rec.Title,
					Fields:     m,
				})
				continue
			}
			entries = append(entries, entry)
			continue
		}
		entry, m, renderErr := RenderGBT7714(rec, gbtVersion)
		if renderErr != nil {
			return ExportResult{}, renderErr
		}
		if len(m) > 0 {
			missing = append(missing, MissingItem{
				DocumentID: rec.DocumentID,
				Title:      rec.Title,
				Fields:     m,
			})
			continue
		}
		entries = append(entries, entry)
	}

	fileName := "citations.bib"
	if style == "gbt7714" {
		fileName = "citations.txt"
	}
	return ExportResult{
		Missing:  missing,
		FileName: fileName,
		Content:  strings.Join(entries, "\n\n"),
	}, nil
}

func cleanUniqueIDs(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		id := strings.TrimSpace(raw)
		if id == "" {
			continue
		}
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

func cleanAuthors(authors []string) []string {
	out := make([]string, 0, len(authors))
	for _, a := range authors {
		trimmed := strings.TrimSpace(a)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func metaVal(rec Record, key string) string {
	if rec.ExtraMeta == nil {
		return ""
	}
	return strings.TrimSpace(rec.ExtraMeta[key])
}

// NormalizeEntryType 返回标准化的文献类型，缺省为 journal。
func NormalizeEntryType(rec Record) string {
	switch strings.ToLower(metaVal(rec, "entry_type")) {
	case "conference", "thesis", "book", "preprint":
		return strings.ToLower(metaVal(rec, "entry_type"))
	default:
		return "journal"
	}
}

// MissingFields 根据文献类型检查导出必需字段，绝不猜测补全。
func MissingFields(rec Record) []string {
	var miss []string
	if len(cleanAuthors(rec.Authors)) == 0 {
		miss = append(miss, "作者")
	}
	if strings.TrimSpace(rec.Title) == "" {
		miss = append(miss, "题名")
	}
	if rec.Year == nil || *rec.Year <= 0 {
		miss = append(miss, "年份")
	}
	switch NormalizeEntryType(rec) {
	case "journal":
		if strings.TrimSpace(rec.Venue) == "" {
			miss = append(miss, "期刊")
		}
	case "conference":
		if strings.TrimSpace(rec.Venue) == "" {
			miss = append(miss, "会议")
		}
	case "thesis":
		if metaVal(rec, "institution") == "" {
			miss = append(miss, "授予单位")
		}
	case "book":
		if metaVal(rec, "publisher") == "" {
			miss = append(miss, "出版社")
		}
	case "preprint":
		if metaVal(rec, "arxiv_id") == "" && strings.TrimSpace(rec.DOI) == "" &&
			metaVal(rec, "url") == "" && strings.TrimSpace(rec.SourceURL) == "" {
			miss = append(miss, "预印本编号或链接")
		}
	}
	return miss
}

// BaseCiteKey 由「第一作者姓氏 + 年份 + 标题首词」确定性生成引用键基础部分。
func BaseCiteKey(rec Record) string {
	authors := cleanAuthors(rec.Authors)
	surname := "anon"
	if len(authors) > 0 {
		surname = extractSurname(authors[0])
	}
	yearStr := ""
	if rec.Year != nil && *rec.Year > 0 {
		yearStr = strconv.Itoa(*rec.Year)
	}
	firstWord := extractFirstTitleWord(rec.Title)
	return surname + yearStr + firstWord
}

// AssignUniqueKey 在单次导出内为重复引用键追加 b、c... 后缀以保证互不重复。
func AssignUniqueKey(base string, used map[string]int) string {
	count := used[base]
	used[base] = count + 1
	if count == 0 {
		return base
	}
	if count < 26 {
		return base + string(rune('a'+count))
	}
	return base + strconv.Itoa(count+1)
}

func extractSurname(author string) string {
	author = strings.TrimSpace(author)
	if idx := strings.Index(author, ","); idx > 0 {
		author = strings.TrimSpace(author[:idx])
	} else {
		parts := strings.Fields(author)
		if len(parts) > 1 {
			author = parts[len(parts)-1]
		}
	}
	cleaned := sanitizeKeyToken(author)
	if cleaned == "" {
		return "anon"
	}
	return cleaned
}

func extractFirstTitleWord(title string) string {
	skip := map[string]bool{"a": true, "an": true, "the": true}
	tokens := strings.FieldsFunc(strings.TrimSpace(title), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	for _, tok := range tokens {
		norm := sanitizeKeyToken(tok)
		if norm == "" {
			continue
		}
		if len(tokens) > 1 && skip[norm] {
			continue
		}
		if hasCJK(norm) {
			runes := []rune(norm)
			if len(runes) > 4 {
				return string(runes[:4])
			}
		}
		return norm
	}
	return "work"
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

func sanitizeKeyToken(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if r <= unicode.MaxASCII {
				b.WriteRune(unicode.ToLower(r))
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func escapeBibValue(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func bibField(lines *[]string, key, val string) {
	val = escapeBibValue(val)
	if val == "" {
		return
	}
	*lines = append(*lines, fmt.Sprintf("  %s = {%s}", key, val))
}

// RenderBibTeX 将单条完整记录渲染为标准 BibTeX 条目；缺字段则返回缺失列表。
func RenderBibTeX(rec Record, key string) (string, []string) {
	if miss := MissingFields(rec); len(miss) > 0 {
		return "", miss
	}
	entryType := NormalizeEntryType(rec)
	kind := "article"
	switch entryType {
	case "conference":
		kind = "inproceedings"
	case "thesis":
		if strings.EqualFold(metaVal(rec, "degree"), "master") || strings.Contains(metaVal(rec, "degree"), "硕士") {
			kind = "mastersthesis"
		} else {
			kind = "phdthesis"
		}
	case "book":
		kind = "book"
	case "preprint":
		kind = "misc"
	}

	var fields []string
	bibField(&fields, "author", strings.Join(cleanAuthors(rec.Authors), " and "))
	bibField(&fields, "title", rec.Title)

	switch entryType {
	case "journal":
		bibField(&fields, "journal", rec.Venue)
		bibField(&fields, "year", strconv.Itoa(*rec.Year))
		bibField(&fields, "volume", rec.Volume)
		bibField(&fields, "number", rec.Issue)
		bibField(&fields, "pages", rec.Pages)
	case "conference":
		bibField(&fields, "booktitle", rec.Venue)
		bibField(&fields, "year", strconv.Itoa(*rec.Year))
		bibField(&fields, "pages", rec.Pages)
		bibField(&fields, "address", metaVal(rec, "city"))
		bibField(&fields, "publisher", metaVal(rec, "publisher"))
	case "thesis":
		bibField(&fields, "school", metaVal(rec, "institution"))
		bibField(&fields, "year", strconv.Itoa(*rec.Year))
		bibField(&fields, "address", metaVal(rec, "city"))
	case "book":
		bibField(&fields, "publisher", metaVal(rec, "publisher"))
		bibField(&fields, "year", strconv.Itoa(*rec.Year))
		bibField(&fields, "address", metaVal(rec, "city"))
		bibField(&fields, "edition", metaVal(rec, "edition"))
		bibField(&fields, "pages", rec.Pages)
	case "preprint":
		bibField(&fields, "year", strconv.Itoa(*rec.Year))
		if arxiv := metaVal(rec, "arxiv_id"); arxiv != "" {
			bibField(&fields, "eprint", arxiv)
			bibField(&fields, "archiveprefix", "arXiv")
		}
		if url := preprintURL(rec); url != "" {
			bibField(&fields, "url", url)
		}
	}
	bibField(&fields, "doi", rec.DOI)

	return fmt.Sprintf("@%s{%s,\n%s\n}", kind, key, strings.Join(fields, ",\n")), nil
}

// RenderGBT7714 按注册模板版本渲染单条 GB/T 7714 条目；缺字段则返回缺失列表。
func RenderGBT7714(rec Record, version string) (string, []string, error) {
	if version == "" {
		version = "2025"
	}
	fn, ok := gbtTemplates[version]
	if !ok {
		return "", nil, apperr.WithDetails(
			"VALIDATION_ERROR",
			"GB/T 7714 版本仅支持 2025 或 2015",
			map[string]any{"field": "gbt_version"},
		)
	}
	if miss := MissingFields(rec); len(miss) > 0 {
		return "", miss, nil
	}
	return fn(rec), nil, nil
}

func formatGBTAuthors(authors []string) string {
	clean := cleanAuthors(authors)
	if len(clean) <= 3 {
		return strings.Join(clean, ", ")
	}
	joined := strings.Join(clean[:3], ", ")
	for _, a := range clean {
		if hasCJK(a) {
			return joined + ", 等"
		}
	}
	return joined + ", et al"
}

func preprintURL(rec Record) string {
	if u := metaVal(rec, "url"); u != "" {
		return u
	}
	if u := strings.TrimSpace(rec.SourceURL); u != "" {
		return u
	}
	if arxiv := metaVal(rec, "arxiv_id"); arxiv != "" {
		return "https://arxiv.org/abs/" + strings.TrimPrefix(arxiv, "arXiv:")
	}
	return ""
}

func formatGBT2025(rec Record) string {
	return formatGBTBase(rec, true)
}

func formatGBT2015(rec Record) string {
	return formatGBTBase(rec, false)
}

func formatGBTBase(rec Record, doiURL bool) string {
	authors := formatGBTAuthors(rec.Authors)
	title := strings.TrimSpace(rec.Title)
	year := strconv.Itoa(*rec.Year)
	entryType := NormalizeEntryType(rec)

	var b strings.Builder
	b.WriteString(authors)
	b.WriteString(". ")
	b.WriteString(title)

	switch entryType {
	case "journal":
		b.WriteString("[J]. ")
		b.WriteString(strings.TrimSpace(rec.Venue))
		b.WriteString(", ")
		b.WriteString(year)
		if vol := strings.TrimSpace(rec.Volume); vol != "" {
			b.WriteString(", ")
			b.WriteString(vol)
			if issue := strings.TrimSpace(rec.Issue); issue != "" {
				b.WriteString("(")
				b.WriteString(issue)
				b.WriteString(")")
			}
		} else if issue := strings.TrimSpace(rec.Issue); issue != "" {
			b.WriteString(", (")
			b.WriteString(issue)
			b.WriteString(")")
		}
		if pages := strings.TrimSpace(rec.Pages); pages != "" {
			b.WriteString(": ")
			b.WriteString(pages)
		}
		b.WriteString(".")
	case "conference":
		b.WriteString("[C]//")
		b.WriteString(strings.TrimSpace(rec.Venue))
		b.WriteString(". ")
		pub := formatPubPrefix(metaVal(rec, "city"), metaVal(rec, "publisher"))
		b.WriteString(pub)
		b.WriteString(year)
		if pages := strings.TrimSpace(rec.Pages); pages != "" {
			b.WriteString(": ")
			b.WriteString(pages)
		}
		b.WriteString(".")
	case "thesis":
		b.WriteString("[D]. ")
		if city := metaVal(rec, "city"); city != "" {
			b.WriteString(city)
			b.WriteString(": ")
		}
		b.WriteString(metaVal(rec, "institution"))
		b.WriteString(", ")
		b.WriteString(year)
		b.WriteString(".")
	case "book":
		b.WriteString("[M]. ")
		if ed := metaVal(rec, "edition"); ed != "" {
			b.WriteString(ed)
			b.WriteString(". ")
		}
		b.WriteString(formatPubPrefix(metaVal(rec, "city"), metaVal(rec, "publisher")))
		b.WriteString(year)
		if pages := strings.TrimSpace(rec.Pages); pages != "" {
			b.WriteString(": ")
			b.WriteString(pages)
		}
		b.WriteString(".")
	case "preprint":
		b.WriteString("[EB/OL]. (")
		b.WriteString(year)
		b.WriteString("). ")
		if url := preprintURL(rec); url != "" {
			b.WriteString(url)
			b.WriteString(".")
		} else if doi := strings.TrimSpace(rec.DOI); doi != "" {
			b.WriteString(formatDOISuffix(doi, doiURL))
			return b.String()
		}
	}

	if doi := strings.TrimSpace(rec.DOI); doi != "" {
		b.WriteString(" ")
		b.WriteString(formatDOISuffix(doi, doiURL))
	}
	return b.String()
}

func formatPubPrefix(city, publisher string) string {
	switch {
	case city != "" && publisher != "":
		return city + ": " + publisher + ", "
	case publisher != "":
		return publisher + ", "
	case city != "":
		return city + ", "
	default:
		return ""
	}
}

func formatDOISuffix(doi string, doiURL bool) string {
	doi = strings.TrimSpace(doi)
	doi = strings.TrimPrefix(doi, "https://doi.org/")
	doi = strings.TrimPrefix(doi, "http://doi.org/")
	if doiURL {
		return "https://doi.org/" + doi + "."
	}
	return "DOI:" + doi + "."
}
