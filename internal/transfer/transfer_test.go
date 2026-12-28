package transfer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

func TestFormatRelativeDestAndSubtitles(t *testing.T) {
	season := 2
	parsed := recognizer.ParsedMeta{
		Title:      "庆余年",
		Year:       "2019",
		Resolution: "1080p",
		Season:     &season,
		Episodes:   []int{12},
	}
	info := &recognizer.TMDBInfo{
		ID:    9527,
		Type:  recognizer.MediaTypeTV,
		Title: "庆余年",
		Year:  "2019",
	}

	gotTV := FormatRelativeDest(DefaultTVFormat, parsed, info, true)
	wantTV := filepath.Join("庆余年 (2019)", "Season 2", "庆余年 - S02E12 - 第12集")
	if gotTV != wantTV {
		t.Fatalf("FormatRelativeDest TV = %q, want %q", gotTV, wantTV)
	}

	parsedTVPart := parsed
	parsedTVPart.Part = "Part1"
	gotTVPart := FormatRelativeDest(DefaultTVFormat, parsedTVPart, info, true)
	wantTVPart := filepath.Join("庆余年 (2019)", "Season 2", "庆余年-Part1 - S02E12 - 第12集")
	if gotTVPart != wantTVPart {
		t.Fatalf("FormatRelativeDest TV with part = %q, want %q", gotTVPart, wantTVPart)
	}

	parsedMovie := recognizer.ParsedMeta{
		Title:      "流浪地球2",
		Year:       "2023",
		Resolution: "2160p",
	}
	infoMovie := &recognizer.TMDBInfo{
		ID:    842675,
		Type:  recognizer.MediaTypeMovie,
		Title: "流浪地球2",
		Year:  "2023",
	}
	gotMovie := FormatRelativeDest(DefaultMovieFormat, parsedMovie, infoMovie, false)
	wantMovie := filepath.Join("流浪地球2 (2023)", "流浪地球2 (2023) - 2160p")
	if gotMovie != wantMovie {
		t.Fatalf("FormatRelativeDest Movie = %q, want %q", gotMovie, wantMovie)
	}

	parsedMoviePart := parsedMovie
	parsedMoviePart.Part = "CD1"
	gotMoviePart := FormatRelativeDest(DefaultMovieFormat, parsedMoviePart, infoMovie, false)
	wantMoviePart := filepath.Join("流浪地球2 (2023)", "流浪地球2-CD1 (2023) - 2160p")
	if gotMoviePart != wantMoviePart {
		t.Fatalf("FormatRelativeDest Movie with part = %q, want %q", gotMoviePart, wantMoviePart)
	}

	// Subtitle transfer check
	tmp := t.TempDir()
	srcDir := filepath.Join(tmp, "src")
	dstDir := filepath.Join(tmp, "dst")
	_ = os.MkdirAll(srcDir, 0o755)
	srcVid := filepath.Join(srcDir, "Movie.2023.mkv")
	srcSub := filepath.Join(srcDir, "Movie.2023.chs.ass")
	dstVid := filepath.Join(dstDir, "流浪地球2 (2023) - 2160p.mkv")
	_ = os.WriteFile(srcVid, []byte("video"), 0o644)
	_ = os.WriteFile(srcSub, []byte("sub"), 0o644)

	ok, skipped, err := TransferFile(srcVid, dstVid, ModeCopy, OverwriteAlways)
	if err != nil || !ok || skipped {
		t.Fatalf("TransferFile failed: ok=%v skipped=%v err=%v", ok, skipped, err)
	}
	TransferMatchingSubtitles(srcVid, dstVid, ModeCopy, OverwriteAlways)

	dstSub := filepath.Join(dstDir, "流浪地球2 (2023) - 2160p.chs.ass")
	if _, err := os.Stat(dstSub); err != nil {
		t.Fatalf("expected subtitle at %s: %v", dstSub, err)
	}
}

