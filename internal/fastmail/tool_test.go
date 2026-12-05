package fastmail

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// The CLI tests run the real dispatcher against an in-process httptest
// Fastmail: a JMAP session resource, a JMAP api endpoint, and the OAuth
// token + revoke endpoints. Only the wire is local; the client, dispatcher,
// envelope, and gate code under test are the real thing.

func newTestServer(t *testing.T) (*httptest.Server, *serverRecorder) {
	t.Helper()
	rec := &serverRecorder{}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", func(w http.ResponseWriter, _ *http.Request) {
		rec.sessionCalls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sessionFixture))
	})
	mux.HandleFunc("/jmap/api/", func(w http.ResponseWriter, r *http.Request) {
		rec.apiCalls++
		var doc struct {
			Using       []string `json:"using"`
			MethodCalls [][]any  `json:"methodCalls"`
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &doc); err != nil {
			t.Errorf("api request is not a JMAP batch: %v", err)
		}
		responses := [][]any{}
		for _, mc := range doc.MethodCalls {
			name, _ := mc[0].(string)
			id, _ := mc[2].(string)
			args, _ := mc[1].(map[string]any)
			rec.calls = append(rec.calls, map[string]any{"name": name, "args": args, "id": id})
			if rec.apiHandler != nil {
				if out := rec.apiHandler(map[string]any{"name": name, "args": args, "id": id}); out != nil {
					responses = append(responses, []any{name, out, id})
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"methodResponses": responses})
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, _ *http.Request) {
		rec.tokenCalls++
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"error": "server_error"}`))
	})
	mux.HandleFunc("/revoke", func(w http.ResponseWriter, r *http.Request) {
		rec.revokeCalls++
		_ = r.ParseForm()
		rec.revokedToken = r.PostForm.Get("token")
		w.WriteHeader(http.StatusOK)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, rec
}

type serverRecorder struct {
	sessionCalls, apiCalls, tokenCalls, revokeCalls int
	revokedToken                                    string
	apiHandler                                      func(call map[string]any) any
	calls                                           []map[string]any
}

// findCall returns the first recorded methodCall with this name.
func (rec *serverRecorder) findCall(name string) map[string]any {
	for _, c := range rec.calls {
		if c["name"] == name {
			return c
		}
	}
	return nil
}

const cliProfiles = `{
  "server": "%s",
  "token_url": "%s",
  "revoke_url": "%s",
  "default_profile": "ro",
  "profiles": {
    "ro": {"account": "jesse@fastmail.example", "tier": "read-only"}
  }
}`

// setupCLIConfig installs a config dir (profiles + a live cached access
// token) pointing at the test server and returns the cos-fastmail dir.
func setupCLIConfig(t *testing.T, srv *httptest.Server, profilesDoc string) string {
	t.Helper()
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	dir := coscore.ConfigDir() + "/cos-fastmail"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(profilesDoc, "%s", srv.URL, 1)
	doc = strings.Replace(doc, "%s", srv.URL+"/token", 1)
	doc = strings.Replace(doc, "%s", srv.URL+"/revoke", 1)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	seedToken(t, filepath.Join(dir, "token.json"), "rt-1", "at-live", time.Now().Add(30*time.Minute))
	return dir
}

func runCLI(t *testing.T, srv *httptest.Server, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	setupCLIConfig(t, srv, cliProfiles)
	var out, errb strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb}, args...)
	return out.String(), errb.String(), exit
}

// runCLIWithProfile runs the CLI against a chosen config document with an
// explicit --profile.
func runCLIWithProfile(t *testing.T, srv *httptest.Server, profilesDoc, profile string, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	setupCLIConfig(t, srv, profilesDoc)
	full := append([]string{"--profile", profile}, args...)
	var out, errb strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb}, full...)
	return out.String(), errb.String(), exit
}

func TestAuthStatusReportsProfileTierAndSession(t *testing.T) {
	srv, rec := newTestServer(t)
	stdout, _, exit := runCLI(t, srv, "auth", "status")

	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if rec.sessionCalls == 0 {
		t.Error("auth status must probe the live session resource")
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Profile    string `json:"profile"`
			Account    string `json:"account"`
			Tier       string `json:"tier"`
			Username   string `json:"username"`
			Authorized bool   `json:"authorized"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("auth status must emit an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || !env.Data.Authorized {
		t.Errorf("envelope = %q", stdout)
	}
	if env.Data.Profile != "ro" || env.Data.Tier != "read-only" {
		t.Errorf("profile/tier = %q/%q", env.Data.Profile, env.Data.Tier)
	}
	if env.Data.Username != "jesse@fastmail.example" {
		t.Errorf("username = %q, want the session's", env.Data.Username)
	}
}

func TestAuthStatusFailsTruthfullyWithoutGrant(t *testing.T) {
	srv, _ := newTestServer(t)
	_, _, exit := runCLI(t, srv, "auth", "status")
	if exit != 0 {
		t.Fatalf("setup: auth status should pass with a grant, got %d", exit)
	}
	// Remove the seeded grant and probe again: the honest answer is exit 3
	// with an auth_required error envelope (machine verbs default to JSON,
	// and coscore renders JSON failures on stdout).
	dir := coscore.ConfigDir() + "/cos-fastmail"
	if err := os.Remove(filepath.Join(dir, "token.json")); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.NewFile(0, os.DevNull)}, "auth", "status")
	if exit != coscore.ExitAuth {
		t.Fatalf("exit %d, want %d (auth_required)", exit, coscore.ExitAuth)
	}
	var env struct {
		OK    bool `json:"ok"`
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("stdout = %q: %v", out.String(), err)
	}
	if env.OK || env.Error.Code != "auth_required" {
		t.Errorf("error envelope = %q, want auth_required", out.String())
	}
}

