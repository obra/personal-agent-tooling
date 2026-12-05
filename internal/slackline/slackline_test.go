package slackline

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// stubSlackline installs a script as the slackline binary. It records its
// argv (one word per line) to $SLACKLINE_ARGS_FILE and behaves per
// $STUB_SLACKLINE, mimicking the real binary's output shapes: JSON where
// slackline prints JSON (its encoder writes compact one-line JSON), the
// labeled-text auth status block, the download summary on stderr, and its
// exit codes (1 SlackAPI, 2 Auth, 3 Config, 4 Usage, 5 Timeout). This is a
// boundary double: the code under test is the façade's real exec and remap
// path; only slackline's canned responses are scripted.
func stubSlackline(t *testing.T) (bin, argsFile string) {
	t.Helper()
	dir := t.TempDir()
	bin = filepath.Join(dir, "slackline")
	argsFile = filepath.Join(dir, "args")
	script := `#!/bin/sh
printf '%s\n' "$@" > "$SLACKLINE_ARGS_FILE"
case "${STUB_SLACKLINE:-ok}" in
  channels)        echo '[{"id":"C1","name":"ops","topic":"","purpose":"ops work"},{"id":"C2","name":"general","topic":"","purpose":""}]' ;;
  channels-text)  printf 'C1 #ops\nC2 #general\n' ;;
  users)           echo '[{"id":"U1","handle":"jesse","display_name":"Jesse","real_name":"Jesse Vincent"},{"id":"U2","handle":"bot","display_name":"","real_name":"Slackline Bot"}]' ;;
  read-text)       printf '1719900000.000100 U1|jesse hello there\n' ;;
  read-json)       echo '[{"ts":"1719900000.000100","user":"U1","user_name":"jesse","text":"hello there"}]' ;;
  send-json)       echo '{"ok":true,"channel":"C1","ts":"1719900000.000200"}' ;;
  send-text)       printf 'C1 1719900000.000200\n' ;;
  react-json)      echo '{"ok":true,"channel":"C1","ts":"1719900000.000100","emoji":"eyes","action":"added"}' ;;
  permalink)       printf 'https://prime-radiant.slack.com/archives/C1/p1719900000000100\n' ;;
  download)        echo '{"ok":true,"file":"F123","name":"report.pdf","mimetype":"application/pdf","size":42,"path":"'"$PWD"'/report.pdf"}' >&2 ;;
  download-bytes)  printf 'PDFDATA\n'; echo 'downloaded F123 - 42' >&2 ;;
  auth-ok)         printf 'Bot:       slackline-bot\nWorkspace: prime-radiant\nBot Token: xoxb-12345...6789 (valid)\nApp Token: (none)\nConfig:    /home/jesse/.config/slackline/config.json\n' ;;
  auth)            echo 'slack api: invalid_auth' >&2; exit 2 ;;
  config)          echo 'config: no bot token configured' >&2; exit 3 ;;
  timeout)         echo 'timeout: slack api did not respond' >&2; exit 5 ;;
  usage)           echo 'usage: invalid --since: not ISO 8601' >&2; exit 4 ;;
  *)               echo 'stub ok' ;;
esac
`
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return bin, argsFile
}

const stubConfig = `{
  "slackline_bin": "%s",
  "default_profile": "work",
  "profiles": {
    "work":   {"config": ""},
    "adasen": {"config": "/home/jesse/.config/slackline/config.adasen.json"}
  }
}`

// runCLI runs the façade against the stub binary with the standard stub
// config. It returns the kit's stdout, stderr, exit code, and the file the
// stub recorded its argv into.
func runCLI(t *testing.T, mode string, args ...string) (stdout, stderr string, exit int, argsFile string) {
	t.Helper()
	return runCLIWithStdin(t, mode, "", args...)
}

