package mikan

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

func TestParserAndFilters(t *testing.T) {
	bID, gID := ParseMikanIDs("https://mikanani.me/RSS/Bangumi?bangumiId=3456&subgroupid=583")
	if bID != "3456" || gID != "583" {
		t.Fatalf("unexpected IDs: %s / %s", bID, gID)
	}
	if !IsRecapEpisode("[LoliHouse] 某番剧 - 12.5 总集篇 [1080p]") {
		t.Fatalf("expected recap detection for 12.5")
	}
	if got := ExtractRevisionVersion("[ANi] 葬送的芙莉莲 - 08v2 [1080P][Baha][简日双语]"); got != 2 {
		t.Fatalf("expected v2 revision, got %d", got)
	}
	sea, ep := ExtractEpisode("[ANi] 某番剧 - 25 [1080P][简日双语]", 2)
	adjS, adjE := ApplyOffset(sea, ep, -24, false)
	if adjS != 2 || adjE != 1 {
		t.Fatalf("expected S02E01 after offset -24, got S%02dE%02d", adjS, adjE)
	}
	ok, _ := MatchFilter("[ANi] 葬送的芙莉莲 - 08 [1080P][简日双语]", []string{"chs_jpn", "1080p"}, "", "4K")
	if !ok {
		t.Fatalf("expected filter pass")
	}
	if ok2, _ := MatchFilter("[ANi] 葬送的芙莉莲 - 08 [1080P][繁体]", []string{"chs_jpn"}, "", ""); ok2 {
		t.Fatalf("expected filter reject for missing chs_jpn")
	}
	if clean := SanitizeSubgroupName("LoliHouse 已订阅订阅订阅设置订阅语言繁中简中全部注：仅会显示订阅/时适用"); clean != "LoliHouse" {
		t.Fatalf("expected sanitized subgroup 'LoliHouse', got %q", clean)
	}
}

