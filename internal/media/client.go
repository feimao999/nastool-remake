package media

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type embyJellyfinClient struct {
	cfg        Config
	httpClient *http.Client

	mu       sync.Mutex
	userID   string
	serverID string
}

func newEmbyJellyfinClient(cfg Config) (*embyJellyfinClient, error) {
	cleanHost, err := normalizeBaseURL(cfg.Host)
	if err != nil {
		return nil, err
	}
	cfg.Host = cleanHost

	if strings.TrimSpace(cfg.PlayHost) != "" {
		cleanPlay, err := normalizeBaseURL(cfg.PlayHost)
		if err != nil {
			return nil, fmt.Errorf("外部播放地址无效: %w", err)
		}
		cfg.PlayHost = cleanPlay
	} else {
		cfg.PlayHost = cleanHost
	}

	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, errors.New("请填写媒体服务器 API Key")
	}
	if cfg.Type != ServerTypeJellyfin {
		cfg.Type = ServerTypeEmby
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user-controlled LAN HTTPS option
	}

	return &embyJellyfinClient{
		cfg: cfg,
		httpClient: &http.Client{
			Timeout:   12 * time.Second,
			Transport: transport,
		},
	}, nil
}

func (c *embyJellyfinClient) Type() ServerType {
	return c.cfg.Type
}

func (c *embyJellyfinClient) prefix() string {
	if c.cfg.Type == ServerTypeEmby {
		return "emby/"
	}
	return ""
}

func (c *embyJellyfinClient) Status(ctx context.Context) (ServerStatus, error) {
	status := ServerStatus{
		Configured: true,
		Enabled:    c.cfg.Enable,
		Type:       c.cfg.Type,
	}

	var info struct {
		ID         string `json:"Id"`
		ServerName string `json:"ServerName"`
		Version    string `json:"Version"`
	}
	if err := c.getJSON(ctx, "System/Info", nil, &info); err != nil {
		status.Error = err.Error()
		return status, err
	}
	if _, err := c.resolveUserID(ctx); err != nil {
		status.Error = err.Error()
		return status, err
	}

	c.mu.Lock()
	c.serverID = info.ID
	c.mu.Unlock()

	status.Online = true
	status.ServerID = info.ID
	status.ServerName = info.ServerName
	status.Version = info.Version
	return status, nil
}

func (c *embyJellyfinClient) GetCounts(ctx context.Context) (MediaCounts, error) {
	var raw struct {
		MovieCount   int `json:"MovieCount"`
		SeriesCount  int `json:"SeriesCount"`
		EpisodeCount int `json:"EpisodeCount"`
	}
	if err := c.getJSON(ctx, c.prefix()+"Items/Counts", nil, &raw); err != nil {
		return MediaCounts{}, err
	}
	return MediaCounts{
		MovieCount:   raw.MovieCount,
		SeriesCount:  raw.SeriesCount,
		EpisodeCount: raw.EpisodeCount,
	}, nil
}

