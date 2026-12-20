package recognizer

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestChineseNumeralsAndCustomWords(t *testing.T) {
	cases := []struct {
		in   string
		want int
	}{
		{"十二", 12},
		{"二十五", 25},
		{"一百零八", 108},
		{"III", 3},
		{"07", 7},
	}
	for _, tc := range cases {
		got, ok := ParseNumber(tc.in)
		if !ok || got != tc.want {
			t.Fatalf("ParseNumber(%q) = (%d, %v), want (%d, true)", tc.in, got, ok, tc.want)
		}
	}

	words := []CustomWord{
		{WordType: WordIgnore, Pattern: "[NOISE]", Enabled: true},
		{WordType: WordReplace, Pattern: "Frieren", Replacement: "葬送的芙莉莲", Enabled: true},
		{WordType: WordReplaceOffset, Pattern: "Part2", Replacement: "S02", FrontRe: `-\s*`, BackRe: `\s*\[`, OffsetExpr: "EP-12", Enabled: true},
		{WordType: WordOffsetOnly, FrontRe: `第`, BackRe: `集`, OffsetExpr: "EP+2", Enabled: true},
	}

	got, applied := ApplyCustomWords("[NOISE] Frieren Part2 - 15 [1080p]", words)
	if got != "葬送的芙莉莲 S02 - 03 [1080p]" {
		t.Fatalf("ApplyCustomWords got %q", got)
	}
	if len(applied.Ignored) != 1 || len(applied.Replaced) != 2 || len(applied.Offset) != 1 {
		t.Fatalf("unexpected applied metadata: %+v", applied)
	}

	got2, _ := ApplyCustomWords("某番 第3集.mkv", words)
	if got2 != "某番 第5集.mkv" {
		t.Fatalf("WordOffsetOnly got %q", got2)
	}
}

func TestParseFilenameAndCategoryRules(t *testing.T) {
	movie := ParseFilename("Oppenheimer.2023.2160p.UHD.BluRay.REMUX.HEVC.TrueHD.Atmos-Group.mkv", nil)
	if movie.Type != MediaTypeMovie || movie.Title != "Oppenheimer" || movie.Year != "2023" || movie.Resolution != "2160p" || movie.VideoCodec != "HEVC" {
		t.Fatalf("unexpected movie parse: %+v", movie)
	}

	cnTV := ParseFilename("庆余年 第二季 第十二集 [1080p].mp4", nil)
	if cnTV.Type != MediaTypeTV || cnTV.Title != "庆余年" || cnTV.SeasonNumber() != 2 || len(cnTV.Episodes) != 1 || cnTV.Episodes[0] != 12 {
		t.Fatalf("unexpected cnTV parse: %+v", cnTV)
	}

	anime := ParseFilename("[ANi] 葬送的芙莉莲 / Sousou no Frieren - 01v2 [1080P][Baha][WEB-DL].mkv", nil)
	if !anime.IsAnime || anime.Title != "葬送的芙莉莲" || anime.EnTitle != "Sousou no Frieren" || len(anime.Episodes) != 1 || anime.Episodes[0] != 1 || anime.Revision != "v2" {
		t.Fatalf("unexpected anime parse: %+v", anime)
	}

	ova := ParseFilename("/downloads/Made in Abyss (2017)/[Subs] Made in Abyss OVA 01.mkv", nil)
	if ova.Season == nil || *ova.Season != 0 || !ova.IsSpecial {
		t.Fatalf("expected OVA to map to Season 0 special: %+v", ova)
	}

	parentFallback := ParseFilename("/downloads/Severance.2022.S02E04.1080p/04.mkv", nil)
	if parentFallback.Title != "Severance" || parentFallback.SeasonNumber() != 2 || len(parentFallback.Episodes) != 1 || parentFallback.Episodes[0] != 4 {
		t.Fatalf("unexpected parent fallback parse: %+v", parentFallback)
	}

	cats := DefaultCategoryConfig()
	if got := cats.Classify(&TMDBInfo{Type: MediaTypeMovie, OriginalLanguage: "zh"}, MediaTypeMovie); got != "华语电影" {
		t.Fatalf("expected 华语电影, got %q", got)
	}
	if got := cats.Classify(&TMDBInfo{Type: MediaTypeMovie, GenreIDs: []int{16}, OriginalLanguage: "ja"}, MediaTypeMovie); got != "动画电影" {
		t.Fatalf("expected 动画电影, got %q", got)
	}
	if got := cats.Classify(&TMDBInfo{Type: MediaTypeTV, GenreIDs: []int{16}, OriginCountry: []string{"CN"}, OriginalLanguage: "zh"}, MediaTypeAnime); got != "国漫" {
		t.Fatalf("expected 国漫, got %q", got)
	}
	if got := cats.Classify(&TMDBInfo{Type: MediaTypeTV, OriginCountry: []string{"JP"}}, MediaTypeTV); got != "日韩剧" {
		t.Fatalf("expected 日韩剧, got %q", got)
	}
}

