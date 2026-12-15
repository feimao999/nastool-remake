package main

import (
	"context"
	"errors"
	"io"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/feimao999/nastool-remake/internal/api"
	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/backup"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/db"
	"github.com/feimao999/nastool-remake/internal/downloader"
	"github.com/feimao999/nastool-remake/internal/indexer"
	"github.com/feimao999/nastool-remake/internal/logbus"
	"github.com/feimao999/nastool-remake/internal/media"
	"github.com/feimao999/nastool-remake/internal/mikan"
	"github.com/feimao999/nastool-remake/internal/notify"
	"github.com/feimao999/nastool-remake/internal/recognizer"
	"github.com/feimao999/nastool-remake/internal/subscribe"
	"github.com/feimao999/nastool-remake/internal/transfer"
	"github.com/feimao999/nastool-remake/internal/webui"
)

func main() {
	cfg := config.Load()
	startedAt := time.Now()

	bus := logbus.New(2000)
	log.SetOutput(io.MultiWriter(os.Stderr, bus.StdLogWriter("system")))
	slog.SetDefault(slog.New(logbus.NewSlogHandler(bus, slog.NewTextHandler(os.Stderr, nil))))

	database, err := db.Open(cfg.DataDir)
	if err != nil {
		log.Fatalf("failed to open database: %v", err)
	}
	defer func() {
		if err := database.Close(); err != nil {
			log.Printf("close database error: %v", err)
		}
	}()

	authSvc := auth.NewService(database, cfg.DisableLocalLogin)
	if err := authSvc.BootstrapFromEnv(context.Background()); err != nil {
		log.Fatalf("failed to bootstrap admin account: %v", err)
	}
	mediaSvc := media.NewService(database)
	dlSvc := downloader.NewService(database)
	recSvc := recognizer.NewService(database)
	recSvc.SetAILogger(func(level, msg string) {
		bus.Log(level, "ai", msg)
	})
	xferSvc := transfer.NewService(database, recSvc, mediaSvc)
	idxSvc := indexer.NewService(database, recSvc)
	mikanSvc := mikan.NewService(database, recSvc, dlSvc, mediaSvc)
	subSvc := subscribe.NewService(database, recSvc, dlSvc, mediaSvc)
	subSvc.SetIndexer(idxSvc)
	notifySvc := notify.NewService(database)
	backupSvc := backup.NewService(database, cfg.Version, func() {
		dlSvc.ResetCooldown()
	})

	notifyHook := func(ctx context.Context, event, title, text string) {
		notifySvc.SendEvent(ctx, notify.Message{Event: event, Title: title, Text: text})
	}
	dlSvc.SetOfflineHooks(func(reason string) {
		go notifySvc.NotifyDownloaderOffline(context.Background(), reason)
	}, notifySvc.NotifyDownloaderRecovered)
	xferSvc.SetNotifier(notifyHook)
	mikanSvc.SetNotifier(notifyHook)
	subSvc.SetNotifier(notifyHook)

	watchCtx, watchCancel := context.WithCancel(context.Background())
	defer watchCancel()
	xferSvc.StartWatcher(watchCtx)
	xferSvc.StartMediaRefreshScheduler(watchCtx)
	dlSvc.StartMonitor(watchCtx, api.NewDownloaderMonitorHandler(xferSvc, bus))
	mikanSvc.StartScheduler(watchCtx)
	subSvc.StartScheduler(watchCtx)

	router := api.NewRouter(api.Dependencies{
		Config:     cfg,
		DB:         database,
		Auth:       authSvc,
		Media:      mediaSvc,
		Downloader: dlSvc,
		Recognizer: recSvc,
		Transfer:   xferSvc,
		Mikan:      mikanSvc,
		Subscribe:  subSvc,
		Indexer:    idxSvc,
		Notify:     notifySvc,
		Backup:     backupSvc,
		LogBus:     bus,
		StartedAt:  startedAt,
		WebHandler: webui.Handler(),
	})
	addr := ":" + cfg.Port

	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Nastool Remake (%s) listening on http://127.0.0.1:%s (db=%s, disableLocalLogin=%v)",
			cfg.Version, cfg.Port, database.Path(), cfg.DisableLocalLogin)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("shutting down server...")
	xferSvc.StopWatcher()
	watchCancel()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}