func (c *embyJellyfinClient) GetLibraries(ctx context.Context) ([]LibraryItem, error) {
	uid, err := c.resolveUserID(ctx)
	if err != nil {
		return nil, err
	}
	var resp struct {
		Items []struct {
			ID             string            `json:"Id"`
			Name           string            `json:"Name"`
			CollectionType string            `json:"CollectionType"`
			ImageTags      map[string]string `json:"ImageTags"`
		} `json:"Items"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("%sUsers/%s/Views", c.prefix(), url.PathEscape(uid)), nil, &resp); err != nil {
		return nil, err
	}

	out := make([]LibraryItem, 0, len(resp.Items))
	for _, it := range resp.Items {
		img := ""
		if tag := it.ImageTags["Primary"]; tag != "" {
			img = proxyImageURL(it.ID, "primary", tag)
		} else if it.ID != "" {
			img = proxyImageURL(it.ID, "primary", "")
		}
		out = append(out, LibraryItem{
			ID:             it.ID,
			Name:           it.Name,
			CollectionType: it.CollectionType,
			ImageURL:       img,
		})
	}
	return out, nil
}

func (c *embyJellyfinClient) GetResume(ctx context.Context, limit int) ([]MediaCard, error) {
	if limit <= 0 {
		limit = 12
	}
	uid, err := c.resolveUserID(ctx)
	if err != nil {
		return nil, err
	}
	sid := c.resolveServerID(ctx)

	q := url.Values{}
	q.Set("Limit", fmt.Sprintf("%d", limit))
	q.Set("MediaTypes", "Video")

	var resp struct {
		Items []struct {
			ID                    string   `json:"Id"`
			Name                  string   `json:"Name"`
			Type                  string   `json:"Type"`
			SeriesID              string   `json:"SeriesId"`
			SeriesName            string   `json:"SeriesName"`
			ParentIndexNumber     int      `json:"ParentIndexNumber"`
			IndexNumber           int      `json:"IndexNumber"`
			BackdropImageTags     []string `json:"BackdropImageTags"`
			SeriesPrimaryImageTag string   `json:"SeriesPrimaryImageTag"`
			UserData              struct {
				PlayedPercentage float64 `json:"PlayedPercentage"`
			} `json:"UserData"`
		} `json:"Items"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("Users/%s/Items/Resume", url.PathEscape(uid)), q, &resp); err != nil {
		return nil, err
	}

	out := make([]MediaCard, 0, len(resp.Items))
	for _, it := range resp.Items {
		if it.Type != "Movie" && it.Type != "Episode" {
			continue
		}
		cardType := "movie"
		title := it.Name
		img := ""

		if it.Type == "Movie" {
			if len(it.BackdropImageTags) > 0 {
				img = proxyImageURL(it.ID, "backdrop", it.BackdropImageTags[0])
			} else {
				img = proxyImageURL(it.ID, "primary", "")
			}
		} else {
			cardType = "tv"
			if it.ParentIndexNumber <= 1 {
				title = fmt.Sprintf("%s 第%d集", it.SeriesName, it.IndexNumber)
			} else {
				title = fmt.Sprintf("%s 第%d季 第%d集", it.SeriesName, it.ParentIndexNumber, it.IndexNumber)
			}
			if c.cfg.Type == ServerTypeEmby && it.SeriesID != "" {
				if it.SeriesPrimaryImageTag != "" {
					img = proxyImageURL(it.SeriesID, "backdrop", it.SeriesPrimaryImageTag)
				} else {
					img = proxyImageURL(it.SeriesID, "primary", "")
				}
			} else if len(it.BackdropImageTags) > 0 {
				img = proxyImageURL(it.ID, "backdrop", it.BackdropImageTags[0])
			} else {
				img = proxyImageURL(it.ID, "primary", "")
			}
		}

		out = append(out, MediaCard{
			ID:       it.ID,
			Name:     title,
			Type:     cardType,
			ImageURL: img,
			PlayURL:  c.playURL(it.ID, sid),
			Percent:  it.UserData.PlayedPercentage,
		})
	}
	return out, nil
}

