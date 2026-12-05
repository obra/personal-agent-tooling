package fastmail

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Integration tests run the REAL cos-fastmail CLI against the REAL Fastmail
// account. They are opt-in: they execute only when COS_FASTMAIL_INTEGRATION=1
// is set AND the cos-fastmail config exists with a stored grant, and they
// only ever READ (the default profile here is read-only; the tests also
// refuse to run any mutating verb). Without both conditions they skip with
// a clear message — never fail, never touch the network.

func integrationReady(t *testing.T) bool {
	t.Helper()
	if os.Getenv("COS_FASTMAIL_INTEGRATION") != "1" {
		t.Skip("integration tests need COS_FASTMAIL_INTEGRATION=1 (they hit the real Fastmail account, read-only)")
	}
	cfg := coscore.ConfigDir() + "/cos-fastmail/config.json"
	if _, err := os.Stat(cfg); err != nil {
		t.Skip("integration tests need a configured cos-fastmail profile (config.json)")
	}
	if _, err := os.Stat(coscore.ConfigDir() + "/cos-fastmail/token.json"); err != nil {
		t.Skip("integration tests need a stored grant (run auth login)")
	}
	return true
}

func TestIntegrationAuthStatusSeesTheRealAccount(t *testing.T) {
	if !integrationReady(t) {
		t.Fatal("unreachable")
	}
	var out strings.Builder
	if code := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.Stderr}, "auth", "status"); code != 0 {
		t.Fatalf("auth status exit %d", code)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Authorized bool   `json:"authorized"`
			Username   string `json:"username"`
			Tier       string `json:"tier"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("auth status output: %v (%q)", err, out.String())
	}
	if !env.OK || !env.Data.Authorized || env.Data.Username == "" || env.Data.Tier != TierReadOnly {
		t.Errorf("auth status = %q", out.String())
	}
	t.Logf("session username: %s", env.Data.Username)
}

func TestIntegrationMailboxesListsRealMailboxes(t *testing.T) {
	if !integrationReady(t) {
		t.Fatal("unreachable")
	}
	var out strings.Builder
	if code := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.Stderr}, "mail", "mailboxes"); code != 0 {
		t.Fatalf("mailboxes exit %d", code)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("mailboxes output: %v (%q)", err, out.String())
	}
	if !env.OK || len(env.Data) == 0 {
		t.Fatalf("a real account has mailboxes: %q", out.String())
	}
	if env.Data[0]["role"] != "inbox" {
		t.Errorf("inbox should lead the mailbox list: %q", out.String())
	}
	t.Logf("mailbox count: %d", len(env.Data))
}

func TestIntegrationSearchReturnsEnvelope(t *testing.T) {
	if !integrationReady(t) {
		t.Fatal("unreachable")
	}
	var out strings.Builder
	// Any week surely has mail; an empty result is still a valid envelope.
	if code := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.Stderr}, "mail", "search", "after:2026-11-28", "--max", "5"); code != 0 {
		t.Fatalf("search exit %d: %s", code, out.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("search output: %v (%q)", err, out.String())
	}
	if !env.OK || env.Meta.Count != len(env.Data) || len(env.Data) > 5 {
		t.Errorf("search envelope = %q", out.String())
	}
	t.Logf("search results: %d", len(env.Data))
}
