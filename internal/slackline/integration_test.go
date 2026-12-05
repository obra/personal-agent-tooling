package slackline

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Integration tests run the REAL slackline binary against the REAL
// configured workspace, read-only: channel list and the auth probe. They
// are opt-in: they execute only when COS_SLACKLINE_INTEGRATION=1 is set
// AND the kit's cos-slackline profile config AND slackline's own config
// exist. They never send, react, or write. Without all conditions they
// skip with a clear message — never fail, never touch the network.

func integrationEnv(t *testing.T) bool {
	t.Helper()
	if os.Getenv("COS_SLACKLINE_INTEGRATION") != "1" {
		t.Skip("integration tests need COS_SLACKLINE_INTEGRATION=1 (they hit the real workspace)")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(home, ".config", "slackline", "config.json")); err != nil {
		t.Skip("integration tests need a configured slackline (~/.config/slackline/config.json)")
	}
	if _, err := os.Stat(coscore.ConfigDir() + "/cos-slackline/config.json"); err != nil {
		t.Skip("integration tests need a cos-slackline profile config (see local-docs/cos-slackline-LOCAL.md)")
	}
	bin := "slackline"
	if raw, err := os.ReadFile(coscore.ConfigDir() + "/cos-slackline/config.json"); err == nil {
		var doc map[string]any
		if json.Unmarshal(raw, &doc) == nil {
			if b, ok := doc["slackline_bin"].(string); ok && b != "" {
				bin = b
			}
		}
	}
	if _, err := exec.LookPath(bin); err != nil {
		t.Skip("integration tests need the slackline binary on PATH (or slackline_bin in the config)")
	}
	return true
}

// runReal runs the façade in-process against the real config and binary.
func runReal(t *testing.T, args ...string) (stdout string, exit int) {
	t.Helper()
	var out strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &out}, args...)
	return out.String(), exit
}

func TestIntegrationChannelListEnvelope(t *testing.T) {
	if !integrationEnv(t) {
		t.Fatal("unreachable")
	}
	stdout, exit := runReal(t, "channel", "list")
	if exit != 0 {
		t.Fatalf("channel list exit %d: %s", exit, stdout)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("channel list must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || env.Meta.Count < 1 {
		t.Errorf("expected at least one channel, envelope = %q", stdout)
	}
	t.Logf("real workspace lists %d channels", env.Meta.Count)
}

func TestIntegrationAuthStatus(t *testing.T) {
	if !integrationEnv(t) {
		t.Fatal("unreachable")
	}
	stdout, exit := runReal(t, "auth", "status")
	if exit != 0 {
		t.Fatalf("auth status exit %d: %s", exit, stdout)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK {
		t.Fatalf("auth status envelope = %q (%v)", stdout, err)
	}
	if bot, _ := env.Data["bot"].(string); bot == "" {
		t.Errorf("auth status should carry the bot identity: %q", stdout)
	}
	t.Logf("real auth status parsed for bot %q", env.Data["bot"])
}
