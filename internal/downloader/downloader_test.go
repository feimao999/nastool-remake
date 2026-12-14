package downloader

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

func TestQBittorrentOperationsAndV5Fallback(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var stopHits atomic.Int32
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
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"hash":     "abc123",
					"name":     "[Lilith-Raws] Frieren - 01",
					"size":     750000000,
					"progress": 0.45,
					"dlspeed":  1024000,
					"upspeed":  50000,
					"eta":      120,
					"state":    "downloading",
					"category": "anime",
					"tags":     "nastool",
					"save_path": "/downloads/anime",
					"added_on": 1700000000,
				},
			})
		case "/api/v2/torrents/categories":
			_ = json.NewEncoder(w).Encode(map[string]any{"anime": map[string]any{"savePath": "/downloads/anime"}})
		case "/api/v2/torrents/stop":
			stopHits.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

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
	if len(ov.Torrents) != 1 || ov.Torrents[0].Progress != 45 {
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
