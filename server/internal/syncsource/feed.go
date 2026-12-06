package syncsource

import (
	"bytes"
	"encoding/xml"
	"html"
	"net/url"
	"regexp"
	"strings"
)

// FeedEntry 表示从 RSS 或 Atom 订阅中解析出的一条内容链接。
type FeedEntry struct {
	Title string
	Link  string
	Key   string
}

var (
	htmlTitleRe      = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	formTagRe        = regexp.MustCompile(`(?is)<form\b`)
	passwordInputRe  = regexp.MustCompile(`(?is)<input\b[^>]*type\s*=\s*["']?password["']?`)
	loginPathSegment = []string{"/login", "/signin", "/sign-in", "/sso", "/auth/login", "/cas/login"}
)

type rssFeedXML struct {
	Channel struct {
		Title string `xml:"title"`
		Items []struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			GUID  string `xml:"guid"`
		} `xml:"item"`
	} `xml:"channel"`
}

type atomFeedXML struct {
	Title   string `xml:"title"`
	Entries []struct {
		Title string `xml:"title"`
		ID    string `xml:"id"`
		Links []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
	} `xml:"entry"`
}

// ParseFeed 解析 RSS 2.0 或 Atom 1.0 XML，并相对 feedURL 规范化每个条目的链接。
func ParseFeed(feedURL string, data []byte) ([]FeedEntry, error) {
	base, err := url.Parse(strings.TrimSpace(feedURL))
	if err != nil {
		return nil, err
	}
	trimmed := bytes.TrimSpace(data)

	var rss rssFeedXML
	if xmlErr := xml.Unmarshal(trimmed, &rss); xmlErr == nil && len(rss.Channel.Items) > 0 {
		out := make([]FeedEntry, 0, len(rss.Channel.Items))
		seen := make(map[string]struct{}, len(rss.Channel.Items))
		for _, item := range rss.Channel.Items {
			link := resolveFeedLink(base, item.Link)
			if link == "" {
				link = resolveFeedLink(base, item.GUID)
			}
			if link == "" {
				continue
			}
			key := strings.TrimSpace(link)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, FeedEntry{
				Title: strings.TrimSpace(html.UnescapeString(item.Title)),
				Link:  link,
				Key:   key,
			})
		}
		return out, nil
	}

	var atom atomFeedXML
	if xmlErr := xml.Unmarshal(trimmed, &atom); xmlErr == nil && (atom.Title != "" || len(atom.Entries) > 0) {
		out := make([]FeedEntry, 0, len(atom.Entries))
		seen := make(map[string]struct{}, len(atom.Entries))
		for _, entry := range atom.Entries {
			var chosenHref string
			for _, l := range entry.Links {
				rel := strings.ToLower(strings.TrimSpace(l.Rel))
				if rel == "" || rel == "alternate" {
					chosenHref = l.Href
					break
				}
			}
			if chosenHref == "" && len(entry.Links) > 0 {
				chosenHref = entry.Links[0].Href
			}
			link := resolveFeedLink(base, chosenHref)
			if link == "" {
				continue
			}
			key := strings.TrimSpace(link)
			if _, dup := seen[key]; dup {
				continue
			}
			seen[key] = struct{}{}
			out = append(out, FeedEntry{
				Title: strings.TrimSpace(html.UnescapeString(entry.Title)),
				Link:  link,
				Key:   key,
			})
		}
		return out, nil
	}

	return nil, xml.Unmarshal(trimmed, &rss)
}

func resolveFeedLink(base *url.URL, raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil {
		return ""
	}
	if !u.IsAbs() && base != nil {
		u = base.ResolveReference(u)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return ""
	}
	return u.String()
}

// ExtractHTMLTitle 从 HTML 文档中提取纯文本 <title>，无标题时回退为空字符串。
func ExtractHTMLTitle(body []byte) string {
	m := htmlTitleRe.FindSubmatch(body)
	if len(m) < 2 {
		return ""
	}
	return strings.TrimSpace(html.UnescapeString(string(m[1])))
}

// LooksLikeLoginPage 判断目标 URL 或页面正文是否属于需要登录的认证页。
func LooksLikeLoginPage(finalURL string, body []byte) bool {
	if u, err := url.Parse(strings.TrimSpace(finalURL)); err == nil {
		p := strings.ToLower(u.Path)
		for _, seg := range loginPathSegment {
			if strings.Contains(p, seg) {
				return true
			}
		}
	}
	if len(body) > 0 && len(body) < 128*1024 {
		if formTagRe.Match(body) && passwordInputRe.Match(body) {
			return true
		}
	}
	return false
}
