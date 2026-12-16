package notify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestChannelsSendAndSecretPreservation(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database)
	ctx := context.Background()

	var ntfyGot map[string]any
	var ntfyAuth string
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ntfyAuth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&ntfyGot)
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfySrv.Close()

	var whGot map[string]any
	whSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&whGot)
		w.WriteHeader(http.StatusOK)
	}))
	defer whSrv.Close()

	var tgCalls atomic.Int32
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tgCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tgSrv.Close()

	chNtfy, err := svc.CreateChannel(ctx, Channel{
		Name:    "Ntfy测试",
		Type:    ChannelNtfy,
		Enabled: true,
		Events:  []string{EventDownload},
		Config:  map[string]string{"server": ntfySrv.URL, "topic": "nas-alert", "token": "tk_secret", "priority": "5"},
	})
	if err != nil || !chNtfy.HasToken || chNtfy.Config["token"] != SecretUnchangedMarker {
		t.Fatalf("unexpected created ntfy channel: %+v err=%v", chNtfy, err)
	}

	// Update keeping secret unchanged
	updatedNtfy, err := svc.UpdateChannel(ctx, chNtfy.ID, Channel{
		Name:    "Ntfy更新",
		Type:    ChannelNtfy,
		Enabled: true,
		Events:  []string{EventDownload, EventTransfer},
		Config:  map[string]string{"server": ntfySrv.URL, "topic": "nas-alert", "token": SecretUnchangedMarker, "priority": "4"},
	})
	if err != nil || !updatedNtfy.HasToken {
		t.Fatalf("update ntfy failed: %v", err)
	}

	if _, err := svc.CreateChannel(ctx, Channel{
		Name:    "TG测试",
		Type:    ChannelTelegram,
		Enabled: true,
		Events:  []string{EventTransfer},
		Config:  map[string]string{"botDomain": tgSrv.URL, "token": "bot123", "chatId": "999"},
	}); err != nil {
		t.Fatalf("create tg channel: %v", err)
	}

	if _, err := svc.CreateChannel(ctx, Channel{
		Name:    "Hook测试",
		Type:    ChannelWebhook,
		Enabled: true,
		Events:  []string{EventDownload},
		Config:  map[string]string{"url": whSrv.URL, "method": "POST", "jsonBody": `{"tag":"media"}`},
	}); err != nil {
		t.Fatalf("create webhook channel: %v", err)
	}

	svc.SendEvent(ctx, Message{Event: EventDownload, Title: "推送成功", Text: "新番更新"})
	if ntfyAuth != "Bearer tk_secret" || ntfyGot["topic"] != "nas-alert" {
		t.Fatalf("expected ntfy payload & secret token preserved, got auth=%q body=%v", ntfyAuth, ntfyGot)
	}
	if whGot["tag"] != "media" || whGot["title"] != "推送成功" {
		t.Fatalf("expected merged webhook body, got %v", whGot)
	}
	if tgCalls.Load() != 0 {
		t.Fatalf("telegram channel should not receive EventDownload, got %d", tgCalls.Load())
	}

	svc.SendEvent(ctx, Message{Event: EventTransfer, Title: "整理完成", Text: "共 3 个文件"})
	if tgCalls.Load() != 1 {
		t.Fatalf("expected 1 telegram delivery for EventTransfer, got %d", tgCalls.Load())
	}
}

