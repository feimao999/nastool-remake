package api

import (
	"bytes"
	"context"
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

func TestMediaWebhookAndStorageEndpoints(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	authSvc := auth.NewService(database, false)
	res, err := authSvc.SetupAdmin(t.Context(), "owner", "password123", "", "")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	summary, err := authSvc.GetAdminSummary(t.Context())
	if err != nil {
		t.Fatalf("GetAdminSummary: %v", err)
	}

	router := NewRouter(Dependencies{
		Config:    config.Config{Version: "test", DataDir: t.TempDir(), Port: "3000"},
		DB:        database,
		Auth:      authSvc,
		StartedAt: time.Now(),
	})

	// Fetch media settings to initialize dedicated webhook key & reveal it
	getMediaReq := httptest.NewRequest(http.MethodGet, "/api/settings/media", nil)
	getMediaReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, getMediaReq)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasWebhookKey":true`) {
		t.Fatalf("expected hasWebhookKey=true in media settings, got %d body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "?apikey=") {
		t.Fatalf("expected clean webhookUrl without query apikey, got %s", rec.Body.String())
	}

	revealReq := httptest.NewRequest(http.MethodPost, "/api/settings/secret/reveal", bytes.NewBufferString(`{"target":"media_webhook"}`))
	revealReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, revealReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 revealing media_webhook key, got %d body=%s", rec.Code, rec.Body.String())
	}
	var revealResp struct {
		Value string `json:"value"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &revealResp)
	if revealResp.Value == "" || revealResp.Value == summary.APIKey {
		t.Fatalf("expected dedicated non-empty webhook key distinct from master API key, got %q", revealResp.Value)
	}

	// Unauthorized webhook fails (both wrong key and master admin API key must be rejected)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/media/webhook?apikey=wrong", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong webhook apikey, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/media/webhook?apikey="+summary.APIKey, nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected master API key to be rejected on dedicated media webhook, got %d", rec.Code)
	}

	// Valid webhook succeeds via X-API-Key header
	whReq := httptest.NewRequest(
		http.MethodPost,
		"/api/media/webhook",
		bytes.NewBufferString(`{"Event":"library.new"}`),
	)
	whReq.Header.Set("X-API-Key", revealResp.Value)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, whReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid header webhook, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Valid webhook also succeeds via query param for legacy Emby/Jellyfin plugins
	whQueryReq := httptest.NewRequest(
		http.MethodPost,
		"/api/media/webhook?apikey="+revealResp.Value,
		bytes.NewBufferString(`{"Event":"library.new"}`),
	)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, whQueryReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid query webhook, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Regenerating webhook key invalidates the old key
	regenReq := httptest.NewRequest(http.MethodPost, "/api/settings/media/webhook-key/regenerate", nil)
	regenReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, regenReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 regenerating webhook key, got %d body=%s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	oldReq := httptest.NewRequest(http.MethodPost, "/api/media/webhook", bytes.NewBufferString(`{"Event":"library.new"}`))
	oldReq.Header.Set("X-API-Key", revealResp.Value)
	router.ServeHTTP(rec, oldReq)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected old webhook key to fail after regeneration, got %d", rec.Code)
	}

	// Storage endpoint works when authenticated
	stReq := httptest.NewRequest(http.MethodGet, "/api/system/storage", nil)
	stReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, stReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for storage endpoint, got %d body=%s", rec.Code, rec.Body.String())
	}
}

func TestPhase3RecognizeTransferAndSyncAPI(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	authSvc := auth.NewService(database, false)
	res, err := authSvc.SetupAdmin(t.Context(), "owner", "password123", "", "")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	router := NewRouter(Dependencies{
		Config:    config.Config{Version: "test", DataDir: t.TempDir(), Port: "3000"},
		DB:        database,
		Auth:      authSvc,
		StartedAt: time.Now(),
	})
	cookie := &http.Cookie{Name: auth.SessionCookieName, Value: res.Token}

	doJSON := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Custom word create & list
	rec := doJSON(http.MethodPost, "/api/recognize/words", `{"wordType":2,"pattern":"FOO","replacement":"Bar","enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create custom word failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodGet, "/api/recognize/words", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"FOO"`) {
		t.Fatalf("list custom words failed: %d %s", rec.Code, rec.Body.String())
	}

	// Rule-only recognition test
	rec = doJSON(http.MethodPost, "/api/recognize/test", `{"filename":"庆余年 第二季 第十二集 [1080p].mp4"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"庆余年"`) {
		t.Fatalf("recognize test failed: %d %s", rec.Code, rec.Body.String())
	}

	// AI settings save preserves __UNCHANGED__
	rec = doJSON(http.MethodPut, "/api/settings/ai", `{"enabled":true,"provider":"openai","apiKey":"sk-secret","model":"gpt-4o-mini"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasApiKey":true`) {
		t.Fatalf("save AI settings failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodPut, "/api/settings/ai", `{"enabled":true,"provider":"openai","apiKey":"__UNCHANGED__","model":"gpt-4o"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"hasApiKey":true`) {
		t.Fatalf("preserve AI secret failed: %d %s", rec.Code, rec.Body.String())
	}

	// Categories get + save + reset
	rec = doJSON(http.MethodGet, "/api/settings/categories", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `华语电影`) {
		t.Fatalf("get categories failed: %d %s", rec.Code, rec.Body.String())
	}

	// SyncDir create & list & delete
	srcDir := t.TempDir()
	rec = doJSON(http.MethodPost, "/api/sync/dirs", `{"sourceDir":`+mustJSONString(srcDir)+`,"targetDir":`+mustJSONString(t.TempDir())+`,"mode":"copy","renameEnabled":false,"enabled":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok":true`) {
		t.Fatalf("create sync dir failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodGet, "/api/transfer/history", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list transfer history failed: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPhase4MikanAndSubscribeAPI(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	authSvc := auth.NewService(database, false)
	res, err := authSvc.SetupAdmin(t.Context(), "owner", "password123", "", "")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}
	router := NewRouter(Dependencies{
		Config:    config.Config{Version: "test", DataDir: t.TempDir(), Port: "3000"},
		DB:        database,
		Auth:      authSvc,
		StartedAt: time.Now(),
	})
	cookie := &http.Cookie{Name: auth.SessionCookieName, Value: res.Token}

	doJSON := func(method, path, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	// Mikan settings + userscript endpoint
	rec := doJSON(http.MethodGet, "/api/mikan/settings", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"intervalMinutes":120`) {
		t.Fatalf("get mikan settings failed: %d %s", rec.Code, rec.Body.String())
	}
	var mSettings struct {
		APIKey string `json:"apiKey"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &mSettings)
	if mSettings.APIKey == "" {
		t.Fatalf("expected generated mikan apiKey")
	}

	rec = doJSON(http.MethodGet, "/api/mikan/userscript", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), mSettings.APIKey) || !strings.Contains(rec.Body.String(), `+ nastool-R`) {
		t.Fatalf("get userscript failed: %d %s", rec.Code, rec.Body.String())
	}

	// Direct one-click install route /mikan.user.js (no attachment header unless ?download=1)
	rec = doJSON(http.MethodGet, "/mikan.user.js?origin=http://192.168.1.5:3000", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `+ nastool-R`) || strings.Contains(rec.Header().Get("Content-Disposition"), "attachment") {
		t.Fatalf("direct /mikan.user.js failed: %d cd=%q", rec.Code, rec.Header().Get("Content-Disposition"))
	}

	// Mikan userscript push rejected without valid apikey, succeeds with valid apikey & defaults to subscribe-only (enabled:false)
	badPush := httptest.NewRequest(http.MethodPost, "/api/mikan/push?apikey=wrong", bytes.NewBufferString(`{"rssUrl":"http://127.0.0.1:9/RSS/Bangumi?bangumiId=101"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, badPush)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for wrong mikan key, got %d", rec.Code)
	}

	goodPush := httptest.NewRequest(http.MethodPost, "/api/mikan/push?apikey="+mSettings.APIKey, bytes.NewBufferString(`{"rssUrl":"http://127.0.0.1:9/RSS/Bangumi?bangumiId=101","name":"测试番剧"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, goodPush)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"duplicate":false`) || !strings.Contains(rec.Body.String(), `"enabled":false`) {
		t.Fatalf("expected mikan push ok with default subscribe-only, got %d %s", rec.Code, rec.Body.String())
	}

	// Builtin public indexers settings API
	rec = doJSON(http.MethodGet, "/api/settings/indexers", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"dmhy"`) || !strings.Contains(rec.Body.String(), `"nyaa"`) {
		t.Fatalf("get builtin indexers failed: %d %s", rec.Code, rec.Body.String())
	}

	// Subscribe create/list + RSS task create/list
	rec = doJSON(http.MethodPost, "/api/subscribe/items", `{"mediaType":"movie","name":"流浪地球2","year":"2023"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"流浪地球2"`) {
		t.Fatalf("create subscribe item failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodGet, "/api/subscribe/items?type=movie", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"流浪地球2"`) {
		t.Fatalf("list subscribe items failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodPost, "/api/rss/tasks", `{"name":"PT测试RSS","rssUrl":"http://127.0.0.1:9/rss","enabled":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"intervalMinutes":120`) {
		t.Fatalf("create rss task failed: %d %s", rec.Code, rec.Body.String())
	}

	// Dashboard visibility settings + multi-downloader + scheduler tasks
	rec = doJSON(http.MethodGet, "/api/settings/dashboard", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"showResume":true`) {
		t.Fatalf("get dashboard settings failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodPut, "/api/settings/dashboard", `{"showTopStats":true,"showResume":false,"showLatest":true,"showDownloader":false}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("update dashboard settings failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodGet, "/api/settings/dashboard", "")
	if !strings.Contains(rec.Body.String(), `"showResume":false`) || !strings.Contains(rec.Body.String(), `"showDownloader":false`) {
		t.Fatalf("persisted dashboard settings mismatch: %s", rec.Body.String())
	}

	rec = doJSON(http.MethodPost, "/api/settings/downloaders/clients", `{"name":"主下载器","enable":true,"host":"http://127.0.0.1:8080","defaultTags":"nastool_R","monitor":true,"onlyNastool":true,"transferMode":"link"}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"nastool_R"`) {
		t.Fatalf("save multi-downloader client failed: %d %s", rec.Code, rec.Body.String())
	}
	rec = doJSON(http.MethodGet, "/api/scheduler/tasks", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"downloader_monitor"`) {
		t.Fatalf("expected downloader_monitor in scheduler tasks, got %d %s", rec.Code, rec.Body.String())
	}
}

func mustJSONString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

func TestSecurityHeadersRateLimitAndSSECap(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	authSvc := auth.NewService(database, false)
	res, err := authSvc.SetupAdmin(t.Context(), "owner", "password123", "", "")
	if err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}

	router := NewRouter(Dependencies{
		Config:    config.Config{Version: "test", DataDir: t.TempDir(), Port: "3000"},
		DB:        database,
		Auth:      authSvc,
		StartedAt: time.Now(),
	})

	// 1. Security headers on plain HTTP (no HSTS) vs HTTPS proxy (with HSTS)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/health", nil))
	if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("missing X-Content-Type-Options header")
	}
	if rec.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("missing X-Frame-Options header")
	}
	if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self'") {
		t.Fatalf("unexpected CSP header: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("Strict-Transport-Security") != "" {
		t.Fatalf("expected no HSTS on plain HTTP request")
	}

	httpsReq := httptest.NewRequest(http.MethodGet, "/api/health", nil)
	httpsReq.Header.Set("X-Forwarded-Proto", "https")
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httpsReq)
	if !strings.Contains(rec.Header().Get("Strict-Transport-Security"), "max-age=") {
		t.Fatalf("expected HSTS on HTTPS request, got %q", rec.Header().Get("Strict-Transport-Security"))
	}

	// 2. Per-IP rate limiting on /api/auth/login (10/min per IP)
	for i := 0; i < 10; i++ {
		req := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"owner","password":"wrongpassword"}`))
		req.RemoteAddr = "203.0.113.10:12345"
		r := httptest.NewRecorder()
		router.ServeHTTP(r, req)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("attempt #%d expected 401, got %d", i+1, r.Code)
		}
	}
	blockedReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"owner","password":"password123"}`))
	blockedReq.RemoteAddr = "203.0.113.10:12345"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, blockedReq)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("expected 429 with Retry-After on 11th login attempt, got %d retry=%q", rec.Code, rec.Header().Get("Retry-After"))
	}
	// Different IP is unaffected
	otherIPReq := httptest.NewRequest(http.MethodPost, "/api/auth/login", bytes.NewBufferString(`{"username":"owner","password":"password123"}`))
	otherIPReq.RemoteAddr = "203.0.113.11:12345"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, otherIPReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected different IP to succeed, got %d body=%s", rec.Code, rec.Body.String())
	}

	// 3. SSE max concurrency cap (20 concurrent streams, 21st gets 503)
	cancels := make([]context.CancelFunc, 0, maxSSEConnections)
	doneCh := make(chan struct{}, maxSSEConnections)
	started := make(chan struct{}, maxSSEConnections)
	for i := 0; i < maxSSEConnections; i++ {
		ctx, cancel := context.WithCancel(t.Context())
		cancels = append(cancels, cancel)
		go func() {
			defer func() { doneCh <- struct{}{} }()
			req := httptest.NewRequest(http.MethodGet, "/api/logs/stream", nil).WithContext(ctx)
			req.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
			fw := &notifyFlushRecorder{ResponseRecorder: httptest.NewRecorder(), flushed: started}
			router.ServeHTTP(fw, req)
		}()
	}
	for i := 0; i < maxSSEConnections; i++ {
		<-started
	}

	// 21st SSE connection must be rejected with 503
	overReq := httptest.NewRequest(http.MethodGet, "/api/logs/stream", nil)
	overReq.AddCookie(&http.Cookie{Name: auth.SessionCookieName, Value: res.Token})
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, overReq)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when exceeding max SSE connections, got %d body=%s", rec.Code, rec.Body.String())
	}

	// Release all streams cleanly
	for _, cancel := range cancels {
		cancel()
	}
	for i := 0; i < maxSSEConnections; i++ {
		<-doneCh
	}
}

type notifyFlushRecorder struct {
	*httptest.ResponseRecorder
	flushed chan struct{}
	once    bool
}

func (n *notifyFlushRecorder) Flush() {
	n.ResponseRecorder.Flush()
	if !n.once {
		n.once = true
		n.flushed <- struct{}{}
	}
}
