package subscribe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

func TestSubscriptionsAndCustomRSSTask(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search/tv":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 999, "name": "庆余年", "first_air_date": "2024-05-16", "original_language": "zh"},
				},
			})
		case "/tv/999":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 999, "name": "庆余年", "first_air_date": "2024-05-16", "poster_path": "/qyn.jpg",
				"original_language": "zh", "origin_country": []string{"CN"},
			})
		case "/tv/999/season/2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "第 2 季",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "E1", "air_date": "2024-05-16"},
					{"episode_number": 2, "name": "E2", "air_date": "2024-05-16"},
					{"episode_number": 3, "name": "E3", "air_date": "2024-05-17"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		}
	}))
	defer tmdbSrv.Close()

	// Emby already has episode 1
	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u1", "Name": "admin", "Policy": map[string]any{"IsAdministrator": true}}})
		case "/System/Info":
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "s1", "ServerName": "Emby", "Version": "4.8"})
		case "/emby/Users/u1/Items":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{{"Id": "ser-qyn", "Name": "庆余年", "ProviderIds": map[string]string{"Tmdb": "999"}}}})
		case "/emby/Shows/ser-qyn/Episodes":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{{"IndexNumber": 1, "ParentIndexNumber": 2}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer embySrv.Close()

	var pushed []string
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			pushed = append(pushed, r.FormValue("urls"))
			_, _ = w.Write([]byte("Ok."))
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()

	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0"><channel><title>Custom</title>
  <item><title>庆余年 S02E01 2160p</title><enclosure url="https://rss.test/qyn-s02e01.torrent" length="2147483648" /></item>
  <item><title>庆余年 S02E02 2160p</title><enclosure url="https://rss.test/qyn-s02e02.torrent" length="2147483648" /></item>
  <item><title>无关剧集 S01E01 1080p</title><enclosure url="https://rss.test/other.torrent" length="1073741824" /></item>
</channel></rss>`))
	}))
	defer rssSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})

	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	medSvc := media.NewService(database)
	_, _ = medSvc.SaveConfig(ctx, media.Config{Type: media.ServerTypeEmby, Enable: true, Host: embySrv.URL, APIKey: "emby-key"})
	dlSvc := downloader.NewService(database)
	_, _ = dlSvc.SaveConfig(ctx, downloader.Config{Enable: true, Host: qbSrv.URL, Username: "admin", Password: "pw"})

	svc := NewService(database, recSvc, dlSvc, medSvc)

	sub, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType: "tv",
		TMDBID:    999,
		Season:    2,
	})
	if err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	if sub.TotalEpisodes != 3 || len(sub.LackEpisodes) != 2 || sub.LackEpisodes[0] != 2 {
		t.Fatalf("expected Total=3 Lack=[2 3] (since E01 in Emby), got %+v", sub)
	}

	task, err := svc.SaveRSSTask(ctx, RSSTask{
		Name:             "自建剧集RSS",
		RSSURL:           rssSrv.URL,
		Mode:             "R", // Match active subscriptions only
		RecognizeEnabled: true,
		IncludeRule:      "2160p",
		Enabled:          true,
	})
	if err != nil || task.IntervalMinutes != 120 {
		t.Fatalf("SaveRSSTask failed: task=%+v err=%v", task, err)
	}

	n, err := svc.RunRSSTask(ctx, task.ID)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 pushed item (E02 only, E01 in Emby & other not subscribed), got %d err=%v", n, err)
	}
	if len(pushed) != 1 || !strings.Contains(pushed[0], "qyn-s02e02.torrent") {
		t.Fatalf("unexpected pushed URLs: %v", pushed)
	}

	// Verify subscription lack episodes updated to [3]
	updated, err := svc.GetSubscription(ctx, sub.ID)
	if err != nil || len(updated.LackEpisodes) != 1 || updated.LackEpisodes[0] != 3 {
		t.Fatalf("expected LackEpisodes=[3] after RSS download, got %+v", updated)
	}
}

func TestGetCalendarIncludesOnlyVisibleMikanSubs(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/316891/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "第 1 季",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "冷淡的佐藤同学", "air_date": "2026-10-06"},
					{"episode_number": 2, "name": "第二次的初恋", "air_date": "2026-10-13"},
				},
			})
		case "/tv/888888/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name": "第 1 季",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "隐藏番剧", "air_date": "2026-10-07"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})

	// Insert one "仅订阅" (enabled=0, hidden=0) Mikan sub with S01E01 downloaded, and one hidden (enabled=1, hidden=1) sub.
	_, err = database.SQL().ExecContext(ctx, `
		INSERT INTO mikan_subscriptions (id, rss_url, name, tmdb_id, season, enabled, hidden, total_episodes, downloaded_episodes_json, created_at, updated_at)
		VALUES
			('m1', 'https://mikan.test/1', '冷淡的佐藤同学只对我撒娇', 316891, 1, 0, 0, 12, '["S01E01"]', '2026-10-01', '2026-10-01'),
			('m2', 'https://mikan.test/2', '已隐藏测试番', 888888, 1, 1, 1, 12, '[]', '2026-10-01', '2026-10-01')
	`)
	if err != nil {
		t.Fatalf("insert mikan subs: %v", err)
	}

	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	svc := NewService(database, recSvc, nil, nil)

	cal, err := svc.GetCalendar(ctx)
	if err != nil {
		t.Fatalf("GetCalendar failed: %v", err)
	}
	if len(cal.Events) != 2 {
		t.Fatalf("expected 2 events from visible 仅订阅 Mikan sub (excluding hidden), got %d: %+v", len(cal.Events), cal.Events)
	}
	if !cal.Events[0].Downloaded || cal.Events[1].Downloaded {
		t.Fatalf("expected E01 downloaded=true and E02 downloaded=false, got E01=%v E02=%v", cal.Events[0].Downloaded, cal.Events[1].Downloaded)
	}
}

func TestSubscribeMikanParityFeatures(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	svc := NewService(database, nil, nil, nil)

	// Defaults: default subscribe-only (Enabled=false) + AutoComplete=true
	defs, err := svc.SaveDefaultSettings(ctx, DefaultSettings{
		DefaultEnableDownload: false,
		GlobalIntervalEnable:  true,
		IntervalMinutes:       90,
		AutoComplete:          true,
		DefaultQuickIncludes:  []string{"1080p", "chs"},
	})
	if err != nil || defs.IntervalMinutes != 90 || defs.DefaultEnableDownload {
		t.Fatalf("unexpected saved defaults: %+v err=%v", defs, err)
	}

	sub, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:     "tv",
		Name:          "庆余年",
		Year:          "2019",
		TMDBID:        95842,
		Season:        1,
		TotalEpisodes: 3,
	})
	if err != nil {
		t.Fatalf("CreateSubscription failed: %v", err)
	}
	if sub.Enabled || sub.State != "paused" || len(sub.QuickIncludes) != 2 {
		t.Fatalf("expected new sub to inherit defaults (subscribe-only + quickIncludes), got %+v", sub)
	}

	// Mark single episode downloaded + batch hide/enable
	sub, err = svc.MarkEpisodeState(ctx, sub.ID, "mark_downloaded", 2)
	if err != nil || len(sub.DownloadedEpisodes) != 1 || sub.DownloadedEpisodes[0] != 2 {
		t.Fatalf("MarkEpisodeState failed: %+v err=%v", sub, err)
	}
	if affected, err := svc.BatchAction(ctx, []int64{sub.ID}, "enable"); err != nil || affected != 1 {
		t.Fatalf("BatchAction enable failed: affected=%d err=%v", affected, err)
	}
	if affected, err := svc.BatchAction(ctx, []int64{sub.ID}, "hide"); err != nil || affected != 1 {
		t.Fatalf("BatchAction hide failed: affected=%d err=%v", affected, err)
	}
	reloaded, _ := svc.GetSubscription(ctx, sub.ID)
	if !reloaded.Enabled || !reloaded.Hidden {
		t.Fatalf("expected enabled=true hidden=true after batch actions, got %+v", reloaded)
	}

	// Archive completed & resubscribe
	if err := svc.archiveCompleted(ctx, reloaded); err != nil {
		t.Fatalf("archiveCompleted failed: %v", err)
	}
	hist, err := svc.ListCompletedHistory(ctx, 50)
	if err != nil || len(hist) != 1 || hist[0].Name != "庆余年" {
		t.Fatalf("expected 1 archived history item, got %+v err=%v", hist, err)
	}
	resub, err := svc.ResubscribeHistory(ctx, hist[0].ID)
	if err != nil || resub.Name != "庆余年" || resub.AutoComplete {
		t.Fatalf("ResubscribeHistory failed: %+v err=%v", resub, err)
	}
	histAfter, _ := svc.ListCompletedHistory(ctx, 50)
	if len(histAfter) != 0 {
		t.Fatalf("expected history row deleted after resubscribe, got %d", len(histAfter))
	}
}

func TestSubgroupFilterAndTMDBEpisodeCheckCadence(t *testing.T) {
	if !MatchSubgroup("[LoliHouse] 葬送的芙莉莲 - 01 [WebRip 1080p]", "LoliHouse|桜都字幕组") {
		t.Fatalf("expected subgroup LoliHouse to match")
	}
	if MatchSubgroup("[ANi] 葬送的芙莉莲 - 01 [1080P]", "LoliHouse|桜都字幕组") {
		t.Fatalf("expected subgroup ANi not to match LoliHouse|桜都字幕组")
	}
	if ok, _ := MatchQuickAndRules("[LoliHouse] Demo - 01 [简日双语 1080P]", 0, "LoliHouse", []string{"chs_jpn", "1080p"}, "", "", 0, 0); !ok {
		t.Fatalf("expected MatchQuickAndRules with Mikan presets + subgroup to match")
	}

	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	epCount := 2
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/777":
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 777, "name": "测试新番", "first_air_date": "2026-01-01"})
		case "/tv/777/season/1":
			eps := make([]map[string]any, 0, epCount)
			for i := 1; i <= epCount; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": "Ep", "air_date": "2026-01-01"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "第 1 季", "episodes": eps})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	svc := NewService(database, recSvc, nil, nil)

	// 1. Auto total episodes: check #1 happens on create, next check scheduled +6 days.
	sub, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType: "tv",
		TMDBID:    777,
		Season:    1,
		Subgroup:  "LoliHouse",
	})
	if err != nil {
		t.Fatalf("create sub: %v", err)
	}
	if sub.TotalEpisodes != 2 || sub.TMDBEpCheckCount != 1 || sub.ManualTotalEpisodes || sub.NextTMDBEpCheckTS <= 0 {
		t.Fatalf("expected initial check count 1 & total=2, got %+v", sub)
	}
	if sub.Subgroup != "LoliHouse" {
		t.Fatalf("expected subgroup LoliHouse persisted, got %q", sub.Subgroup)
	}

	// 2. Before 6 days elapsed, even if TMDB changes to 12, TotalEpisodes stays 2.
	epCount = 12
	checkedEarly, err := svc.CheckOneSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatalf("early check: %v", err)
	}
	if checkedEarly.TotalEpisodes != 2 || checkedEarly.TMDBEpCheckCount != 1 {
		t.Fatalf("expected no refresh before 6 days, got total=%d count=%d", checkedEarly.TotalEpisodes, checkedEarly.TMDBEpCheckCount)
	}

	// 3. Simulate 6 days passed -> check #2 updates total to 12.
	_, _ = database.SQL().ExecContext(ctx, `UPDATE media_subscriptions SET next_tmdb_ep_check_ts = 1 WHERE id = ?`, sub.ID)
	checkedDue, err := svc.CheckOneSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatalf("due check #2: %v", err)
	}
	if checkedDue.TotalEpisodes != 12 || checkedDue.TMDBEpCheckCount != 2 {
		t.Fatalf("expected check #2 to update total=12 count=2, got total=%d count=%d", checkedDue.TotalEpisodes, checkedDue.TMDBEpCheckCount)
	}

	// 4. Manual lock sets ManualTotalEpisodes=true and blocks further auto updates.
	checkedDue.TotalEpisodes = 24
	locked, err := svc.UpdateSubscription(ctx, sub.ID, checkedDue)
	if err != nil || !locked.ManualTotalEpisodes || locked.TotalEpisodes != 24 {
		t.Fatalf("expected manual lock total=24, got %+v err=%v", locked, err)
	}
	epCount = 13
	_, _ = database.SQL().ExecContext(ctx, `UPDATE media_subscriptions SET next_tmdb_ep_check_ts = 1 WHERE id = ?`, sub.ID)
	afterLock, err := svc.CheckOneSubscription(ctx, sub.ID)
	if err != nil || afterLock.TotalEpisodes != 24 {
		t.Fatalf("expected manual total=24 preserved, got %+v err=%v", afterLock, err)
	}

	// 5. Explicitly unlock manual total -> immediately refetches TMDB and resets cadence to 1/3.
	unlock := false
	afterLock.ManualTotalOverride = &unlock
	unlocked, err := svc.UpdateSubscription(ctx, sub.ID, afterLock)
	if err != nil || unlocked.ManualTotalEpisodes || unlocked.TotalEpisodes != 13 || unlocked.TMDBEpCheckCount != 1 {
		t.Fatalf("expected immediate TMDB refresh on unlock (total=13 count=1), got %+v err=%v", unlocked, err)
	}

	// 5b. Manual lock with TotalEpisodes=0 (infinite episodes) must stay locked at 0 and never be overwritten.
	lockInf := true
	unlocked.TotalEpisodes = 0
	unlocked.ManualTotalOverride = &lockInf
	unlocked.StartEpisode = 10
	infLocked, err := svc.UpdateSubscription(ctx, sub.ID, unlocked)
	if err != nil || !infLocked.ManualTotalEpisodes || infLocked.TotalEpisodes != 0 || infLocked.StartEpisode != 10 {
		t.Fatalf("expected infinite lock total=0 start=10, got %+v err=%v", infLocked, err)
	}
	checkedInf, err := svc.CheckOneSubscription(ctx, sub.ID)
	if err != nil || checkedInf.TotalEpisodes != 0 || checkedInf.State == "completed" {
		t.Fatalf("expected infinite subscription to remain total=0 and active, got %+v err=%v", checkedInf, err)
	}
	for _, ep := range checkedInf.LackEpisodes {
		if ep < 10 {
			t.Fatalf("expected lack episodes >= startEpisode(10), got %v", checkedInf.LackEpisodes)
		}
	}

	// 6. Recent subgroup history is automatically remembered without duplicating entries.
	defs, err := svc.GetDefaultSettings(ctx)
	if err != nil {
		t.Fatalf("GetDefaultSettings: %v", err)
	}
	if len(defs.RecentSubgroups) != 1 || defs.RecentSubgroups[0] != "LoliHouse" {
		t.Fatalf("expected recentSubgroups=[LoliHouse], got %+v", defs.RecentSubgroups)
	}
}

func TestRSSTaskNotifyOnlyModeAndDigestFrequency(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	feedStage := 1
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		itemsXML := `
		<item><title>[VCB-Studio] Old Anime 01</title><link>https://vcb-s.com/old1</link><enclosure url="magnet:?xt=urn:btih:1111111111111111111111111111111111111111" length="1073741824"/></item>
		<item><title>[VCB-Studio] Old Anime 02</title><link>https://vcb-s.com/old2</link><enclosure url="magnet:?xt=urn:btih:2222222222222222222222222222222222222222" length="2147483648"/></item>`
		if feedStage >= 2 {
			itemsXML = `<item><title>[VCB-Studio] New Show A [1080p]</title><link>https://vcb-s.com/newA</link><enclosure url="magnet:?xt=urn:btih:3333333333333333333333333333333333333333" length="10737418240"/></item>` + itemsXML
		}
		if feedStage >= 3 {
			itemsXML = `<item><title>[VCB-Studio] New Show B [1080p]</title><link>https://vcb-s.com/newB</link><enclosure url="magnet:?xt=urn:btih:4444444444444444444444444444444444444444" length="21474836480"/></item>` + itemsXML
		}
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>VCB-Studio</title>` + itemsXML + `</channel></rss>`))
	}))
	defer rssSrv.Close()

	svc := NewService(database, nil, nil, nil)
	var mu sync.Mutex
	var notices []notify.Message
	svc.SetNotifier(func(_ context.Context, msg notify.Message) {
		mu.Lock()
		notices = append(notices, msg)
		mu.Unlock()
	})

	ctx := context.Background()
	task, err := svc.SaveRSSTask(ctx, RSSTask{
		Name:               "VCB-Studio",
		RSSURL:             rssSrv.URL,
		Format:             "xml",
		Mode:               "N",
		Enabled:            true,
		NotifyEnabled:      true,
		NotifyIntervalDays: 7,
	})
	if err != nil {
		t.Fatalf("SaveRSSTask: %v", err)
	}

	// 1. First run establishes baseline silently (0 downloads, 0 notifications).
	pushed, err := svc.RunRSSTask(ctx, task.ID)
	if err != nil || pushed != 0 {
		t.Fatalf("run #1 failed: pushed=%d err=%v", pushed, err)
	}
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if len(notices) != 0 {
		t.Fatalf("expected 0 notifications on initial baseline, got %d", len(notices))
	}
	mu.Unlock()

	// 2. Second run finds 1 new item within 7-day window -> queues pending without sending yet.
	feedStage = 2
	pushed, err = svc.RunRSSTask(ctx, task.ID)
	if err != nil || pushed != 0 {
		t.Fatalf("run #2 failed: pushed=%d err=%v", pushed, err)
	}
	reloaded, err := svc.GetRSSTask(ctx, task.ID)
	if err != nil || reloaded.PendingNotifyCount != 1 {
		t.Fatalf("expected 1 pending notify item, got %+v err=%v", reloaded, err)
	}
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if len(notices) != 0 {
		t.Fatalf("expected 0 notifications before 7-day interval elapses, got %d", len(notices))
	}
	mu.Unlock()

	// 3. Simulate 8 days passed + 1 more new item -> sends a single digest containing both new items.
	oldTime := time.Now().Add(-8 * 24 * time.Hour).Format(time.RFC3339)
	_, _ = database.SQL().ExecContext(ctx, `UPDATE rss_tasks SET last_notify_at = ? WHERE id = ?`, oldTime, task.ID)
	feedStage = 3
	pushed, err = svc.RunRSSTask(ctx, task.ID)
	if err != nil || pushed != 0 {
		t.Fatalf("run #3 failed: pushed=%d err=%v", pushed, err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(notices)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	if len(notices) != 1 {
		t.Fatalf("expected 1 digest notification after 7 days, got %d", len(notices))
	}
	got := notices[0]
	mu.Unlock()
	if got.Event != notify.EventSubscribe || !strings.Contains(got.Title, "新增 2 条") || !strings.Contains(got.Text, "New Show A") || !strings.Contains(got.Text, "New Show B") {
		t.Fatalf("unexpected digest notification payload: %+v", got)
	}

	// 4. Fourth run with no new items sends nothing.
	_, _ = database.SQL().ExecContext(ctx, `UPDATE rss_tasks SET last_notify_at = ? WHERE id = ?`, oldTime, task.ID)
	if _, err := svc.RunRSSTask(ctx, task.ID); err != nil {
		t.Fatalf("run #4 failed: %v", err)
	}
	time.Sleep(80 * time.Millisecond)
	mu.Lock()
	if len(notices) != 1 {
		t.Fatalf("expected no notification when no new items appeared, got %d", len(notices))
	}
	mu.Unlock()
}

func TestDMHYRSSNotifyTrackerRotationPubDateAndZeroKB(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	now := time.Now().UTC()
	oldPub := now.Add(-15 * 24 * time.Hour).Format(time.RFC1123Z)
	freshPub := now.Add(-10 * time.Minute).Format(time.RFC1123Z)

	stage := 1
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		if stage == 1 {
			// Baseline: 1 existing DMHY item with dummy length="10" and tracker A
			_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>DMHY VCB</title>
				<item>
					<title>[VCB-Studio] 星灵感应 [Fin]</title>
					<link>https://share.dmhy.org/topics/view/1001</link>
					<guid>https://share.dmhy.org/topics/view/1001</guid>
					<pubDate>` + oldPub + `</pubDate>
					<enclosure url="magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567&amp;tr=http://tracker-a.example/announce" length="10"/>
				</item>
			</channel></rss>`))
			return
		}
		// Day 2:
		// 1) Existing item with ROTATED tracker B -> must NOT re-notify
		// 2) Old unseen historical item (15 days ago) drifting back into feed -> must NOT notify due to pubDate
		// 3) Genuinely new item published 10 min ago with dummy length="10" -> MUST notify WITHOUT "(0 KB)"
		_, _ = w.Write([]byte(`<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>DMHY VCB</title>
			<item>
				<title>[VCB-Studio] Girls Band Cry [Fin]</title>
				<link>https://share.dmhy.org/topics/view/2001</link>
				<guid>https://share.dmhy.org/topics/view/2001</guid>
				<pubDate>` + freshPub + `</pubDate>
				<enclosure url="magnet:?xt=urn:btih:BBBBBBBBBBBBBBBBBBBBBBBBBB234567&amp;tr=http://tracker-b.example/announce" length="10"/>
			</item>
			<item>
				<title>[VCB-Studio] 魔王2099 [Fin]</title>
				<link>https://share.dmhy.org/topics/view/999</link>
				<guid>https://share.dmhy.org/topics/view/999</guid>
				<pubDate>` + oldPub + `</pubDate>
				<enclosure url="magnet:?xt=urn:btih:CCCCCCCCCCCCCCCCCCCCCCCCCC234567&amp;tr=http://tracker-b.example/announce" length="10"/>
			</item>
			<item>
				<title>[VCB-Studio] 星灵感应 [Fin]</title>
				<link>https://share.dmhy.org/topics/view/1001</link>
				<guid>https://share.dmhy.org/topics/view/1001</guid>
				<pubDate>` + oldPub + `</pubDate>
				<enclosure url="magnet:?xt=urn:btih:ABCDEFGHIJKLMNOPQRSTUVWXYZ234567&amp;tr=http://tracker-b.example/announce" length="10"/>
			</item>
		</channel></rss>`))
	}))
	defer rssSrv.Close()

	svc := NewService(database, nil, nil, nil)
	var mu sync.Mutex
	var notices []notify.Message
	svc.SetNotifier(func(_ context.Context, msg notify.Message) {
		mu.Lock()
		notices = append(notices, msg)
		mu.Unlock()
	})

	ctx := context.Background()
	task, err := svc.SaveRSSTask(ctx, RSSTask{
		Name:               "vcb",
		RSSURL:             rssSrv.URL,
		Format:             "xml",
		Mode:               "N",
		Enabled:            true,
		NotifyEnabled:      true,
		NotifyIntervalDays: 0, // immediate
	})
	if err != nil {
		t.Fatalf("SaveRSSTask: %v", err)
	}

	// Stage 1: baseline
	if _, err := svc.RunRSSTask(ctx, task.ID); err != nil {
		t.Fatalf("stage 1: %v", err)
	}

	// Stage 2: only Girls Band Cry should notify, without "(0 KB)"
	stage = 2
	if _, err := svc.RunRSSTask(ctx, task.ID); err != nil {
		t.Fatalf("stage 2: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(notices)
		mu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(notices) != 1 {
		t.Fatalf("expected 1 notification, got %d", len(notices))
	}
	msg := notices[0]
	if !strings.Contains(msg.Title, "新增 1 条") || !strings.Contains(msg.Text, "Girls Band Cry") {
		t.Fatalf("expected only Girls Band Cry (1 item), got title=%q text=%q", msg.Title, msg.Text)
	}
	if strings.Contains(msg.Text, "魔王2099") || strings.Contains(msg.Text, "星灵感应") {
		t.Fatalf("old/tracker-rotated items should not be notified: %q", msg.Text)
	}
	if strings.Contains(msg.Text, "(0 KB)") {
		t.Fatalf("dummy <1KB length should not render (0 KB): %q", msg.Text)
	}
}

func TestSubscribeMissingSeasonFallbackSpecialsAndSiblingMerge(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/8888":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             8888,
				"name":           "测试多季番",
				"first_air_date": "2025-01-01",
				"seasons": []map[string]any{
					{"season_number": 0, "name": "特别篇", "episode_count": 1, "air_date": "2025-03-01"},
					{"season_number": 1, "name": "第 1 季", "episode_count": 2, "air_date": "2025-01-01"},
				},
			})
		case "/tv/8888/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 1,
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "第一话", "air_date": "2025-01-01"},
					{"episode_number": 2, "name": "第二话", "air_date": "2025-01-08"},
				},
			})
		case "/tv/8888/season/0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 0,
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "特别篇 OVA", "air_date": "2025-03-01"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"status_code":34}`))
		}
	}))
	defer tmdbSrv.Close()

	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/Users"):
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u1", "Name": "admin", "Policy": map[string]any{"IsAdministrator": true}}})
		case strings.HasSuffix(r.URL.Path, "/System/Info"):
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "srv1", "ServerName": "Emby"})
		case strings.HasSuffix(r.URL.Path, "/Items"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "series-8888", "Name": "测试多季番", "Type": "Series", "ProviderIds": map[string]any{"Tmdb": "8888"}},
				},
			})
		case strings.Contains(r.URL.Path, "/Shows/series-8888/Episodes"):
			switch r.URL.Query().Get("Season") {
			case "0":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"IndexNumber": 1, "ParentIndexNumber": 0},
					},
				})
			case "1":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"IndexNumber": 1, "ParentIndexNumber": 1},
					},
				})
			default:
				_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{}})
			}
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{})
		}
	}))
	defer embySrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	medSvc := media.NewService(database)
	_, _ = medSvc.SaveConfig(ctx, media.Config{Type: media.ServerTypeEmby, Enable: true, Host: embySrv.URL, APIKey: "emby-key"})
	svc := NewService(database, recSvc, nil, medSvc)

	// Sibling S01 sub with E02 downloaded
	sub1, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:          "tv",
		Name:               "测试多季番",
		TMDBID:             8888,
		Season:             1,
		DownloadedEpisodes: []int{2},
	})
	if err != nil {
		t.Fatalf("create sub1: %v", err)
	}
	_ = sub1

	// Subscribed to S02 which does NOT exist on TMDB
	sub2, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType: "tv",
		Name:      "测试多季番",
		TMDBID:    8888,
		Season:    2,
	})
	if err != nil {
		t.Fatalf("create sub2: %v", err)
	}

	// 1. Default report for S02 falls back to S01, sees E01 in Emby + E02 merged from sibling S01 sub!
	rep, err := svc.GetMissingReport(ctx, sub2.ID, -1)
	if err != nil {
		t.Fatalf("GetMissingReport(default): %v", err)
	}
	if rep.Season != 1 || rep.FallbackFromSeason != 2 || rep.LibraryCount != 1 || rep.DownloadedCount != 1 || len(rep.MissingEpisodes) != 0 {
		t.Fatalf("expected fallback S02->S01 with E01 in Emby & E02 downloaded, got %+v", rep)
	}
	if len(rep.Seasons) != 2 || rep.Seasons[0].SeasonNumber != 1 || rep.Seasons[1].SeasonNumber != 0 {
		t.Fatalf("expected seasons [S01, S00], got %+v", rep.Seasons)
	}

	// 2. Explicit season=0 fetches Specials S00 + checks Emby Season=0!
	repS0, err := svc.GetMissingReport(ctx, sub2.ID, 0)
	if err != nil {
		t.Fatalf("GetMissingReport(season=0): %v", err)
	}
	if repS0.Season != 0 || len(repS0.Episodes) != 1 || repS0.Episodes[0].Name != "特别篇 OVA" || !repS0.Episodes[0].InLibrary {
		t.Fatalf("expected S00 Specials in Emby library, got %+v", repS0)
	}
}

func TestSubscribeSetSeasonAndAutoArchiveParity(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/9901":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 9901, "name": "并季测试剧", "first_air_date": "2026-01-01",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 24, "air_date": "2026-01-01"},
				},
			})
		case "/tv/9901/season/1":
			eps := make([]map[string]any, 0, 24)
			for i := 1; i <= 12; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": "Ep", "air_date": fmt.Sprintf("2026-01-%02d", i)})
			}
			for i := 13; i <= 24; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": "Ep", "air_date": fmt.Sprintf("2026-10-%02d", i-12)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "第 1 季", "episodes": eps})
		case "/tv/9902":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 9902, "name": "多季测试剧", "first_air_date": "2025-01-01",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 24, "air_date": "2025-01-01"},
					{"season_number": 2, "name": "第 2 季", "episode_count": 10, "air_date": "2026-01-01"},
				},
			})
		case "/tv/9902/season/2":
			eps := make([]map[string]any, 0, 10)
			for i := 1; i <= 10; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": "Ep", "air_date": "2026-01-01"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "第 2 季", "episodes": eps})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	svc := NewService(database, recSvc, nil, nil)

	// 1. Set subscribed season S02 -> S01 (merged cour with 75d gap at E13):
	// must auto-update TotalEpisodes=24, StartEpisode=13, LackEpisodes=[13..24].
	subMerged, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:     "tv",
		Name:          "并季测试剧",
		TMDBID:        9901,
		Season:        2,
		TotalEpisodes: 12,
	})
	if err != nil {
		t.Fatalf("create subMerged: %v", err)
	}
	unlock := false
	subMerged.Season = 1
	subMerged.StartEpisode = 0
	subMerged.TotalEpisodes = 0
	subMerged.ManualTotalOverride = &unlock
	switched, err := svc.UpdateSubscription(ctx, subMerged.ID, subMerged)
	if err != nil {
		t.Fatalf("switch season S02->S01: %v", err)
	}
	if switched.Season != 1 || switched.TotalEpisodes != 24 || switched.StartEpisode != 13 || len(switched.LackEpisodes) != 12 || switched.LackEpisodes[0] != 13 {
		t.Fatalf("expected S01 total=24 start=13 lack=13..24, got %+v", switched)
	}

	// 2. Switch to an independent S02 (10 eps): resets StartEpisode=1 and TotalEpisodes=10.
	subMulti, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:     "tv",
		Name:          "多季测试剧",
		TMDBID:        9902,
		Season:        1,
		StartEpisode:  13,
		TotalEpisodes: 24,
	})
	if err != nil {
		t.Fatalf("create subMulti: %v", err)
	}
	subMulti.Season = 2
	subMulti.StartEpisode = 0
	subMulti.TotalEpisodes = 0
	subMulti.ManualTotalOverride = &unlock
	switchedMulti, err := svc.UpdateSubscription(ctx, subMulti.ID, subMulti)
	if err != nil {
		t.Fatalf("switch season S01->S02: %v", err)
	}
	if switchedMulti.Season != 2 || switchedMulti.TotalEpisodes != 10 || switchedMulti.StartEpisode != 1 {
		t.Fatalf("expected S02 total=10 start=1, got %+v", switchedMulti)
	}

	// 3. Enabled TV sub auto-archives immediately once downloaded episodes cover [start..total] WITHOUT Emby online.
	autoOn := true
	enOn := true
	subAuto, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:            "tv",
		Name:                 "手动下载自动归档剧",
		Season:               1,
		TotalEpisodes:        3,
		EnabledOverride:      &enOn,
		AutoCompleteOverride: &autoOn,
	})
	if err != nil {
		t.Fatalf("create subAuto: %v", err)
	}
	for _, ep := range []int{1, 2} {
		if m, err := svc.MarkEpisodeState(ctx, subAuto.ID, "mark_downloaded", ep); err != nil || m.Archived {
			t.Fatalf("mark ep %d should not archive yet: %+v err=%v", ep, m, err)
		}
	}
	done, err := svc.MarkEpisodeState(ctx, subAuto.ID, "mark_downloaded", 3)
	if err != nil || !done.Archived || done.State != "completed" {
		t.Fatalf("expected immediate auto-archive on final episode, got %+v err=%v", done, err)
	}
	if _, err := svc.GetSubscription(ctx, subAuto.ID); err == nil {
		t.Fatalf("expected archived subscription to be removed from media_subscriptions")
	}
	hist, err := svc.ListCompletedHistory(ctx, 20)
	if err != nil || len(hist) != 1 || hist[0].Name != "手动下载自动归档剧" {
		t.Fatalf("expected archived item in completed history, got %+v err=%v", hist, err)
	}

	// 4. Per-sub AutoComplete=false must prevent auto-archive even when global AutoComplete=true;
	// turning it back to true triggers archive immediately.
	autoOff := false
	subManual, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:            "tv",
		Name:                 "单条关归档剧",
		Season:               1,
		TotalEpisodes:        3,
		EnabledOverride:      &enOn,
		AutoCompleteOverride: &autoOff,
	})
	if err != nil {
		t.Fatalf("create subManual: %v", err)
	}
	markedAll, err := svc.MarkEpisodeState(ctx, subManual.ID, "mark_all_downloaded", 0)
	if err != nil || markedAll.Archived || markedAll.State != "completed" {
		t.Fatalf("expected completed but NOT archived when per-sub autoComplete=false, got %+v err=%v", markedAll, err)
	}
	markedAll.AutoCompleteOverride = &autoOn
	reEnabled, err := svc.UpdateSubscription(ctx, subManual.ID, markedAll)
	if err != nil || !reEnabled.Archived {
		t.Fatalf("expected re-enabling autoComplete on completed sub to archive immediately, got %+v err=%v", reEnabled, err)
	}

	// 5. Subscribe-only (enabled=false) must NOT auto-archive accidentally.
	enOff := false
	subOnly, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:            "tv",
		Name:                 "仅订阅剧",
		Season:               1,
		TotalEpisodes:        3,
		EnabledOverride:      &enOff,
		AutoCompleteOverride: &autoOn,
	})
	if err != nil {
		t.Fatalf("create subOnly: %v", err)
	}
	markedOnly, err := svc.MarkEpisodeState(ctx, subOnly.ID, "mark_all_downloaded", 0)
	if err != nil || markedOnly.Archived {
		t.Fatalf("expected subscribe-only item NOT to auto-archive, got %+v err=%v", markedOnly, err)
	}

	// 6. RunDueTasks must sweep pre-existing state='completed' rows when auto-archive is enabled.
	subStuck, err := svc.CreateSubscription(ctx, MediaSubscription{
		MediaType:            "movie",
		Name:                 "卡住的已完成电影",
		EnabledOverride:      &enOn,
		AutoCompleteOverride: &autoOn,
	})
	if err != nil {
		t.Fatalf("create subStuck: %v", err)
	}
	_, _ = database.SQL().ExecContext(ctx, `UPDATE media_subscriptions SET state = 'completed', auto_complete = 1 WHERE id = ?`, subStuck.ID)
	svc.RunDueTasks(ctx)
	if _, err := svc.GetSubscription(ctx, subStuck.ID); err == nil {
		t.Fatalf("expected RunDueTasks to archive stuck state='completed' subscription")
	}
}
