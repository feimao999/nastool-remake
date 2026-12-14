package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/feimao999/nastool-remake/internal/api"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/webui"
)

func main() {
	cfg := config.Load()
	startedAt := time.Now()

	if err := os.MkdirAll(cfg.DataDir, 0o755); err != nil {
		log.Fatalf("failed to create data dir %q: %v", cfg.DataDir, err)
	}

	router := api.NewRouter(cfg, startedAt, webui.Handler())
	addr := ":" + cfg.Port

	srv := &http.Server{
		Addr:              addr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("Nastool Remake (%s) listening on http://127.0.0.1:%s (dataDir=%s, disableLocalLogin=%v)",
			cfg.Version, cfg.Port, cfg.DataDir, cfg.DisableLocalLogin)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop

	log.Println("shutting down server...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Printf("graceful shutdown error: %v", err)
	}
}
