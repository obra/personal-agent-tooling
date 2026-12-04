package gwork

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Integration tests run the REAL gog binary against the REAL configured
// account. They are opt-in: they execute only when COS_GWORK_INTEGRATION=1
// is set AND the cos-gwork config exists, and they never perform OAuth (the
// one-time connect is a human step). Without both conditions they skip
// with a clear message — never fail, never touch the network.

func integrationEnv(t *testing.T) (bin string, ok bool) {
	t.Helper()
	if os.Getenv("COS_GWORK_INTEGRATION") != "1" {
		t.Skip("integration tests need COS_GWORK_INTEGRATION=1 (they hit the real account)")
	}
	raw, err := os.ReadFile(coscore.ConfigDir() + "/cos-gwork/config.json")
	if err != nil {
		t.Skip("integration tests need a configured cos-gwork profile (config.json)")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("cos-gwork config is not JSON: %v", err)
	}
	bin = "gog"
	if g, ok := doc["gog_bin"].(string); ok && g != "" {
		bin = g
	}
	return bin, true
}

func TestIntegrationAuthListShowsConfiguredAccount(t *testing.T) {
	bin, ok := integrationEnv(t)
	if !ok {
		t.Fatal("unreachable")
	}
	out, err := exec.Command(bin, "auth", "list").Output()
	if err != nil {
		t.Fatalf("gog auth list: %v", err)
	}
	// shape-agnostic presence check, same as auth status uses
	if len(strings.TrimSpace(string(out))) == 0 {
		t.Fatal("gog auth list is empty; connect first (cos-gwork auth login)")
	}
	t.Logf("gog auth list output present (%d bytes)", len(out))
}

func TestIntegrationMailSearchEnvelope(t *testing.T) {
	bin, ok := integrationEnv(t)
	if !ok {
		t.Fatal("unreachable")
	}
	// The façade must produce a valid envelope end to end against real gog.
	t.Setenv("COS_CONFIG_DIR", os.Getenv("COS_CONFIG_DIR")) // unchanged; real config in use
	_ = bin
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"mail", "search", "in:inbox", "--max", "1")
	if exit == coscore.ExitAuth {
		t.Skip("account not connected; run cos-gwork auth login first")
	}
	if exit != coscore.ExitOK {
		t.Fatalf("mail search exit %d: %s", exit, out.String())
	}
	var env struct {
		OK   bool                `json:"ok"`
		Meta struct{ Count int } `json:"meta"`
		Data any                 `json:"data"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("not an envelope: %v (%s)", err, out.String())
	}
	if !env.OK {
		t.Fatalf("envelope not ok: %s", out.String())
	}
	if env.Meta.Count > 1 {
		t.Errorf("--max 1 must cap results, got %d", env.Meta.Count)
	}
}