func TestRichPosterAndSimplifiedModesAndPosterTest(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database)
	ctx := context.Background()

	var ntfyPayloads []map[string]any
	ntfySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		ntfyPayloads = append(ntfyPayloads, p)
		w.WriteHeader(http.StatusOK)
	}))
	defer ntfySrv.Close()

	var tgPaths []string
	var tgPayloads []map[string]any
	tgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tgPaths = append(tgPaths, r.URL.Path)
		var p map[string]any
		_ = json.NewDecoder(r.Body).Decode(&p)
		tgPayloads = append(tgPayloads, p)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tgSrv.Close()

	// 1) Rich channels (default simplified=false)
	richTG, err := svc.CreateChannel(ctx, Channel{
		Name:    "TG海报",
		Type:    ChannelTelegram,
		Enabled: true,
		Events:  []string{EventTransfer},
		Config:  map[string]string{"botDomain": tgSrv.URL, "token": "bot1", "chatId": "100"},
	})
	if err != nil {
		t.Fatalf("create rich tg: %v", err)
	}
	richNtfy, err := svc.CreateChannel(ctx, Channel{
		Name:    "Ntfy海报",
		Type:    ChannelNtfy,
		Enabled: true,
		Events:  []string{EventTransfer},
		Config:  map[string]string{"server": ntfySrv.URL, "topic": "media", "tags": "rotating_light"},
	})
	if err != nil {
		t.Fatalf("create rich ntfy: %v", err)
	}

	svc.SendEvent(ctx, Message{
		Event:          EventTransfer,
		Title:          "葬送的芙莉莲 (2023) S01E01-E12 共12集 已入库",
		Text:           "⭐ 评分：8.8 · 动漫\n🎞️ 规格：1080p · VCB-Studio\n📦 总大小：8.65 GB（硬链接）",
		SimplifiedText: "VCB-Studio，8.65 GB，1080p，类型：动漫",
		Image:          "/backdrop.jpg",
		PosterImage:    "/api/media/tmdb-image?path=%2Fposter.jpg",
	})

	if len(tgPaths) != 1 || tgPaths[0] != "/botbot1/sendPhoto" {
		t.Fatalf("expected Telegram sendPhoto for rich mode, got paths=%v", tgPaths)
	}
	if tgPayloads[0]["photo"] != "https://image.tmdb.org/t/p/w780/backdrop.jpg" {
		t.Fatalf("unexpected Telegram photo URL: %v", tgPayloads[0]["photo"])
	}
	if len(ntfyPayloads) != 1 {
		t.Fatalf("expected 1 ntfy payload, got %d", len(ntfyPayloads))
	}
	if ntfyPayloads[0]["attach"] != "https://image.tmdb.org/t/p/w780/backdrop.jpg" ||
		ntfyPayloads[0]["icon"] != "https://image.tmdb.org/t/p/w342/poster.jpg" {
		t.Fatalf("expected ntfy attach & icon URLs, got %+v", ntfyPayloads[0])
	}

	// TestChannel in rich mode sends poster preview
	simp, err := svc.TestChannel(ctx, richTG.ID)
	if err != nil || simp {
		t.Fatalf("TestChannel richTG failed: simp=%v err=%v", simp, err)
	}
	if len(tgPaths) != 2 || tgPaths[1] != "/botbot1/sendPhoto" {
		t.Fatalf("expected TestChannel richTG to use sendPhoto, got %v", tgPaths)
	}

	// 2) Switch both channels to simplified=true -> no poster, uses SimplifiedText
	tgPaths = nil
	tgPayloads = nil
	ntfyPayloads = nil

	_, _ = svc.UpdateChannel(ctx, richTG.ID, Channel{
		Name:    "TG精简",
		Type:    ChannelTelegram,
		Enabled: true,
		Events:  []string{EventTransfer},
		Config:  map[string]string{"botDomain": tgSrv.URL, "token": SecretUnchangedMarker, "chatId": "100", "simplified": "true"},
	})
	_, _ = svc.UpdateChannel(ctx, richNtfy.ID, Channel{
		Name:    "Ntfy精简",
		Type:    ChannelNtfy,
		Enabled: true,
		Events:  []string{EventTransfer},
		Config:  map[string]string{"server": ntfySrv.URL, "topic": "media", "simplified": "true"},
	})

	svc.SendEvent(ctx, Message{
		Event:          EventTransfer,
		Title:          "葬送的芙莉莲 (2023) S01E01-E12 共12集 已入库",
		Text:           "⭐ 评分：8.8 · 动漫",
		SimplifiedText: "VCB-Studio，8.65 GB，1080p，类型：动漫",
		Image:          "/backdrop.jpg",
		PosterImage:    "/poster.jpg",
	})

	if len(tgPaths) != 1 || tgPaths[0] != "/botbot1/sendMessage" {
		t.Fatalf("expected Telegram sendMessage (no poster) in simplified mode, got %v", tgPaths)
	}
	if _, hasAttach := ntfyPayloads[0]["attach"]; hasAttach {
		t.Fatalf("expected ntfy simplified mode to omit attach, got %+v", ntfyPayloads[0])
	}
	if ntfyPayloads[0]["message"] != "VCB-Studio，8.65 GB，1080p，类型：动漫" {
		t.Fatalf("expected ntfy simplified message body, got %v", ntfyPayloads[0]["message"])
	}

	simp, err = svc.TestChannel(ctx, richNtfy.ID)
	if err != nil || !simp {
		t.Fatalf("TestChannel simplified ntfy failed: simp=%v err=%v", simp, err)
	}
}

func TestDownloaderOfflineDedupAndRecovery(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database)
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	svc.nowFn = func() time.Time { return now }

	var sent atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		sent.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	ctx := context.Background()
	_, err = svc.CreateChannel(ctx, Channel{
		Name:    "离线监控",
		Type:    ChannelWebhook,
		Enabled: true,
		Events:  []string{EventOffline},
		Config:  map[string]string{"url": srv.URL, "method": "POST"},
	})
	if err != nil {
		t.Fatalf("create channel: %v", err)
	}

	if !svc.NotifyDownloaderOffline(ctx, "connection refused") {
		t.Fatalf("first offline alert should fire")
	}
	now = now.Add(3 * time.Minute)
	if svc.NotifyDownloaderOffline(ctx, "connection refused") {
		t.Fatalf("second offline alert within 15m window should be deduped")
	}
	if sent.Load() != 1 {
		t.Fatalf("expected 1 alert during cooldown, got %d", sent.Load())
	}

	// Simulate recovery + new offline episode
	svc.NotifyDownloaderRecovered()
	if !svc.NotifyDownloaderOffline(ctx, "timeout") {
		t.Fatalf("after recovery, next offline alert should fire immediately")
	}
	if sent.Load() != 2 {
		t.Fatalf("expected 2 alerts total after recovery, got %d", sent.Load())
	}
}
