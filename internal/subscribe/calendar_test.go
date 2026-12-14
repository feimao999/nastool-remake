package subscribe

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/recognizer"
)

func TestGetCalendarAggregatesMovieTVAndMikan(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	tmdbSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/movie/101":
			_, _ = w.Write([]byte(`{"id":101,"title":"剧场版测试","release_date":"2026-12-20","poster_path":"/m101.jpg","vote_average":8.2}`))
		case "/tv/202/season/1":
			_, _ = w.Write([]byte(`{"air_date":"2026-12-01","poster_path":"/s202.jpg","episodes":[{"episode_number":1,"name":"第一话","air_date":"2026-12-01"},{"episode_number":2,"name":"第二话","air_date":"2026-12-08"}]}`))
		case "/tv/303/season/1":
			_, _ = w.Write([]byte(`{"air_date":"2026-12-05","poster_path":"/s303.jpg","episodes":[{"episode_number":1,"name":"Mikan第1话","air_date":"2026-12-05"}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer tmdbSrv.Close()

	ctx := context.Background()
	_ = database.SetConfig(ctx, "system.basic", map[string]string{"tmdbKey": "tmdb-test"})
	rec := recognizer.NewService(database)
	rec.SetTMDBBaseURL(tmdbSrv.URL)

	subSvc := NewService(database, rec, nil, nil)

	// Insert Movie sub, TV sub (same tmdb=202,s=1 as Mikan below to test dedup), and Mikan subs.
	now := time.Now().Format(time.RFC3339)
	_, err = database.SQL().ExecContext(ctx, `
		INSERT INTO media_subscriptions (media_type, name, tmdb_id, season, downloaded_episodes_json, lack_episodes_json, state, created_at, updated_at)
		VALUES ('movie', '剧场版测试', 101, 1, '[]', '[]', 'active', ?, ?),
		       ('tv', '联动剧集', 202, 1, '[1]', '[2]', 'active', ?, ?)`,
		now, now, now, now)
	if err != nil {
		t.Fatalf("insert media_subscriptions: %v", err)
	}
	_, err = database.SQL().ExecContext(ctx, `
		INSERT INTO mikan_subscriptions (id, name, rss_url, tmdb_id, season, downloaded_episodes_json, enabled, created_at, updated_at)
		VALUES ('mk1', '联动剧集', 'https://mikan/rss/1', 202, 1, '[2]', 1, ?, ?),
		       ('mk2', '纯Mikan新番', 'https://mikan/rss/2', 303, 1, '[]', 1, ?, ?)`,
		now, now, now, now)
	if err != nil {
		t.Fatalf("insert mikan_subscriptions: %v", err)
	}

	cal, err := subSvc.GetCalendar(ctx)
	if err != nil {
		t.Fatalf("GetCalendar failed: %v", err)
	}
	if len(cal.Events) != 3 {
		t.Fatalf("expected 3 deduplicated TV/Mikan events (movies excluded from calendar), got %d: %+v", len(cal.Events), cal.Events)
	}
	if cal.Events[0].Source != "both" || !cal.Events[0].Downloaded ||
		cal.Events[1].Source != "mikan" ||
		cal.Events[2].Source != "both" || !cal.Events[2].Downloaded {
		t.Fatalf("expected chronological calendar [both, mikan, both], got %+v", cal.Events)
	}

	// Verify custom subscription intervalMinutes < 120 persists accurately
	created, err := subSvc.CreateSubscription(ctx, MediaSubscription{
		MediaType:       "tv",
		Name:            "短间隔测试剧集",
		Season:          1,
		IntervalMinutes: 45,
	})
	if err != nil || created.IntervalMinutes != 45 {
		t.Fatalf("expected intervalMinutes=45, got %+v err=%v", created, err)
	}
}
