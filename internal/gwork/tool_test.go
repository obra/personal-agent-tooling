package gwork

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// stubGog installs a script as the gog binary. It records its argv (one
// shell-quoted word per line) to the file in $GOG_ARGS_FILE and behaves per
// $STUB_GOG. This is a boundary double: the code under test is the façade's
// real exec and translation path; only gog's canned responses are scripted.
func stubGog(t *testing.T) (gogBin, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	gogBin = filepath.Join(dir, "gog")
	argsFile = filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$GOG_ARGS_FILE"
if [ -n "$GOG_STDIN_CAPTURE" ]; then
  for a in "$@"; do
    case "$prev" in --body-file|--note-file) if [ "$a" = "-" ]; then cat > "$GOG_STDIN_CAPTURE"; fi ;; esac
    prev="$a"
  done
fi
case "${STUB_GOG:-ok}" in
  search-ok) echo '[{"id":"m1","snippet":"first"},{"id":"m2","snippet":"second"}]'; exit 0 ;;
  empty)     exit 3 ;;
  plain)     echo "FROM: someone"; echo "SUBJECT: a message"; exit 0 ;;
  auth)      echo "no stored credentials" >&2; exit 4 ;;
  rate)      echo "rate limit exceeded" >&2; exit 7 ;;
  usage)     echo "bad flag" >&2; exit 2 ;;
  auth-list) echo '["robot@example.com"]'; exit 0 ;;
  auth-lookalike) echo '["notrobot@example.com"]'; exit 0 ;;
  *)         echo '{"stub":"ok"}'; exit 0 ;;