func TestAuthLoginStep1EmitsConsentURL(t *testing.T) {
	srv, _ := newTestServer(t)
	stdout, _, exit := runCLI(t, srv, "auth", "login", "--remote", "--step", "1")

	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		Data struct {
			AuthURL string `json:"auth_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("login step 1 must emit an envelope with auth_url: %v (%q)", err, stdout)
	}
	if !strings.Contains(env.Data.AuthURL, "authorize?") {
		t.Errorf("auth_url = %q", env.Data.AuthURL)
	}
	// The grant requests Fastmail's live mailmaint scope (RFC 8414 metadata);
	// the AS rejects offline_access as client metadata, so it is not requested.
	if !strings.Contains(env.Data.AuthURL, "urn%3Aietf%3Aparams%3Aoauth%3Ascope%3Amail") {
		t.Errorf("auth_url must request the mailmaint mail scope: %q", env.Data.AuthURL)
	}
	if strings.Contains(env.Data.AuthURL, "offline_access") {
		t.Errorf("auth_url must not request offline_access (the AS rejects it): %q", env.Data.AuthURL)
	}
}

func TestAuthLogoutRevokesAndClearsTheGrant(t *testing.T) {
	srv, rec := newTestServer(t)
	_, _, exit := runCLI(t, srv, "auth", "logout")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if rec.revokeCalls != 1 || rec.revokedToken != "rt-1" {
		t.Errorf("revoke calls = %d token = %q, want the stored refresh token", rec.revokeCalls, rec.revokedToken)
	}
	if _, err := os.Stat(coscore.ConfigDir() + "/cos-fastmail/token.json"); !os.IsNotExist(err) {
		t.Error("logout must remove the stored grant")
	}
}

func TestDoctorReportsFullHealth(t *testing.T) {
	srv, _ := newTestServer(t)
	dir := setupCLIConfig(t, srv, cliProfiles)
	if err := os.WriteFile(filepath.Join(dir, "LOCAL.md"), []byte("# local facts\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.NewFile(0, os.DevNull)}, "doctor")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	for _, want := range []string{"profiles", "local_doc", "token", "session"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor output should name the %s check: %q", want, out.String())
		}
	}
	if strings.Contains(out.String(), "fail") {
		t.Errorf("healthy doctor must not fail: %q", out.String())
	}
}

func TestDoctorWarnsWhenUnconfigured(t *testing.T) {
	_, _ = newTestServer(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())

	var out, errb strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb}, "doctor")
	if exit == 0 && !strings.Contains(out.String(), "warn") && !strings.Contains(out.String(), "fail") {
		t.Fatalf("unconfigured doctor must surface problems, got: %q", out.String())
	}
}
