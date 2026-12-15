package api

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPhase5NotifyBackupLogsAndSchedulerAPI(t *testing.T) {
	srv := newTestRouter(t, false)

	// Setup creates admin and returns session cookies
	setupReq := httptest.NewRequest(http.MethodPost, "/api/auth/setup", bytes.NewBufferString(`{"username":"owner","password":"password123"}`))
	setupReq.Header.Set("Content-Type", "application/json")
	setupRec := httptest.NewRecorder()
	srv.ServeHTTP(setupRec, setupReq)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	cookies := setupRec.Result().Cookies()

	attachCookies := func(req *http.Request) {
		for _, c := range cookies {
			req.AddCookie(c)
		}
	}

	doReq := func(method, path, body string) *httptest.ResponseRecorder {
		var rBody *bytes.Reader
		if body != "" {
			rBody = bytes.NewReader([]byte(body))
		} else {
			rBody = bytes.NewReader(nil)
		}
		req := httptest.NewRequest(method, path, rBody)
		req.Header.Set("Content-Type", "application/json")
		attachCookies(req)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		return rec
	}

	// 1. Notifications CRUD
	rec := doReq(http.MethodPost, "/api/notify/channels", `{"name":"N1","type":"ntfy","enabled":true,"events":["download"],"config":{"server":"https://ntfy.sh","topic":"t1","token":"secret"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("create notify channel status=%d body=%s", rec.Code, rec.Body.String())
	}
	var ch struct {
		ID       string `json:"id"`
		HasToken bool   `json:"hasToken"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &ch)
	if ch.ID == "" || !ch.HasToken {
		t.Fatalf("unexpected channel response: %s", rec.Body.String())
	}

	rec = doReq(http.MethodGet, "/api/notify/channels", "")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "N1") {
		t.Fatalf("list notify channels failed: %d %s", rec.Code, rec.Body.String())
	}

	// 2. Unified Subscribe Calendar endpoint
	if rec = doReq(http.MethodGet, "/api/subscribe/calendar", ""); rec.Code != http.StatusOK {
		t.Fatalf("subscribe calendar failed: %d %s", rec.Code, rec.Body.String())
	}

	// 3. Backup download & restore roundtrip
	dlReq := httptest.NewRequest(http.MethodGet, "/api/backup/download?includeHistory=0", nil)
	attachCookies(dlReq)
	dlRec := httptest.NewRecorder()
	srv.ServeHTTP(dlRec, dlReq)
	if dlRec.Code != http.StatusOK || dlRec.Body.Len() < 100 {
		t.Fatalf("backup download failed: status=%d size=%d", dlRec.Code, dlRec.Body.Len())
	}

	var mpBuf bytes.Buffer
	mw := multipart.NewWriter(&mpBuf)
	fw, _ := mw.CreateFormFile("file", "backup.zip")
	_, _ = fw.Write(dlRec.Body.Bytes())
	_ = mw.Close()

	upReq := httptest.NewRequest(http.MethodPost, "/api/backup/restore", &mpBuf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	attachCookies(upReq)
	upRec := httptest.NewRecorder()
	srv.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK || !strings.Contains(upRec.Body.String(), "snapshotFile") {
		t.Fatalf("backup restore failed: status=%d body=%s", upRec.Code, upRec.Body.String())
	}

	// 4. Re-login cleanly (since config-only backup pruned sessions table) then verify Scheduler & Logs
	loginRec := doReq(http.MethodPost, "/api/auth/login", `{"username":"owner","password":"password123"}`)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("re-login after config-only restore failed: %d %s", loginRec.Code, loginRec.Body.String())
	}
	cookies = loginRec.Result().Cookies()

	if rec = doReq(http.MethodGet, "/api/scheduler/tasks", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "mikan_poll") {
		t.Fatalf("scheduler list failed: %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodGet, "/api/logs", ""); rec.Code != http.StatusOK {
		t.Fatalf("logs list failed: %d %s", rec.Code, rec.Body.String())
	}

	// 5. StoragePath persistence, Transfer TMDB key + on-demand secret reveal, log export & TMDB cache API
	if rec = doReq(http.MethodPut, "/api/settings/system", `{"siteTitle":"StorageTest","storagePath":".","logLevel":"info"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"storagePath":"."`) {
		t.Fatalf("expected storagePath saved, got %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodGet, "/api/system/storage", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"customPath":true`) {
		t.Fatalf("expected customPath=true in storage endpoint, got %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodPut, "/api/settings/transfer", `{"tmdbKey":"my-tmdb-secret-999","tmdbCacheExpireEnabled":true,"tmdbCacheExpireDays":10,"mediaRefreshMode":"scheduled","mediaRefreshTime":"20:00"}`); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "my-tmdb-secret-999") {
		t.Fatalf("expected transfer settings saved & redacted, got %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodPost, "/api/settings/secret/reveal", `{"target":"tmdb"}`); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "my-tmdb-secret-999") {
		t.Fatalf("expected reveal secret to return tmdb key, got %d %s", rec.Code, rec.Body.String())
	}
	if rec = doReq(http.MethodGet, "/api/logs/export?source=all", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Disposition"), "nastool-remake-logs-") {
		t.Fatalf("expected log export download, got %d %v", rec.Code, rec.Header())
	}
	if rec = doReq(http.MethodGet, "/api/tmdb-cache", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"expireDays":10`) {
		t.Fatalf("expected tmdb cache list with default 10 days, got %d %s", rec.Code, rec.Body.String())
	}
}