esac
`
	if err := os.WriteFile(gogBin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return gogBin, argsFile
}

const stubProfiles = `{
  "gog_bin": "%s",
  "default_profile": "ro",
  "profiles": {
    "ro":    {"account": "robot@example.com", "client": "main-client", "tier": "read-only"},
    "rw":    {"account": "robot@example.com", "tier": "read-write", "send_policy": "as-account"},
    "alias": {"account": "robot@example.com", "tier": "read-write", "send_policy": "fixed-alias", "send_from": "assistant@example.com"},
    "nosend":{"account": "robot@example.com", "tier": "read-write", "send_policy": "never-send"}
  }
}`

func runCLI(t *testing.T, mode string, args ...string) (stdout, stderr string, exit int, argsFile string) {
	t.Helper()
	gogBin, argsFile := stubGog(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("GOG_ARGS_FILE", argsFile)
	t.Setenv("STUB_GOG", mode)
	cfg := filepath.Join(coscore.ConfigDir(), "cos-gwork")
	if err := os.MkdirAll(cfg, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg, "config.json"),
		[]byte(strings.Replace(stubProfiles, "%s", gogBin, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb}, args...)
	return out.String(), errb.String(), exit, argsFile
}

func recordedArgs(t *testing.T, argsFile string) []string {
	t.Helper()
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("gog was never executed: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

func argJoin(args []string) string { return strings.Join(args, " ") }

func TestMailSearchWrapsGogJSONInEnvelope(t *testing.T) {
	stdout, stderr, exit, argsFile := runCLI(t, "search-ok", "mail", "search", "from:me")
	if exit != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q", exit, stderr)
	}
	var env struct {
		OK      bool `json:"ok"`
		Account any  `json:"account"`
		Data    []any
		Meta    struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("search must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || len(env.Data) != 2 || env.Meta.Count != 2 {
		t.Errorf("envelope wrong: %q", stdout)
	}
	args := recordedArgs(t, argsFile)
	for _, want := range []string{"--json", "--no-input", "--account", "robot@example.com", "--client", "main-client", "--readonly", "--gmail-no-send", "gmail", "search", "from:me"} {
		if !strings.Contains(argJoin(args), want) {
			t.Errorf("gog args must contain %q, got %v", want, args)
		}
	}
}

func TestMailSearchEmptyResultsIsOK(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "empty", "mail", "search", "nothing")
	if exit != 0 {
		t.Fatalf("empty results must be ok, exit %d", exit)
	}
	if !strings.Contains(stdout, `"data":[]`) {
		t.Errorf("empty results must emit [], got %q", stdout)
	}
}

func TestMailReadDefaultsToStableText(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "plain", "mail", "read", "m1")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, "FROM: someone") {
		t.Errorf("reading verb must pass through stable text, got %q", stdout)
	}
	args := recordedArgs(t, argsFile)
	if !strings.Contains(argJoin(args), "--plain") || !strings.Contains(argJoin(args), "get m1") {
		t.Errorf("read must exec gog gmail get with --plain in text mode, got %v", args)
	}
}

func TestReadOnlyTierRefusesMutationsBeforeExec(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "ok", "--yes", "mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "hello")
	if exit != 1 || !strings.Contains(stdout, `"policy_denied"`) {
		t.Fatalf("read-only tier must refuse sends with policy_denied, exit %d stdout %q", exit, stdout)
	}
	if _, err := os.Stat(argsFile); !os.IsNotExist(err) {
		t.Error("read-only tier must refuse before executing gog")
	}
}

func TestNeverSendPolicyRefuses(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "ok", "--profile", "nosend", "--yes", "mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "b")
	if exit != 1 || !strings.Contains(stdout, `"policy_denied"`) {
		t.Fatalf("never-send policy must refuse sends, exit %d stdout %q", exit, stdout)
	}
}

func TestSendMutatingVerbsAreGated(t *testing.T) {
	// rw profile: no --yes/--dry-run → dispatcher approval gate
	stdout, _, exit, _ := runCLI(t, "ok", "--profile", "rw", "mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "b")
	if exit != 1 || !strings.Contains(stdout, `"approval_required"`) {
		t.Fatalf("send without --yes must be gated, exit %d stdout %q", exit, stdout)
	}
}

func TestSendFixedAliasForcesFrom(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "ok", "--profile", "alias", "--yes",
		"mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "b")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := recordedArgs(t, argsFile)
	joined := argJoin(args)
	if !strings.Contains(joined, "--from assistant@example.com") {
		t.Errorf("fixed-alias policy must pass --from, got %v", args)
	}
	if !strings.Contains(joined, "--force") {
		t.Errorf("--yes must map to gog --force, got %v", args)
	}
}

func TestSendAsAccountPassesNoFrom(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "ok", "--profile", "rw", "--yes",
		"mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "b")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := recordedArgs(t, argsFile)
	if strings.Contains(argJoin(args), "--from") {
		t.Errorf("as-account policy must not pass --from, got %v", args)
	}
}

func TestDryRunPassesGogDryRun(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "ok", "--profile", "rw", "--dry-run",
		"mail", "send", "--to", "a@b.c", "--subject", "s", "--body", "b")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(argJoin(recordedArgs(t, argsFile)), "--dry-run") {
		t.Error("--dry-run must map to gog --dry-run")
	}
}

func TestSendStdinBecomesBodyFile(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "ok", "--profile", "rw", "--yes",
		"mail", "send", "--to", "a@b.c", "--subject", "s", "--stdin")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(argJoin(recordedArgs(t, argsFile)), "--body-file -") {
		t.Error("--stdin must map to gog --body-file -")
	}
}

func TestGogAuthExitRemapsToContractAuth(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "auth", "mail", "search", "x")
	if exit != coscore.ExitAuth {
		t.Fatalf("gog exit 4 (auth) must become contract exit 3, got %d", exit)
	}
	var env map[string]any
	json.Unmarshal([]byte(stdout), &env)
	errBody := env["error"].(map[string]any)
	if errBody["code"] != "auth_required" {
		t.Errorf("error code = %v, want auth_required", errBody["code"])
	}
}

func TestGogRateLimitRemapsToTransient(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "rate", "mail", "search", "x")
	if exit != coscore.ExitTransient {
		t.Fatalf("gog exit 7 must become contract exit 4, got %d", exit)
	}
	if !strings.Contains(stdout, `"retryable":true`) || strings.Contains(stdout, `"idempotent_safe_to_retry":true`) {
		t.Errorf("rate limit must be retryable but not idempotent-safe (sends), got %q", stdout)
	}
}

func TestCalendarEventsAndAgenda(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "search-ok", "cal", "events", "--days", "3")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || env["ok"] != true {
		t.Fatalf("cal events must be an envelope: %v (%q)", err, stdout)
	}
	args := recordedArgs(t, argsFile)
	if !strings.Contains(argJoin(args), "calendar events") || !strings.Contains(argJoin(args), "--days 3") {
		t.Errorf("cal events must exec gog calendar events --days 3, got %v", args)
	}
	// agenda is the reading form of the same window
	stdout, _, exit, agendaArgs := runCLI(t, "plain", "cal", "agenda", "--today")
	if exit != 0 || !strings.Contains(stdout, "FROM: someone") {
		t.Fatalf("agenda must render stable text, exit %d stdout %q", exit, stdout)
	}
	if !strings.Contains(argJoin(recordedArgs(t, agendaArgs)), "--today") {
		t.Error("agenda --today must pass through")
	}
}

func TestAuthStatusReportsAccountPresence(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "auth-list", "auth", "status")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, `"account":"robot@example.com"`) || !strings.Contains(stdout, `"authorized":true`) {
		t.Errorf("auth status must report the profile account authorized, got %q", stdout)
	}
}

func TestAuthStatusRejectsLookalikeAccounts(t *testing.T) {
	// gog stores "notrobot@example.com"; the profile acts as
	// "robot@example.com". Substring matching would report authorized
	// (the short address appears inside the stored one); the probe must
	// require an exact token match.
	gogBin, _ := stubGog(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("STUB_GOG", "auth-lookalike")
	cfg := filepath.Join(coscore.ConfigDir(), "cos-gwork")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "config.json"), []byte(strings.Replace(stubProfiles, "%s", gogBin, 1)), 0o644)
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "auth", "status")
	if exit != coscore.ExitAuth {
		t.Fatalf("lookalike account must NOT be authorized, exit %d out %q", exit, out.String())
	}
	if !strings.Contains(out.String(), "auth_required") {
		t.Errorf("expected auth_required, got %q", out.String())
	}
}

func TestStdinFlowsToGog(t *testing.T) {
	// The stub copies stdin to $GOG_STDIN_CAPTURE when it sees --body-file -
	gogBin, argsFile := stubGog(t)
	capture := filepath.Join(filepath.Dir(gogBin), "stdin.txt")
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("GOG_ARGS_FILE", argsFile)
	t.Setenv("GOG_STDIN_CAPTURE", capture)
	t.Setenv("STUB_GOG", "ok")
	cfg := filepath.Join(coscore.ConfigDir(), "cos-gwork")
	os.MkdirAll(cfg, 0o755)
	os.WriteFile(filepath.Join(cfg, "config.json"), []byte(strings.Replace(stubProfiles, "%s", gogBin, 1)), 0o644)
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}, Stdin: strings.NewReader("typed body")},
		"--profile", "rw", "--yes", "mail", "send", "--to", "a@b.c", "--subject", "s", "--stdin")
	if exit != 0 {
		t.Fatalf("exit %d (%s)", exit, out.String())
	}
	got, err := os.ReadFile(capture)
	if err != nil || strings.TrimSpace(string(got)) != "typed body" {
		t.Errorf("gog must receive the piped body on stdin, got %q (%v)", got, err)
	}
}

func TestAuthStatusFailsWhenAccountAbsent(t *testing.T) {
	// stub default mode prints {"stub":"ok"}: account not in it
	stdout, _, exit, _ := runCLI(t, "ok", "auth", "status")
	if exit != coscore.ExitAuth {
		t.Fatalf("missing account must exit 3, got %d", exit)
	}
	if !strings.Contains(stdout, `"auth_required"`) {
		t.Errorf("missing account must be auth_required, got %q", stdout)
	}
}

func TestAuthLoginNeverHangs(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "ok", "auth", "login")
	if exit != coscore.ExitAuth {
		t.Fatalf("auth login must fail fast in non-TTY, got %d", exit)
	}
	if !strings.Contains(stdout, "gog auth add") {
		t.Errorf("auth login must print the exact interactive command, got %q", stdout)
	}
}

func TestProfileGlobalFlagSelectsProfile(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "search-ok", "--profile", "rw", "mail", "search", "x")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := recordedArgs(t, argsFile)
	// rw profile has no client configured
	if strings.Contains(argJoin(args), "--client") {
		t.Errorf("rw profile passes no --client, got %v", args)
	}
	if strings.Contains(argJoin(args), "--readonly") {
		t.Errorf("rw profile must not pass --readonly, got %v", args)
	}
}