func TestRecognizeTMDBAndTwoStageAIFallback(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	if err := database.SetConfig(ctx, configKeySystemBasic, map[string]string{
		"tmdbKey": "test-tmdb-key",
	}); err != nil {
		t.Fatalf("set system config: %v", err)
	}

	var seenProviders []string
	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/tv":
			q := r.URL.Query().Get("query")
			if strings.Contains(q, "芙莉莲") || strings.Contains(q, "Frieren") {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"results": []map[string]any{
						{
							"id":                209867,
							"name":              "葬送的芙莉莲",
							"original_name":     "葬送のフリーレン",
							"first_air_date":    "2023-09-29",
							"genre_ids":         []int{16, 18},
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
				_ = json.NewEncoder(w).Encode(map[string]any{"name": "Frieren: Beyond Journey's End"})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":                209867,
				"name":              "葬送的芙莉莲",
				"original_name":     "葬送のフリーレン",
				"first_air_date":    "2023-09-29",
				"overview":          "勇者一行打倒魔王之后的故事。",
				"poster_path":       "/poster.jpg",
				"backdrop_path":     "/backdrop.jpg",
				"vote_average":      8.9,
				"original_language": "ja",
				"origin_country":    []string{"JP"},
				"status":            "Ended",
				"genres":            []map[string]any{{"id": 16, "name": "动画"}, {"id": 18, "name": "剧情"}},
				"external_ids":      map[string]any{"imdb_id": "tt22248376", "tvdb_id": 424536},
			})
		case "/3/tv/209867/season/1":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"name":     "第 1 季",
				"air_date": "2023-09-29",
				"episodes": []map[string]any{
					{"episode_number": 5, "name": "死者的幻影", "air_date": "2023-10-06", "vote_average": 8.4},
				},
			})
		case "/v1/chat/completions":
			seenProviders = append(seenProviders, "openai")
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			msgs := req["messages"].([]any)
			userText := msgs[len(msgs)-1].(map[string]any)["content"].(string)
			content := `{"title":"葬送的芙莉莲","original_title":"葬送のフリーレン","en_title":"Frieren","search_keywords":["葬送的芙莉莲"],"type":"tv","season":1,"episode":5}`
			if strings.Contains(userText, "tmdb_candidates") {
				content = `{"tmdb_id":209867,"type":"tv"}`
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": "<think>checking</think>\n```json\n" + content + "\n```"}}},
			})
		case "/claude/v1/messages":
			seenProviders = append(seenProviders, "claude")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"content": []map[string]any{{"type": "text", "text": "OK"}},
			})
		case "/gemini/v1beta/models/gemini-2.5-flash:generateContent":
			seenProviders = append(seenProviders, "gemini")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"candidates": []map[string]any{
					{"content": map[string]any{"parts": []map[string]any{{"text": "OK"}}}},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	svc := NewService(database)
	svc.tmdb.baseURL = mockServer.URL + "/3"

	// 1. Direct TMDB match
	direct := svc.Recognize(ctx, "[ANi] 葬送的芙莉莲 - 05 [1080P].mkv", 0, "")
	if !direct.Matched || direct.Method != "tmdb" || direct.TMDB == nil || direct.TMDB.ID != 209867 || direct.Category != "完结动漫" {
		t.Fatalf("expected direct TMDB match, got: %+v", direct)
	}
	if direct.TMDB.EpisodeTitle != "死者的幻影" {
		t.Fatalf("expected enriched episode title, got %q", direct.TMDB.EpisodeTitle)
	}

	// 2. Cryptic filename requiring AI Stage-1 extraction + TMDB lookup
	if _, err := svc.SaveAIConfig(ctx, AIConfig{
		Enabled:  true,
		Provider: "openai",
		BaseURL:  mockServer.URL + "/v1",
		APIKey:   "sk-test",
		Model:    "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("SaveAIConfig: %v", err)
	}
	aiMatch := svc.Recognize(ctx, "XYZ.Cryptic.S01E05.mkv", 0, "")
	if !aiMatch.Matched || aiMatch.Method != "ai+tmdb" || aiMatch.TMDB == nil || aiMatch.TMDB.ID != 209867 {
		t.Fatalf("expected ai+tmdb match, got: %+v", aiMatch)
	}

	// 3. Test Claude & Gemini provider test paths cleanly
	if msg, err := svc.TestAIConnection(ctx, AIConfig{Provider: "claude", BaseURL: mockServer.URL + "/claude", APIKey: "sk-ant", Model: "claude-sonnet-4-5"}); err != nil || !strings.Contains(msg, "OK") {
		t.Fatalf("claude test failed: msg=%q err=%v", msg, err)
	}
	if msg, err := svc.TestAIConnection(ctx, AIConfig{Provider: "gemini", BaseURL: mockServer.URL + "/gemini", APIKey: "gm-key", Model: "gemini-2.5-flash"}); err != nil || !strings.Contains(msg, "OK") {
		t.Fatalf("gemini test failed: msg=%q err=%v", msg, err)
	}
	if len(seenProviders) < 3 {
		t.Fatalf("expected openai/claude/gemini calls, saw %v", seenProviders)
	}
}

func TestSequelTVRecognitionIgnoresAISequelBroadcastYear(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("db.Open: %v", err)
	}
	defer func() { _ = database.Close() }()

	ctx := context.Background()
	if err := database.SetConfig(ctx, configKeySystemBasic, map[string]string{
		"tmdbKey": "test-tmdb-key",
	}); err != nil {
		t.Fatalf("set system config: %v", err)
	}

	mockServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/3/search/tv":
			if r.URL.Query().Get("first_air_date_year") == "2026" {
				// Parent series aired in 2024, so year=2026 returns empty
				_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []map[string]any{
					{
						"id":             206679,
						"name":           "佐佐木与文鸟小哔",
						"original_name":  "佐々木とピーちゃん",
						"first_air_date": "2024-01-05",
					},
				},
			})
		case "/3/tv/206679":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id":             206679,
				"name":           "佐佐木与文鸟小哔",
				"original_name":  "佐々木とピーちゃん",
				"first_air_date": "2024-01-05",
				"origin_country": []string{"JP"},
				"genres":         []map[string]any{{"id": 16, "name": "动画"}},
			})
		case "/3/tv/206679/season/2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"season_number": 2,
				"episodes":      []map[string]any{{"episode_number": 1, "name": "Ep1"}},
			})
		case "/v1/chat/completions":
			// Simulate AI Stage 1 mistakenly returning Season 2's broadcast year (2026)
			content := `{"title":"佐佐木与文鸟小哔","original_title":"佐々木とピーちゃん","en_title":"Sasaki and Peeps","search_keywords":["佐佐木与文鸟小哔"],"type":"tv","year":"2026","season":2,"episode":null}`
			_ = json.NewEncoder(w).Encode(map[string]any{
				"choices": []map[string]any{{"message": map[string]any{"content": content}}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer mockServer.Close()

	svc := NewService(database)
	svc.tmdb.baseURL = mockServer.URL + "/3"
	if _, err := svc.SaveAIConfig(ctx, AIConfig{
		Enabled:  true,
		Priority: true,
		Provider: "openai",
		BaseURL:  mockServer.URL + "/v1",
		APIKey:   "sk-test",
		Model:    "gpt-4o-mini",
	}); err != nil {
		t.Fatalf("SaveAIConfig: %v", err)
	}

	res := svc.Recognize(ctx, "佐佐木与文鸟小哔 第二季", 0, MediaTypeTV)
	if !res.Matched || res.TMDB == nil || res.TMDB.ID != 206679 {
		t.Fatalf("expected sequel TV to match parent TMDB #206679 despite 2026 sequel year, got: %+v", res)
	}
	if res.Parsed.SeasonNumber() != 2 {
		t.Fatalf("expected season=2, got %d", res.Parsed.SeasonNumber())
	}
}
