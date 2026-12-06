package preference

import (
	"regexp"
	"strings"
)

var (
	zhAddressRe = regexp.MustCompile(`(?:请称呼我为|称呼我为|请叫我|以后叫我|叫我)([^\s，。,.！!？?：:；;]{1,20})`)
	enAddressRe = regexp.MustCompile(`(?i)\bcall me ([A-Za-z][A-Za-z0-9 _-]{0,19})`)
)

// DetectCandidates 从自然语言输入中提取可复用的称呼或回答语言候选；提取结果默认仅为待确认状态。
func DetectCandidates(text string) []Candidate {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return nil
	}
	lower := strings.ToLower(trimmed)
	var out []Candidate

	if match := zhAddressRe.FindStringSubmatch(trimmed); len(match) >= 2 {
		val := strings.TrimSpace(match[1])
		if val != "" {
			out = append(out, Candidate{Kind: KindAddress, Value: val})
		}
	} else if match := enAddressRe.FindStringSubmatch(trimmed); len(match) >= 2 {
		val := strings.TrimSpace(match[1])
		if val != "" {
			out = append(out, Candidate{Kind: KindAddress, Value: val})
		}
	}

	switch {
	case strings.Contains(trimmed, "用英文") ||
		strings.Contains(trimmed, "用英语") ||
		strings.Contains(lower, "reply in english") ||
		strings.Contains(lower, "answer in english"):
		out = append(out, Candidate{Kind: KindLanguage, Value: "英文"})
	case strings.Contains(trimmed, "用中文") ||
		strings.Contains(trimmed, "用简体中文") ||
		strings.Contains(trimmed, "用汉语") ||
		strings.Contains(lower, "reply in chinese") ||
		strings.Contains(lower, "answer in chinese"):
		out = append(out, Candidate{Kind: KindLanguage, Value: "简体中文"})
	}

	return out
}