func TestCollectionTransferScrapingUnmatchedAndWatcher(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]string{
		"tmdbKey": "test-tmdb-key",
	})

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/tv":
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "芙莉莲") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":                209867,
							"name":              "葬送的芙莉莲",
							"original_name":     "葬送のフリーレン",
							"first_air_date":    "2023-09-29",
							"genre_ids":         []int{16},
							"original_language": "ja",
							"origin_country":    []string{"JP"},
						},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		case "/3/search/movie", "/3/search/multi":
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		case "/3/tv/209867":
			if r.URL.Query().Get("language") == "en-US" {
				_ = json.NewEncoder(w).Encode(map[string]any{"name": "Frieren"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                209867,
				"name":              "葬送的芙莉莲",
				"original_name":     "葬送のフリーレン",
				"first_air_date":    "2023-09-29",
				"overview":          "魔幻冒险故事",
				"poster_path":       "/poster.jpg",
				"backdrop_path":     "/backdrop.jpg",
				"vote_average":      8.8,
				"original_language": "ja",
				"origin_country":    []string{"JP"},
				"status":            "Ended",
				"genres":            []map[string]any{{"id": 16, "name": "动画"}},
				"external_ids":      map[string]any{"imdb_id": "tt22248376"},
			})
		case "/3/tv/209867/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "第 1 季",
				"air_date": "2023-09-29",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "冒险的结束", "air_date": "2023-09-29", "vote_average": 8.5},
					{"episode_number": 2, "name": "不必杀死魔法", "air_date": "2023-09-29", "vote_average": 8.6},
				},
			})
		case "/img/poster.jpg", "/img/backdrop.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("fake-jpeg-bytes"))
		case "/ai/v1/chat/completions":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "一、【合集内容概览】：正片 2 集 + NCOP。\n二、【已转入媒体库】：Season 01。\n三、【未转移】：NCOP 留在原目录。"}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(mockServer.URL + "/3")
	_, _ = recSvc.SaveAIConfig(ctx, recognizer.AIConfig{
		Enabled:  true,
		Provider: "local",
		BaseURL:  mockServer.URL + "/ai",
		Model:    "qwen2.5:7b",
	})

	xferSvc := NewService(database, recSvc, nil)
	xferSvc.SetScraperImageBaseURL(mockServer.URL + "/img")
	var noticeMu sync.Mutex
	var notices []notify.Message
	xferSvc.SetNotifier(func(_ context.Context, msg notify.Message) {
		noticeMu.Lock()
		notices = append(notices, msg)
		noticeMu.Unlock()
	})

	workspace := t.TempDir()
	srcCollection := filepath.Join(workspace, "downloads", "FrierenCollection")
	animeLib := filepath.Join(workspace, "library", "anime")
	_ = os.MkdirAll(filepath.Join(srcCollection, "SPs"), 0o755)
	_ = os.MkdirAll(animeLib, 0o755)

	_ = os.WriteFile(filepath.Join(srcCollection, "[ANi] 葬送的芙莉莲 - 01 [1080P].mkv"), []byte("ep1"), 0o644)
	_ = os.WriteFile(filepath.Join(srcCollection, "[ANi] 葬送的芙莉莲 - 02 [1080P].mkv"), []byte("ep2"), 0o644)
	_ = os.WriteFile(filepath.Join(srcCollection, "[ANi] 葬送的芙莉莲 - NCOP [1080P].mkv"), []byte("ncop"), 0o644)
	_ = os.WriteFile(filepath.Join(srcCollection, "SPs", "[ANi] 葬送的芙莉莲 [Visual Commentary 01].mkv"), []byte("sp1"), 0o644)

	_, err = xferSvc.SaveSettings(ctx, Settings{
		DefaultMode:        ModeCopy,
		OverwriteMode:      OverwriteAlways,
		MinFileSizeMB:      0,
		AnimeTargetDir:     animeLib,
		TVTargetDir:        animeLib,
		MovieTargetDir:     animeLib,
		MovieFormat:        DefaultMovieFormat,
		TVFormat:           DefaultTVFormat,
		SecondaryCategory:  true,
		ScrapeNFO:          true,
		ScrapeImages:       true,
		CollectionGuideTxt: true,
		RefreshMediaServer: false,
	})
	if err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	report, err := xferSvc.TransferPath(ctx, TransferRequest{SourcePath: srcCollection})
	if err != nil {
		t.Fatalf("TransferPath collection: %v", err)
	}
	if report.TotalFiles != 3 || report.Succeeded != 3 {
		t.Fatalf("expected 2 main episodes + 1 SPs special transferred (skipping NCOP), got %+v", report)
	}
	if report.GuideWritten == "" {
		t.Fatalf("expected 文件夹内容说明.txt to be written")
	}

	showDir := filepath.Join(animeLib, "完结动漫", "葬送的芙莉莲 (2023)")
	for _, mustExist := range []string{
		filepath.Join(showDir, "tvshow.nfo"),
		filepath.Join(showDir, "poster.jpg"),
		filepath.Join(showDir, "fanart.jpg"),
		filepath.Join(showDir, "文件夹内容说明.txt"),
		filepath.Join(showDir, "Season 1", "season.nfo"),
		filepath.Join(showDir, "Season 1", "葬送的芙莉莲 - S01E01 - 第1集.mkv"),
		filepath.Join(showDir, "Season 1", "葬送的芙莉莲 - S01E01 - 第1集.nfo"),
		filepath.Join(showDir, "Specials", "[ANi] 葬送的芙莉莲 [Visual Commentary 01].mkv"),
	} {
		if _, err := os.Stat(mustExist); err != nil {
			t.Fatalf("expected artifact missing (%s): %v", mustExist, err)
		}
	}

	guideRaw, err := os.ReadFile(filepath.Join(showDir, "文件夹内容说明.txt"))
	if err != nil {
		t.Fatalf("read guide txt: %v", err)
	}
	guideStr := string(guideRaw)
	if strings.Contains(guideStr, "Season 01") || !strings.Contains(guideStr, "Season 1") {
		t.Fatalf("expected Season 01 normalized to Season 1 in 文件夹内容说明.txt, got:\n%s", guideStr)
	}

	deadlineNotice := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadlineNotice) {
		noticeMu.Lock()
		n := len(notices)
		noticeMu.Unlock()
		if n >= 1 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	noticeMu.Lock()
	if len(notices) != 1 {
		t.Fatalf("expected 1 merged collection transfer notification, got %d: %+v", len(notices), notices)
	}
	gotNotice := notices[0]
	noticeMu.Unlock()
	if !strings.Contains(gotNotice.Title, "葬送的芙莉莲 (2023) S01E01-E02 共2集（含1个特典） 已入库") {
		t.Fatalf("unexpected transfer notification title: %q", gotNotice.Title)
	}
	if gotNotice.Image != "/backdrop.jpg" || gotNotice.PosterImage != "/poster.jpg" || gotNotice.SimplifiedText == "" {
		t.Fatalf("expected rich image + simplified text on transfer notification, got %+v", gotNotice)
	}

	// Unmatched manual resolution test
	unknownSrc := filepath.Join(workspace, "downloads", "MysteryShow.S01E01.mkv")
	_ = os.WriteFile(unknownSrc, []byte("mystery"), 0o644)
	unReport, err := xferSvc.TransferPath(ctx, TransferRequest{SourcePath: unknownSrc})
	if err != nil {
		t.Fatalf("TransferPath unknown: %v", err)
	}
	if unReport.Unmatched != 1 {
		t.Fatalf("expected 1 unmatched item, got %+v", unReport)
	}
	pending, err := xferSvc.ListUnmatched(ctx, false)
	if err != nil || len(pending) != 1 {
		t.Fatalf("expected 1 pending unmatched row, got %+v err=%v", pending, err)
	}
	resReport, err := xferSvc.ResolveUnmatched(ctx, pending[0].ID, 209867, recognizer.MediaTypeAnime, nil, "", ModeCopy)
	if err != nil || resReport.Succeeded != 1 {
		t.Fatalf("ResolveUnmatched failed: rep=%+v err=%v", resReport, err)
	}
	pendingAfter, _ := xferSvc.ListUnmatched(ctx, false)
	if len(pendingAfter) != 0 {
		t.Fatalf("expected 0 pending after resolution, got %d", len(pendingAfter))
	}

	// SyncDir CRUD + fsnotify Watcher test
	watchSrc := filepath.Join(workspace, "watch-in")
	_ = os.MkdirAll(watchSrc, 0o755)
	syncRule, err := xferSvc.CreateSyncDir(ctx, SyncDir{
		SourceDir:     watchSrc,
		TargetDir:     animeLib,
		Mode:          ModeCopy,
		RenameEnabled: true,
		Compatibility: false,
		Enabled:       true,
	})
	if err != nil || syncRule.ID == 0 {
		t.Fatalf("CreateSyncDir failed: %+v err=%v", syncRule, err)
	}

	// Speed up watcher debounce in test by constructing watcher directly
	wCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	w := &Watcher{
		svc:            xferSvc,
		debounceDelay:  200 * time.Millisecond,
		compatInterval: 10 * time.Second,
		cancel:         cancel,
		reloadC:        make(chan struct{}, 1),
		pending:        make(map[string]pendingEvent),
	}
	go w.run(wCtx)
	time.Sleep(250 * time.Millisecond)

	dropped := filepath.Join(watchSrc, "葬送的芙莉莲.S01E02.1080p.mkv")
	_ = os.WriteFile(dropped, []byte("watched-ep2"), 0o644)

	deadline := time.Now().Add(4 * time.Second)
	syncedOK := false
	for time.Now().Before(deadline) {
		if xferSvc.IsSourceSucceeded(ctx, dropped) {
			syncedOK = true
			break
		}
		time.Sleep(150 * time.Millisecond)
	}
	if !syncedOK {
		t.Fatalf("expected fsnotify watcher to auto-transfer %s within 4s", dropped)
	}
}

