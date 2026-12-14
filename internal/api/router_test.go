package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/auth"
	"github.com/feimao999/nastool-remake/internal/config"
	"github.com/feimao999/nastool-remake/internal/db"
)

func newTestRouter(t *testing.T, disableLocal bool) http.Handler {
	t.Helper()
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })

	authSvc := auth.NewService(database, disableLocal)
	stubWeb := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("<html>spa</html>"))
	})

	return NewRouter(Dependencies{
		Config:     config.Config{Version: "test-v1", DataDir: t.TempDir(), Port: "3000"},
		DB:         database,
		Auth:       authSvc,
		StartedAt:  time.Now().Add(-5 * time.Second),
		WebHandler: stubWeb,
	})
}

func TestHealthAndUnknownAPIAndRoot(t *testing.T) {
	router := newTestRouter(t, false)

	// Health
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var body healthPayload
	if err := json.NewDecoder(rec.Body).Decode(&body); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
	if body.Status != "ok" || body.Version != "test-v1" {
		t.Fatalf("unexpected health body: %+v", body)
	}

	// Unknown API -> 404 JSON
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nonexistent", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected 404 json, got %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}

	// Root -> frontend
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "<html>spa</html>") {
		t.Fatalf("expected frontend html, got %d %q", rec.Code, rec.Body.String())
	}
}

func TestAuthLifecycleAndProtectedRoutes(t *testing.T) {
	router := newTestRouter(t, false)

	// Protected route blocked initially
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/settings/system", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 before login, got %d", rec.Code)
	}

	// Setup creates admin and sets session cookie
	setupBody := bytes.NewBufferString(`{"username":"owner","password":"password123"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", setupBody)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup expected 200, got %d body=%s", rec.Code, rec.Body.String())
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected session cookie after setup")
	}

	// Authenticated request succeeds
	sysReq := httptest.NewRequest(http.MethodGet, "/api/settings/system", nil)
	for _, c := range cookies {
		sysReq.AddCookie(c)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, sysReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 after auth, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestDisableLocalLoginBlocksLoginEndpoint(t *testing.T) {
	router := newTestRouter(t, true)
	req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"a","password":"b"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when local login disabled, got %d", rec.Code)
	}
}
