package search

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Integration tests hit the REAL configured SearXNG instance. Opt-in via
// COS_SEARCH_INTEGRATION=1 plus a configured instance; otherwise they skip.

func integrationReady(t *testing.T) bool {
	t.Helper()
	if os.Getenv("COS_SEARCH_INTEGRATION") != "1" {
		t.Skip("integration tests need COS_SEARCH_INTEGRATION=1 (they hit the real search instance)")
	}
	loadConfigOrSkip(t)
	return true
}

func loadConfigOrSkip(t *testing.T) *coscore.Config {
	t.Helper()
	cfg, err := coscore.LoadConfig("cos-search")
	if err != nil {
		t.Skip("no cos-search config layer")
	}
	if cfg.GetString("instance") == "" {
		t.Skip("no search instance configured")
	}
	return cfg
}

func TestIntegrationSearchReturnsRealResults(t *testing.T) {
	if !integrationReady(t) {
		t.Fatal("unreachable")
	}
	rc := &coscore.RunContext{Config: loadConfigOrSkip(t), Stdout: os.Stdout, Stderr: os.Stderr, Args: []string{"obsidian notes"}}
	if err := runSearch(rc, nil); err != nil {
		t.Fatalf("live search: %v", err)
	}
}

func TestIntegrationDoctorIsHealthy(t *testing.T) {
	if !integrationReady(t) {
		t.Fatal("unreachable")
	}
	rc := &coscore.RunContext{Config: loadConfigOrSkip(t)}
	checks, err := runDoctor(rc)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range checks {
		if strings.Contains(c.Status, "fail") {
			t.Errorf("doctor check %s failed: %s", c.Name, c.Detail)
		}
	}
	raw, _ := json.Marshal(checks)
	t.Logf("doctor: %s", raw)
}