func TestMikanPushPollRevisionAndMissingReport(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Mock TMDB server
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/209867":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                209867,
				"name":              "葬送的芙莉莲",
				"original_name":     "葬送のフリーレン",
				"first_air_date":    "2023-09-29",
				"overview":          "勇者一行打倒魔王之后的故事",
				"poster_path":       "/frieren.jpg",
				"original_language": "ja",
				"origin_country":    []string{"JP"},
				"genres":            []map[string]any{{"id": 16, "name": "动画"}},
			})
		case "/tv/209867/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "第 1 季",
				"air_date": "2023-09-29",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "冒险的终点", "air_date": "2023-09-29"},
					{"episode_number": 2, "name": "没必要是魔法", "air_date": "2023-09-29"},
					{"episode_number": 3, "name": "杀人魔法", "air_date": "2023-09-29"},
					{"episode_number": 4, "name": "魂魄安眠之地", "air_date": "2023-10-06"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		}
	}))
	defer tmdbSrv.Close()

	// Mock Emby server: episodes 1 and 2 exist in library
	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{{"Id": "u1", "Name": "admin", "Policy": map[string]any{"IsAdministrator": true}}})
		case "/System/Info":
			_ = json.NewEncoder(w).Encode(map[string]any{"Id": "s1", "ServerName": "Emby", "Version": "4.8"})
		case "/emby/Users/u1/Items":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{{"Id": "ser-1", "Name": "葬送的芙莉莲", "ProviderIds": map[string]string{"Tmdb": "209867"}}}})
		case "/emby/Shows/ser-1/Episodes":
			_ = json.NewEncoder(w).Encode(map[string]any{"Items": []map[string]any{
				{"IndexNumber": 1, "ParentIndexNumber": 1},
				{"IndexNumber": 2, "ParentIndexNumber": 1},
			}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer embySrv.Close()

	// Mock qBittorrent server capturing pushed enclosure URLs
	var pushedURLs []string
	qbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			_, _ = w.Write([]byte("v4.6.5"))
		case "/api/v2/torrents/add":
			_ = r.ParseForm()
			pushedURLs = append(pushedURLs, r.FormValue("urls"))
			_, _ = w.Write([]byte("Ok."))
		default:
			http.NotFound(w, r)
		}
	}))
	defer qbSrv.Close()

	// Mock Mikan RSS server
	rssXML := `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0">
  <channel>
    <title>Mikan Project - 葬送的芙莉莲</title>
    <item>
      <title>[ANi] 葬送的芙莉莲 - 03 [1080P][简日双语]</title>
      <enclosure url="https://mikan.test/dl/ep3-v1.torrent" length="524288000" type="application/x-bittorrent" />
    </item>
    <item>
      <title>[ANi] 葬送的芙莉莲 - 03v2 [1080P][简日双语]</title>
      <enclosure url="https://mikan.test/dl/ep3-v2.torrent" length="524288000" type="application/x-bittorrent" />
    </item>
    <item>
      <title>[ANi] 葬送的芙莉莲 - 03.5 总集篇 [1080P][简日双语]</title>
      <enclosure url="https://mikan.test/dl/ep3.5.torrent" length="204800000" type="application/x-bittorrent" />
    </item>
  </channel>
</rss>`
	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(rssXML))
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
	defaults, err := svc.GetDefaultSettings(ctx)
	if err != nil || defaults.IntervalMinutes != 120 || defaults.APIKey == "" {
		t.Fatalf("unexpected defaults: %+v err=%v", defaults, err)
	}
	if !svc.VerifyAPIKey(ctx, defaults.APIKey) {
		t.Fatalf("expected APIKey verification success")
	}

	sub, dup, err := svc.PushFromUserscript(ctx, UserscriptPayload{
		RSSURL:       rssSrv.URL + "/RSS/Bangumi?bangumiId=3141&subgroupid=583",
		Name:         "葬送的芙莉莲",
		SubgroupName: "ANi",
	})
	if err != nil || dup {
		t.Fatalf("PushFromUserscript failed: dup=%v err=%v", dup, err)
	}

	// Duplicate push must report duplicate=true
	_, dup2, err := svc.PushFromUserscript(ctx, UserscriptPayload{
		RSSURL: rssSrv.URL + "/RSS/Bangumi?bangumiId=3141&subgroupid=583",
		Name:   "葬送的芙莉莲",
	})
	if err != nil || !dup2 {
		t.Fatalf("expected duplicate=true, got dup=%v err=%v", dup2, err)
	}

	// Rescrape TMDB
	sub, err = svc.RescrapeTMDB(ctx, sub.ID, 209867, 1)
	if err != nil || sub.TotalEpisodes != 4 || sub.AirWeekday != 5 {
		t.Fatalf("RescrapeTMDB unexpected: %+v err=%v", sub, err)
	}

	// Poll RSS -> should pick ONLY ep3-v2 (skip v1 because v2 exists in same feed, skip 03.5 recap)
	n, err := svc.CheckOne(ctx, sub.ID)
	if err != nil || n != 1 {
		t.Fatalf("expected 1 pushed download, got %d err=%v", n, err)
	}
	if len(pushedURLs) != 1 || !strings.Contains(pushedURLs[0], "ep3-v2.torrent") {
		t.Fatalf("expected ep3-v2 pushed, got %v", pushedURLs)
	}

	// Missing report: TMDB has 1..4 aired, Emby has 1..2, Mikan downloaded 3 -> Missing=[4], LibraryMissing=[3,4]
	rep, err := svc.CheckMissing(ctx, sub.ID)
	if err != nil {
		t.Fatalf("CheckMissing failed: %v", err)
	}
	if rep.TotalEpisodes != 4 || rep.LibraryCount != 2 || rep.DownloadedCount != 1 {
		t.Fatalf("unexpected report counts: %+v", rep)
	}
	if len(rep.MissingEpisodes) != 1 || rep.MissingEpisodes[0] != 4 {
		t.Fatalf("expected MissingEpisodes=[4], got %v", rep.MissingEpisodes)
	}
	if len(rep.LibraryMissingEpisodes) != 2 || rep.LibraryMissingEpisodes[0] != 3 || rep.LibraryMissingEpisodes[1] != 4 {
		t.Fatalf("expected LibraryMissingEpisodes=[3 4], got %v", rep.LibraryMissingEpisodes)
	}

	// Verify preview distinguishes exactDownloaded (ep3-v2) from episodeSkipped (ep3 v1)
	preview, err := svc.FetchRSSPreview(ctx, sub.ID, nil)
	if err != nil {
		t.Fatalf("FetchRSSPreview failed: %v", err)
	}
	var sawExact, sawEpSkipped bool
	for _, it := range preview {
		if strings.Contains(it.Enclosure, "ep3-v2.torrent") {
			if !it.ExactDownloaded || it.EpisodeSkipped {
				t.Fatalf("expected ep3-v2 exactDownloaded=true episodeSkipped=false, got %+v", it)
			}
			sawExact = true
		}
		if strings.Contains(it.Enclosure, "ep3-v1.torrent") {
			if it.ExactDownloaded || !it.EpisodeSkipped {
				t.Fatalf("expected ep3 v1 exactDownloaded=false episodeSkipped=true, got %+v", it)
			}
			sawEpSkipped = true
		}
	}
	if !sawExact || !sawEpSkipped {
		t.Fatalf("expected both exact and episodeSkipped items in preview, sawExact=%v sawEpSkipped=%v", sawExact, sawEpSkipped)
	}

	// Verify extra revision syntax & manual mark locking version=99
	for _, tc := range []struct {
		title string
		want  int
	}{
		{"[ANi] 番剧 第05话v2 [1080P]", 2},
		{"[ANi] 番剧 第05v3集 [1080P]", 3},
		{"[LoliHouse] Show - 01 [v2][1080p]", 2},
		{"[LoliHouse] Show - 01 (v3) [1080p]", 3},
	} {
		if got := ExtractRevisionVersion(tc.title); got != tc.want {
			t.Fatalf("ExtractRevisionVersion(%q) = %d, want %d", tc.title, got, tc.want)
		}
	}
	marked, err := svc.MarkEpisodeState(ctx, sub.ID, "mark_downloaded", "S01E04", "https://example.com/ep4.torrent")
	if err != nil {
		t.Fatalf("MarkEpisodeState failed: %v", err)
	}
	if marked.EpisodeVersions["S01E04"] != 99 {
		t.Fatalf("expected manual mark to lock version=99, got %d", marked.EpisodeVersions["S01E04"])
	}
}

