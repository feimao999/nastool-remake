package rss

import (
	"context"
	"crypto/tls"
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Item represents one normalized entry from an RSS 2.0 or Atom feed.
type Item struct {
	Title     string `json:"title"`
	Link      string `json:"link"`
	Enclosure string `json:"enclosure"`
	GUID      string `json:"guid,omitempty"`
	PubDate   string `json:"pubDate,omitempty"`
	SizeBytes int64  `json:"sizeBytes"`
}

// Feed holds parsed channel metadata and items.
type Feed struct {
	Title string `json:"title"`
	Items []Item `json:"items"`
}

// BuildHTTPClient creates an HTTP client with optional HTTP/SOCKS proxy support.
func BuildHTTPClient(proxyURL string, timeout time.Duration, insecureSkipVerify bool) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	if insecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user option
	}
	if p := strings.TrimSpace(proxyURL); p != "" {
		if pu, err := url.Parse(p); err == nil && (pu.Scheme == "http" || pu.Scheme == "https" || strings.HasPrefix(pu.Scheme, "socks5")) {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

// FetchXML downloads and parses an RSS 2.0 / Atom XML feed.
func FetchXML(ctx context.Context, feedURL, proxyURL string) (Feed, error) {
	u := strings.TrimSpace(feedURL)
	if u == "" {
		return Feed{}, fmt.Errorf("RSS 地址不能为空")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return Feed{}, fmt.Errorf("构造 RSS 请求失败：%w", err)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; NastoolRemake/1.0)")
	req.Header.Set("Accept", "application/rss+xml, application/xml, text/xml;q=0.9, */*;q=0.8")

	cli := BuildHTTPClient(proxyURL, 20*time.Second, false)
	resp, err := cli.Do(req)
	if err != nil {
		return Feed{}, fmt.Errorf("请求 RSS 失败：%w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Feed{}, fmt.Errorf("RSS 返回状态码 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return Feed{}, fmt.Errorf("读取 RSS 内容失败：%w", err)
	}
	return ParseXML(body)
}

// ParseXML parses raw RSS 2.0 or Atom XML bytes into a normalized Feed.
func ParseXML(raw []byte) (Feed, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return Feed{}, fmt.Errorf("RSS 内容为空")
	}

	// Try RSS 2.0 first.
	var doc struct {
		XMLName xml.Name `xml:"rss"`
		Channel struct {
			Title string `xml:"title"`
			Items []struct {
				Title     string `xml:"title"`
				Link      string `xml:"link"`
				GUID      string `xml:"guid"`
				PubDate   string `xml:"pubDate"`
				Enclosure struct {
					URL    string `xml:"url,attr"`
					Length string `xml:"length,attr"`
				} `xml:"enclosure"`
				Torrent struct {
					ContentLength string `xml:"contentLength"`
				} `xml:"torrent"`
			} `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(raw, &doc); err == nil && (doc.Channel.Title != "" || len(doc.Channel.Items) > 0) {
		items := make([]Item, 0, len(doc.Channel.Items))
		for _, it := range doc.Channel.Items {
			title := strings.TrimSpace(it.Title)
			if title == "" {
				continue
			}
			enc := strings.TrimSpace(it.Enclosure.URL)
			link := strings.TrimSpace(it.Link)
			if enc == "" {
				enc = link
			}
			sizeBytes, _ := strconv.ParseInt(strings.TrimSpace(it.Enclosure.Length), 10, 64)
			if sizeBytes <= 0 {
				sizeBytes, _ = strconv.ParseInt(strings.TrimSpace(it.Torrent.ContentLength), 10, 64)
			}
			items = append(items, Item{
				Title:     title,
				Link:      link,
				Enclosure: enc,
				GUID:      strings.TrimSpace(it.GUID),
				PubDate:   strings.TrimSpace(it.PubDate),
				SizeBytes: sizeBytes,
			})
		}
		return Feed{Title: strings.TrimSpace(doc.Channel.Title), Items: items}, nil
	}

	// Fallback to Atom feed.
	var atom struct {
		Title   string `xml:"title"`
		Entries []struct {
			Title   string `xml:"title"`
			ID      string `xml:"id"`
			Updated string `xml:"updated"`
			Links   []struct {
				Rel    string `xml:"rel,attr"`
				Href   string `xml:"href,attr"`
				Length string `xml:"length,attr"`
			} `xml:"link"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(raw, &atom); err == nil && (atom.Title != "" || len(atom.Entries) > 0) {
		items := make([]Item, 0, len(atom.Entries))
		for _, ent := range atom.Entries {
			title := strings.TrimSpace(ent.Title)
			if title == "" {
				continue
			}
			var link, enc string
			var sizeBytes int64
			for _, l := range ent.Links {
				if l.Rel == "enclosure" && enc == "" {
					enc = strings.TrimSpace(l.Href)
					sizeBytes, _ = strconv.ParseInt(strings.TrimSpace(l.Length), 10, 64)
				} else if (l.Rel == "" || l.Rel == "alternate") && link == "" {
					link = strings.TrimSpace(l.Href)
				}
			}
			if enc == "" {
				enc = link
			}
			items = append(items, Item{
				Title:     title,
				Link:      link,
				Enclosure: enc,
				GUID:      strings.TrimSpace(ent.ID),
				PubDate:   strings.TrimSpace(ent.Updated),
				SizeBytes: sizeBytes,
			})
		}
		return Feed{Title: strings.TrimSpace(atom.Title), Items: items}, nil
	}

	return Feed{}, fmt.Errorf("无法解析 RSS/Atom 格式内容")
}

// MatchRule evaluates case-insensitive regex (or substring fallback) include/exclude rules plus optional MB size bounds.
func MatchRule(title string, sizeBytes int64, includeExpr, excludeExpr string, minSizeMB, maxSizeMB int64) (bool, string) {
	if inc := strings.TrimSpace(includeExpr); inc != "" {
		if !matchRegexOrSubstr(title, inc) {
			return false, fmt.Sprintf("未命中包含规则：%s", inc)
		}
	}
	if exc := strings.TrimSpace(excludeExpr); exc != "" {
		if matchRegexOrSubstr(title, exc) {
			return false, fmt.Sprintf("命中排除规则：%s", exc)
		}
	}
	if sizeBytes > 0 {
		sizeMB := sizeBytes / (1024 * 1024)
		if minSizeMB > 0 && sizeMB < minSizeMB {
			return false, fmt.Sprintf("体积过小 (%d MB < %d MB)", sizeMB, minSizeMB)
		}
		if maxSizeMB > 0 && sizeMB > maxSizeMB {
			return false, fmt.Sprintf("体积过大 (%d MB > %d MB)", sizeMB, maxSizeMB)
		}
	}
	return true, "匹配通过"
}

func matchRegexOrSubstr(text, expr string) bool {
	re, err := regexp.Compile("(?i)" + expr)
	if err == nil {
		return re.MatchString(text)
	}
	return strings.Contains(strings.ToLower(text), strings.ToLower(expr))
}
