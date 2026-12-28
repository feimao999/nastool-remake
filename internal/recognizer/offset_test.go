package recognizer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestInferOffsetFromAirDateGapsAndDirectionA_B(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database)
	ctx := context.Background()

	// Direction A: TMDB has S01(12) + S02(12), fansub used absolute continuous numbering 13..24
	multiTMDB := &TMDBInfo{
		ID:   1001,
		Type: MediaTypeTV,
		Seasons: []SeasonSummary{
			{SeasonNumber: 1, EpisodeCount: 12},
			{SeasonNumber: 2, EpisodeCount: 12},
		},
	}
	// A1: S02E13 -> S02E01
	s, b, e := svc.MapEpisodeWithTMDBSeasons(ctx, multiTMDB, 2, 13, 14, nil, "")
	if s != 2 || b != 1 || e != 2 {
		t.Fatalf("Direction A1 expected S02E01-02, got S%02dE%02d-%02d", s, b, e)
	}
	// A2: unlabeled (S01) E15 -> S02E03
	s, b, _ = svc.MapEpisodeWithTMDBSeasons(ctx, multiTMDB, 1, 15, 0, nil, "")
	if s != 2 || b != 3 {
		t.Fatalf("Direction A2 expected S02E03, got S%02dE%02d", s, b)
	}

	// Direction B1: TMDB only has S01(24), batch has S01(1..12) and S02(1..12)
	mergedTMDB := &TMDBInfo{
		ID:   2002,
		Type: MediaTypeTV,
		Seasons: []SeasonSummary{
			{SeasonNumber: 1, EpisodeCount: 24},
		},
	}
	batch := &BatchSeasonStats{
		Counts: map[int]int{1: 12, 2: 12},
		MinEp:  map[int]int{1: 1, 2: 1},
		MaxEp:  map[int]int{1: 12, 2: 12},
	}
	s, b, _ = svc.MapEpisodeWithTMDBSeasons(ctx, mergedTMDB, 2, 1, 0, batch, "")
	if s != 1 || b != 13 {
		t.Fatalf("Direction B1 expected S01E13, got S%02dE%02d", s, b)
	}

	// Air-date gap fallback (>= 75 days between cour 1 & cour 2)
	s1Eps := []SeasonEpisodeInfo{
		{EpisodeNumber: 1, AirDate: "2024-01-05"},
		{EpisodeNumber: 12, AirDate: "2024-03-22"},
		{EpisodeNumber: 13, AirDate: "2024-07-05"}, // +105 days gap
		{EpisodeNumber: 24, AirDate: "2024-09-20"},
	}
	if off := InferOffsetFromAirDateGaps(s1Eps, 2); off != 12 {
		t.Fatalf("expected air-date gap offset 12, got %d", off)
	}
}

func TestSmartEpisodeOffsetEndToEndWithMockTMDBAndAI(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/3003":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                3003,
				"name":              "示例半年番",
				"original_name":     "Example Anime",
				"first_air_date":    "2024-01-05",
				"original_language": "ja",
				"genre_ids":         []int{16},
				"genres":            []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{
					{"season_number": 1, "episode_count": 24},
				},
			})
		case "/tv/3003/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 1,
				"name":          "第 1 季",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "第1集", "air_date": "2024-01-05"},
					{"episode_number": 12, "name": "第12集", "air_date": "2024-03-22"},
					{"episode_number": 13, "name": "第13集", "air_date": "2024-07-05"},
					{"episode_number": 24, "name": "第24集", "air_date": "2024-09-20"},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer tmdbSrv.Close()

	_ = database.SetConfig(context.Background(), configKeySystemBasic, map[string]any{"tmdbKey": "test-key"})
	svc := NewService(database)
	svc.SetTMDBBaseURL(tmdbSrv.URL)

	ctx := context.Background()
	if _, err := svc.SaveAIConfig(ctx, AIConfig{
		Provider:           "openai",
		SmartEpisodeOffset: true,
	}); err != nil {
		t.Fatalf("SaveAIConfig: %v", err)
	}

	// Single item S02E01 on merged TMDB S01 should auto-map to S01E13 via air-date gap + persist cache
	res := svc.Recognize(ctx, "Example Anime S02E01.mkv", 3003, MediaTypeTV)
	if !res.Matched || res.Parsed.SeasonNumber() != 1 || len(res.Parsed.Episodes) == 0 || res.Parsed.Episodes[0] != 13 {
		t.Fatalf("expected mapped S01E13, got matched=%v S=%v Eps=%v", res.Matched, res.Parsed.Season, res.Parsed.Episodes)
	}
	if res.TMDB == nil || res.TMDB.EpisodeTitle != "第13集" {
		t.Fatalf("expected enriched episode title 第13集, got %+v", res.TMDB)
	}
}

