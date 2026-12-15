package recognizer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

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

	// Clear cache and verify empty.
	if err := svc.ClearTMDBCache(ctx); err != nil {
		t.Fatalf("clear cache: %v", err)
	}
	itemsAfter, totalAfter, _ := svc.ListTMDBCache(ctx, "", 1, 20)
	if totalAfter != 0 || len(itemsAfter) != 0 {
		t.Fatalf("expected empty cache after clear, got %d", totalAfter)
	}
}
