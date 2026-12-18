package auth

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/feimao999/nastool-remake/internal/db"
)

func newTestAuthService(t *testing.T, disableLocal bool) *Service {
	t.Helper()
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewService(database, disableLocal)
}

func TestLocalSetupLoginUpdateAndDisableGuard(t *testing.T) {
	ctx := context.Background()
	svc := newTestAuthService(t, false)

	needs, err := svc.NeedsSetup(ctx)
	if err != nil || !needs {
		t.Fatalf("expected NeedsSetup=true, got %v err=%v", needs, err)
	}

	res, err := svc.SetupAdmin(ctx, "feimao", "secret123", "TestAgent", "127.0.0.1")
	if err != nil {
		t.Fatalf("SetupAdmin failed: %v", err)
	}
	if res.Token == "" || res.Session.Username != "feimao" || res.Session.AuthMethod != "local" {
		t.Fatalf("unexpected setup session: %+v", res)
	}

	if _, ok := svc.Authenticate(ctx, res.Token); !ok {
		t.Fatalf("expected setup session token to authenticate")
	}

	if _, err := svc.LoginLocal(ctx, "feimao", "wrong", "", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("expected ErrInvalidCredentials, got %v", err)
	}

	if err := svc.UpdateCredentials(ctx, "secret123", "feimao2", "newpass456"); err != nil {
		t.Fatalf("UpdateCredentials failed: %v", err)
	}

	loginRes, err := svc.LoginLocal(ctx, "feimao2", "newpass456", "", "")
	if err != nil || loginRes.Session.Username != "feimao2" {
		t.Fatalf("LoginLocal after update failed: %v", err)
	}

	summary, err := svc.GetAdminSummary(ctx)
	if err != nil || !svc.ValidateAPIKey(ctx, summary.APIKey) {
		t.Fatalf("ValidateAPIKey failed")
	}
	newKey, err := svc.RegenerateAPIKey(ctx)
	if err != nil || newKey == summary.APIKey || !svc.ValidateAPIKey(ctx, newKey) {
		t.Fatalf("RegenerateAPIKey failed")
	}

	if err := svc.Logout(ctx, loginRes.Token); err != nil {
		t.Fatalf("Logout failed: %v", err)
	}
	if _, ok := svc.Authenticate(ctx, loginRes.Token); ok {
		t.Fatalf("expected logged out token to fail")
	}

	// Disable local login guard on same DB
	disabledSvc := NewService(svc.db, true)
	if _, err := disabledSvc.LoginLocal(ctx, "feimao2", "newpass456", "", ""); !errors.Is(err, ErrLocalLoginDisabled) {
		t.Fatalf("expected ErrLocalLoginDisabled, got %v", err)
	}
}

