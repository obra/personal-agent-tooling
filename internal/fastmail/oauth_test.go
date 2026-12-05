package fastmail

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const prodClientID = "f3f641ac"

func newTestFlow(t *testing.T, tokenSrv http.Handler) (*AuthFlow, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(tokenSrv)
	t.Cleanup(srv.Close)
	return NewAuthFlow(t.TempDir(), srv.URL+"/authorize", srv.URL+"/token", srv.URL+"/revoke"), srv
}

func statePath(flow *AuthFlow) string { return filepath.Join(flow.Dir(), "auth-state.json") }
func tokenPath(flow *AuthFlow) string { return filepath.Join(flow.Dir(), "token.json") }
func readJSON(t *testing.T, p string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v", p, err)
	}
	return doc
}

func mustMode600(t *testing.T, p string) {
	t.Helper()
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("%s mode is %v, want 0600", p, info.Mode().Perm())
	}
}

func TestAuthorizeURLCarriesPKCEAndState(t *testing.T) {
	flow, _ := newTestFlow(t, http.NotFoundHandler())
	flow.WithResources("https://api.fastmail.com/jmap/session")

	raw, err := flow.Step1BuildAuthorizeURL([]string{CapCore, CapMail})
	if err != nil {
		t.Fatalf("Step1BuildAuthorizeURL: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("authorize URL: %v", err)
	}
	q := u.Query()
	if q.Get("client_id") != prodClientID {
		t.Errorf("client_id = %q, want the metadata-doc URL", q.Get("client_id"))
	}
	if q.Get("response_type") != "code" {
		t.Errorf("response_type = %q", q.Get("response_type"))
	}
	if q.Get("code_challenge_method") != "S256" {
		t.Errorf("code_challenge_method = %q", q.Get("code_challenge_method"))
	}
	if len(q.Get("code_challenge")) != 43 {
		t.Errorf("code_challenge is %d chars, want 43 (base64url SHA-256)", len(q.Get("code_challenge")))
	}
	ru, err := url.Parse(q.Get("redirect_uri"))
	if err != nil || !strings.HasPrefix(ru.Host, "127.0.0.1:") || ru.Path != "/oauth/callback" {
		t.Errorf("redirect_uri = %q, want http://127.0.0.1:<port>/oauth/callback", q.Get("redirect_uri"))
	}
	// RFC 8707 resource indicators: Fastmail's AS rejects a mail-scope
	// authorize request without a target (error invalid_target).
	if got := q.Get("resource"); got != "https://api.fastmail.com/jmap/session" {
		t.Errorf("resource = %q, want the JMAP session resource", got)
	}
	if got, want := q.Get("scope"), "urn:ietf:params:jmap:core urn:ietf:params:jmap:mail"; got != want {
		t.Errorf("scope = %q, want %q", got, want)
	}

	// The pending flow state must pair this URL with its PKCE verifier.
	doc := readJSON(t, statePath(flow))
	if doc["state"] != q.Get("state") {
		t.Errorf("state file holds %q, URL carries %q", doc["state"], q.Get("state"))
	}
	ver, _ := doc["code_verifier"].(string)
	if len(ver) < 43 || len(ver) > 128 {
		t.Errorf("code_verifier length %d, want 43-128", len(ver))
	}
	mustMode600(t, statePath(flow))
}

func TestStep2ExchangesCodeAndStoresGrant(t *testing.T) {
	var challenge string
	tokenCalls := 0
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		tokenCalls++
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := r.PostForm.Get("grant_type"); got != "authorization_code" {
			t.Errorf("grant_type = %q", got)
		}
		if got := r.PostForm.Get("client_id"); got != prodClientID {
			t.Errorf("client_id = %q", got)
		}
		// Verify PKCE end to end: the verifier must hash to the challenge
		// the authorize URL carried.
		verifier := r.PostForm.Get("code_verifier")
		sum := sha256.Sum256([]byte(verifier))
		if got := base64.RawURLEncoding.EncodeToString(sum[:]); got != challenge {
			t.Errorf("verifier hash %q != challenge %q", got, challenge)
		}
		if r.PostForm.Get("redirect_uri") == "" {
			t.Error("exchange must post redirect_uri")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"access_token": "at-1", "token_type": "bearer",
		  "expires_in": 3600, "scope": "urn:ietf:params:jmap:core urn:ietf:params:jmap:mail",
		  "refresh_token": "rt-1"}`))
	})
	flow, _ := newTestFlow(t, mux)

	raw, err := flow.Step1BuildAuthorizeURL([]string{CapCore, CapMail})
	if err != nil {
		t.Fatal(err)
	}
	au, _ := url.Parse(raw)
	challenge = au.Query().Get("code_challenge")
	state := au.Query().Get("state")

	cb := "http://127.0.0.1:49152/oauth/callback?state=" + url.QueryEscape(state) + "&code=CODE-123"
	if err := flow.Step2ExchangeCode(cb); err != nil {
		t.Fatalf("Step2ExchangeCode: %v", err)
	}
	if tokenCalls != 1 {
		t.Errorf("token endpoint called %d times, want 1", tokenCalls)
	}
	doc := readJSON(t, tokenPath(flow))
	if doc["refresh_token"] != "rt-1" {
		t.Errorf("refresh_token = %v, want rt-1", doc["refresh_token"])
	}
	if doc["access_token"] != "at-1" {
		t.Errorf("access_token = %v", doc["access_token"])
	}
	mustMode600(t, tokenPath(flow))
	if _, err := os.Stat(statePath(flow)); !os.IsNotExist(err) {
		t.Error("state file must be removed after a successful exchange")
	}
}

func TestStep2RejectsExpiredAndForeignState(t *testing.T) {
	flow, _ := newTestFlow(t, http.NotFoundHandler())

	// Expired: the state is 11 minutes old; gog-style flows die at 10.
	st := authState{
		State:        "st-expired",
		CodeVerifier: "v",
		RedirectURI:  "http://127.0.0.1:1/oauth/callback",
		CreatedAt:    time.Now().Add(-11 * time.Minute),
	}
	if err := writeAuthState(flow, st); err != nil {
		t.Fatal(err)
	}
	err := flow.Step2ExchangeCode("http://127.0.0.1:1/oauth/callback?state=st-expired&code=C")
	if err == nil || !strings.Contains(err.Error(), "expired") {
		t.Errorf("expired state: got %v, want an expiry error", err)
	}

	// Foreign: state does not match the stored one.
	st.State, st.CreatedAt = "st-real", time.Now()
	if err := writeAuthState(flow, st); err != nil {
		t.Fatal(err)
	}
	err = flow.Step2ExchangeCode("http://127.0.0.1:1/oauth/callback?state=st-forged&code=C")
	if err == nil || !strings.Contains(err.Error(), "state") {
		t.Errorf("forged state: got %v, want a state mismatch error", err)
	}
}

func TestRefreshRotatesTheStoredToken(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		if got := r.PostForm.Get("grant_type"); got != "refresh_token" {
			t.Errorf("grant_type = %q, want refresh_token", got)
		}
		if got := r.PostForm.Get("refresh_token"); got != "rt-old" {
			t.Errorf("refresh_token = %q, want rt-old", got)
		}
		_, _ = w.Write([]byte(`{"access_token": "at-2", "token_type": "bearer",
		  "expires_in": 3600, "scope": "urn:ietf:params:jmap:core urn:ietf:params:jmap:mail",
		  "refresh_token": "rt-new"}`))
	})
	flow, _ := newTestFlow(t, mux)
	seedToken(t, tokenPath(flow), "rt-old", "", time.Now().Add(-time.Minute))

	tok, err := flow.LoadAccessToken()
	if err != nil {
		t.Fatalf("LoadAccessToken: %v", err)
	}
	if tok != "at-2" {
		t.Errorf("access token = %q, want at-2", tok)
	}
	doc := readJSON(t, tokenPath(flow))
	if doc["refresh_token"] != "rt-new" {
		t.Errorf("rotated refresh token = %v, want rt-new", doc["refresh_token"])
	}
	mustMode600(t, tokenPath(flow))
}

func TestLoadAccessTokenReplaysCachedToken(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		t.Error("refresh endpoint must not be called while the access token is live")
	})
	flow, _ := newTestFlow(t, mux)
	seedToken(t, tokenPath(flow), "rt-seed", "at-live", time.Now().Add(30*time.Minute))

	tok, err := flow.LoadAccessToken()
	if err != nil {
		t.Fatalf("LoadAccessToken: %v", err)
	}
	if tok != "at-live" {
		t.Errorf("access token = %q, want at-live", tok)
	}
}

func TestRevokePostsTokenAndClientID(t *testing.T) {
	var gotToken, gotClient string
	mux := http.NewServeMux()
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
		}
		gotToken = r.PostForm.Get("token")
		gotClient = r.PostForm.Get("client_id")
		w.WriteHeader(http.StatusOK)
	})
	flow, _ := newTestFlow(t, mux)

	if err := flow.Revoke("rt-doomed"); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	if gotToken != "rt-doomed" {
		t.Errorf("revoked token = %q, want rt-doomed", gotToken)
	}
	if gotClient != prodClientID {
		t.Errorf("client_id = %q, want the metadata-doc URL", gotClient)
	}
}

func seedToken(t *testing.T, path, refresh, access string, expires time.Time) {
	t.Helper()
	doc := map[string]any{
		"refresh_token": refresh,
		"access_token":  access,
		"scope":         "urn:ietf:params:jmap:core urn:ietf:params:jmap:mail",
		"expires_at":    expires.Unix(),
	}
	raw, _ := json.Marshal(doc)
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}