func TestSplitCourAutoStartEpisodeAndSeasonFallback(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database, nil, nil, nil)
	ctx := context.Background()

	// 1. Part 2 subscription starting at S02E13 of 24 must auto-infer start_episode=13 and auto-complete at 12 episodes.
	part2Sub := Subscription{
		ID:            "mk_part2",
		Name:          "夜樱家的大作战",
		RawName:       "夜樱家的大作战 第二季 第2部分",
		TMDBID:        216467,
		Season:        2,
		StartEpisode:  1,
		TotalEpisodes: 24,
		AutoComplete:  true,
		Enabled:       true,
	}
	svc.maybeInferSplitCourStartEpisode(ctx, &part2Sub, []int{13, 14, 15, 24}, []string{"[LoliHouse] 夜樱家的大作战 第二季 第2部分 - 40"}, false)
	if part2Sub.StartEpisode != 13 {
		t.Fatalf("expected split-cour start_episode=13, got %d", part2Sub.StartEpisode)
	}
	for ep := 13; ep <= 24; ep++ {
		part2Sub.DownloadedEpisodes = append(part2Sub.DownloadedEpisodes, FormatEpisodeKey(2, ep))
	}
	if !svc.shouldAutoComplete(part2Sub, DefaultSettings{AutoComplete: true}) {
		t.Fatalf("expected split-cour Part 2 subscription to auto-complete after E13..E24")
	}

	// 2. Long-running anime (e.g. Conan starting at E1110 in RSS without Part 2 marker or air-date gap) must NOT auto-bump start_episode.
	conanSub := Subscription{
		ID:            "mk_conan",
		Name:          "名侦探柯南",
		RawName:       "名侦探柯南",
		TMDBID:        30983,
		Season:        1,
		StartEpisode:  1,
		TotalEpisodes: 0,
	}
	svc.maybeInferSplitCourStartEpisode(ctx, &conanSub, []int{1110, 1111, 1112}, []string{"[银色子弹字幕组] 名侦探柯南 - 1110"}, false)
	if conanSub.StartEpisode != 1 {
		t.Fatalf("expected long-running anime without split-cour signal to keep start_episode=1, got %d", conanSub.StartEpisode)
	}

	// 3. Even when recognizer/TMDB is unavailable, enrichInitialMetadata preserves locally parsed Season=2.
	s2Sub := Subscription{
		Name:    "佐佐木与文鸟小哔 第二季",
		RawName: "佐佐木与文鸟小哔 第二季",
		Season:  1,
	}
	svc.enrichInitialMetadata(ctx, &s2Sub, DefaultSettings{})
	if s2Sub.Season != 2 {
		t.Fatalf("expected local fallback season=2 for '佐佐木与文鸟小哔 第二季', got %d", s2Sub.Season)
	}
}

