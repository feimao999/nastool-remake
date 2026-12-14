package media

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

func TestEmbyDashboardAndImageCacheProxy(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	var imgHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("api_key") != "secret-emby-key" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/System/Info":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Id":         "srv-1",
				"ServerName": "MyEmby",
				"Version":    "4.8.10",
			})
		case "/Users":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "user-1", "Name": "owner", "Policy": map[string]any{"IsAdministrator": true}},
			})
		case "/emby/Items/Counts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"MovieCount":   42,
				"SeriesCount":  15,
				"EpisodeCount": 320,
			})
		case "/emby/Users/user-1/Views":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "lib-1", "Name": "动漫番剧", "CollectionType": "tvshows", "ImageTags": map[string]string{"Primary": "tag1"}},
				},
			})
		case "/Users/user-1/Items/Resume":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{
						"Id":                    "ep-9",
						"Name":                  "Episode 3",
						"Type":                  "Episode",
						"SeriesId":              "series-1",
						"SeriesName":            "葬送的芙莉莲",
						"ParentIndexNumber":     1,
						"IndexNumber":           3,
						"SeriesPrimaryImageTag": "stag1",
						"UserData":              map[string]any{"PlayedPercentage": 65.5},
					},
				},
			})
		case "/Users/user-1/Items/Latest":
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{"Id": "mov-7", "Name": "沙丘2", "Type": "Movie", "ImageTags": map[string]string{"Primary": "mtag1"}},
			})
		case "/emby/Users/user-1/Items":
			if r.URL.Query().Get("IncludeItemTypes") == "Movie" {
				_ = json.NewEncoder(w).Encode(map[string]any{
					"Items": []map[string]any{
						{"Id": "mov-7", "Name": "沙丘2", "ProductionYear": 2024, "ProviderIds": map[string]string{"Tmdb": "693134"}},
					},
				})
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"Id": "series-1", "Name": "葬送的芙莉莲", "ProductionYear": 2023, "ProviderIds": map[string]string{"Tmdb": "209867"}},
				},
			})
		case "/emby/Shows/series-1/Episodes":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"Items": []map[string]any{
					{"IndexNumber": 1, "ParentIndexNumber": 1},
					{"IndexNumber": 2, "IndexNumberEnd": 3, "ParentIndexNumber": 1},
				},
			})
		case "/Items/mov-7/Images/Primary":
			imgHits.Add(1)
			w.Header().Set("Content-Type", "image/jpeg")
			_, _ = w.Write([]byte("fake-jpeg-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := NewService(database)
	ctx := context.Background()

	if _, err := svc.SaveConfig(ctx, Config{
		Type:   ServerTypeEmby,
		Enable: true,
		Host:   srv.URL,
		APIKey: "secret-emby-key",
	}); err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	dash := svc.Dashboard(ctx)
	if !dash.Status.Online || dash.Status.ServerName != "MyEmby" {
		t.Fatalf("expected online MyEmby, got %+v", dash.Status)
	}
	if dash.Counts.MovieCount != 42 || dash.Counts.SeriesCount != 15 || dash.Counts.EpisodeCount != 320 {
		t.Fatalf("unexpected counts: %+v", dash.Counts)
	}
	if len(dash.Libraries) != 1 || dash.Libraries[0].Name != "动漫番剧" {
		t.Fatalf("unexpected libraries: %+v", dash.Libraries)
	}
	if len(dash.Resume) != 1 || dash.Resume[0].Name != "葬送的芙莉莲 第3集" {
		t.Fatalf("unexpected resume: %+v", dash.Resume)
	}
	if len(dash.Latest) != 1 || dash.Latest[0].Name != "沙丘2" {
		t.Fatalf("unexpected latest: %+v", dash.Latest)
	}

	// Verify image cache hits once for duplicate requests
	data1, ct1, err := svc.GetImage(ctx, "mov-7", "primary", "mtag1")
	if err != nil || string(data1) != "fake-jpeg-bytes" || ct1 != "image/jpeg" {
		t.Fatalf("GetImage 1 failed: err=%v ct=%s", err, ct1)
	}
	data2, _, err := svc.GetImage(ctx, "mov-7", "primary", "mtag1")
	if err != nil || string(data2) != "fake-jpeg-bytes" {
		t.Fatalf("GetImage 2 failed: err=%v", err)
	}
	if imgHits.Load() != 1 {
		t.Fatalf("expected 1 upstream image fetch due to RAM cache, got %d", imgHits.Load())
	}

	movCheck := svc.CheckMovie(ctx, 693134, "沙丘2", "2024")
	if !movCheck.Online || !movCheck.Found || movCheck.ItemID != "mov-7" {
		t.Fatalf("expected movie found, got %+v", movCheck)
	}
	epCheck := svc.CheckSeriesSeason(ctx, 209867, "葬送的芙莉莲", "2023", 1)
	if !epCheck.Online || !epCheck.Found || len(epCheck.Episodes) != 3 || epCheck.Episodes[2] != 3 {
		t.Fatalf("expected episodes [1 2 3], got %+v", epCheck)
	}
}

func TestImageCacheEvictionAndTTL(t *testing.T) {
	c := NewImageCache(10, 50*time.Millisecond)
	c.Set("k1", []byte("1234"), "image/png")
	c.Set("k2", []byte("1234"), "image/png")
	// Total 8 bytes <= 10, both fit
	if _, _, ok := c.Get("k1"); !ok {
		t.Fatalf("expected k1 present")
	}
	// Insert k3 (4 bytes): evicts k2 (LRU since k1 was just touched)
	c.Set("k3", []byte("1234"), "image/png")
	if _, _, ok := c.Get("k2"); ok {
		t.Fatalf("expected k2 evicted by LRU")
	}
	if _, _, ok := c.Get("k1"); !ok {
		t.Fatalf("expected k1 still present")
	}

	time.Sleep(70 * time.Millisecond)
	if _, _, ok := c.Get("k1"); ok {
		t.Fatalf("expected k1 expired by TTL")
	}
}
