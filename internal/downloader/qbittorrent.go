package downloader

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

var errForbidden = errors.New("qbittorrent session expired (HTTP 403)")

type qBittorrentClient struct {
	baseURL    string
	username   string
	password   string
	httpClient *http.Client

	mu      sync.Mutex
	version string
}

func newQBittorrentClient(cfg Config) (*qBittorrentClient, error) {
	base, err := normalizeHostURL(cfg.Host)
	if err != nil {
		return nil, err
	}
	jar, err := cookiejar.New(nil)
	if err != nil {
		return nil, err
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // user-controlled LAN HTTPS option
	}

	return &qBittorrentClient{
		baseURL:  base,
		username: strings.TrimSpace(cfg.Username),
		password: cfg.Password,
		httpClient: &http.Client{
			Timeout:   15 * time.Second,
			Transport: transport,
			Jar:       jar,
		},
	}, nil
}

func (c *qBittorrentClient) Login(ctx context.Context) error {
	form := url.Values{}
	form.Set("username", c.username)
	form.Set("password", c.password)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v2/auth/login", strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Referer", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接 qBittorrent：%v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	text := strings.TrimSpace(string(body))
	if resp.StatusCode == http.StatusForbidden {
		return errors.New("qBittorrent 登录失败次数过多导致 IP 暂时被封禁，请稍后再试")
	}
	if resp.StatusCode != http.StatusOK || !strings.EqualFold(text, "Ok.") {
		return errors.New("qBittorrent 用户名或密码错误")
	}

	ver, err := c.fetchVersion(ctx)
	if err == nil {
		c.mu.Lock()
		c.version = ver
		c.mu.Unlock()
	}
	return nil
}

func (c *qBittorrentClient) Version(ctx context.Context) (string, error) {
	c.mu.Lock()
	v := c.version
	c.mu.Unlock()
	if v != "" {
		return v, nil
	}
	v, err := c.fetchVersion(ctx)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	c.version = v
	c.mu.Unlock()
	return v, nil
}