func runCLIWithStdin(t *testing.T, mode, stdin string, args ...string) (stdout, stderr string, exit int, argsFile string) {
	t.Helper()
	bin, argsFile := stubSlackline(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("SLACKLINE_ARGS_FILE", argsFile)
	t.Setenv("STUB_SLACKLINE", mode)
	if err := os.MkdirAll(coscore.ConfigDir()+"/cos-slackline", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(coscore.ConfigDir(), "cos-slackline", "config.json"),
		[]byte(strings.Replace(stubConfig, "%s", bin, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	var out, errb strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb, Stdin: strings.NewReader(stdin)}, args...)
	return out.String(), errb.String(), exit, argsFile
}

func recordedArgs(t *testing.T, argsFile string) []string {
	t.Helper()
	raw, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("slackline was never executed: %v", err)
	}
	return strings.Split(strings.TrimSpace(string(raw)), "\n")
}

// slacklineWasNotRun proves the gate: the stub never ran, so no args file.
func slacklineWasNotRun(t *testing.T, argsFile string) {
	t.Helper()
	if _, err := os.Stat(argsFile); err == nil {
		t.Error("slackline was executed when it must not be")
	}
}

func TestChannelListWrapsJSONInEnvelope(t *testing.T) {
	stdout, stderr, exit, argsFile := runCLI(t, "channels", "channel", "list")
	if exit != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q", exit, stderr)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("channel list must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || env.Meta.Count != 2 || env.Data[0]["name"] != "ops" {
		t.Errorf("envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if args != "channels --format json" {
		t.Errorf("slackline args = %q", args)
	}
}

func TestChannelListTextPassesThrough(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "channels-text", "--format", "text", "channel", "list")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, "#ops") {
		t.Errorf("text mode passes slackline's text through, got %q", stdout)
	}
	if args := strings.Join(recordedArgs(t, argsFile), " "); args != "channels --format text" {
		t.Errorf("slackline args = %q", args)
	}
}

func TestUserListPassesMatch(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "users", "user", "list", "--match", "vincent")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "--match vincent") || !strings.Contains(args, "users --format json") {
		t.Errorf("slackline args = %q", args)
	}
	if !strings.Contains(stdout, "jesse") {
		t.Errorf("users envelope = %q", stdout)
	}
}

func TestMsgReadTextPassesThrough(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "read-text", "msg", "read", "--channel", "#ops", "--limit", "5")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, "hello there") {
		t.Errorf("reading verb must pass slackline's text through, got %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if args != "read --channel #ops --limit 5" {
		t.Errorf("text mode adds no --format (slackline defaults to text): %q", args)
	}
}

func TestMsgReadJSONEnvelopesMessages(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "read-json", "--format", "json", "msg", "read", "--channel", "#ops", "--limit", "5")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("json read must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || env.Meta.Count != 1 || env.Data[0]["text"] != "hello there" {
		t.Errorf("envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "read --channel #ops --limit 5 --format json") {
		t.Errorf("slackline args = %q", args)
	}
}

func TestMsgSendIsGatedAndDryRunMakesNoCall(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "send-json", "msg", "send", "--channel", "#ops", "--text", "hi")
	if exit == 0 {
		t.Fatal("send without --yes or --dry-run must be refused")
	}
	slacklineWasNotRun(t, argsFile)

	stdout, _, exit, _ := runCLI(t, "send-json", "msg", "send", "--channel", "#ops", "--text", "hi", "--dry-run")
	if exit != 0 {
		t.Fatalf("dry-run exit %d", exit)
	}
	if !strings.Contains(stdout, "slackline send") {
		t.Errorf("dry-run should print the slackline command, got %q", stdout)
	}
}

func TestMsgSendWithYesRunsAndWraps(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "send-json", "msg", "send", "--channel", "#ops", "--text", "hi", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK || env.Data["ts"] == "" {
		t.Errorf("send envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "send --channel #ops --format json") {
		t.Errorf("slackline args = %q", args)
	}
	if !strings.Contains(args, "--message hi") {
		t.Errorf("--text must map to slackline's --message: %q", args)
	}
}

func TestMsgSendTextModePassesSummaryThrough(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "send-text", "--format", "text", "msg", "send", "--channel", "#ops", "--text", "hi", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, "C1 1719900000.000200") {
		t.Errorf("text send passes slackline's summary through, got %q", stdout)
	}
	if args := strings.Join(recordedArgs(t, argsFile), " "); !strings.Contains(args, "--format text") {
		t.Errorf("slackline args = %q", args)
	}
}

