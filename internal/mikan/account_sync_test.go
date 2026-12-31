package mikan

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestExtractMikanToken(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"https://mikanani.me/RSS/MyBangumi?token=abc%2Bdef%3d", "abc+def="},
		{"https://mikanime.tv/RSS/MyBangumi?foo=1&token=xyz123%3D&bar=2", "xyz123="},
		{"abc+def%3d", "abc+def="},
		{"rawToken==", "rawToken=="},
		{"  ", ""},
	}
	for _, tc := range cases {
		if got := ExtractMikanToken(tc.in); got != tc.want {
			t.Fatalf("ExtractMikanToken(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestAccountSyncFlowAndAutoPrune(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var mu sync.Mutex
	remoteSubs := []map[string]any{
		{
			"bangumiId":         4059,
			"bangumiTitle":      "FX战士久留美",
			"bangumiCoverUrl":   "/images/Bangumi/202610/fd74ed32.jpg",
			"subtitleGroupId":   1236,
			"subtitleGroupName": "绿茶字幕组",
			"language":          "ALL",
		},
		{
			"bangumiId":         3178,
			"bangumiTitle":      "16bit的感动",
			"bangumiCoverUrl":   "/images/Bangumi/202310/758b5950.jpg",
			"subtitleGroupId":   370,
			"subtitleGroupName": "LoliHouse",
			"language":          "ALL",
		},
	}

	mikanSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/subscriptions":
			if r.URL.Query().Get("token") != "tok+123=" {
				http.NotFound(w, r)
				return
			}
			mu.Lock()
			items := append([]map[string]any(nil), remoteSubs...)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items":   items,
				"page":    1,
				"total":   len(items),
				"hasMore": false,
			})
		case "/api/v1/bangumi":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"items": []map[string]any{
					{
						"id":      4059,
						"seasons": []map[string]any{{"year": 2026, "season": "秋"}},
					},
				},
			})
		case "/RSS/Bangumi":
			w.Header().Set("Content-Type", "application/xml")
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?><rss version="2.0"><channel><title>Mikan Project</title></channel></rss>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer mikanSrv.Close()

	svc := NewService(database, nil, nil, nil)
	svc.mikanAPIBaseURL = mikanSrv.URL
	ctx := context.Background()

	// 1. Save config with full RSS URL
	cfg, err := svc.SaveAccountSyncConfig(ctx, AccountSyncConfig{
		Enabled:       true,
		Token:         "https://mikanani.me/RSS/MyBangumi?token=tok%2B123%3d",
		AutoSync:      true,
		IntervalHours: 24,
	})
	if err != nil {
		t.Fatalf("SaveAccountSyncConfig: %v", err)
	}
	if cfg.Token != "tok+123=" || cfg.Initialized {
		t.Fatalf("unexpected saved cfg: %+v", cfg)
	}

	// 2. Incremental sync before initialization must request init
	initGuard, err := svc.SyncAccountSubscriptions(ctx, AccountSyncRequest{Mode: "incremental"})
	if err != nil || !initGuard.NeedsInit {
		t.Fatalf("expected NeedsInit=true before init, got %+v err=%v", initGuard, err)
	}

	// 3. Preview classifies current season vs 2023 old anime
	prev, err := svc.PreviewAccountSubscriptions(ctx)
	if err != nil {
		t.Fatalf("PreviewAccountSubscriptions: %v", err)
	}
	if prev.Total != 2 || prev.CurrentSeasonCount != 1 || prev.CurrentSeasonLabel != "2026 秋" || prev.PendingCount != 2 {
		t.Fatalf("unexpected preview: %+v", prev)
	}
	if prev.Items[0].BangumiID != "4059" || !prev.Items[0].InCurrentSeason || prev.Items[0].Year != "2026" {
		t.Fatalf("expected current season item first, got %+v", prev.Items[0])
	}
	if prev.Items[1].Year != "2023" || prev.Items[1].InCurrentSeason {
		t.Fatalf("expected 2023 old item second, got %+v", prev.Items[1])
	}

	// 4. First-time import_current_season imports 4059 and ignores 3178
	res, err := svc.SyncAccountSubscriptions(ctx, AccountSyncRequest{Mode: "import_current_season"})
	if err != nil {
		t.Fatalf("import_current_season: %v", err)
	}
	if res.Added != 1 || res.Ignored != 1 || !res.Config.Initialized {
		t.Fatalf("unexpected import_current_season result: %+v", res)
	}

	// 5. Incremental refresh with no new remote items adds 0
	res2, err := svc.SyncAccountSubscriptions(ctx, AccountSyncRequest{Mode: "incremental"})
	if err != nil || res2.Added != 0 {
		t.Fatalf("expected 0 added on unchanged remote, got %+v err=%v", res2, err)
	}

	// 6. User subscribes a brand-new anime on Mikan web -> incremental refresh adds only the new one
	mu.Lock()
	remoteSubs = append(remoteSubs, map[string]any{
		"bangumiId":         4119,
		"bangumiTitle":      "PSYREN",
		"bangumiCoverUrl":   "/images/Bangumi/202610/2fe3f9ae.jpg",
		"subtitleGroupId":   370,
		"subtitleGroupName": "LoliHouse",
		"language":          "ALL",
	})
	mu.Unlock()

	res3, err := svc.SyncAccountSubscriptions(ctx, AccountSyncRequest{Mode: "incremental"})
	if err != nil || res3.Added != 1 {
		t.Fatalf("expected 1 newly added sub, got %+v err=%v", res3, err)
	}

	// 7. User unsubscribes ignored 3178 on Mikan -> preview prunes it from IgnoredKeys -> re-subscribing makes it pending again
	mu.Lock()
	remoteSubs = []map[string]any{remoteSubs[0], remoteSubs[2]}
	mu.Unlock()
	if _, err := svc.PreviewAccountSubscriptions(ctx); err != nil {
		t.Fatalf("preview prune: %v", err)
	}

	mu.Lock()
	remoteSubs = append(remoteSubs, map[string]any{
		"bangumiId":         3178,
		"bangumiTitle":      "16bit的感动",
		"bangumiCoverUrl":   "/images/Bangumi/202310/758b5950.jpg",
		"subtitleGroupId":   370,
		"subtitleGroupName": "LoliHouse",
		"language":          "ALL",
	})
	mu.Unlock()
	prevRe, err := svc.PreviewAccountSubscriptions(ctx)
	if err != nil || prevRe.PendingCount != 1 {
		t.Fatalf("expected re-subscribed 3178 to become pending again, got %+v err=%v", prevRe, err)
	}
}