func (c *qBittorrentClient) fetchVersion(ctx context.Context) (string, error) {
	data, err := c.doWithReauth(ctx, http.MethodGet, "/api/v2/app/version", nil)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// TransferSpeedOnly calls the lightweight /api/v2/transfer/info endpoint without scanning torrents.
func (c *qBittorrentClient) TransferSpeedOnly(ctx context.Context) (TransferStats, error) {
	data, err := c.doWithReauth(ctx, http.MethodGet, "/api/v2/transfer/info", nil)
	if err != nil {
		return TransferStats{}, err
	}
	var info struct {
		DlInfoSpeed int64 `json:"dl_info_speed"`
		UpInfoSpeed int64 `json:"up_info_speed"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return TransferStats{}, err
	}
	return TransferStats{
		DownloadSpeed: info.DlInfoSpeed,
		UploadSpeed:   info.UpInfoSpeed,
	}, nil
}

func (c *qBittorrentClient) TransferStats(ctx context.Context) (TransferStats, error) {
	// Prefer sync/maindata which includes free_space_on_disk alongside transfer speeds.
	if data, err := c.doWithReauth(ctx, http.MethodGet, "/api/v2/sync/maindata?rid=0", nil); err == nil {
		var main struct {
			ServerState struct {
				DlInfoSpeed     int64 `json:"dl_info_speed"`
				UpInfoSpeed     int64 `json:"up_info_speed"`
				FreeSpaceOnDisk int64 `json:"free_space_on_disk"`
			} `json:"server_state"`
		}
		if json.Unmarshal(data, &main) == nil {
			return TransferStats{
				DownloadSpeed: main.ServerState.DlInfoSpeed,
				UploadSpeed:   main.ServerState.UpInfoSpeed,
				FreeDiskBytes: main.ServerState.FreeSpaceOnDisk,
			}, nil
		}
	}
	return c.TransferSpeedOnly(ctx)
}

func (c *qBittorrentClient) ListTorrents(ctx context.Context, filter, tag string) ([]TorrentItem, error) {
	path := "/api/v2/torrents/info?sort=added_on&reverse=true"
	if f := strings.TrimSpace(filter); f != "" && f != "all" {
		path += "&filter=" + url.QueryEscape(f)
	}
	trimmedTag := strings.TrimSpace(tag)
	if trimmedTag != "" {
		path += "&tag=" + url.QueryEscape(trimmedTag)
	}

	data, err := c.doWithReauth(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	return parseTorrentsInfo(data, trimmedTag)
}

func (c *qBittorrentClient) GetTorrentsByHashes(ctx context.Context, hashes []string) ([]TorrentItem, error) {
	cleaned := make([]string, 0, len(hashes))
	for _, h := range hashes {
		if s := strings.TrimSpace(h); s != "" {
			cleaned = append(cleaned, s)
		}
	}
	if len(cleaned) == 0 {
		return []TorrentItem{}, nil
	}
	path := "/api/v2/torrents/info?hashes=" + url.QueryEscape(strings.Join(cleaned, "|"))
	data, err := c.doWithReauth(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	return parseTorrentsInfo(data, "")
}

func parseTorrentsInfo(data []byte, trimmedTag string) ([]TorrentItem, error) {
	var raw []struct {
		Hash        string  `json:"hash"`
		Name        string  `json:"name"`
		Size        int64   `json:"size"`
		Progress    float64 `json:"progress"`
		DlSpeed     int64   `json:"dlspeed"`
		UpSpeed     int64   `json:"upspeed"`
		ETA         int64   `json:"eta"`
		State       string  `json:"state"`
		ForceStart  bool    `json:"force_start"`
		Category    string  `json:"category"`
		Tags        string  `json:"tags"`
		SavePath    string  `json:"save_path"`
		ContentPath string  `json:"content_path"`
		AddedOn     int64   `json:"added_on"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}

	items := make([]TorrentItem, 0, len(raw))
	for _, r := range raw {
		if trimmedTag != "" && !hasTagToken(r.Tags, trimmedTag) {
			continue
		}
		pct := r.Progress * 100
		if pct > 100 {
			pct = 100
		}
		forceStart := r.ForceStart || strings.HasPrefix(strings.ToLower(strings.TrimSpace(r.State)), "forced")
		items = append(items, TorrentItem{
			Hash:        r.Hash,
			Name:        r.Name,
			Size:        r.Size,
			Progress:    pct,
			DlSpeed:     r.DlSpeed,
			UpSpeed:     r.UpSpeed,
			ETA:         r.ETA,
			State:       r.State,
			ForceStart:  forceStart,
			Category:    r.Category,
			Tags:        r.Tags,
			SavePath:    r.SavePath,
			ContentPath: r.ContentPath,
			AddedOn:     r.AddedOn,
		})
	}
	return items, nil
}

func (c *qBittorrentClient) PauseTorrents(ctx context.Context, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))

	// qBittorrent v5 renamed pause -> stop; try v5 endpoint first when >=5 or fall back cleanly on 404.
	primary, fallback := "/api/v2/torrents/pause", "/api/v2/torrents/stop"
	if c.isV5OrNewer() {
		primary, fallback = fallback, primary
	}
	_, err := c.doWithReauth(ctx, http.MethodPost, primary, form)
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		_, err = c.doWithReauth(ctx, http.MethodPost, fallback, form)
	}
	return err
}

func (c *qBittorrentClient) ResumeTorrents(ctx context.Context, hashes []string) error {
	if len(hashes) == 0 {
		return nil
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))

	primary, fallback := "/api/v2/torrents/resume", "/api/v2/torrents/start"
	if c.isV5OrNewer() {
		primary, fallback = fallback, primary
	}
	_, err := c.doWithReauth(ctx, http.MethodPost, primary, form)
	if err != nil && strings.Contains(err.Error(), "HTTP 404") {
		_, err = c.doWithReauth(ctx, http.MethodPost, fallback, form)
	}
	return err
}

