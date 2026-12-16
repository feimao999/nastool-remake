package recognizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

func TestPersistentTMDBCacheLifecycleAndTitleOverride(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var searchCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/search/tv"):
			searchCalls.Add(1)
			_, _ = w.Write([]byte(`{"results":[{"id":12345,"name":"葬送的芙莉莲","original_name":"葬送のフリーレン","first_air_date":"2023-09-29","genre_ids":[16],"original_language":"ja","origin_country":["JP"]}]}`))
		case r.URL.Path == "/tv/12345":
			_, _ = w.Write([]byte(`{"id":12345,"name":"葬送的芙莉莲","original_name":"葬送のフリーレン","first_air_date":"2023-09-29","poster_path":"/frieren.jpg","genres":[{"id":16,"name":"动画"}],"original_language":"ja","origin_country":["JP"]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer srv.Close()

	_ = database.SetConfig(context.Background(), configKeyTransferSettings, map[string]any{
		"tmdbKey":                "test-tmdb-key",
		"tmdbCacheExpireEnabled": true,
		"tmdbCacheExpireDays":    10,
	})

	svc := NewService(database)
	svc.SetTMDBBaseURL(srv.URL)

	ctx := context.Background()
	res1 := svc.Recognize(ctx, "[LoliHouse] 葬送的芙莉莲 - 01 [WebRip 1080p].mkv", 0, MediaTypeTV)
	if !res1.Matched || res1.TMDB == nil || res1.TMDB.ID != 12345 {
		t.Fatalf("first recognize failed: %+v", res1)
	}
	if searchCalls.Load() != 1 {
		t.Fatalf("expected 1 TMDB search call, got %d", searchCalls.Load())
	}

	// Verify entry appears in ListTMDBCache and edit its display title.
	items, total, err := svc.ListTMDBCache(ctx, "芙莉莲", 1, 20)
	if err != nil || total != 1 || len(items) != 1 {
		t.Fatalf("expected 1 cache entry, got total=%d len=%d err=%v", total, len(items), err)
	}
	if err := svc.UpdateTMDBCacheTitle(ctx, items[0].CacheKey, "芙莉莲（自定义标题）"); err != nil {
		t.Fatalf("update cache title: %v", err)
	}

	// Second recognize should hit persistent cache without searching TMDB and apply custom title!
	res2 := svc.Recognize(ctx, "[LoliHouse] 葬送的芙莉莲 - 02 [WebRip 1080p].mkv", 0, MediaTypeTV)
	if !res2.Matched || res2.Method != "cache" || res2.TMDB == nil || res2.TMDB.Title != "芙莉莲（自定义标题）" {
		t.Fatalf("expected cache hit with custom title, got method=%s title=%v", res2.Method, res2.TMDB)
	}
	if searchCalls.Load() != 1 {
		t.Fatalf("expected no additional TMDB search on cache hit, got %d", searchCalls.Load())
	}

	// BypassCache should skip persistent cache, hit TMDB again, and refresh the cached title!
	res3 := svc.RecognizeWithOptions(ctx, "[LoliHouse] 葬送的芙莉莲 - 03 [WebRip 1080p].mkv", 0, MediaTypeTV, nil, RecognizeOptions{BypassCache: true})
	if !res3.Matched || res3.Method == "cache" || res3.TMDB == nil || res3.TMDB.Title != "葬送的芙莉莲" {
		t.Fatalf("expected bypass cache fresh lookup, got method=%s title=%v", res3.Method, res3.TMDB)
	}
	if searchCalls.Load() != 2 {
		t.Fatalf("expected 2 TMDB search calls after bypass, got %d", searchCalls.Load())
	}
	itemsRefreshed, _, _ := svc.ListTMDBCache(ctx, "芙莉莲", 1, 20)
	if len(itemsRefreshed) != 1 || itemsRefreshed[0].Title != "葬送的芙莉莲" {
		t.Fatalf("expected cache title refreshed to TMDB title, got %+v", itemsRefreshed)
	}

	// Clear cache and verify empty.
	if err := svc.ClearTMDBCache(ctx); err != nil {
		t.Fatalf("clear cache: %v", err)
	}
	itemsAfter, totalAfter, _ := svc.ListTMDBCache(ctx, "", 1, 20)
	if totalAfter != 0 || len(itemsAfter) != 0 {
		t.Fatalf("expected empty cache after clear, got %d", totalAfter)
	}
}

func TestTMDBKeyValidationAndAIPriority(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var aiCalls atomic.Int32
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		aiCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"title\":\"葬送的芙莉莲\",\"original_title\":\"葬送のフリーレン\",\"en_title\":\"Frieren\",\"search_keywords\":[\"葬送的芙莉莲\"],\"type\":\"tv\",\"year\":\"2023\",\"season\":1,\"episode\":1}"}}]}`))
	}))
	defer aiSrv.Close()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/configuration":
			if r.URL.Query().Get("api_key") != "valid-key" {
				w.WriteHeader(http.StatusUnauthorized)
				_, _ = w.Write([]byte(`{"status_message":"Invalid API key"}`))
				return
			}
			_, _ = w.Write([]byte(`{"images":{"secure_base_url":"https://image.tmdb.org/t/p/"}}`))
		case strings.HasPrefix(r.URL.Path, "/search/tv"):
			_, _ = w.Write([]byte(`{"results":[{"id":12345,"name":"葬送的芙莉莲","original_name":"葬送のフリーレン","first_air_date":"2023-09-29","genre_ids":[16],"original_language":"ja","origin_country":["JP"]}]}`))
		case r.URL.Path == "/tv/12345":
			_, _ = w.Write([]byte(`{"id":12345,"name":"葬送的芙莉莲","original_name":"葬送のフリーレン","first_air_date":"2023-09-29","poster_path":"/frieren.jpg","genres":[{"id":16,"name":"动画"}],"original_language":"ja","origin_country":["JP"]}`))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, configKeyTransferSettings, map[string]any{"tmdbKey": "valid-key"})

	svc := NewService(database)
	svc.SetTMDBBaseURL(tmdbSrv.URL)

	// Valid key test (including sentinel fallback) and invalid key test.
	if msg, err := svc.TestTMDBKey(ctx, secretUnchangedSentinel); err != nil || !strings.Contains(msg, "有效") {
		t.Fatalf("expected valid saved TMDB key, got msg=%q err=%v", msg, err)
	}
	if _, err := svc.TestTMDBKey(ctx, "bad-key"); err == nil {
		t.Fatalf("expected error for invalid TMDB key")
	}

	// Enable AI Priority and verify AI is invoked BEFORE rule-based TMDB.
	_, err = svc.SaveAIConfig(ctx, AIConfig{
		Enabled:  true,
		Priority: true,
		Provider: "openai",
		BaseURL:  aiSrv.URL,
		APIKey:   "sk-test",
		Model:    "gpt-4o-mini",
	})
	if err != nil {
		t.Fatalf("save ai config: %v", err)
	}
	res := svc.RecognizeWithOptions(ctx, "[LoliHouse] 葬送的芙莉莲 - 01.mkv", 0, MediaTypeTV, nil, RecognizeOptions{BypassCache: true})
	if !res.Matched || res.Method != "ai+tmdb" {
		t.Fatalf("expected ai+tmdb priority match, got %+v", res)
	}
	if aiCalls.Load() < 1 {
		t.Fatalf("expected AI to be called in priority mode")
	}

	// Enable CompactLog and verify verbose prompts & Tavily details are suppressed while concise AI success remains.
	tavilySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"answer":"Frieren official Chinese title is 葬送的芙莉莲","results":[{"title":"TMDB","url":"https://tmdb.test","content":"SECRET_TAVILY_SNIPPET"}]}`))
	}))
	defer tavilySrv.Close()
	svc.AI().tavilyEndpoint = tavilySrv.URL

	var logs []string
	svc.SetAILogger(func(level, msg string) {
		logs = append(logs, msg)
	})
	_, err = svc.SaveAIConfig(ctx, AIConfig{
		Enabled:       true,
		Priority:      true,
		Provider:      "openai",
		BaseURL:       aiSrv.URL,
		APIKey:        "sk-test",
		Model:         "gpt-4o-mini",
		TavilyEnabled: true,
		TavilyAPIKey:  "tvly-test",
		CompactLog:    true,
	})
	if err != nil {
		t.Fatalf("save compact ai config: %v", err)
	}
	res2 := svc.RecognizeWithOptions(ctx, "[LoliHouse] 葬送的芙莉莲 - 02.mkv", 0, MediaTypeTV, nil, RecognizeOptions{BypassCache: true})
	if !res2.Matched || res2.Method != "ai+tmdb" {
		t.Fatalf("expected compact ai+tmdb match, got %+v", res2)
	}
	joinedLogs := strings.Join(logs, "\n")
	if !strings.Contains(joinedLogs, "[AI 调用成功]") {
		t.Fatalf("expected concise AI success log in compact mode, got:\n%s", joinedLogs)
	}
	if strings.Contains(joinedLogs, "System Prompt") || strings.Contains(joinedLogs, "SECRET_TAVILY_SNIPPET") || strings.Contains(joinedLogs, "[Tavily") {
		t.Fatalf("expected prompts and Tavily details to be hidden in compact mode, got:\n%s", joinedLogs)
	}

	// Verify episode 3 without year hits the cache written by AI for episode 2 (no duplicate AI call).
	callsBefore := aiCalls.Load()
	res3 := svc.RecognizeWithOptions(ctx, "[LoliHouse] 葬送的芙莉莲 - 03.mkv", 0, MediaTypeTV, nil, RecognizeOptions{})
	if !res3.Matched || res3.Method != "cache" {
		t.Fatalf("expected cache hit for ep 3 after AI match, got method=%q matched=%v", res3.Method, res3.Matched)
	}
	if aiCalls.Load() != callsBefore {
		t.Fatalf("expected zero extra AI calls on cache hit, before=%d after=%d", callsBefore, aiCalls.Load())
	}

	// Verify 503 retry logic (3 retries -> succeeds on 3rd attempt) and NoAIRetry fast-fail.
	var flakyCalls atomic.Int32
	flakySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := flakyCalls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if n <= 2 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":503,"message":"overloaded"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"title\":\"葬送的芙莉莲\",\"search_keywords\":[\"葬送的芙莉莲\"],\"type\":\"tv\",\"year\":\"2023\",\"season\":1,\"episode\":4}"}}]}`))
	}))
	defer flakySrv.Close()

	svc.AI().retryDelay = 5 * time.Millisecond
	_, _ = svc.SaveAIConfig(ctx, AIConfig{
		Enabled:  true,
		Priority: true,
		Provider: "openai",
		BaseURL:  flakySrv.URL,
		APIKey:   "sk-test",
		Model:    "gpt-4o-mini",
	})

	// With NoAIRetry=true (interactive filename test), 503 fails fast after 1 attempt without waiting.
	flakyCalls.Store(0)
	_, err = svc.AI().ExtractMediaName(WithNoAIRetry(ctx), AIConfig{
		Enabled: true, Provider: "openai", BaseURL: flakySrv.URL, APIKey: "sk-test", Model: "gpt-4o-mini",
	}, "", "test-ep4.mkv")
	if err == nil || flakyCalls.Load() != 1 {
		t.Fatalf("expected NoAIRetry fast-fail after 1 attempt, calls=%d err=%v", flakyCalls.Load(), err)
	}

	// With normal retry enabled, 503 retries and succeeds on attempt #3.
	flakyCalls.Store(0)
	ext, err := svc.AI().ExtractMediaName(ctx, AIConfig{
		Enabled: true, Provider: "openai", BaseURL: flakySrv.URL, APIKey: "sk-test", Model: "gpt-4o-mini",
	}, "", "test-ep4.mkv")
	if err != nil || ext == nil || flakyCalls.Load() != 3 {
		t.Fatalf("expected 503 retry success on 3rd attempt, calls=%d err=%v ext=%+v", flakyCalls.Load(), err, ext)
	}
}