func (c *embyJellyfinClient) GetLatest(ctx context.Context, limit int) ([]MediaCard, error) {
	if limit <= 0 {
		limit = 20
	}
	uid, err := c.resolveUserID(ctx)
	if err != nil {
		return nil, err
	}
	sid := c.resolveServerID(ctx)

	q := url.Values{}
	q.Set("Limit", fmt.Sprintf("%d", limit))
	q.Set("MediaTypes", "Video")

	var items []struct {
		ID        string            `json:"Id"`
		Name      string            `json:"Name"`
		Type      string            `json:"Type"`
		ImageTags map[string]string `json:"ImageTags"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("Users/%s/Items/Latest", url.PathEscape(uid)), q, &items); err != nil {
		return nil, err
	}

	out := make([]MediaCard, 0, len(items))
	for _, it := range items {
		if it.Type != "Movie" && it.Type != "Series" {
			continue
		}
		cardType := "movie"
		if it.Type == "Series" {
			cardType = "tv"
		}
		out = append(out, MediaCard{
			ID:       it.ID,
			Name:     it.Name,
			Type:     cardType,
			ImageURL: proxyImageURL(it.ID, "primary", it.ImageTags["Primary"]),
			PlayURL:  c.playURL(it.ID, sid),
		})
	}
	return out, nil
}

func (c *embyJellyfinClient) FetchImage(ctx context.Context, itemID, kind, tag string) ([]byte, string, error) {
	if strings.TrimSpace(itemID) == "" {
		return nil, "", errors.New("missing item id")
	}
	imageType := "Primary"
	q := url.Values{}
	q.Set("api_key", c.cfg.APIKey)
	if strings.EqualFold(kind, "backdrop") {
		imageType = "Backdrop"
		q.Set("fillWidth", "666")
	} else {
		q.Set("maxWidth", "480")
	}
	if tag != "" {
		q.Set("tag", tag)
	}

	endpoint := fmt.Sprintf("%sItems/%s/Images/%s?%s", c.cfg.Host, url.PathEscape(itemID), imageType, q.Encode())
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, "", err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("media image returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, "", err
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "image/jpeg"
	}
	return data, ct, nil
}

func (c *embyJellyfinClient) RefreshLibrary(ctx context.Context) error {
	reqURL := fmt.Sprintf("%s%sLibrary/Refresh?api_key=%s", c.cfg.Host, c.prefix(), url.QueryEscape(c.cfg.APIKey))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("刷新媒体库失败：HTTP %d", resp.StatusCode)
	}
	return nil
}

type librarySearchItem struct {
	ID             string            `json:"Id"`
	Name           string            `json:"Name"`
	OriginalTitle  string            `json:"OriginalTitle"`
	ProductionYear int               `json:"ProductionYear"`
	ProviderIDs    map[string]string `json:"ProviderIds"`
}

func (c *embyJellyfinClient) findLibraryItem(ctx context.Context, uid, itemType string, tmdbID int, title, year string) (librarySearchItem, bool, error) {
	matchTMDB := func(it librarySearchItem) bool {
		if tmdbID <= 0 {
			return false
		}
		target := strconv.Itoa(tmdbID)
		for k, v := range it.ProviderIDs {
			if strings.EqualFold(k, "Tmdb") && strings.TrimSpace(v) == target {
				return true
			}
		}
		return false
	}

	if tmdbID > 0 {
		q := url.Values{}
		q.Set("IncludeItemTypes", itemType)
		q.Set("Recursive", "true")
		q.Set("Fields", "ProviderIds,ProductionYear")
		q.Set("AnyProviderIdEquals", fmt.Sprintf("tmdb.%d", tmdbID))
		var resp struct {
			Items []librarySearchItem `json:"Items"`
		}
		if err := c.getJSON(ctx, fmt.Sprintf("%sUsers/%s/Items", c.prefix(), url.PathEscape(uid)), q, &resp); err == nil {
			for _, it := range resp.Items {
				if matchTMDB(it) {
					return it, true, nil
				}
			}
		}
	}

	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" {
		return librarySearchItem{}, false, nil
	}

	q := url.Values{}
	q.Set("IncludeItemTypes", itemType)
	q.Set("Recursive", "true")
	q.Set("Fields", "ProviderIds,ProductionYear")
	q.Set("SearchTerm", cleanTitle)
	q.Set("Limit", "25")
	var resp struct {
		Items []librarySearchItem `json:"Items"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("%sUsers/%s/Items", c.prefix(), url.PathEscape(uid)), q, &resp); err != nil {
		return librarySearchItem{}, false, err
	}
	for _, it := range resp.Items {
		if matchTMDB(it) {
			return it, true, nil
		}
	}
	wantYear, _ := strconv.Atoi(strings.TrimSpace(year))
	for _, it := range resp.Items {
		if strings.EqualFold(strings.TrimSpace(it.Name), cleanTitle) || strings.EqualFold(strings.TrimSpace(it.OriginalTitle), cleanTitle) {
			if wantYear > 0 && it.ProductionYear > 0 && absInt(wantYear-it.ProductionYear) > 1 {
				continue
			}
			return it, true, nil
		}
	}
	return librarySearchItem{}, false, nil
}

func (c *embyJellyfinClient) CheckMovie(ctx context.Context, tmdbID int, title, year string) (LibraryMediaCheck, error) {
	uid, err := c.resolveUserID(ctx)
	if err != nil {
		return LibraryMediaCheck{}, err
	}
	item, found, err := c.findLibraryItem(ctx, uid, "Movie", tmdbID, title, year)
	if err != nil {
		return LibraryMediaCheck{}, err
	}
	out := LibraryMediaCheck{Online: true, Found: found}
	if found {
		sid := c.resolveServerID(ctx)
		out.ItemID = item.ID
		out.PlayURL = c.playURL(item.ID, sid)
	}
	return out, nil
}