func (c *qBittorrentClient) SetForceStart(ctx context.Context, hashes []string, value bool) error {
	if len(hashes) == 0 {
		return nil
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))
	form.Set("value", strconv.FormatBool(value))
	_, err := c.doWithReauth(ctx, http.MethodPost, "/api/v2/torrents/setForceStart", form)
	return err
}

func (c *qBittorrentClient) DeleteTorrents(ctx context.Context, hashes []string, deleteFiles bool) error {
	if len(hashes) == 0 {
		return nil
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))
	form.Set("deleteFiles", strconv.FormatBool(deleteFiles))
	_, err := c.doWithReauth(ctx, http.MethodPost, "/api/v2/torrents/delete", form)
	return err
}

func (c *qBittorrentClient) AddTags(ctx context.Context, hashes []string, tags string) error {
	tags = strings.TrimSpace(tags)
	if len(hashes) == 0 || tags == "" {
		return nil
	}
	form := url.Values{}
	form.Set("hashes", strings.Join(hashes, "|"))
	form.Set("tags", tags)
	_, err := c.doWithReauth(ctx, http.MethodPost, "/api/v2/torrents/addTags", form)
	return err
}

func (c *qBittorrentClient) AddTorrent(ctx context.Context, req AddTorrentRequest) error {
	if strings.TrimSpace(req.URLs) == "" {
		return errors.New("请提供下载链接或磁力链接")
	}
	form := url.Values{}
	form.Set("urls", strings.TrimSpace(req.URLs))
	if strings.TrimSpace(req.SavePath) != "" {
		form.Set("savepath", strings.TrimSpace(req.SavePath))
		form.Set("autoTMM", "false")
	}
	if strings.TrimSpace(req.Category) != "" {
		form.Set("category", strings.TrimSpace(req.Category))
	}
	if strings.TrimSpace(req.Tags) != "" {
		form.Set("tags", strings.TrimSpace(req.Tags))
	}
	if req.Paused {
		form.Set("paused", "true")
		form.Set("stopped", "true")
	}
	_, err := c.doWithReauth(ctx, http.MethodPost, "/api/v2/torrents/add", form)
	return err
}

func (c *qBittorrentClient) Categories(ctx context.Context) ([]string, error) {
	data, err := c.doWithReauth(ctx, http.MethodGet, "/api/v2/torrents/categories", nil)
	if err != nil {
		return nil, err
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(raw))
	for k := range raw {
		names = append(names, k)
	}
	sort.Strings(names)
	return names, nil
}

func (c *qBittorrentClient) isV5OrNewer() bool {
	c.mu.Lock()
	ver := c.version
	c.mu.Unlock()
	ver = strings.TrimPrefix(strings.TrimSpace(ver), "v")
	if ver == "" {
		return false
	}
	majorStr, _, _ := strings.Cut(ver, ".")
	major, err := strconv.Atoi(majorStr)
	return err == nil && major >= 5
}

func (c *qBittorrentClient) doWithReauth(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	data, err := c.doRequest(ctx, method, path, form)
	if errors.Is(err, errForbidden) {
		if loginErr := c.Login(ctx); loginErr != nil {
			return nil, loginErr
		}
		return c.doRequest(ctx, method, path, form)
	}
	return data, err
}

func (c *qBittorrentClient) doRequest(ctx context.Context, method, path string, form url.Values) ([]byte, error) {
	var bodyReader io.Reader
	if form != nil {
		bodyReader = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return nil, err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Referer", c.baseURL)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("qBittorrent 请求失败：%v", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusForbidden {
		return nil, errForbidden
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("qBittorrent 返回异常 HTTP %d", resp.StatusCode)
	}
	return data, nil
}

func normalizeHostURL(raw string) (string, error) {
	text := strings.TrimSpace(raw)
	if text == "" {
		return "", errors.New("请填写 qBittorrent WebUI 地址")
	}
	if !strings.Contains(text, "://") {
		text = "http://" + text
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errors.New("qBittorrent 地址格式无效，例如 http://192.168.0.10:8080")
	}
	return strings.TrimRight(u.String(), "/"), nil
}