func TestAuthentikOIDCBindAndStrictSubLogin(t *testing.T) {
	ctx := context.Background()
	svc := newTestAuthService(t, false)
	if _, err := svc.SetupAdmin(ctx, "admin", "secret123", "", ""); err != nil {
		t.Fatalf("SetupAdmin: %v", err)
	}

	var currentSub atomic.Value
	currentSub.Store("sub-owner-1")
	var lastNonce atomic.Value
	lastNonce.Store("")
	var expectedChallenge atomic.Value
	expectedChallenge.Store("")

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/application/o/nastool/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"issuer":                                srv.URL + "/application/o/nastool",
				"authorization_endpoint":                srv.URL + "/authorize",
				"token_endpoint":                        srv.URL + "/token",
				"userinfo_endpoint":                     srv.URL + "/userinfo",
				"token_endpoint_auth_methods_supported": []string{"client_secret_basic"},
			})
		case "/token":
			_ = r.ParseForm()
			verifier := r.FormValue("code_verifier")
			sum := sha256.Sum256([]byte(verifier))
			gotChallenge := base64.RawURLEncoding.EncodeToString(sum[:])
			if want := expectedChallenge.Load().(string); want != "" && gotChallenge != want {
				http.Error(w, "pkce mismatch", http.StatusBadRequest)
				return
			}
			payloadBytes, _ := json.Marshal(map[string]any{
				"sub":   currentSub.Load().(string),
				"nonce": lastNonce.Load().(string),
			})
			fakeJWT := "eyJhbGciOiJSUzI1NiJ9." + base64.RawURLEncoding.EncodeToString(payloadBytes) + ".sig"
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token": "acc-123",
				"id_token":     fakeJWT,
			})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"sub":                currentSub.Load().(string),
				"preferred_username": "richard",
				"email":              "richard@example.com",
				"name":               "Richard",
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	_, err := svc.SaveAuthentikConfig(ctx, AuthentikConfig{
		Enable:       true,
		Issuer:       srv.URL + "/application/o/nastool",
		ClientID:     "client-1",
		ClientSecret: "secret-1",
	})
	if err != nil {
		t.Fatalf("SaveAuthentikConfig: %v", err)
	}

	msg, err := svc.TestAuthentikConnection(ctx, nil)
	if err != nil || !strings.Contains(msg, "连接成功") {
		t.Fatalf("TestAuthentikConnection failed: msg=%q err=%v", msg, err)
	}

	// 1. Bind owner sub
	authURL, flowToken, err := svc.StartAuthentikFlow(ctx, "http://127.0.0.1:3000/api/auth/authentik/callback", "bind", "settings")
	if err != nil {
		t.Fatalf("StartAuthentikFlow(bind): %v", err)
	}
	parsedAuth, _ := url.Parse(authURL)
	state := parsedAuth.Query().Get("state")
	lastNonce.Store(parsedAuth.Query().Get("nonce"))
	expectedChallenge.Store(parsedAuth.Query().Get("code_challenge"))

	bindRes, err := svc.CompleteAuthentikFlow(ctx, "code-1", state, flowToken, "UA", "127.0.0.1", true)
	if err != nil || bindRes.Binding == nil || bindRes.Binding.Sub != "sub-owner-1" {
		t.Fatalf("CompleteAuthentikFlow(bind) failed: res=%+v err=%v", bindRes, err)
	}

	// 2. Login as bound owner succeeds
	authURL2, flowToken2, err := svc.StartAuthentikFlow(ctx, "http://127.0.0.1:3000/api/auth/authentik/callback", "login", "")
	if err != nil {
		t.Fatalf("StartAuthentikFlow(login): %v", err)
	}
	p2, _ := url.Parse(authURL2)
	lastNonce.Store(p2.Query().Get("nonce"))
	expectedChallenge.Store(p2.Query().Get("code_challenge"))

	loginRes, err := svc.CompleteAuthentikFlow(ctx, "code-2", p2.Query().Get("state"), flowToken2, "UA", "127.0.0.1", false)
	if err != nil || loginRes.SessionResult == nil || loginRes.SessionResult.Session.AuthMethod != "authentik" {
		t.Fatalf("CompleteAuthentikFlow(login) failed: res=%+v err=%v", loginRes, err)
	}

	// 3. Login as another Authentik user must be rejected
	currentSub.Store("sub-intruder-999")
	authURL3, flowToken3, err := svc.StartAuthentikFlow(ctx, "http://127.0.0.1:3000/api/auth/authentik/callback", "login", "")
	if err != nil {
		t.Fatalf("StartAuthentikFlow(intruder): %v", err)
	}
	p3, _ := url.Parse(authURL3)
	lastNonce.Store(p3.Query().Get("nonce"))
	expectedChallenge.Store(p3.Query().Get("code_challenge"))

	if _, err := svc.CompleteAuthentikFlow(ctx, "code-3", p3.Query().Get("state"), flowToken3, "UA", "127.0.0.1", false); err == nil {
		t.Fatalf("expected intruder sub to be rejected")
	}
}

