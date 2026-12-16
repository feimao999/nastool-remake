package notify

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

type systemBasicSlice struct {
	HTTPProxy string `json:"httpProxy"`
}

// Service manages notification channels, delivery logs, and downloader-offline deduplication.
type Service struct {
	db            *db.DB
	offlineWindow time.Duration
	nowFn         func() time.Time

	mu                   sync.Mutex
	offlineActive        bool
	offlineCooldownUntil time.Time
	lastOfflineReason    string
}

// NewService constructs a notification service backed by SQLite.
func NewService(database *db.DB) *Service {
	return &Service{
		db:            database,
		offlineWindow: DefaultOfflineWindow,
		nowFn:         time.Now,
	}
}

// ListChannels returns all configured channels with secret tokens redacted.
func (s *Service) ListChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, name, type, enabled, events_json, config_json, created_at, updated_at
		FROM notification_channels
		ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []Channel{}
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, redactChannel(ch))
	}
	return out, rows.Err()
}

// CreateChannel persists a new notification channel.
func (s *Service) CreateChannel(ctx context.Context, input Channel) (Channel, error) {
	ch, err := s.normalizeInput(input, nil)
	if err != nil {
		return Channel{}, err
	}
	now := s.nowFn().UTC().Format(time.RFC3339)
	ch.ID = randomID()
	ch.CreatedAt = now
	ch.UpdatedAt = now

	eventsJSON, _ := json.Marshal(ch.Events)
	cfgJSON, _ := json.Marshal(ch.Config)
	_, err = s.db.SQL().ExecContext(ctx, `
		INSERT INTO notification_channels (id, name, type, enabled, events_json, config_json, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.Name, ch.Type, boolToInt(ch.Enabled), string(eventsJSON), string(cfgJSON), ch.CreatedAt, ch.UpdatedAt,
	)
	if err != nil {
		return Channel{}, err
	}
	return redactChannel(ch), nil
}

// UpdateChannel modifies an existing notification channel, preserving existing secrets when __UNCHANGED__.
func (s *Service) UpdateChannel(ctx context.Context, id string, input Channel) (Channel, error) {
	existing, err := s.getRawChannel(ctx, id)
	if err != nil {
		return Channel{}, err
	}
	ch, err := s.normalizeInput(input, &existing)
	if err != nil {
		return Channel{}, err
	}
	ch.ID = existing.ID
	ch.CreatedAt = existing.CreatedAt
	ch.UpdatedAt = s.nowFn().UTC().Format(time.RFC3339)

	eventsJSON, _ := json.Marshal(ch.Events)
	cfgJSON, _ := json.Marshal(ch.Config)
	_, err = s.db.SQL().ExecContext(ctx, `
		UPDATE notification_channels
		SET name = ?, type = ?, enabled = ?, events_json = ?, config_json = ?, updated_at = ?
		WHERE id = ?`,
		ch.Name, ch.Type, boolToInt(ch.Enabled), string(eventsJSON), string(cfgJSON), ch.UpdatedAt, ch.ID,
	)
	if err != nil {
		return Channel{}, err
	}
	return redactChannel(ch), nil
}

// DeleteChannel deletes a notification channel by ID.
func (s *Service) DeleteChannel(ctx context.Context, id string) error {
	_, err := s.db.SQL().ExecContext(ctx, `DELETE FROM notification_channels WHERE id = ?`, strings.TrimSpace(id))
	return err
}

// TestChannel sends a realistic preview notification (with poster unless simplified) through a saved channel ID.
func (s *Service) TestChannel(ctx context.Context, id string) (bool, error) {
	ch, err := s.getRawChannel(ctx, id)
	if err != nil {
		return false, err
	}
	eff := prepareChannelMessage(ch, s.buildSampleTestMessage(ctx, ch))
	if err := s.dispatchPrepared(ctx, ch, eff); err != nil {
		s.recordLog(ctx, ch, eff, "failed", err.Error())
		return IsChannelSimplified(ch.Config), err
	}
	s.recordLog(ctx, ch, eff, "sent", "")
	return IsChannelSimplified(ch.Config), nil
}

// TestDraftChannel validates and sends a realistic preview notification for unsaved channel form settings.
func (s *Service) TestDraftChannel(ctx context.Context, id string, input Channel) (bool, error) {
	var existing *Channel
	if strings.TrimSpace(id) != "" {
		if raw, err := s.getRawChannel(ctx, id); err == nil {
			existing = &raw
		}
	}
	ch, err := s.normalizeInput(input, existing)
	if err != nil {
		return false, err
	}
	eff := prepareChannelMessage(ch, s.buildSampleTestMessage(ctx, ch))
	return IsChannelSimplified(ch.Config), s.dispatchPrepared(ctx, ch, eff)
}

// ListLogs returns recent notification delivery records.
func (s *Service) ListLogs(ctx context.Context, limit int) ([]DeliveryLog, error) {
	if limit <= 0 || limit > 200 {
		limit = 80
	}
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, channel_id, channel_name, channel_type, event_type, title, message, status, error, created_at
		FROM notification_logs
		ORDER BY id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := []DeliveryLog{}
	for rows.Next() {
		var item DeliveryLog
		if err := rows.Scan(
			&item.ID, &item.ChannelID, &item.ChannelName, &item.ChannelType,
			&item.EventType, &item.Title, &item.Message, &item.Status, &item.Error, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// SendEvent broadcasts an event concurrently to every enabled channel subscribed to msg.Event.
func (s *Service) SendEvent(ctx context.Context, msg Message) {
	if s == nil || s.db == nil || strings.TrimSpace(msg.Title) == "" && strings.TrimSpace(msg.Text) == "" {
		return
	}
	channels, err := s.listRawChannels(ctx)
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, ch := range channels {
		if !ch.Enabled || !channelWantsEvent(ch, msg.Event) {
			continue
		}
		ch := ch
		wg.Add(1)
		go func() {
			defer wg.Done()
			eff := prepareChannelMessage(ch, msg)
			if err := s.dispatchPrepared(ctx, ch, eff); err != nil {
				slog.Warn("notify send failed", "channel", ch.Name, "type", ch.Type, "err", err)
				s.recordLog(ctx, ch, eff, "failed", err.Error())
			} else {
				s.recordLog(ctx, ch, eff, "sent", "")
			}
		}()
	}
	wg.Wait()
}

// NotifyDownloaderOffline emits an offline alert unless the same offline streak was already notified inside offlineWindow.
func (s *Service) NotifyDownloaderOffline(ctx context.Context, reason string) bool {
	if s == nil {
		return false
	}
	now := s.nowFn()
	cleanReason := strings.TrimSpace(reason)

	s.mu.Lock()
	if s.offlineActive && now.Before(s.offlineCooldownUntil) {
		s.mu.Unlock()
		return false
	}
	s.offlineActive = true
	s.offlineCooldownUntil = now.Add(s.offlineWindow)
	s.lastOfflineReason = cleanReason
	s.mu.Unlock()

	msgText := "qBittorrent 下载器当前无法连接，已进入 15 分钟重连冷却。"
	if cleanReason != "" {
		msgText += "\n原因：" + cleanReason
	}
	s.SendEvent(ctx, Message{
		Event:   EventOffline,
		Title:   "下载器离线告警",
		Text:    msgText,
		IsAlert: true,
	})
	return true
}

// NotifyDownloaderRecovered clears the offline dedup state when the downloader comes back online.
func (s *Service) NotifyDownloaderRecovered() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.offlineActive = false
	s.offlineCooldownUntil = time.Time{}
	s.lastOfflineReason = ""
	s.mu.Unlock()
}

// ResolveExternalImageURL converts raw TMDB paths ("/abc.jpg") or local "/api/media/tmdb-image?path=..."
// proxy URLs into externally reachable HTTPS image URLs suitable for Telegram and ntfy cards.
func ResolveExternalImageURL(rawPath, size string) string {
	p := strings.TrimSpace(rawPath)
	if p == "" {
		return ""
	}
	if size == "" {
		size = "w780"
	}
	if strings.Contains(p, "tmdb-image?") {
		if u, err := url.Parse(p); err == nil {
			if inner := strings.TrimSpace(u.Query().Get("path")); inner != "" {
				p = inner
			}
		}
	}
	lower := strings.ToLower(p)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return p
	}
	if strings.HasPrefix(p, "/") {
		return "https://image.tmdb.org/t/p/" + size + p
	}
	return ""
}

// IsChannelSimplified reports whether a channel has simplified text-only mode enabled.
func IsChannelSimplified(cfg map[string]string) bool {
	return strings.EqualFold(strings.TrimSpace(cfg["simplified"]), "true")
}

func prepareChannelMessage(ch Channel, msg Message) Message {
	out := msg
	if IsChannelSimplified(ch.Config) {
		out.Image = ""
		out.PosterImage = ""
		if strings.TrimSpace(msg.SimplifiedText) != "" {
			out.Text = strings.TrimSpace(msg.SimplifiedText)
		}
		return out
	}
	img := ResolveExternalImageURL(msg.Image, "w780")
	poster := ResolveExternalImageURL(msg.PosterImage, "w342")
	if img == "" && strings.TrimSpace(msg.PosterImage) != "" {
		img = ResolveExternalImageURL(msg.PosterImage, "w500")
	}
	out.Image = img
	out.PosterImage = poster
	return out
}

const fallbackTestPosterURL = "https://image.tmdb.org/t/p/w500/dqZENchTd7lp5zht7BdlqM7RBhD.jpg"

func (s *Service) buildSampleTestMessage(ctx context.Context, ch Channel) Message {
	title := "葬送的芙莉莲"
	year := "2023"
	mediaType := "anime"
	poster := ""
	backdrop := ""

	if s != nil && s.db != nil {
		_ = s.db.SQL().QueryRowContext(ctx, `
			SELECT title, year, media_type, poster_path, backdrop_path
			FROM tmdb_cache
			WHERE poster_path != '' OR backdrop_path != ''
			ORDER BY updated_at DESC LIMIT 1`,
		).Scan(&title, &year, &mediaType, &poster, &backdrop)

		if poster == "" && backdrop == "" {
			_ = s.db.SQL().QueryRowContext(ctx, `
				SELECT name, year, poster_url, backdrop_url
				FROM mikan_subscriptions
				WHERE poster_url != '' OR backdrop_url != ''
				ORDER BY updated_at DESC LIMIT 1`,
			).Scan(&title, &year, &poster, &backdrop)
			if poster != "" || backdrop != "" {
				mediaType = "anime"
			}
		}

		if poster == "" && backdrop == "" {
			_ = s.db.SQL().QueryRowContext(ctx, `
				SELECT name, year, media_type, poster_url
				FROM media_subscriptions
				WHERE poster_url != ''
				ORDER BY updated_at DESC LIMIT 1`,
			).Scan(&title, &year, &mediaType, &poster)
		}
	}

	if strings.TrimSpace(title) == "" {
		title = "葬送的芙莉莲"
		year = "2023"
		mediaType = "anime"
	}
	if strings.TrimSpace(poster) == "" && strings.TrimSpace(backdrop) == "" {
		poster = fallbackTestPosterURL
	}

	displayTitle := strings.TrimSpace(title)
	if strings.TrimSpace(year) != "" && !strings.Contains(displayTitle, "("+strings.TrimSpace(year)+")") {
		displayTitle = fmt.Sprintf("%s (%s)", displayTitle, strings.TrimSpace(year))
	}
	chLabel := strings.TrimSpace(ch.Name)
	if chLabel == "" {
		chLabel = strings.ToUpper(ch.Type)
	}

	var msgTitle, richText, simpleText string
	if strings.EqualFold(mediaType, "movie") {
		msgTitle = fmt.Sprintf("【测试预览】%s 已入库", displayTitle)
		richText = fmt.Sprintf("⭐ 评分：8.6 · 电影\n🎞️ 规格：2160p BluRay · WiKi\n📦 大小：18.40 GB（硬链接）\n🔔 渠道「%s」海报图文通知测试成功", chLabel)
		simpleText = fmt.Sprintf("WiKi，18.40 GB，2160p BluRay，类型：电影（渠道「%s」精简通知测试成功）", chLabel)
	} else {
		typeLabel := "动漫"
		if strings.EqualFold(mediaType, "tv") {
			typeLabel = "电视剧"
		}
		msgTitle = fmt.Sprintf("【测试预览】%s S01E01-E12 共12集 已入库", displayTitle)
		richText = fmt.Sprintf("⭐ 评分：8.8 · %s\n🎞️ 规格：1080p · VCB-Studio\n📦 总大小：8.65 GB（硬链接）\n🔔 渠道「%s」海报图文通知测试成功", typeLabel, chLabel)
		simpleText = fmt.Sprintf("VCB-Studio，8.65 GB，1080p，类型：%s（渠道「%s」精简通知测试成功）", typeLabel, chLabel)
	}

	banner := backdrop
	if strings.TrimSpace(banner) == "" {
		banner = poster
	}
	thumb := poster
	if strings.TrimSpace(thumb) == "" {
		thumb = backdrop
	}

	return Message{
		Event:          "test",
		Title:          msgTitle,
		Text:           richText,
		SimplifiedText: simpleText,
		Image:          banner,
		PosterImage:    thumb,
	}
}

func (s *Service) dispatchPrepared(ctx context.Context, ch Channel, msg Message) error {
	proxyURL := s.loadProxyURL(ctx)
	switch ch.Type {
	case ChannelNtfy:
		return sendNtfy(ctx, ch.Config, msg)
	case ChannelTelegram:
		return sendTelegram(ctx, ch.Config, proxyURL, msg)
	case ChannelWebhook:
		return sendWebhook(ctx, ch.Config, msg)
	default:
		return fmt.Errorf("不支持的通知类型：%s", ch.Type)
	}
}

func resolveNtfyTags(tagsRaw string, msg Message) []string {
	trimmed := strings.TrimSpace(tagsRaw)
	if trimmed != "" && !strings.EqualFold(trimmed, "rotating_light") {
		var custom []string
		for _, part := range strings.Split(trimmed, ",") {
			if t := strings.TrimSpace(part); t != "" {
				custom = append(custom, t)
			}
		}
		if len(custom) > 0 {
			return custom
		}
	}
	if msg.IsAlert || msg.Event == EventOffline {
		return []string{"rotating_light"}
	}
	switch msg.Event {
	case EventTransfer:
		return []string{"clapper", "white_check_mark"}
	case EventDownload:
		return []string{"arrow_down", "film_frames"}
	case EventSubscribe:
		return []string{"sparkles"}
	default:
		return []string{"clapper", "bell"}
	}
}

func sendNtfy(ctx context.Context, cfg map[string]string, msg Message) error {
	server := strings.TrimRight(strings.TrimSpace(cfg["server"]), "/")
	topic := strings.TrimSpace(cfg["topic"])
	token := strings.TrimSpace(cfg["token"])
	if server == "" || topic == "" {
		return errors.New("ntfy 需要填写服务器地址与主题 (topic)")
	}
	priority := 3
	if msg.IsAlert || msg.Event == EventOffline {
		priority = 4
	}
	if p, err := strconv.Atoi(strings.TrimSpace(cfg["priority"])); err == nil && p >= 1 && p <= 5 {
		priority = p
	}
	tags := resolveNtfyTags(cfg["tags"], msg)

	payload := map[string]any{
		"topic":    topic,
		"title":    msg.Title,
		"message":  msg.Text,
		"priority": priority,
		"tags":     tags,
	}
	if strings.TrimSpace(msg.Image) != "" {
		payload["attach"] = strings.TrimSpace(msg.Image)
		iconURL := strings.TrimSpace(msg.PosterImage)
		if iconURL == "" {
			iconURL = strings.TrimSpace(msg.Image)
		}
		payload["icon"] = iconURL
	}
	if strings.TrimSpace(msg.LinkURL) != "" {
		payload["click"] = strings.TrimSpace(msg.LinkURL)
	}
	raw, _ := json.Marshal(payload)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, server, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	cli := buildHTTPClient(server, "", 15*time.Second)
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("ntfy HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

func sendTelegram(ctx context.Context, cfg map[string]string, proxyURL string, msg Message) error {
	token := strings.TrimSpace(cfg["token"])
	chatID := strings.TrimSpace(cfg["chatId"])
	threadID := strings.TrimSpace(cfg["threadId"])
	domain := strings.TrimRight(strings.TrimSpace(cfg["botDomain"]), "/")
	if domain == "" {
		domain = "https://api.telegram.org"
	}
	if token == "" || chatID == "" {
		return errors.New("Telegram 需要填写 Bot Token 与 Chat ID")
	}

	mdEscaper := strings.NewReplacer(
		"[", `\[`,
		"_", `\_`,
		"*", `\*`,
		"`", "\\`",
	)
	escapedTitle := mdEscaper.Replace(msg.Title)
	escapedText := mdEscaper.Replace(msg.Text)

	caption := escapedTitle
	if escapedTitle != "" && escapedText != "" {
		caption = fmt.Sprintf("*%s*\n%s", escapedTitle, strings.ReplaceAll(escapedText, "\n\n", "\n"))
	} else if escapedText != "" {
		caption = escapedText
	}
	plainCaption := strings.TrimSpace(msg.Title)
	if plainCaption != "" && strings.TrimSpace(msg.Text) != "" {
		plainCaption = plainCaption + "\n" + strings.ReplaceAll(msg.Text, "\n\n", "\n")
	} else if strings.TrimSpace(msg.Text) != "" {
		plainCaption = msg.Text
	}
	if msg.Image != "" && msg.LinkURL != "" {
		caption += fmt.Sprintf("\n\n[查看详情](%s)", msg.LinkURL)
		plainCaption += "\n\n" + msg.LinkURL
	}

	activeProxy := ""
	if cfg["useProxy"] != "false" {
		activeProxy = proxyURL
	}
	cli := buildHTTPClient(domain, activeProxy, 15*time.Second)

	sendMethod := func(method string, payload map[string]any) error {
		if threadID != "" {
			payload["message_thread_id"] = threadID
		}
		endpoint := fmt.Sprintf("%s/bot%s/%s", domain, url.PathEscape(token), method)
		raw, _ := json.Marshal(payload)
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(raw))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := cli.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("Telegram HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		var tgRes struct {
			OK          bool   `json:"ok"`
			Description string `json:"description"`
		}
		if err := json.Unmarshal(body, &tgRes); err == nil && !tgRes.OK {
			return errors.New(tgRes.Description)
		}
		return nil
	}

	sendPhotoUpload := func(imageURL, capText, parseMode string) error {
		imgCli := buildHTTPClient(imageURL, activeProxy, 15*time.Second)
		imgReq, err := http.NewRequestWithContext(ctx, http.MethodGet, imageURL, nil)
		if err != nil {
			return err
		}
		imgResp, err := imgCli.Do(imgReq)
		if err != nil {
			return err
		}
		defer func() { _ = imgResp.Body.Close() }()
		if imgResp.StatusCode != http.StatusOK {
			return fmt.Errorf("fetch image HTTP %d", imgResp.StatusCode)
		}
		imgBytes, err := io.ReadAll(io.LimitReader(imgResp.Body, 8<<20))
		if err != nil || len(imgBytes) == 0 {
			return errors.New("empty image body")
		}

		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		_ = mw.WriteField("chat_id", chatID)
		_ = mw.WriteField("caption", capText)
		if parseMode != "" {
			_ = mw.WriteField("parse_mode", parseMode)
		}
		if threadID != "" {
			_ = mw.WriteField("message_thread_id", threadID)
		}
		fname := "poster.jpg"
		if u, uErr := url.Parse(imageURL); uErr == nil && path.Base(u.Path) != "" && path.Base(u.Path) != "/" {
			fname = path.Base(u.Path)
		}
		fw, err := mw.CreateFormFile("photo", fname)
		if err != nil {
			return err
		}
		if _, err := fw.Write(imgBytes); err != nil {
			return err
		}
		_ = mw.Close()

		endpoint := fmt.Sprintf("%s/bot%s/sendPhoto", domain, url.PathEscape(token))
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &buf)
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", mw.FormDataContentType())
		resp, err := cli.Do(req)
		if err != nil {
			return err
		}
		defer func() { _ = resp.Body.Close() }()
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("Telegram upload HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
		}
		return nil
	}

	if strings.HasPrefix(strings.ToLower(msg.Image), "http") {
		err := sendMethod("sendPhoto", map[string]any{
			"chat_id":    chatID,
			"photo":      msg.Image,
			"caption":    caption,
			"parse_mode": "Markdown",
		})
		if err == nil {
			return nil
		}
		if strings.Contains(strings.ToLower(err.Error()), "parse entities") {
			if plainErr := sendMethod("sendPhoto", map[string]any{
				"chat_id": chatID,
				"photo":   msg.Image,
				"caption": plainCaption,
			}); plainErr == nil {
				return nil
			}
		}
		// Fallback: download image via Nastool's proxy and upload directly to Telegram.
		if upErr := sendPhotoUpload(msg.Image, caption, "Markdown"); upErr == nil {
			return nil
		} else if strings.Contains(strings.ToLower(upErr.Error()), "parse entities") {
			if plainUpErr := sendPhotoUpload(msg.Image, plainCaption, ""); plainUpErr == nil {
				return nil
			}
		}
	}

	err := sendMethod("sendMessage", map[string]any{
		"chat_id":    chatID,
		"text":       caption,
		"parse_mode": "Markdown",
	})
	if err != nil && strings.Contains(err.Error(), "Telegram HTTP 400") {
		// Fallback to plain text if Markdown entity parsing fails on unusual filenames.
		return sendMethod("sendMessage", map[string]any{
			"chat_id": chatID,
			"text":    plainCaption,
		})
	}
	return err
}

func sendWebhook(ctx context.Context, cfg map[string]string, msg Message) error {
	rawURL := strings.TrimSpace(cfg["url"])
	method := strings.ToUpper(strings.TrimSpace(cfg["method"]))
	if method == "" {
		method = http.MethodPost
	}
	if method != http.MethodGet && method != http.MethodPost && method != http.MethodPut {
		return fmt.Errorf("不支持的 Webhook 请求方式：%s", method)
	}
	if rawURL == "" {
		return errors.New("Webhook 需要填写请求 URL")
	}

	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("Webhook URL 无效: %w", err)
	}

	queryMap := map[string]any{}
	if qRaw := strings.TrimSpace(cfg["queryParams"]); qRaw != "" {
		if err := json.Unmarshal([]byte(qRaw), &queryMap); err != nil {
			return fmt.Errorf("queryParams JSON 格式错误: %w", err)
		}
	}
	bodyMap := map[string]any{}
	if bRaw := strings.TrimSpace(cfg["jsonBody"]); bRaw != "" {
		if err := json.Unmarshal([]byte(bRaw), &bodyMap); err != nil {
			return fmt.Errorf("jsonBody JSON 格式错误: %w", err)
		}
	}

	mediaData := map[string]any{
		"title": msg.Title,
		"text":  msg.Text,
		"image": msg.Image,
		"url":   msg.LinkURL,
		"event": msg.Event,
	}

	q := u.Query()
	for k, v := range queryMap {
		q.Set(k, fmt.Sprint(v))
	}
	var reqBody io.Reader
	if method == http.MethodGet {
		for k, v := range mediaData {
			q.Set(k, fmt.Sprint(v))
		}
	} else {
		for k, v := range mediaData {
			bodyMap[k] = v
		}
		encoded, _ := json.Marshal(bodyMap)
		reqBody = bytes.NewReader(encoded)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, method, u.String(), reqBody)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if tok := strings.TrimSpace(cfg["token"]); tok != "" {
		req.Header.Set("Authorization", tok)
	}

	cli := buildHTTPClient(u.String(), "", 15*time.Second)
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("Webhook HTTP %d", resp.StatusCode)
	}
	return nil
}

func (s *Service) normalizeInput(input Channel, existing *Channel) (Channel, error) {
	chType := strings.ToLower(strings.TrimSpace(input.Type))
	if chType != ChannelNtfy && chType != ChannelTelegram && chType != ChannelWebhook {
		return Channel{}, fmt.Errorf("不支持的通知类型：%s", input.Type)
	}
	name := strings.TrimSpace(input.Name)
	if name == "" {
		name = strings.ToUpper(chType) + " 通知"
	}

	cfg := make(map[string]string, len(input.Config))
	for k, v := range input.Config {
		cfg[k] = strings.TrimSpace(v)
	}
	if cfg["token"] == SecretUnchangedMarker && existing != nil {
		cfg["token"] = existing.Config["token"]
	}

	events := make([]string, 0, len(input.Events))
	seen := make(map[string]struct{})
	for _, ev := range input.Events {
		clean := strings.ToLower(strings.TrimSpace(ev))
		if clean == "" {
			continue
		}
		if _, ok := seen[clean]; !ok {
			seen[clean] = struct{}{}
			events = append(events, clean)
		}
	}
	if len(events) == 0 {
		events = append([]string(nil), AllEvents...)
	}

	return Channel{
		Name:    name,
		Type:    chType,
		Enabled: input.Enabled,
		Events:  events,
		Config:  cfg,
	}, nil
}

func (s *Service) listRawChannels(ctx context.Context) ([]Channel, error) {
	rows, err := s.db.SQL().QueryContext(ctx, `
		SELECT id, name, type, enabled, events_json, config_json, created_at, updated_at
		FROM notification_channels
		ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []Channel
	for rows.Next() {
		ch, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, ch)
	}
	return out, rows.Err()
}

// RevealChannelToken returns the stored unredacted token for a notification channel.
func (s *Service) RevealChannelToken(ctx context.Context, id string) (string, error) {
	ch, err := s.getRawChannel(ctx, id)
	if err != nil {
		return "", err
	}
	return ch.Config["token"], nil
}

func (s *Service) getRawChannel(ctx context.Context, id string) (Channel, error) {
	row := s.db.SQL().QueryRowContext(ctx, `
		SELECT id, name, type, enabled, events_json, config_json, created_at, updated_at
		FROM notification_channels
		WHERE id = ?`, strings.TrimSpace(id))
	var ch Channel
	var enabledInt int
	var eventsJSON, cfgJSON string
	if err := row.Scan(&ch.ID, &ch.Name, &ch.Type, &enabledInt, &eventsJSON, &cfgJSON, &ch.CreatedAt, &ch.UpdatedAt); err != nil {
		return Channel{}, err
	}
	ch.Enabled = enabledInt == 1
	_ = json.Unmarshal([]byte(eventsJSON), &ch.Events)
	_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
	if ch.Config == nil {
		ch.Config = map[string]string{}
	}
	return ch, nil
}

func scanChannel(rows interface {
	Scan(dest ...any) error
}) (Channel, error) {
	var ch Channel
	var enabledInt int
	var eventsJSON, cfgJSON string
	if err := rows.Scan(&ch.ID, &ch.Name, &ch.Type, &enabledInt, &eventsJSON, &cfgJSON, &ch.CreatedAt, &ch.UpdatedAt); err != nil {
		return Channel{}, err
	}
	ch.Enabled = enabledInt == 1
	_ = json.Unmarshal([]byte(eventsJSON), &ch.Events)
	_ = json.Unmarshal([]byte(cfgJSON), &ch.Config)
	if ch.Config == nil {
		ch.Config = map[string]string{}
	}
	return ch, nil
}

func redactChannel(ch Channel) Channel {
	copied := make(map[string]string, len(ch.Config))
	for k, v := range ch.Config {
		copied[k] = v
	}
	ch.HasToken = strings.TrimSpace(copied["token"]) != ""
	if ch.HasToken {
		copied["token"] = SecretUnchangedMarker
	}
	ch.Config = copied
	return ch
}

func channelWantsEvent(ch Channel, ev string) bool {
	if ev == "" || ev == "test" {
		return true
	}
	for _, item := range ch.Events {
		if item == ev {
			return true
		}
	}
	return false
}

func (s *Service) recordLog(ctx context.Context, ch Channel, msg Message, status, errMsg string) {
	if s.db == nil {
		return
	}
	_, _ = s.db.SQL().ExecContext(ctx, `
		INSERT INTO notification_logs (channel_id, channel_name, channel_type, event_type, title, message, status, error, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		ch.ID, ch.Name, ch.Type, msg.Event, msg.Title, msg.Text, status, errMsg, s.nowFn().UTC().Format(time.RFC3339),
	)
	_, _ = s.db.SQL().ExecContext(ctx, `
		DELETE FROM notification_logs
		WHERE id NOT IN (SELECT id FROM notification_logs ORDER BY id DESC LIMIT 300)`)
}

func (s *Service) loadProxyURL(ctx context.Context) string {
	if s.db == nil {
		return ""
	}
	var cfg systemBasicSlice
	_, _ = s.db.GetConfig(ctx, "system.basic", &cfg)
	return strings.TrimSpace(cfg.HTTPProxy)
}

func buildHTTPClient(targetURL, proxyURL string, timeout time.Duration) *http.Client {
	transport := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 8 * time.Second}).DialContext,
	}
	if strings.TrimSpace(proxyURL) != "" && !isLocalTarget(targetURL) {
		if pu, err := url.Parse(strings.TrimSpace(proxyURL)); err == nil {
			transport.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Timeout: timeout, Transport: transport}
}

func isLocalTarget(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	h := strings.ToLower(u.Hostname())
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && (ip.IsLoopback() || ip.IsPrivate())
}

func randomID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func boolToInt(v bool) int {
	if v {
		return 1
	}
	return 0
}
