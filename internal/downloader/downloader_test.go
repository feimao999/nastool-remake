package downloader

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestQBittorrentOperationsAndV5Fallback(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var stopHits atomic.Int32
	var infoPolls atomic.Int32
	var forceStartLastValue string
	curState := "forcedUP"
	curForced := true
	pendingState := ""
	pendingForced := false
	transitionAfterPolls := 0

	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_ = r.ParseForm()
			if r.FormValue("username") != "admin" || r.FormValue("password") != "qbpass" {
				_, _ = w.Write([]byte("Fails."))
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid-123"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.0.2"))
		case "/api/v2/sync/maindata":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"server_state": map[string]any{
					"dl_info_speed":      1024000,
					"up_info_speed":      256000,
					"free_space_on_disk": 500000000000,
				},
			})
		case "/api/v2/torrents/info":
			mu.Lock()
			if transitionAfterPolls > 0 {
				infoPolls.Add(1)
				transitionAfterPolls--
				if transitionAfterPolls == 0 && pendingState != "" {
					curState = pendingState
					curForced = pendingForced
					pendingState = ""
				}
			}
			st, fc := curState, curForced
			mu.Unlock()
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"hash":        "abc123",
					"name":        "[Lilith-Raws] Frieren - 01",
					"size":        750000000,
					"progress":    0.45,
					"dlspeed":     1024000,
					"upspeed":     50000,
					"eta":         120,
					"state":       st,
					"force_start": fc,
					"category":    "anime",
					"tags":        "nastool",
					"save_path":   "/downloads/anime",
					"added_on":    1700000000,
				},
			})
		case "/api/v2/torrents/categories":
			_ = json.NewEncoder(w).Encode(map[string]any{"anime": map[string]any{"savePath": "/downloads/anime"}})
		case "/api/v2/torrents/stop":
			stopHits.Add(1)
			mu.Lock()
			pendingState = "stoppedUP"
			pendingForced = false
			transitionAfterPolls = 2
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/setForceStart":
			_ = r.ParseForm()
			mu.Lock()
			forceStartLastValue = r.FormValue("hashes") + ":" + r.FormValue("value")
			if r.FormValue("value") == "true" {
				curState = "forcedUP"
				curForced = true
			} else {
				curState = "stalledUP"
				curForced = false
			}
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	oldInit, oldPoll := actionSettleInitialDelay, actionSettlePollInterval
	actionSettleInitialDelay = 5 * time.Millisecond
	actionSettlePollInterval = 10 * time.Millisecond
	defer func() {
		actionSettleInitialDelay = oldInit
		actionSettlePollInterval = oldPoll
	}()

	svc := NewService(database)
	ctx := context.Background()
	if _, err := svc.SaveConfig(ctx, Config{
		Enable:   true,
		Host:     srv.URL,
		Username: "admin",
		Password: "qbpass",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	ov := svc.Overview(ctx, "")
	if !ov.Status.Online || ov.Status.Version != "v5.0.2" {
		t.Fatalf("expected online v5.0.2, got %+v", ov.Status)
	}
	if len(ov.Torrents) != 1 || ov.Torrents[0].Progress != 45 || !ov.Torrents[0].ForceStart {
		t.Fatalf("unexpected torrents: %+v", ov.Torrents)
	}
	if ov.Status.FreeDiskBytes != 500000000000 {
		t.Fatalf("unexpected free disk bytes: %d", ov.Status.FreeDiskBytes)
	}

	if err := svc.ControlTorrents(ctx, "pause", []string{"abc123"}, false); err != nil {
		t.Fatalf("ControlTorrents(pause): %v", err)
	}
	if stopHits.Load() != 1 {
		t.Fatalf("expected v5 /torrents/stop hit once, got %d", stopHits.Load())
	}
	if infoPolls.Load() < 2 {
		t.Fatalf("expected ControlTorrents(pause) to wait until stoppedUP settled, got polls=%d", infoPolls.Load())
	}
	mu.Lock()
	settledState := curState
	mu.Unlock()
	if settledState != "stoppedUP" {
		t.Fatalf("expected settled state stoppedUP, got %q", settledState)
	}
	if err := svc.ControlTorrents(ctx, "force_start", []string{"abc123"}, false); err != nil {
		t.Fatalf("ControlTorrents(force_start): %v", err)
	}
	if forceStartLastValue != "abc123:true" {
		t.Fatalf("expected setForceStart abc123:true, got %q", forceStartLastValue)
	}
	if err := svc.ControlTorrents(ctx, "unforce_start", []string{"abc123"}, false); err != nil {
		t.Fatalf("ControlTorrents(unforce_start): %v", err)
	}
	if forceStartLastValue != "abc123:false" {
		t.Fatalf("expected setForceStart abc123:false, got %q", forceStartLastValue)
	}
}

func TestReconnectCooldownAndManualOverride(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var online atomic.Bool
	var loginAttempts atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !online.Load() {
			http.Error(w, "down", http.StatusForbidden)
			return
		}
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginAttempts.Add(1)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		case "/api/v2/sync/maindata":
			_, _ = w.Write([]byte(`{"server_state":{}}`))
		case "/api/v2/torrents/categories":
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	now := time.Now()
	svc := NewService(database)
	svc.nowFn = func() time.Time { return now }

	ctx := context.Background()
	if _, err := svc.SaveConfig(ctx, Config{
		Enable:   true,
		Host:     srv.URL,
		Username: "admin",
		Password: "pwd",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	// Turn server down (close or return forbidden -> login fails)
	srv.Close()
	ov1 := svc.Overview(ctx, "")
	if ov1.Status.Online {
		t.Fatalf("expected offline")
	}

	// Second call 1 minute later must stay in cooldown without touching network
	now = now.Add(1 * time.Minute)
	ov2 := svc.Overview(ctx, "")
	if !ov2.Status.InCooldown || ov2.Status.RetryAfterSeconds <= 0 {
		t.Fatalf("expected InCooldown=true, got %+v", ov2.Status)
	}

	// Start a fresh online server at same config URL -> manual Reconnect clears cooldown
	srv2 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			loginAttempts.Add(1)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/torrents/info":
			_, _ = w.Write([]byte("[]"))
		case "/api/v2/sync/maindata":
			_, _ = w.Write([]byte(`{"server_state":{}}`))
		case "/api/v2/torrents/categories":
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv2.Close()

	_, _ = svc.SaveConfig(ctx, Config{Enable: true, Host: srv2.URL, Username: "admin", Password: "pwd"})
	// Trigger failure state manually then clear via Reconnect
	svc.enterCooldown(context.DeadlineExceeded)
	ovCooldown := svc.Overview(ctx, "")
	if !ovCooldown.Status.InCooldown {
		t.Fatalf("expected cooldown before Reconnect")
	}

	st := svc.Reconnect(ctx)
	if !st.Online || st.InCooldown {
		t.Fatalf("expected Reconnect to clear cooldown and succeed, got %+v", st)
	}
	if loginAttempts.Load() == 0 {
		t.Fatalf("expected login attempt after Reconnect")
	}
}

func TestLightSpeedStatsAndIsolationAndMonitor(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var infoHits atomic.Int32
	var maindataHits atomic.Int32
	var transferInfoHits atomic.Int32
	var lastTagQuery string
	var addedTags string
	var deletedHashes string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid-1"})
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v5.0.0"))
		case "/api/v2/transfer/info":
			transferInfoHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"dl_info_speed": 2048000,
				"up_info_speed": 512000,
			})
		case "/api/v2/sync/maindata":
			maindataHits.Add(1)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"server_state": map[string]any{"dl_info_speed": 2048000, "up_info_speed": 512000},
			})
		case "/api/v2/torrents/categories":
			_, _ = w.Write([]byte(`{}`))
		case "/api/v2/torrents/info":
			infoHits.Add(1)
			lastTagQuery = r.URL.Query().Get("tag")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"hash":         "h1",
					"name":         "Anime S01E01",
					"size":         1000,
					"progress":     1.0,
					"state":        "uploading",
					"tags":         "nastool_R",
					"save_path":    "/downloads/anime",
					"content_path": "/downloads/anime/Anime S01E01.mkv",
				},
				{
					"hash":         "h2",
					"name":         "Software ISO",
					"size":         2000,
					"progress":     1.0,
					"state":        "uploading",
					"tags":         "nastool_R",
					"save_path":    "/downloads/software",
					"content_path": "/downloads/software/ubuntu.iso",
				},
				{
					"hash":         "h3",
					"name":         "Already Organized",
					"size":         1000,
					"progress":     1.0,
					"state":        "uploading",
					"tags":         "nastool_R, 已整理",
					"save_path":    "/downloads/anime",
					"content_path": "/downloads/anime/Done.mkv",
				},
			})
		case "/api/v2/torrents/addTags":
			_ = r.ParseForm()
			addedTags = r.FormValue("hashes") + ":" + r.FormValue("tags")
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			deletedHashes = r.FormValue("hashes") + ":" + r.FormValue("deleteFiles")
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := NewService(database)
	ctx := context.Background()
	saved, err := svc.SaveClientConfig(ctx, Config{
		Name:        "主力QB",
		Enable:      true,
		Host:        srv.URL,
		Username:    "admin",
		Password:    "pwd",
		DefaultTags: "nastool_R",
		Monitor:     true,
		OnlyNastool: true,
		MatchPath:   true,
		DownloadDirs: []DownloadDirRule{
			{MediaType: "anime", SavePath: "/downloads/anime", ContainerPath: "/mnt/anime"},
		},
	})
	if err != nil {
		t.Fatalf("SaveClientConfig: %v", err)
	}

	// 1. LightSpeedStats must ONLY call /api/v2/transfer/info
	spd := svc.LightSpeedStats(ctx, saved.ID)
	if !spd.Online || spd.DownloadSpeed != 2048000 || spd.UploadSpeed != 512000 {
		t.Fatalf("unexpected speed stats: %+v", spd)
	}
	if transferInfoHits.Load() != 1 || infoHits.Load() != 0 || maindataHits.Load() != 0 {
		t.Fatalf("expected only transfer/info hit; got transferInfo=%d torrentsInfo=%d maindata=%d",
			transferInfoHits.Load(), infoHits.Load(), maindataHits.Load())
	}

	// 2. Overview honors OnlyNastool (tag=nastool_R) & MatchPath (drops /downloads/software)
	ov := svc.OverviewForClient(ctx, saved.ID, "all", false)
	if lastTagQuery != "nastool_R" {
		t.Fatalf("expected qBittorrent query tag=nastool_R, got %q", lastTagQuery)
	}
	if len(ov.Torrents) != 2 {
		t.Fatalf("expected 2 torrents matching /downloads/anime, got %d (%+v)", len(ov.Torrents), ov.Torrents)
	}

	// 3. RunMonitorTransfer skips h3 (已整理) and h2 (outside MatchPath), translates h1 -> /mnt/anime/..., adds 已整理 tag
	var transferredSrc string
	rep, err := svc.RunMonitorTransfer(ctx, saved.ID, func(_ context.Context, task MonitorTask) MonitorTransferOutcome {
		transferredSrc = task.SourcePath
		return MonitorTransferOutcome{Succeeded: true}
	})
	if err != nil {
		t.Fatalf("RunMonitorTransfer: %v", err)
	}
	if rep.MatchedTasks != 1 || rep.Succeeded != 1 {
		t.Fatalf("expected 1 matched & 1 succeeded, got %+v", rep)
	}
	if transferredSrc != "/mnt/anime/Anime S01E01.mkv" {
		t.Fatalf("expected translated container path /mnt/anime/Anime S01E01.mkv, got %q", transferredSrc)
	}
	if addedTags != "h1:已整理" {
		t.Fatalf("expected h1 tagged 已整理, got %q", addedTags)
	}

	// 4. Move mode deletes torrent + files
	_, err = svc.SaveClientConfig(ctx, Config{
		ID:           saved.ID,
		Name:         "主力QB",
		Enable:       true,
		Host:         srv.URL,
		Username:     "admin",
		Password:     SecretUnchangedMarker,
		DefaultTags:  "nastool_R",
		Monitor:      true,
		TransferMode: "move",
		OnlyNastool:  true,
		MatchPath:    true,
		DownloadDirs: []DownloadDirRule{
			{MediaType: "anime", SavePath: "/downloads/anime", ContainerPath: "/mnt/anime"},
		},
	})
	if err != nil {
		t.Fatalf("SaveClientConfig move mode: %v", err)
	}
	_, err = svc.RunMonitorTransfer(ctx, saved.ID, func(_ context.Context, task MonitorTask) MonitorTransferOutcome {
		return MonitorTransferOutcome{Succeeded: true}
	})
	if err != nil {
		t.Fatalf("RunMonitorTransfer move: %v", err)
	}
	if deletedHashes != "h1:true" {
		t.Fatalf("expected deleteFiles=true for move mode, got %q", deletedHashes)
	}
}

