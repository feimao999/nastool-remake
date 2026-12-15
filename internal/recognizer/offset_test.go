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