func (c *embyJellyfinClient) CheckSeriesSeason(ctx context.Context, tmdbID int, title, year string, season int) (LibraryMediaCheck, error) {
	uid, err := c.resolveUserID(ctx)
	if err != nil {
		return LibraryMediaCheck{}, err
	}
	if season < 0 {
		season = 1
	}
	item, found, err := c.findLibraryItem(ctx, uid, "Series", tmdbID, title, year)
	if err != nil {
		return LibraryMediaCheck{}, err
	}
	out := LibraryMediaCheck{Online: true, Found: found, Episodes: []int{}}
	if !found {
		return out, nil
	}
	sid := c.resolveServerID(ctx)
	out.ItemID = item.ID
	out.PlayURL = c.playURL(item.ID, sid)

	q := url.Values{}
	q.Set("UserId", uid)
	q.Set("Season", strconv.Itoa(season))
	var epResp struct {
		Items []struct {
			IndexNumber       int  `json:"IndexNumber"`
			IndexNumberEnd    int  `json:"IndexNumberEnd"`
			ParentIndexNumber *int `json:"ParentIndexNumber"`
		} `json:"Items"`
	}
	if err := c.getJSON(ctx, fmt.Sprintf("%sShows/%s/Episodes", c.prefix(), url.PathEscape(item.ID)), q, &epResp); err != nil {
		return out, err
	}
	seen := make(map[int]struct{})
	for _, ep := range epResp.Items {
		if ep.ParentIndexNumber != nil && *ep.ParentIndexNumber != season {
			continue
		}
		if ep.IndexNumber <= 0 {
			continue
		}
		endEp := ep.IndexNumberEnd
		if endEp < ep.IndexNumber {
			endEp = ep.IndexNumber
		}
		for n := ep.IndexNumber; n <= endEp && n <= ep.IndexNumber+50; n++ {
			seen[n] = struct{}{}
		}
	}
	eps := make([]int, 0, len(seen))
	for n := range seen {
		eps = append(eps, n)
	}
	sort.Ints(eps)
	out.Episodes = eps
	return out, nil
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

func (c *embyJellyfinClient) resolveUserID(ctx context.Context) (string, error) {
	c.mu.Lock()
	cached := c.userID
	c.mu.Unlock()
	if cached != "" {
		return cached, nil
	}

	var users []struct {
		ID     string `json:"Id"`
		Name   string `json:"Name"`
		Policy struct {
			IsAdministrator bool `json:"IsAdministrator"`
		} `json:"Policy"`
	}
	if err := c.getJSON(ctx, "Users", nil, &users); err != nil {
		return "", err
	}
	var chosen string
	if c.cfg.Username != "" {
		for _, u := range users {
			if strings.EqualFold(u.Name, c.cfg.Username) {
				chosen = u.ID
				break
			}
		}
	}
	if chosen == "" {
		for _, u := range users {
			if u.Policy.IsAdministrator {
				chosen = u.ID
				break
			}
		}
	}
	if chosen == "" && len(users) > 0 {
		chosen = users[0].ID
	}
	if chosen == "" {
		return "", errors.New("媒体服务器中未找到可用用户")
	}

	c.mu.Lock()
	c.userID = chosen
	c.mu.Unlock()
	return chosen, nil
}

func (c *embyJellyfinClient) resolveServerID(ctx context.Context) string {
	c.mu.Lock()
	sid := c.serverID
	c.mu.Unlock()
	if sid != "" {
		return sid
	}
	var info struct {
		ID string `json:"Id"`
	}
	if err := c.getJSON(ctx, "System/Info", nil, &info); err == nil && info.ID != "" {
		c.mu.Lock()
		c.serverID = info.ID
		c.mu.Unlock()
		return info.ID
	}
	return ""
}

func (c *embyJellyfinClient) playURL(itemID, serverID string) string {
	if c.cfg.Type == ServerTypeJellyfin {
		return fmt.Sprintf("%sweb/index.html#!/details?id=%s&serverId=%s", c.cfg.PlayHost, url.QueryEscape(itemID), url.QueryEscape(serverID))
	}
	return fmt.Sprintf("%sweb/index.html#!/item?id=%s&serverId=%s", c.cfg.PlayHost, url.QueryEscape(itemID), url.QueryEscape(serverID))
}

func (c *embyJellyfinClient) getJSON(ctx context.Context, path string, extraQuery url.Values, dst any) error {
	q := url.Values{}
	for k, vals := range extraQuery {
		for _, v := range vals {
			q.Add(k, v)
		}
	}
	q.Set("api_key", c.cfg.APIKey)

	reqURL := c.cfg.Host + strings.TrimLeft(path, "/") + "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("连接媒体服务器失败：%v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return errors.New("媒体服务器 API Key 无效或权限不足")
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("媒体服务器返回异常状态码 HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(dst); err != nil {
		return fmt.Errorf("解析媒体服务器响应失败：%v", err)
	}
	return nil
}

func normalizeBaseURL(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", errors.New("请填写媒体服务器地址")
	}
	if !strings.Contains(text, "://") {
		text = "http://" + text
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("媒体服务器地址格式无效，请以 http:// 或 https:// 开头")
	}
	return strings.TrimRight(u.String(), "/") + "/", nil
}

func proxyImageURL(itemID, kind, tag string) string {
	u := fmt.Sprintf("/api/media/image/%s?kind=%s", url.PathEscape(itemID), url.QueryEscape(kind))
	if tag != "" {
		u += "&tag=" + url.QueryEscape(tag)
	}
	return u
}