func TestBatchAndNoEpisodeSkipBehavior(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// 1. Parser checks: batch packs, unnumbered specials, legacy recaps, and normal 4-digit episodes.
	batchTitle := "[银色子弹字幕组][名侦探柯南][SEASON1996 年度TV合集][1-42][WEBRIP][简繁日多语MKV][1080P]"
	specialTitle := "[银色子弹字幕组][名侦探柯南][特别篇 30号杀人事件][WEBRIP][简繁日多语MKV][PGS][1080P]"
	normalTitle := "[银色子弹字幕组][名侦探柯南][第1224集 —来自江户川柯南的挑战书—][WEBRIP][简繁日多语MKV][1080P]"

	if !IsBatchOrCollection(batchTitle) {
		t.Fatalf("expected batch title to be detected as batch/collection")
	}
	if _, ep := ExtractEpisode(batchTitle, 1); ep != 0 {
		t.Fatalf("expected batch title episode=0, got %d", ep)
	}
	if IsBatchOrCollection(specialTitle) {
		t.Fatalf("expected special title not to be marked as batch")
	}
	if _, ep := ExtractEpisode(specialTitle, 1); ep != 0 {
		t.Fatalf("expected unnumbered special episode=0, got %d", ep)
	}
	if IsBatchOrCollection(normalTitle) {
		t.Fatalf("expected normal single episode not to be marked as batch")
	}
	if sea, ep := ExtractEpisode(normalTitle, 1); sea != 1 || ep != 1224 {
		t.Fatalf("expected S01E1224 for Conan normal title, got S%02dE%02d", sea, ep)
	}
	for _, recap := range []string{
		"[LoliHouse] 某番 - 06.5 [1080p]",
		"[字幕组] 某番 總集篇 [1080p]",
		"[字幕组] 某番 回顾篇 [1080p]",
		"[字幕组] 某番 S01E12.5 [1080p]",
	} {
		if !IsRecapEpisode(recap) {
			t.Fatalf("expected legacy recap title %q to be detected as recap", recap)
		}
	}

	// 2. Mock RSS feed + subscription default SkipNoEpisode=true & toggle persistence.
	rssXML := `<?xml version="1.0" encoding="UTF-8"?><rss version="2.0"><channel><title>Conan</title>
<item><title>` + specialTitle + `</title><enclosure url="https://example.com/sp.torrent" length="1400000000"/></item>
<item><title>` + batchTitle + `</title><enclosure url="https://example.com/batch.torrent" length="46900000000"/></item>
<item><title>` + normalTitle + `</title><enclosure url="https://example.com/1224.torrent" length="365000000"/></item>
</channel></rss>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		_, _ = w.Write([]byte(rssXML))
	}))
	defer srv.Close()

	svc := NewService(database, nil, nil, nil)
	ctx := context.Background()

	defs, err := svc.GetDefaultSettings(ctx)
	if err != nil {
		t.Fatalf("GetDefaultSettings: %v", err)
	}
	if !EffectiveSkipNoEpisode(defs) {
		t.Fatalf("expected default SkipNoEpisode to be true")
	}

	sub, _, err := svc.CreateOrPush(ctx, Subscription{
		Name:   "名侦探柯南",
		RSSURL: srv.URL,
		Season: 1,
	})
	if err != nil {
		t.Fatalf("CreateOrPush: %v", err)
	}
	if !sub.SkipNoEpisode {
		t.Fatalf("expected newly created subscription to inherit SkipNoEpisode=true")
	}

	items, err := svc.FetchRSSPreview(ctx, sub.ID, nil)
	if err != nil {
		t.Fatalf("FetchRSSPreview: %v", err)
	}
	if len(items) != 3 {
		t.Fatalf("expected 3 preview items, got %d", len(items))
	}
	if items[0].Episode != 0 || items[0].IsBatch {
		t.Fatalf("expected special item episode=0 isBatch=false, got ep=%d batch=%v", items[0].Episode, items[0].IsBatch)
	}
	if items[1].Episode != 0 || !items[1].IsBatch {
		t.Fatalf("expected batch item episode=0 isBatch=true, got ep=%d batch=%v", items[1].Episode, items[1].IsBatch)
	}
	if items[2].Episode != 1224 || items[2].EpisodeKey != "S01E1224" {
		t.Fatalf("expected normal item S01E1224, got ep=%d key=%q", items[2].Episode, items[2].EpisodeKey)
	}

	// Toggle off SkipNoEpisode and verify persistence.
	sub.SkipNoEpisode = false
	updated, err := svc.UpdateSubscription(ctx, sub.ID, sub)
	if err != nil {
		t.Fatalf("UpdateSubscription: %v", err)
	}
	if updated.SkipNoEpisode {
		t.Fatalf("expected SkipNoEpisode=false after update")
	}
	reloaded, err := svc.GetSubscription(ctx, sub.ID)
	if err != nil {
		t.Fatalf("GetSubscription: %v", err)
	}
	if reloaded.SkipNoEpisode {
		t.Fatalf("expected persisted SkipNoEpisode=false after reload")
	}
}

func TestTMDBSeasonFallbackSpecialsAndMultiSeasonLibraryCheck(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/278043":
			// Only Season 1 + Specials S00 exist on TMDB (no Season 2!)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             278043,
				"name":           "正相反的你与我",
				"first_air_date": "2026-01-11",
				"seasons": []map[string]any{
					{"season_number": 0, "name": "特别篇", "episode_count": 2, "air_date": "2026-03-01"},
					{"season_number": 1, "name": "第 1 季", "episode_count": 2, "air_date": "2026-01-11"},
				},
			})
		case "/tv/278043/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 1,
				"episodes": []map[string]any{
					{"episode_number": 13, "name": "第13话", "air_date": "2026-04-05"},
					{"episode_number": 14, "name": "第14话", "air_date": "2026-04-12"},
				},
			})
		case "/tv/278043/season/0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 0,
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "OVA 1", "air_date": "2026-03-01"},
					{"episode_number": 2, "name": "OVA 2", "air_date": "2026-03-08"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"status_code":34,"status_message":"The resource you requested could not be found."}`))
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
					{"Id": "series-1", "Name": "正相反的你与我", "Type": "Series", "ProviderIds": map[string]any{"Tmdb": "278043"}},
				},
			})
		case strings.Contains(r.URL.Path, "/Shows/series-1/Episodes"):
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
						{"IndexNumber": 13, "ParentIndexNumber": 1},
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

	// Subscription is Season=2, while TMDB only has Season 1 & Specials S00; auto-offset downloaded S01E14.
	sub, _, err := svc.CreateOrPush(ctx, Subscription{
		Name:               "正相反的你与我",
		RSSURL:             "https://mikanani.me/RSS/Bangumi?bangumiId=9999&subgroupid=583",
		TMDBID:             278043,
		Season:             2,
		DownloadedEpisodes: []string{"S01E14", "S00E02"},
	})
	if err != nil {
		t.Fatalf("CreateOrPush: %v", err)
	}

	// 1. GetTMDBEpisodes with default (-1) or explicit non-existent season=2 must auto-fallback to S01 (NO 404!).
	epResp, err := svc.GetTMDBEpisodes(ctx, sub.ID, 2, false)
	if err != nil {
		t.Fatalf("GetTMDBEpisodes(season=2) should fallback instead of 404, got err=%v", err)
	}
	if epResp.ViewedSeason != 1 || epResp.FallbackFromSeason != 2 || len(epResp.Episodes) != 2 {
		t.Fatalf("expected fallback S02->S01 with 2 eps, got %+v", epResp)
	}
	if len(epResp.Seasons) != 2 || epResp.Seasons[0].SeasonNumber != 1 || epResp.Seasons[1].SeasonNumber != 0 {
		t.Fatalf("expected seasons ordered [S01, S00], got %+v", epResp.Seasons)
	}

	// 2. CheckMissing with season=2 falls back to S01, sees E13 in Emby & E14 downloaded (S01E14), no S00E02 leak!
	repS1, err := svc.CheckMissing(ctx, sub.ID, 2)
	if err != nil {
		t.Fatalf("CheckMissing(season=2): %v", err)
	}
	if repS1.Season != 1 || repS1.FallbackFromSeason != 2 || repS1.LibraryCount != 1 || repS1.DownloadedCount != 1 {
		t.Fatalf("expected S01 fallback report (lib=1, dl=1), got %+v", repS1)
	}
	if !strings.Contains(repS1.Warning, "第 2 季") || !strings.Contains(repS1.Warning, "第 1 季") {
		t.Fatalf("expected gentle fallback warning, got %q", repS1.Warning)
	}

	// 3. Explicit season=0 must fetch REAL Specials S00 (NOT current season 2!) + Emby S00 in-library check!
	spResp, err := svc.GetTMDBEpisodes(ctx, sub.ID, 0, false)
	if err != nil {
		t.Fatalf("GetTMDBEpisodes(season=0): %v", err)
	}
	if spResp.ViewedSeason != 0 || len(spResp.Episodes) != 2 || spResp.Episodes[0].Name != "OVA 1" {
		t.Fatalf("expected real S00 Specials (OVA 1), got %+v", spResp)
	}
	repS0, err := svc.CheckMissing(ctx, sub.ID, 0)
	if err != nil {
		t.Fatalf("CheckMissing(season=0): %v", err)
	}
	if repS0.Season != 0 || repS0.LibraryCount != 1 || repS0.DownloadedCount != 1 || len(repS0.MissingEpisodes) != 0 {
		t.Fatalf("expected S00 report (E01 in Emby, E02 downloaded, 0 missing), got %+v", repS0)
	}
}

