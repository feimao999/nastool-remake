package transfer

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/media"
)

func TestScheduledMediaRefreshOnlyWhenTransfersOccurred(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer database.Close()

	var refreshHits atomic.Int32
	embySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/emby/Library/Refresh" {
			refreshHits.Add(1)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer embySrv.Close()

	mediaSvc := media.NewService(database)
	if _, err := mediaSvc.SaveConfig(context.Background(), media.Config{
		Type:   "emby",
		Enable: true,
		Host:   embySrv.URL,
		APIKey: "emby-key",
	}); err != nil {
		t.Fatalf("save media config: %v", err)
	}

	svc := NewService(database, nil, mediaSvc)
	ctx := context.Background()
	cfg := DefaultSettings()
	cfg.MediaRefreshMode = MediaRefreshScheduled
	cfg.MediaRefreshTime = "20:00"
	if _, err := svc.SaveSettings(ctx, cfg); err != nil {
		t.Fatalf("save transfer settings: %v", err)
	}

	loc := time.Local
	// 1. At 20:05 with NO transfers today -> must NOT refresh.
	triggered, err := svc.CheckScheduledMediaRefresh(ctx, time.Date(2026, 12, 15, 20, 5, 0, 0, loc))
	if err != nil || triggered || refreshHits.Load() != 0 {
		t.Fatalf("expected no refresh when clean: triggered=%v hits=%d err=%v", triggered, refreshHits.Load(), err)
	}

	// 2. Simulate a successful transfer at 14:00 -> marks dirty, does NOT refresh immediately.
	svc.handlePostTransferMediaRefresh(ctx, cfg, 2)
	if refreshHits.Load() != 0 {
		t.Fatalf("expected deferred refresh, got immediate hits=%d", refreshHits.Load())
	}
	if st := svc.GetPendingMediaRefresh(ctx); !st.Dirty || st.PendingCount != 2 {
		t.Fatalf("expected dirty pendingCount=2, got %+v", st)
	}

	// 3. Before 20:00 (19:59) -> must NOT refresh yet.
	triggered, err = svc.CheckScheduledMediaRefresh(ctx, time.Date(2026, 12, 15, 19, 59, 0, 0, loc))
	if err != nil || triggered || refreshHits.Load() != 0 {
		t.Fatalf("expected wait until 20:00, triggered=%v hits=%d", triggered, refreshHits.Load())
	}

	// 4. At 20:01 -> triggers once and clears dirty flag!
	triggered, err = svc.CheckScheduledMediaRefresh(ctx, time.Date(2026, 12, 15, 20, 1, 0, 0, loc))
	if err != nil || !triggered || refreshHits.Load() != 1 {
		t.Fatalf("expected scheduled refresh trigger: triggered=%v hits=%d err=%v", triggered, refreshHits.Load(), err)
	}
	if st := svc.GetPendingMediaRefresh(ctx); st.Dirty || st.PendingCount != 0 {
		t.Fatalf("expected dirty cleared after refresh, got %+v", st)
	}

	// 5. Another check at 20:10 same day -> must NOT trigger again.
	triggered, err = svc.CheckScheduledMediaRefresh(ctx, time.Date(2026, 12, 15, 20, 10, 0, 0, loc))
	if err != nil || triggered || refreshHits.Load() != 1 {
		t.Fatalf("expected no duplicate refresh same day: triggered=%v hits=%d", triggered, refreshHits.Load())
	}
}
