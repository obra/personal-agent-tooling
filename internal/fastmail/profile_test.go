package fastmail

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// The profile layer mirrors cos-gwork's: identities are configured per
// profile in the local config layer, each carrying a capability tier and a
// send policy. The tier is a property of which OAuth grant the profile
// carries — read-only grants request only core+mail scopes.

const profileFixture = `{
  "server": "%s",
  "token_url": "%s",
  "default_profile": "ro",
  "profiles": {
    "ro":     {"account": "jesse@fastmail.example", "tier": "read-only"},
    "rw":     {"account": "jesse@fastmail.example", "tier": "read-write", "send_policy": "as-account"},
    "nosend": {"account": "jesse@fastmail.example", "tier": "read-write", "send_policy": "never-send"}
  }
}`

func writeConfig(t *testing.T) {
	t.Helper()
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	dir := coscore.ConfigDir() + "/cos-fastmail"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(profileFixture, "%s", "https://api.fastmail.com", 1)
	doc = strings.Replace(doc, "%s", "https://api.fastmail.com/oauth/refresh", 1)
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
}

// rcWithConfig builds a RunContext whose Config is loaded the way the
// dispatcher loads it before any verb runs.
func rcWithConfig(t *testing.T) *coscore.RunContext {
	t.Helper()
	cfg, err := coscore.LoadConfig("cos-fastmail")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return &coscore.RunContext{Config: cfg}
}

func TestResolveProfilePicksDefaultAndNamed(t *testing.T) {
	writeConfig(t)
	rc := rcWithConfig(t)

	p, err := ResolveProfile(rc, "")
	if err != nil {
		t.Fatalf("default profile: %v", err)
	}
	if p.Name != "ro" || p.Tier != TierReadOnly || p.Account != "jesse@fastmail.example" {
		t.Errorf("default profile = %+v", p)
	}

	p, err = ResolveProfile(rc, "nosend")
	if err != nil {
		t.Fatalf("named profile: %v", err)
	}
	if p.SendsAllowed() {
		t.Error("never-send profile must refuse sends")
	}
	p, err = ResolveProfile(rc, "rw")
	if err != nil {
		t.Fatal(err)
	}
	if !p.SendsAllowed() {
		t.Error("rw profile with as-account policy must allow sends")
	}
}

func TestResolveProfileWithoutConfigFailsWithHint(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	rc := rcWithConfig(t)

	_, err := ResolveProfile(rc, "")
	if err == nil {
		t.Fatal("missing config must fail")
	}
	ce, ok := err.(*coscore.CLIError)
	if !ok || ce.Code != "config_missing" {
		t.Errorf("error = %v, want config_missing", err)
	}
	if !strings.Contains(ce.Hint, "local-docs/cos-fastmail-LOCAL.md") {
		t.Errorf("hint should point at the template: %q", ce.Hint)
	}
}

func TestGrantScopesUseFastmailsLiveASScopes(t *testing.T) {
	ro := ScopesForTier(TierReadOnly)
	rw := ScopesForTier(TierReadWrite)
	// The live AS (RFC 8414 metadata) supports the mailmaint mail scope and
	// offline_access for refresh tokens; it does NOT accept JMAP-URN scopes
	// and offers no separate submission scope, so both tiers request the
	// same grant — the tier gates policy in the CLI, not the server.
	for _, scopes := range [][]string{ro, rw} {
		if len(scopes) != 2 || scopes[0] != "urn:ietf:params:oauth:scope:mail" || scopes[1] != "urn:ietf:params:oauth:scope:offline_access" {
			t.Errorf("grant scopes = %v, want mailmaint mail + offline_access", scopes)
		}
	}
}