func TestRescrapeSetSeasonUpdatesStartAndTotalAcrossOffsets(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Mock TMDB covering:
	// - Show 278043: merged S01 (24 eps) with >=75d air-date gap between E12 and E13 (no S02)
	// - Show 278044: merged S01 (24 eps) consecutive weekly air dates (no >=75d gap, no S02)
	// - Show 278045: split S01 (12 eps) + S02 (12 eps)
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/278043":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 278043, "name": "正相反的你与我", "first_air_date": "2026-01-11",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 24, "air_date": "2026-01-11"},
				},
			})
		case "/tv/278043/season/1":
			eps := make([]map[string]any, 0, 24)
			for i := 1; i <= 12; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": fmt.Sprintf("E%02d", i), "air_date": fmt.Sprintf("2026-01-%02d", i)})
			}
			for i := 13; i <= 24; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": fmt.Sprintf("E%02d", i), "air_date": fmt.Sprintf("2026-10-%02d", i-12)})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "第 1 季", "air_date": "2026-01-11", "episodes": eps})
		case "/tv/278044":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 278044, "name": "连播两季番", "first_air_date": "2026-01-01",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 24, "air_date": "2026-01-01"},
				},
			})
		case "/tv/278044/season/1":
			eps := make([]map[string]any, 0, 24)
			for i := 1; i <= 24; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": fmt.Sprintf("E%02d", i), "air_date": "2026-01-01"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "第 1 季", "air_date": "2026-01-01", "episodes": eps})
		case "/tv/278045":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 278045, "name": "独立多季番", "first_air_date": "2025-01-01",
				"seasons": []map[string]any{
					{"season_number": 1, "name": "第 1 季", "episode_count": 12, "air_date": "2025-01-01"},
					{"season_number": 2, "name": "第 2 季", "episode_count": 12, "air_date": "2026-01-01"},
				},
			})
		case "/tv/278045/season/1", "/tv/278045/season/2":
			eps := make([]map[string]any, 0, 12)
			for i := 1; i <= 12; i++ {
				eps = append(eps, map[string]any{"episode_number": i, "name": fmt.Sprintf("E%02d", i), "air_date": "2026-01-01"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "季", "air_date": "2026-01-01", "episodes": eps})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	rssSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/xml")
		switch r.URL.Path {
		case "/rss/continuous":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>Continuous</title>
				<item><title>[LoliHouse] 相反的你和我 - 13 [1080p]</title><enclosure url="https://dl.test/13.torrent" length="1000"/></item>
				<item><title>[LoliHouse] 相反的你和我 - 14 [1080p]</title><enclosure url="https://dl.test/14.torrent" length="1000"/></item>
			</channel></rss>`))
		case "/rss/restarted":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>Restarted</title>
				<item><title>[LoliHouse] 相反的你和我 - 01 [1080p]</title><enclosure url="https://dl.test/01.torrent" length="1000"/></item>
				<item><title>[LoliHouse] 相反的你和我 - 02 [1080p]</title><enclosure url="https://dl.test/02.torrent" length="1000"/></item>
			</channel></rss>`))
		case "/rss/normal":
			_, _ = w.Write([]byte(`<?xml version="1.0"?><rss version="2.0"><channel><title>Normal</title>
				<item><title>[LoliHouse] 独立多季番 - 01 [1080p]</title><enclosure url="https://dl.test/n01.torrent" length="1000"/></item>
			</channel></rss>`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer rssSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	_ = database.SetConfig(ctx, "ai.config", map[string]any{"smartEpisodeOffset": true})

	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	svc := NewService(database, recSvc, nil, nil)

	insertSub := func(sub Subscription) Subscription {
		t.Helper()
		if sub.EpisodeVersions == nil {
			sub.EpisodeVersions = map[string]int{}
		}
		if sub.FailedEnclosures == nil {
			sub.FailedEnclosures = map[string]int{}
		}
		if err := svc.insertSubscription(ctx, sub); err != nil {
			t.Fatalf("insertSub %s: %v", sub.ID, err)
		}
		return sub
	}

	// Case A: Merged S01 + continuous Part 2 RSS (13..14), originally subscribed as S02 with manual total=12.
	// Clicking "设为订阅季 (S01)" must set Season=1, TotalEpisodes=24, StartEpisode=13, CachedEpOffset=nil (no double offset!).
	subA := insertSub(Subscription{
		ID:                  "sub_a",
		RSSURL:              rssSrv.URL + "/rss/continuous",
		Name:                "正相反的你与我",
		TMDBID:              278043,
		Season:              2,
		StartEpisode:        1,
		TotalEpisodes:       12,
		ManualTotalEpisodes: true,
	})
	resA, err := svc.RescrapeTMDB(ctx, subA.ID, 278043, 1)
	if err != nil {
		t.Fatalf("RescrapeTMDB subA: %v", err)
	}
	if resA.Season != 1 || resA.TotalEpisodes != 24 || resA.StartEpisode != 13 || resA.ManualTotalEpisodes {
		t.Fatalf("Case A expected S01 total=24 start=13 autoTotal, got %+v", resA)
	}
	if resA.CachedEpOffset != nil {
		t.Fatalf("Case A continuous feed must NOT cache +12 offset (would double-offset 13->25), got %+v", resA.CachedEpOffset)
	}
	prevA, err := svc.FetchRSSPreview(ctx, resA.ID, nil)
	if err != nil || len(prevA) != 2 || prevA[0].EpisodeKey != "S01E13" {
		t.Fatalf("Case A preview expected S01E13, got %+v err=%v", prevA, err)
	}

	// Case B: Merged S01 + restarted Part 2 RSS (01..02, no S02 label), originally S02.
	// Clicking "设为订阅季 (S01)" must set Season=1, TotalEpisodes=24, StartEpisode=13 AND preserve +12 CachedEpOffset so 01->S01E13!
	subB := insertSub(Subscription{
		ID:            "sub_b",
		RSSURL:        rssSrv.URL + "/rss/restarted",
		Name:          "正相反的你与我",
		TMDBID:        278043,
		Season:        2,
		StartEpisode:  1,
		TotalEpisodes: 0,
	})
	resB, err := svc.RescrapeTMDB(ctx, subB.ID, 278043, 1)
	if err != nil {
		t.Fatalf("RescrapeTMDB subB: %v", err)
	}
	if resB.Season != 1 || resB.TotalEpisodes != 24 || resB.StartEpisode != 13 {
		t.Fatalf("Case B expected S01 total=24 start=13, got %+v", resB)
	}
	if resB.CachedEpOffset == nil || resB.CachedEpOffset.Offset != 12 || resB.CachedEpOffset.Season != 1 {
		t.Fatalf("Case B restarted feed must keep CachedEpOffset=+12 for S01, got %+v", resB.CachedEpOffset)
	}
	prevB, err := svc.FetchRSSPreview(ctx, resB.ID, nil)
	if err != nil || len(prevB) != 2 || prevB[0].EpisodeKey != "S01E13" || prevB[1].EpisodeKey != "S01E14" {
		t.Fatalf("Case B preview expected S01E13/S01E14, got %+v err=%v", prevB, err)
	}

	// Case C: Merged S01 WITHOUT >=75d air-date gap, continuous RSS (13..14), originally S02 -> S01 falls back to RSS minEp=13.
	subC := insertSub(Subscription{
		ID:           "sub_c",
		RSSURL:       rssSrv.URL + "/rss/continuous",
		Name:         "连播两季番",
		TMDBID:       278044,
		Season:       2,
		StartEpisode: 1,
	})
	resC, err := svc.RescrapeTMDB(ctx, subC.ID, 278044, 1)
	if err != nil {
		t.Fatalf("RescrapeTMDB subC: %v", err)
	}
	if resC.Season != 1 || resC.TotalEpisodes != 24 || resC.StartEpisode != 13 {
		t.Fatalf("Case C expected S01 total=24 start=13 from continuous RSS, got %+v", resC)
	}

	// Case D: Switching from StartEpisode=13 to an independent S02 (12 eps) must reset StartEpisode=1 and TotalEpisodes=12.
	subD := insertSub(Subscription{
		ID:            "sub_d",
		RSSURL:        rssSrv.URL + "/rss/normal",
		Name:          "独立多季番",
		TMDBID:        278045,
		Season:        1,
		StartEpisode:  13,
		TotalEpisodes: 24,
	})
	resD, err := svc.RescrapeTMDB(ctx, subD.ID, 278045, 2)
	if err != nil {
		t.Fatalf("RescrapeTMDB subD: %v", err)
	}
	if resD.Season != 2 || resD.TotalEpisodes != 12 || resD.StartEpisode != 1 {
		t.Fatalf("Case D expected S02 total=12 start=1, got %+v", resD)
	}

	// Case E: Same-season rescrape preserves user's custom StartEpisode (e.g. long-running anime start=1000).
	resD.StartEpisode = 1000
	if _, err := svc.UpdateSubscription(ctx, resD.ID, resD); err != nil {
		t.Fatalf("update resD start=1000: %v", err)
	}
	resE, err := svc.RescrapeTMDB(ctx, resD.ID, 278045, 2)
	if err != nil {
		t.Fatalf("RescrapeTMDB resD same season: %v", err)
	}
	if resE.StartEpisode != 1000 {
		t.Fatalf("Case E expected same-season rescrape to preserve startEpisode=1000, got %d", resE.StartEpisode)
	}
}

func TestBuildUserscriptSupportsYuzuAndClassicUI(t *testing.T) {
	script := BuildUserscript("http://192.168.1.10:3000", "test-key-123", "https://mikan.mirror.test")
	for _, want := range []string{
		"@version      1.3.0",
		"@match        *://mikan.mirror.test/*",
		"http://192.168.1.10:3000",
		"test-key-123",
		// Yuzu UI detail page & homepage expanded drawer selectors
		".yz-banner h1.yz-t-title",
		"img.yz-banner__poster",
		".yz-gsec__head",
		"a.yz-gnav__item",
		"li.yz-expand",
		"li.yz-group[data-subtitlegroupid]",
		"li.yz-card[data-bangumiid=",
		// Classic UI backwards compatibility
		".bangumi-title",
		".bangumi-poster",
		".subgroup-text",
		`a[href*="/RSS/Bangumi?"]`,
	} {
		if !strings.Contains(script, want) {
			t.Fatalf("expected userscript to contain %q", want)
		}
	}
}