func TestMultiSeasonPart2AndOverflowOffsetAndSeason0Plan(t *testing.T) {
	if got := ExtractCourPartNumber("ReZero S02 Part 2 - 01.mkv"); got != 2 {
		t.Fatalf("expected Part 2 -> 2, got %d", got)
	}
	if got := ExtractCourPartNumber("无职转生 第2季 下半 - 01.mkv"); got != 2 {
		t.Fatalf("expected 下半 -> 2, got %d", got)
	}

	s0List := []SeasonEpisodeInfo{
		{EpisodeNumber: 1, Name: "Memory Snow 记忆雪", AirDate: "2018-10-06"},
		{EpisodeNumber: 2, Name: "冰结之绊", AirDate: "2019-11-08"},
		{EpisodeNumber: 3, Name: "OVA 1 特别篇", AirDate: "2020-01-01"},
	}
	if ep, title, ok := MatchSeasonZeroEpisodeLocal("[LoliHouse] ReZero - S00E01.mkv", s0List); !ok || ep != 1 || title == "" {
		t.Fatalf("expected S00E01 local match, got ep=%d title=%q ok=%v", ep, title, ok)
	}
	if ep, _, ok := MatchSeasonZeroEpisodeLocal("[VCB] 冰结之绊 [1080p].mkv", s0List); !ok || ep != 2 {
		t.Fatalf("expected 冰结之绊 -> S00E02, got ep=%d ok=%v", ep, ok)
	}
	if ep, _, ok := MatchSeasonZeroEpisodeLocal("[VCB] Visual Commentary 01.mkv", s0List); ok || ep != 0 {
		t.Fatalf("expected commentary not matched locally, got ep=%d ok=%v", ep, ok)
	}

	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	// Multi-season show: S1 (12 eps), S2 (24 eps split across >75-day break at E13), S0 (2 specials).
	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/4004":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 4004, "name": "示例多季番", "original_name": "Sample Multi", "first_air_date": "2023-01-01",
				"genres": []map[string]any{{"id": 16, "name": "动画"}},
				"seasons": []map[string]any{
					{"season_number": 0, "episode_count": 2, "name": "特别篇"},
					{"season_number": 1, "episode_count": 12, "name": "第 1 季", "air_date": "2023-01-01"},
					{"season_number": 2, "episode_count": 24, "name": "第 2 季", "air_date": "2024-01-05"},
				},
			})
		case "/search/tv":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{"id": 4004, "name": "示例多季番", "original_name": "Sample Multi", "first_air_date": "2023-01-01"},
				},
			})
		case "/tv/4004/season/2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 2, "name": "第 2 季",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "S2E1", "air_date": "2024-01-05"},
					{"episode_number": 12, "name": "S2E12", "air_date": "2024-03-22"},
					{"episode_number": 13, "name": "S2E13", "air_date": "2024-07-05"},
					{"episode_number": 24, "name": "S2E24", "air_date": "2024-09-20"},
				},
			})
		case "/tv/4004/season/0":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 0, "name": "特别篇",
				"episodes": []map[string]any{
					{"episode_number": 1, "name": "记忆雪", "air_date": "2023-10-01"},
					{"episode_number": 2, "name": "冰结之绊", "air_date": "2024-05-01"},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
		}
	}))
	defer tmdbSrv.Close()

	tavilyHits := 0
	tavilySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tavilyHits++
		_ = json.NewEncoder(w).Encode(map[string]any{
			"answer":  "异名续作《示例异名副标题》是《示例多季番》第 2 季下半部分，接第 13 集开始。",
			"results": []map[string]any{{"title": "Wiki", "url": "https://example.test", "content": "第2季下半从13集开始"}},
		})
	}))
	defer tavilySrv.Close()

	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reply := `{"dirs":[{"dir":"示例异名副标题","tmdb_id":4004,"media_type":"tv","season":2,"episode_offset":12,"reason":"Tavily证实为S2下半"}],"specials":[{"rel_path":"SPs/Special_Bond.mkv","action":"season0","season0_episode":2,"reason":"冰结之绊"},{"rel_path":"SPs/Hallucinated_Bonus.mkv","action":"season0","season0_episode":99,"reason":"不存在的集号测试防幻觉"}]}`
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"content": reply}}},
		})
	}))
	defer aiSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, configKeySystemBasic, map[string]any{"tmdbKey": "test-key"})
	svc := NewService(database)
	svc.SetTMDBBaseURL(tmdbSrv.URL)
	svc.AI().tavilyEndpoint = tavilySrv.URL
	if _, err := svc.SaveAIConfig(ctx, AIConfig{
		Enabled:             true,
		Provider:            "openai",
		BaseURL:             aiSrv.URL,
		APIKey:              "sk-test",
		Model:               "gpt-4o-mini",
		TavilyEnabled:       true,
		TavilyAPIKey:        "tvly-test",
		SmartEpisodeOffset:  true,
		SmartCollectionPlan: true,
	}); err != nil {
		t.Fatalf("SaveAIConfig: %v", err)
	}

	// 1. S02 Part 2 - 01 -> S02E13 and clears redundant PART2
	rPart2 := svc.Recognize(ctx, "示例多季番 S02 Part 2 - 01.mkv", 4004, MediaTypeTV)
	if rPart2.Parsed.SeasonNumber() != 2 || len(rPart2.Parsed.Episodes) == 0 || rPart2.Parsed.Episodes[0] != 13 {
		t.Fatalf("expected S02 Part 2 - 01 -> S02E13, got S=%v Eps=%v", rPart2.Parsed.Season, rPart2.Parsed.Episodes)
	}
	if rPart2.Parsed.Part != "" {
		t.Fatalf("expected redundant PART2 cleared after offset, got %q", rPart2.Parsed.Part)
	}

	// 2. Overflow season S03E01 (when TMDB only has 2 seasons) -> S02E13
	rOver := svc.Recognize(ctx, "示例多季番 S03E01.mkv", 4004, MediaTypeTV)
	if rOver.Parsed.SeasonNumber() != 2 || len(rOver.Parsed.Episodes) == 0 || rOver.Parsed.Episodes[0] != 13 {
		t.Fatalf("expected overflow S03E01 -> S02E13, got S=%v Eps=%v", rOver.Parsed.Season, rOver.Parsed.Episodes)
	}

	// 3. Complex collection planning: proactive Tavily + 1 AI call + anti-hallucination Season 0 guard
	root := t.TempDir()
	files := []string{
		root + "/Season 1/示例多季番 - 01.mkv",
		root + "/示例异名副标题/示例异名副标题 - 01.mkv",
		root + "/SPs/Special_Bond.mkv",
		root + "/SPs/Hallucinated_Bonus.mkv",
	}
	plan := svc.PlanComplexCollection(ctx, root, files, func(p string) bool {
		return p == files[2] || p == files[3]
	})
	if plan == nil || !plan.UsedAI || !plan.UsedTavily || tavilyHits == 0 {
		t.Fatalf("expected holistic AI + proactive Tavily plan, got plan=%+v tavilyHits=%d", plan, tavilyHits)
	}
	dp, ok := plan.DirPlans["示例异名副标题"]
	if !ok || dp.Season != 2 || dp.EpisodeOffset != 12 {
		t.Fatalf("expected alias subdir -> S2 +12, got %+v ok=%v", dp, ok)
	}
	spValid, ok := plan.SpecialPlans["SPs/Special_Bond.mkv"]
	if !ok || spValid.Action != "season0" || spValid.Season0Episode != 2 || spValid.Season0Title != "冰结之绊" {
		t.Fatalf("expected valid Season 0 match S00E02, got %+v ok=%v", spValid, ok)
	}
	spGuard, ok := plan.SpecialPlans["SPs/Hallucinated_Bonus.mkv"]
	if !ok || spGuard.Action != "special_raw" {
		t.Fatalf("expected hallucinated S00E99 downgraded to special_raw, got %+v ok=%v", spGuard, ok)
	}
}