func TestPasswordMinLengthAndSessionCap(t *testing.T) {
	database, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer func() { _ = database.Close() }()

	svc := NewService(database, false)
	ctx := context.Background()

	// 7-char password rejected on SetupAdmin
	if _, err := svc.SetupAdmin(ctx, "owner", "1234567", "", ""); err == nil {
		t.Fatalf("expected 7-char password to be rejected")
	}
	first, err := svc.SetupAdmin(ctx, "owner", "12345678", "UA0", "127.0.0.1")
	if err != nil {
		t.Fatalf("SetupAdmin with 8-char password failed: %v", err)
	}

	// 7-char password rejected on UpdateCredentials
	if err := svc.UpdateCredentials(ctx, "12345678", "owner", "short77"); err == nil {
		t.Fatalf("expected 7-char new password to be rejected")
	}

	// Create 24 more sessions (total 25); only the newest 20 should remain valid.
	tokens := []string{first.Token}
	for i := 0; i < 24; i++ {
		res, err := svc.LoginLocal(ctx, "owner", "12345678", "UA", "127.0.0.1")
		if err != nil {
			t.Fatalf("LoginLocal #%d failed: %v", i, err)
		}
		tokens = append(tokens, res.Token)
	}

	for i := 0; i < 5; i++ {
		if _, ok := svc.Authenticate(ctx, tokens[i]); ok {
			t.Fatalf("expected evicted oldest session #%d to be invalid", i)
		}
	}
	for i := 5; i < len(tokens); i++ {
		if _, ok := svc.Authenticate(ctx, tokens[i]); !ok {
			t.Fatalf("expected recent session #%d to stay valid", i)
		}
	}
}

func TestValidateIDTokenClaims(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	issuer := "https://auth.example.com/application/o/nastool/"
	clientID := "nastool-client"
	nonce := "nonce-abc"

	// Valid string aud + matching issuer (without trailing slash) + future exp
	if err := validateIDTokenClaims(map[string]any{
		"iss":   "https://auth.example.com/application/o/nastool",
		"aud":   clientID,
		"nonce": nonce,
		"exp":   float64(now.Unix() + 300),
		"nbf":   float64(now.Unix() - 10),
	}, issuer, clientID, nonce, now); err != nil {
		t.Fatalf("expected valid ID token claims to pass, got %v", err)
	}

	// Valid array aud
	if err := validateIDTokenClaims(map[string]any{
		"iss": issuer,
		"aud": []any{"other-app", clientID},
		"exp": float64(now.Unix() + 60),
	}, issuer, clientID, nonce, now); err != nil {
		t.Fatalf("expected array aud to pass, got %v", err)
	}

	// Mismatched issuer
	if err := validateIDTokenClaims(map[string]any{
		"iss": "https://evil.example.com",
		"aud": clientID,
		"exp": float64(now.Unix() + 60),
	}, issuer, clientID, nonce, now); err == nil {
		t.Fatalf("expected mismatched iss to fail")
	}

	// Mismatched aud
	if err := validateIDTokenClaims(map[string]any{
		"iss": issuer,
		"aud": "wrong-client",
		"exp": float64(now.Unix() + 60),
	}, issuer, clientID, nonce, now); err == nil {
		t.Fatalf("expected mismatched aud to fail")
	}

	// Expired exp (beyond 60s skew)
	if err := validateIDTokenClaims(map[string]any{
		"iss": issuer,
		"aud": clientID,
		"exp": float64(now.Unix() - 120),
	}, issuer, clientID, nonce, now); err == nil {
		t.Fatalf("expected expired exp to fail")
	}

	// Not yet valid nbf (beyond 60s skew)
	if err := validateIDTokenClaims(map[string]any{
		"iss": issuer,
		"aud": clientID,
		"nbf": float64(now.Unix() + 120),
	}, issuer, clientID, nonce, now); err == nil {
		t.Fatalf("expected future nbf to fail")
	}
}