func TestMsgSendReadsStdin(t *testing.T) {
	_, _, exit, argsFile := runCLIWithStdin(t, "send-json", "from stdin\n", "msg", "send", "--channel", "#ops", "--stdin", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "--message from stdin") {
		t.Errorf("--stdin must map to --message with the piped body: %q", args)
	}
}

func TestMsgReactGatedThenRuns(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "react-json", "msg", "react", "add", "--channel", "#ops",
		"--ts", "1719900000.000100", "--emoji", "eyes")
	if exit == 0 {
		t.Fatal("react without --yes or --dry-run must be refused")
	}
	slacklineWasNotRun(t, argsFile)

	stdout, _, exit, _ := runCLI(t, "react-json", "msg", "react", "add", "--channel", "#ops",
		"--ts", "1719900000.000100", "--emoji", "eyes", "--dry-run")
	if exit != 0 {
		t.Fatalf("dry-run exit %d", exit)
	}
	if !strings.Contains(stdout, "slackline react add") {
		t.Errorf("dry-run should print the slackline command, got %q", stdout)
	}

	stdout, _, exit, argsFile = runCLI(t, "react-json", "msg", "react", "add", "--channel", "#ops",
		"--ts", "1719900000.000100", "--emoji", "eyes", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK || env.Data["action"] != "added" {
		t.Errorf("react envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "react add --channel #ops --ts 1719900000.000100 --emoji eyes --format json") {
		t.Errorf("slackline args = %q", args)
	}
}

func TestMsgPermalinkEnvelopesURL(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "permalink", "msg", "permalink", "--channel", "#ops", "--ts", "1719900000.000100")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data string
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK ||
		env.Data != "https://prime-radiant.slack.com/archives/C1/p1719900000000100" {
		t.Errorf("permalink envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if args != "permalink --channel #ops --ts 1719900000.000100" {
		t.Errorf("slackline args = %q", args)
	}
}

func TestFileDownloadEnvelopesSummary(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "download", "file", "download", "--file", "F123", "--out", "report.pdf")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK ||
		env.Data["file"] != "F123" || env.Data["size"] != float64(42) {
		t.Errorf("download summary envelope = %q", stdout)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "download --file F123 --out report.pdf --format json") {
		t.Errorf("slackline args = %q", args)
	}
}

func TestFileDownloadToStdoutPassesBytesThrough(t *testing.T) {
	stdout, stderr, exit, _ := runCLI(t, "download-bytes", "file", "download", "--file", "F123", "--out", "-")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if stdout != "PDFDATA\n" {
		t.Errorf("--out - must stream the file bytes raw, got %q", stdout)
	}
	if !strings.Contains(stderr, "downloaded") {
		t.Errorf("slackline's summary goes to stderr: %q", stderr)
	}
}

func TestProfileMapsToSlacklineConfig(t *testing.T) {
	_, _, exit, argsFile := runCLI(t, "channels", "--profile", "adasen", "channel", "list")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if !strings.Contains(args, "--config /home/jesse/.config/slackline/config.adasen.json") {
		t.Errorf("profile adasen must select its slackline config: %q", args)
	}
}

func TestUnknownProfileIsRejected(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "channels", "--profile", "nope", "channel", "list")
	if exit == 0 {
		t.Fatal("unknown profile must be an error")
	}
	slacklineWasNotRun(t, argsFile)
	// machine verbs report errors as the JSON error envelope on stdout
	if !strings.Contains(stdout, "config_missing") || !strings.Contains(stdout, "nope") {
		t.Errorf("error envelope should carry the code and profile name: %q", stdout)
	}
}

