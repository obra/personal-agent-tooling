package gwork

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

func writeConfig(t *testing.T, content string) {
	t.Helper()
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	tool := "cos-gwork"
	if err := os.MkdirAll(filepath.Join(coscore.ConfigDir(), tool), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coscore.ConfigDir(), tool, "config.json"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const twoTierConfig = `{
  "default_profile": "assistant-ro",
  "profiles": {
    "assistant-ro": {
      "account": "robot@example.com",
      "client": "main-oauth-client",
      "tier": "read-only"
    },
    "assistant-rw": {
      "account": "robot@example.com",
      "tier": "read-write",
      "send_policy": "as-account"
    }
  }
}`

// rcWithConfig builds a RunContext whose Config is loaded the way the
// dispatcher loads it before any verb runs.
func rcWithConfig(t *testing.T) *coscore.RunContext {
	t.Helper()
	cfg, err := coscore.LoadConfig("cos-gwork")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	return &coscore.RunContext{Config: cfg}
}

func TestProfileResolutionDefaultsAndOverride(t *testing.T) {
	writeConfig(t, twoTierConfig)
	// default profile
	p, err := ResolveProfile(rcWithConfig(t), "")
	if err != nil {
		t.Fatalf("ResolveProfile default: %v", err)
	}
	if p.Name != "assistant-ro" || p.Tier != TierReadOnly {
		t.Errorf("default profile = %+v, want assistant-ro read-only", p)
	}
	// named override
	p, err = ResolveProfile(rcWithConfig(t), "assistant-rw")
	if err != nil {
		t.Fatalf("ResolveProfile named: %v", err)
	}
	if p.Tier != TierReadWrite {
		t.Errorf("named profile tier = %v", p.Tier)
	}
	// --account global overrides the profile's account
	rc := rcWithConfig(t)
	rc.Account = "other@example.com"
	p, err = ResolveProfile(rc, "assistant-rw")
	if err != nil || p.Account != "other@example.com" {
		t.Errorf("global --account must override the profile account, got %+v %v", p, err)
	}
}

func TestProfileMissingIsConfigError(t *testing.T) {
	writeConfig(t, twoTierConfig)
	_, err := ResolveProfile(rcWithConfig(t), "no-such-profile")
	if err == nil {
		t.Fatal("unknown profile must fail")
	}
	cliErr, ok := err.(*coscore.CLIError)
	if !ok || cliErr.Code != "config_missing" || cliErr.ExitCode != coscore.ExitError {
		t.Errorf("unknown profile must be config_missing exit 1, got %+v", err)
	}
}

func TestProfileNoConfigIsConfigErrorWithSetupHint(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	_, err := ResolveProfile(rcWithConfig(t), "")
	if err == nil {
		t.Fatal("no config must fail")
	}
	cliErr, ok := err.(*coscore.CLIError)
	if !ok || !strings.Contains(cliErr.Hint, "config set") {
		t.Errorf("no-config error must hint the setup command, got %+v", err)
	}
}

func TestProfileInvalidTierRejected(t *testing.T) {
	writeConfig(t, `{"default_profile": "x", "profiles": {"x": {"account": "a@b.c", "tier": "root"}}}`)
	_, err := ResolveProfile(rcWithConfig(t), "")
	if err == nil {
		t.Fatal("invalid tier must fail")
	}
	if _, ok := err.(*coscore.CLIError); !ok {
		t.Errorf("invalid tier must be a CLIError, got %T", err)
	}
}

func TestProfileSendsAllowedPerPolicy(t *testing.T) {
	writeConfig(t, `{
	  "default_profile": "r",
	  "profiles": {
	    "r": {"account": "a@b.c", "tier": "read-write", "send_policy": "never-send"},
	    "s": {"account": "a@b.c", "tier": "read-write", "send_policy": "as-account"}
	  }}`)
	p, _ := ResolveProfile(rcWithConfig(t), "s")
	if !p.SendsAllowed() {
		t.Error("as-account policy must allow sends")
	}
	p, _ = ResolveProfile(rcWithConfig(t), "r")
	if p.SendsAllowed() {
		t.Error("never-send policy must block sends")
	}
	// read-only tier blocks sends regardless of policy
	writeConfig(t, `{"default_profile": "ro", "profiles": {"ro": {"account": "a@b.c", "tier": "read-only", "send_policy": "as-account"}}}`)
	p, _ = ResolveProfile(rcWithConfig(t), "ro")
	if p.SendsAllowed() {
		t.Error("read-only tier must block sends even with as-account policy")
	}
}

func TestProfileConfigShapePersists(t *testing.T) {
	// the config is plain JSON in the cos config dir, set via config set
	writeConfig(t, twoTierConfig)
	raw, err := os.ReadFile(filepath.Join(coscore.ConfigDir(), "cos-gwork", "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("profiles config must be JSON: %v", err)
	}
}

func TestAccountFlagRejectsProfileNames(t *testing.T) {
	writeConfig(t, twoTierConfig)
	rc := rcWithConfig(t)
	rc.Account = "assistant-rw" // a profile name, not an email address
	_, err := ResolveProfile(rc, "")
	if err == nil {
		t.Fatal("--account with a profile name must be refused, not silently ignored")
	}
	cliErr, ok := err.(*coscore.CLIError)
	if !ok || cliErr.Code != "usage" || !strings.Contains(cliErr.Hint, "--profile") {
		t.Errorf("must be a usage error pointing at --profile, got %+v", err)
	}
}