func TestHistoryPaginationAndMaxRecordsPruning(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	svc := NewService(database, nil, nil)
	maxThree := 3
	if _, err := svc.SaveSettings(ctx, Settings{
		DefaultMode:       ModeCopy,
		HistoryMaxRecords: &maxThree,
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	for i := 1; i <= 5; i++ {
		svc.insertHistory(ctx, HistoryRecord{
			SourcePath: filepath.Join("/dl", "ep"+string(rune('0'+i))+".mkv"),
			DestPath:   filepath.Join("/lib", "ep"+string(rune('0'+i))+".mkv"),
			Mode:       ModeCopy,
			Title:      "测试剧集",
			Status:     "success",
		})
	}

	page1, total, err := svc.ListHistoryPage(ctx, "", 2, 0)
	if err != nil || total != 3 || len(page1) != 2 {
		t.Fatalf("expected total=3 pruned and page1 len=2, got total=%d len=%d err=%v", total, len(page1), err)
	}
	page2, total2, err := svc.ListHistoryPage(ctx, "", 2, 2)
	if err != nil || total2 != 3 || len(page2) != 1 {
		t.Fatalf("expected page2 len=1, got total=%d len=%d err=%v", total2, len(page2), err)
	}
}

func TestExtractAndAppendMediaRevisionTag(t *testing.T) {
	cases := []struct {
		src  string
		want string
	}{
		{"[ANi] 葬送的芙莉莲 - 05 [1080P].mkv", ""},
		{"[ANi] 葬送的芙莉莲 - 05v2 [1080P].mkv", "v2"},
		{"[LoliHouse] Show [05v2][1080p].mkv", "v2"},
		{"Show.S01E05v3.1080p.mkv", "v3"},
		{"Show EP05v2.mkv", "v2"},
		{"番剧 第05话v2.mkv", "v2"},
		{"番剧 第05v2集.mkv", "v2"},
		{"[Sub] Show - 05 [v2].mkv", "v2"},
		{"Show - S01E05 - 第5集 - v2.mkv", "v2"},
	}
	for _, tc := range cases {
		if got := ExtractMediaRevisionTag(tc.src); got != tc.want {
			t.Fatalf("ExtractMediaRevisionTag(%q) = %q, want %q", tc.src, got, tc.want)
		}
	}

	base := filepath.Join("葬送的芙莉莲 (2023)", "Season 1", "葬送的芙莉莲 - S01E05 - 第5集")
	gotV2 := AppendRevisionTag(base, "[ANi] 葬送的芙莉莲 - 05v2 [1080P].mkv")
	wantV2 := base + " - v2"
	if gotV2 != wantV2 {
		t.Fatalf("AppendRevisionTag v2 = %q, want %q", gotV2, wantV2)
	}
	// Idempotent when already ending with " - v2"
	if gotAgain := AppendRevisionTag(gotV2, "[ANi] 葬送的芙莉莲 - 05v2 [1080P].mkv"); gotAgain != wantV2 {
		t.Fatalf("AppendRevisionTag idempotent = %q, want %q", gotAgain, wantV2)
	}
	// Regular v1 stays untouched
	if gotV1 := AppendRevisionTag(base, "[ANi] 葬送的芙莉莲 - 05 [1080P].mkv"); gotV1 != base {
		t.Fatalf("AppendRevisionTag v1 = %q, want %q", gotV1, base)
	}
}

func TestSingleSpecialSeason0MatchAndOptionAFallback(t *testing.T) {
	// 1. Keyword detection: Chinese 特别篇 matches without false-matching [Spring]
	if !IsOVAOrSpecialHint("/dl/[SBSUB][CONAN][the_Counterfeit_Case_of_Ultra_30].mkv", "[银色子弹字幕组][名侦探柯南][特别篇 30号杀人事件][1080P]", recognizer.ParsedMeta{}) {
		t.Fatalf("expected IsOVAOrSpecialHint to detect Chinese 特别篇 in titleHint")
	}
	if IsOVAOrSpecialHint("/dl/[Sub][Spring] Show - 01.mkv", "", recognizer.ParsedMeta{}) {
		t.Fatalf("expected [Spring] not to false-match SP special regex")
	}

	// 2. Empty episode number must never emit dangling "第集"
	s1 := 1
	relEmptyEp := FormatRelativeDest(DefaultTVFormat, recognizer.ParsedMeta{Title: "名侦探柯南", Year: "1996", Season: &s1}, &recognizer.TMDBInfo{Title: "名侦探柯南", Year: "1996"}, true)
	if strings.Contains(relEmptyEp, "第集") {
		t.Fatalf("FormatRelativeDest emitted dangling 第集: %q", relEmptyEp)
	}

	// 3. End-to-end single-file transfer for Conan special (local S00 match + Option A fallback)
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/30983":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             30983,
				"name":           "名侦探柯南",
				"original_name":  "名探偵コナン",
				"first_air_date": "1996-01-08",
				"genres":         []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{
					{"season_number": 0, "name": "特别篇", "episode_count": 1},
					{"season_number": 1, "name": "第 1 季", "episode_count": 1225},
				},
			})
		case "/tv/30983/season/0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 0,
				"episodes": []map[string]any{
					{"episode_number": 35, "name": "30号杀人事件", "air_date": "2026-12-20"},
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"success":false,"status_code":34}`))
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	recSvc := recognizer.NewService(database)
	recSvc.SetTMDBBaseURL(tmdbSrv.URL)
	xferSvc := NewService(database, recSvc, nil)

	workspace := t.TempDir()
	animeLib := filepath.Join(workspace, "anime")
	_ = os.MkdirAll(animeLib, 0o755)
	if _, err := xferSvc.SaveSettings(ctx, Settings{
		DefaultMode:       ModeCopy,
		OverwriteMode:     OverwriteAlways,
		MinFileSizeMB:     0,
		AnimeTargetDir:    animeLib,
		TVFormat:          DefaultTVFormat,
		SecondaryCategory: false,
		ScrapeNFO:         false,
		ScrapeImages:      false,
	}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	// Case A: Matched in TMDB Season 0 via Mikan original title hint -> Specials/名侦探柯南 - S00E35 - 30号杀人事件.mkv
	srcMatched := filepath.Join(workspace, "[SBSUB][CONAN][the_Counterfeit_Case_of_Ultra_30][WEBRIP][1080P].mkv")
	_ = os.WriteFile(srcMatched, []byte("conan-special-30"), 0o644)
	repA, err := xferSvc.TransferPath(ctx, TransferRequest{
		SourcePath:      srcMatched,
		Mode:            ModeCopy,
		TMDBID:          30983,
		MediaType:       recognizer.MediaTypeAnime,
		HintSeason:      1,
		SourceTitleHint: "[银色子弹字幕组][名侦探柯南][特别篇 30号杀人事件][WEBRIP][简繁日多语MKV][PGS][1080P]",
	})
	if err != nil || repA.Succeeded != 1 {
		t.Fatalf("Case A transfer failed: rep=%+v err=%v", repA, err)
	}
	wantA := filepath.Join(animeLib, "名侦探柯南 (1996)", "Specials", "名侦探柯南 - S00E35 - 30号杀人事件.mkv")
	if repA.Items[0].DestPath != wantA {
		t.Fatalf("Case A DestPath = %q, want %q", repA.Items[0].DestPath, wantA)
	}

	// Case B: Unnumbered special with NO TMDB Season 0 hit -> Option A raw filename inside Specials/ (never S01 - 第集.mkv!)
	srcRaw := filepath.Join(workspace, "[SBSUB][CONAN][Unmatched_Bonus_Clip][WEBRIP][1080P].mkv")
	_ = os.WriteFile(srcRaw, []byte("conan-bonus-raw"), 0o644)
	repB, err := xferSvc.TransferPath(ctx, TransferRequest{
		SourcePath: srcRaw,
		Mode:       ModeCopy,
		TMDBID:     30983,
		MediaType:  recognizer.MediaTypeAnime,
		HintSeason: 1,
	})
	if err != nil || repB.Succeeded != 1 {
		t.Fatalf("Case B transfer failed: rep=%+v err=%v", repB, err)
	}
	wantB := filepath.Join(animeLib, "名侦探柯南 (1996)", "Specials", "[SBSUB][CONAN][Unmatched_Bonus_Clip][WEBRIP][1080P].mkv")
	if repB.Items[0].DestPath != wantB {
		t.Fatalf("Case B DestPath = %q, want %q", repB.Items[0].DestPath, wantB)
	}
}