func TestExitRemaps(t *testing.T) {
	// slackline Auth (2) surfaces on API verbs: the kit maps it to auth (3).
	_, _, exit, _ := runCLI(t, "auth", "msg", "read", "--channel", "#ops")
	if exit != coscore.ExitAuth {
		t.Errorf("auth failure exit = %d, want %d", exit, coscore.ExitAuth)
	}
	// slackline Config (3) is a setup failure: kit error (1).
	_, _, exit, _ = runCLI(t, "config", "channel", "list")
	if exit != coscore.ExitError {
		t.Errorf("config failure exit = %d, want %d", exit, coscore.ExitError)
	}
	// slackline Usage (4): kit usage (2).
	_, _, exit, _ = runCLI(t, "usage", "msg", "read", "--channel", "#ops", "--since", "not-a-date")
	if exit != coscore.ExitUsage {
		t.Errorf("usage failure exit = %d, want %d", exit, coscore.ExitUsage)
	}
	// slackline Timeout (5): kit transient (4).
	_, _, exit, _ = runCLI(t, "timeout", "channel", "list")
	if exit != coscore.ExitTransient {
		t.Errorf("timeout exit = %d, want %d", exit, coscore.ExitTransient)
	}
}

func TestAuthStatusEnvelopesParsedFields(t *testing.T) {
	stdout, _, exit, _ := runCLI(t, "auth-ok", "auth", "status")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK {
		t.Fatalf("auth status envelope = %q (%v)", stdout, err)
	}
	for k, want := range map[string]string{
		"bot":       "slackline-bot",
		"workspace": "prime-radiant",
		"bot_token": "xoxb-12345...6789 (valid)",
		"config":    "/home/jesse/.config/slackline/config.json",
	} {
		if got, _ := env.Data[k].(string); got != want {
			t.Errorf("auth status %q = %q, want %q (envelope %q)", k, got, want, stdout)
		}
	}
}

func TestAuthLoginRunsSlacklineInit(t *testing.T) {
	stdout, _, exit, argsFile := runCLI(t, "ok", "auth", "login")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	args := strings.Join(recordedArgs(t, argsFile), " ")
	if args != "init" {
		t.Errorf("auth login wraps slackline's interactive init, args = %q", args)
	}
	if !strings.Contains(stdout, "stub ok") {
		t.Errorf("init's interactive output passes through, got %q", stdout)
	}
}

func TestMissingBinaryReportsSetupError(t *testing.T) {
	bin, argsFile := stubSlackline(t)
	_ = bin
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("SLACKLINE_ARGS_FILE", argsFile)
	t.Setenv("STUB_SLACKLINE", "channels")
	if err := os.MkdirAll(coscore.ConfigDir()+"/cos-slackline", 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := strings.Replace(stubConfig, "%s", "/nonexistent/slackline", 1)
	if err := os.WriteFile(filepath.Join(coscore.ConfigDir(), "cos-slackline", "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.NewFile(0, os.DevNull)}, "channel", "list")
	if exit != coscore.ExitError {
		t.Fatalf("exit %d, want %d", exit, coscore.ExitError)
	}
	if !strings.Contains(out.String(), "slackline_missing") {
		t.Errorf("machine channel should carry the slackline_missing code: %q", out.String())
	}
}

func TestDoctorChecksBinaryConfigAuth(t *testing.T) {
	bin, argsFile := stubSlackline(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("SLACKLINE_ARGS_FILE", argsFile)
	t.Setenv("STUB_SLACKLINE", "auth-ok")
	dir := coscore.ConfigDir() + "/cos-slackline"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(strings.Replace(stubConfig, "%s", bin, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "LOCAL.md"), []byte("# local\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: os.NewFile(0, os.DevNull)}, "doctor")
	if exit != 0 {
		t.Fatalf("doctor exit %d: %s", exit, out.String())
	}
	for _, want := range []string{"slackline", "profiles", "local_doc", "auth"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor should name the %s check: %q", want, out.String())
		}
	}
}
