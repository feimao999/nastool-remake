package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/config"
)

func TestHealthEndpoint(t *testing.T) {
	stubWeb := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>hello</html>"))
	})

	router := NewRouter(config.Config{Version: "test-v1"}, time.Now().Add(-5*time.Second), stubWeb)

	req := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var body healthPayload
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("invalid json response: %v", err)
	}
	if body.Status != "ok" || body.Service != "nastool-remake" || body.Version != "test-v1" {
		t.Fatalf("unexpected health payload: %+v", body)
	}
}

func TestUnknownAPIReturns404JSON(t *testing.T) {
	stubWeb := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("<html>spa</html>"))
	})
	router := NewRouter(config.Config{}, time.Now(), stubWeb)

	req := httptest.NewRequest(http.MethodGet, "/api/nonexistent", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected application/json, got %q", rec.Header().Get("Content-Type"))
	}
}

func TestRootServesFrontend(t *testing.T) {
	stubWeb := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>spa</html>"))
	})
	router := NewRouter(config.Config{}, time.Now(), stubWeb)

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html>spa</html>") {
		t.Fatalf("expected frontend html, got %d %q", rec.Code, rec.Body.String())
	}
}