func TestForceStartSettleCheckAndOfflineNotifyToggle(t *testing.T) {
	// 1. force_start must NOT settle while state text is still stalledUP even if forceStart bool flipped early.
	if torrentsSettledForAction("force_start", []string{"h1"}, []TorrentItem{
		{Hash: "h1", ForceStart: true, State: "stalledUP"},
	}) {
		t.Fatalf("expected force_start to keep waiting while state is still stalledUP")
	}
	if !torrentsSettledForAction("force_start", []string{"h1"}, []TorrentItem{
		{Hash: "h1", ForceStart: true, State: "forcedUP"},
	}) {
		t.Fatalf("expected force_start to settle once state reaches forcedUP")
	}
	if torrentsSettledForAction("unforce_start", []string{"h1"}, []TorrentItem{
		{Hash: "h1", ForceStart: false, State: "forcedUP"},
	}) {
		t.Fatalf("expected unforce_start to keep waiting while state is still forcedUP")
	}
	if !torrentsSettledForAction("unforce_start", []string{"h1"}, []TorrentItem{
		{Hash: "h1", ForceStart: false, State: "stalledUP"},
	}) {
		t.Fatalf("expected unforce_start to settle once state is stalledUP")
	}

	// 2. OfflineNotify defaults to true, and setting false suppresses offline hook.
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	svc := NewService(database)
	var hits atomic.Int32
	svc.SetOfflineHooks(func(_ string) {
		hits.Add(1)
	}, nil)

	view, err := svc.GetMultiConfigView(ctx)
	if err != nil || !view.OfflineNotify {
		t.Fatalf("expected OfflineNotify default true, got %+v err=%v", view, err)
	}
	svc.enterClientCooldown("default", context.DeadlineExceeded)
	if hits.Load() != 1 {
		t.Fatalf("expected offline hook called once when enabled, got %d", hits.Load())
	}

	off := false
	view, err = svc.SaveMultiSettings(ctx, "", 300, 10, 120, &off)
	if err != nil || view.OfflineNotify {
		t.Fatalf("expected OfflineNotify=false after save, got %+v err=%v", view, err)
	}
	svc.enterClientCooldown("default", context.DeadlineExceeded)
	if hits.Load() != 1 {
		t.Fatalf("expected offline hook suppressed when disabled, got %d", hits.Load())
	}
}