func TestMergedS1ContinuousEp13BoundaryAndBatchDistinction(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	// TMDB S01 has 25 episodes total: Part 1 (1..12) + >=75-day hiatus + Part 2 (13..25), offset=12.
	var s1Eps []map[string]any
	for i := 1; i <= 12; i++ {
		s1Eps = append(s1Eps, map[string]any{
			"episode_number": i,
			"name":           "Part1",
			"air_date":       "2026-01-11",
		})
	}
	for i := 13; i <= 25; i++ {
		s1Eps = append(s1Eps, map[string]any{
			"episode_number": i,
			"name":           "Part2",
			"air_date":       "2026-10-04",
		})
	}

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/278043":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             278043,
				"name":           "正相反的你与我",
				"first_air_date": "2026-01-11",
				"seasons": []map[string]any{
					{"season_number": 1, "episode_count": 25, "name": "第 1 季", "air_date": "2026-01-11"},
				},
			})
		case "/tv/278043/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 1,
				"episodes":      s1Eps,
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]any{"tmdbKey": "test-key"})
	svc := NewService(database)
	svc.SetTMDBBaseURL(tmdbSrv.URL)
	_, _ = svc.SaveAIConfig(ctx, AIConfig{SmartEpisodeOffset: true})

	// 1. Single-item S02E13 (no batch stats) must map to S01E13, NOT S01E25!
	sSingle, eSingle := svc.MapMikanEpisode(ctx, 278043, "正相反的你与我", 2, 13)
	if sSingle != 1 || eSingle != 13 {
		t.Fatalf("single S02E13 -> S%02dE%02d, want S01E13", sSingle, eSingle)
	}

	// 2. Continuous Mikan feed batch (S02E13..S02E17) must keep 13..17 as S01E13..S01E17.
	contBatch := &BatchSeasonStats{
		Counts: map[int]int{2: 5},
		MinEp:  map[int]int{2: 13},
		MaxEp:  map[int]int{2: 17},
	}
	for ep := 13; ep <= 17; ep++ {
		sGot, eGot := svc.MapMikanEpisodeWithBatch(ctx, 278043, "正相反的你与我", 2, ep, contBatch)
		if sGot != 1 || eGot != ep {
			t.Fatalf("continuous batch S02E%02d -> S%02dE%02d, want S01E%02d", ep, sGot, eGot, ep)
		}
	}

	// 3. Restarted Part 2 batch (S02E01..S02E13, MinEp=1 <= 12) must add +12 -> S01E13..S01E25.
	restartBatch := &BatchSeasonStats{
		Counts: map[int]int{2: 13},
		MinEp:  map[int]int{2: 1},
		MaxEp:  map[int]int{2: 13},
	}
	sRestart13, eRestart13 := svc.MapMikanEpisodeWithBatch(ctx, 278043, "正相反的你与我", 2, 13, restartBatch)
	if sRestart13 != 1 || eRestart13 != 25 {
		t.Fatalf("restarted batch S02E13 -> S%02dE%02d, want S01E25", sRestart13, eRestart13)
	}
}
