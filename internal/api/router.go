package api

import (
	"encoding/json"
	"net/http"
	"runtime"
	"time"

	"github.com/feimao999/nastool-remake/internal/config"
)

type healthPayload struct {
	Status        string `json:"status"`
	Service       string `json:"service"`
	Version       string `json:"version"`
	GoVersion     string `json:"goVersion"`
	UptimeSeconds int64  `json:"uptimeSeconds"`
	Timestamp     string `json:"timestamp"`
}

// NewRouter builds the root HTTP handler combining /api endpoints and the embedded SPA.
func NewRouter(cfg config.Config, startedAt time.Time, webHandler http.Handler) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		uptime := int64(time.Since(startedAt).Seconds())
		if uptime < 0 {
			uptime = 0
		}
		writeJSON(w, http.StatusOK, healthPayload{
			Status:        "ok",
			Service:       "nastool-remake",
			Version:       cfg.Version,
			GoVersion:     runtime.Version(),
			UptimeSeconds: uptime,
			Timestamp:     time.Now().UTC().Format(time.RFC3339),
		})
	})

	// Reject unknown API paths as JSON 404 instead of falling through to SPA HTML.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusNotFound, map[string]string{
			"error": "not_found",
		})
	})

	if webHandler != nil {
		mux.Handle("/", webHandler)
	}

	return mux
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
