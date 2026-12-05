package vault

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runCLI runs the cos-obsidian-vault tool in-process against a fixture vault and a
// scratch config dir, returning stdout, stderr, and the exit code.
func runCLI(t *testing.T, root string, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", root)
	var out, errb strings.Builder
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb}, args...)
	return out.String(), errb.String(), exit
}

func TestCLISearchDefaultsToJSONEnvelope(t *testing.T) {
	stdout, stderr, exit := runCLI(t, fixtureVault(t), "note", "search", "Widget")
	if exit != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q", exit, stderr)
	}
	var env struct {
		OK   bool                `json:"ok"`
		Data []Match             `json:"data"`
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("search output must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || env.Meta.Count != 5 || len(env.Data) != 5 {
		t.Errorf("want ok envelope with 5 matches, got %q", stdout)
	}
	if env.Data[0].Path != "Concepts/Widget.md" {
		t.Errorf("first match path = %q", env.Data[0].Path)
	}
}

func TestCLIReadDefaultsToText(t *testing.T) {
	stdout, _, exit := runCLI(t, fixtureVault(t), "note", "read", "Widget")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	for _, want := range []string{"path: Concepts/Widget.md", "title: Widget", "A widget concept."} {
		if !strings.Contains(stdout, want) {
			t.Errorf("read output missing %q:\n%s", want, stdout)
		}
	}
}

func TestCLIReadJSONOverride(t *testing.T) {
	stdout, _, exit := runCLI(t, fixtureVault(t), "--format", "json", "note", "read", "Widget")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("must be envelope: %v", err)
	}
	if env["ok"] != true {
		t.Error("ok envelope")
	}
	data := env["data"].(map[string]any)
	if data["path"] != "Concepts/Widget.md" {
		t.Errorf("data.path = %v", data["path"])
	}
	fm := data["front_matter"].(map[string]any)
	if fm["title"] != "Widget" {
		t.Errorf("front_matter.title = %v", fm["title"])
	}
}

func TestCLIReadMissingNoteFailsWithHint(t *testing.T) {
	_, stderr, exit := runCLI(t, fixtureVault(t), "note", "read", "No Such Note")
	if exit != 1 {
		t.Fatalf("missing note must exit 1, got %d", exit)
	}
	if !strings.Contains(stderr, "not_found") || !strings.Contains(stderr, "note search") {
		t.Errorf("error should carry a search hint, got %q", stderr)
	}
}

func TestCLICreateRequiresYesAndDryRunShowsPlan(t *testing.T) {
	root := fixtureVault(t)
	// without --yes: refused, nothing written
	_, _, exit := runCLI(t, root, "note", "create", "Concepts/X.md", "--title", "X", "--body", "hi")
	if exit != 1 {
		t.Fatalf("create without --yes must exit 1, got %d", exit)
	}
	if _, err := os.Stat(root + "/Concepts/X.md"); err == nil {
		t.Error("create without --yes must not write")
	}
	// dry run: shows the file it would write, writes nothing
	stdout, _, exit := runCLI(t, root, "--dry-run", "note", "create", "Concepts/X.md", "--title", "X", "--body", "hi")
	if exit != 0 {
		t.Fatalf("dry-run exit %d", exit)
	}
	if !strings.Contains(stdout, `"dry_run":true`) || !strings.Contains(stdout, "Concepts/X.md") {
		t.Errorf("dry-run envelope should name the file: %q", stdout)
	}
	if _, err := os.Stat(root + "/Concepts/X.md"); err == nil {
		t.Error("dry-run must not write")
	}
	// with --yes: writes
	_, _, exit = runCLI(t, root, "--yes", "note", "create", "Concepts/X.md", "--title", "X", "--body", "hi")
	if exit != 0 {
		t.Fatalf("create --yes exit %d", exit)
	}
	raw, _ := os.ReadFile(root + "/Concepts/X.md")
	if !strings.HasPrefix(string(raw), "---\ntitle: X\n") {
		t.Errorf("created file wrong:\n%s", raw)
	}
}

func TestCLICreateTagsAndRelated(t *testing.T) {
	root := fixtureVault(t)
	_, _, exit := runCLI(t, root, "--yes", "note", "create", "Concepts/Linked.md",
		"--title", "Linked", "--tags", "a,b", "--related", "[[Concepts/Widget]]", "--related", "[[Ideas/Active Idea One]]",
		"--body", "links")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	raw, _ := os.ReadFile(root + "/Concepts/Linked.md")
	for _, want := range []string{"tags: [a, b]", `related: ["[[Concepts/Widget]]", "[[Ideas/Active Idea One]]"]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("created front matter missing %q:\n%s", want, raw)
		}
	}
}

func TestCLIUpdateSetsAndAppends(t *testing.T) {
	root := fixtureVault(t)
	_, _, exit := runCLI(t, root, "--yes", "note", "update", "Jane Doe",
		"--set", "status=active", "--set-list", "tags=person,urgent",
		"--under", "## Mentions", "--line", "- 2026-12-04 - pinged")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	raw, _ := os.ReadFile(root + "/People/Jane Doe.md")
	for _, want := range []string{"status: active", "tags: [person, urgent]"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("update missing %q:\n%s", want, raw)
		}
	}
	if !strings.Contains(string(raw), "- 2026-12-04 - pinged") {
		t.Errorf("append missing:\n%s", raw)
	}
}

func TestCLIDailyAppendDefaultsToToday(t *testing.T) {
	root := fixtureVault(t)
	stdout, _, exit := runCLI(t, root, "--yes", "daily", "append", "Standup with the team")
	if exit != 0 {
		t.Fatalf("exit %d (%s)", exit, stdout)
	}
	// find the file the envelope names
	var env struct {
		Data struct {
			RelPath string `json:"rel_path"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("daily append must return an envelope: %v (%q)", err, stdout)
	}
	if !strings.Contains(env.Data.RelPath, "Daily Notes/") || !strings.HasSuffix(env.Data.RelPath, ".md") {
		t.Errorf("envelope must name the daily note, got %q", env.Data.RelPath)
	}
	raw, _ := os.ReadFile(filepath.Join(root, filepath.FromSlash(env.Data.RelPath)))
	if !strings.Contains(string(raw), "- Standup with the team") {
		t.Errorf("daily note must contain the line:\n%s", raw)
	}
	if !strings.Contains(string(raw), "## Meetings") {
		t.Errorf("daily note must have the Meetings heading:\n%s", raw)
	}
}

func TestCLISyncCommand(t *testing.T) {
	root := fixtureVault(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", root)
	v := &Vault{Root: root}
	fakeOb(t, v)
	// point the tool at the fake ob through config
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"config", "set", "ob_bin", v.ObBin)
	if exit != 0 {
		t.Fatalf("config set ob_bin: %d", exit)
	}
	out.Reset()
	exit = NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "sync")
	if exit != 0 {
		t.Fatalf("sync exit %d (%s)", exit, out.String())
	}
	if !strings.Contains(out.String(), `"synced":true`) || !strings.Contains(out.String(), "Fully synced") {
		t.Errorf("sync envelope wrong: %q", out.String())
	}
}

func TestCLISyncLockedExitsOneWithHint(t *testing.T) {
	root := fixtureVault(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", root)
	t.Setenv("FAKE_OB_MODE", "locked")
	v := &Vault{Root: root}
	fakeOb(t, v)
	var out strings.Builder
	if exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "config", "set", "ob_bin", v.ObBin); exit != 0 {
		t.Fatalf("config set: %d", exit)
	}
	out.Reset()
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "sync")
	if exit != 1 {
		t.Fatalf("locked sync must exit 1 (permanent), got %d", exit)
	}
	if !strings.Contains(out.String(), `"sync_locked"`) || !strings.Contains(out.String(), "writable session") {
		t.Errorf("locked sync envelope must carry code and hint, got %q", out.String())
	}
}

func TestCLIDoctorReportsHealth(t *testing.T) {
	root := fixtureVault(t)
	stdout, _, exit := runCLI(t, root, "doctor")
	if exit != 0 {
		t.Fatalf("doctor on a healthy fixture must exit 0, got %d", exit)
	}
	for _, want := range []string{"ok: vault_path", "ok: vault_dir"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("doctor must report %q, got:\n%s", want, stdout)
		}
	}
}

func TestCLIDoctorWithoutVaultPathFails(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", "")
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "doctor")
	if exit != 1 {
		t.Fatalf("doctor without a vault must exit 1, got %d", exit)
	}
	if !strings.Contains(out.String(), "vault_path") {
		t.Errorf("doctor must name the missing config key, got:\n%s", out.String())
	}
}

func TestCLIVaultPathResolutionOrder(t *testing.T) {
	root := fixtureVault(t)
	root2 := fixtureVault(t)
	// flag beats env
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", root2)
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"--vault", root, "note", "read", "Widget")
	if exit != 0 || !strings.Contains(out.String(), "path: Concepts/Widget.md") {
		t.Errorf("--vault flag must win over env, exit %d out %q", exit, out.String())
	}
	out.Reset()
	// config wins when flag and env are absent
	t.Setenv("COS_VAULT_PATH", "")
	cfgTool := NewTool()
	if exit := cfgTool.Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "config", "set", "vault_path", root2); exit != 0 {
		t.Fatalf("config set: %d", exit)
	}
	out.Reset()
	exit = cfgTool.Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "note", "read", "Widget")
	if exit != 0 {
		t.Errorf("config vault_path must resolve the vault, exit %d", exit)
	}
}

func TestCLISearchEmptyResultsIsEmptyArray(t *testing.T) {
	stdout, _, exit := runCLI(t, fixtureVault(t), "note", "search", "zzz-no-such-term")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(stdout, `"data":[]`) {
		t.Errorf("zero-match search must emit an empty array, not null, got %q", stdout)
	}
}

func TestCLIDoctorHonorsVaultFlag(t *testing.T) {
	root := fixtureVault(t)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	t.Setenv("COS_VAULT_PATH", "")
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "--vault", root, "doctor")
	if exit != 0 {
		t.Fatalf("doctor with --vault must pass without config, exit %d:\n%s", exit, out.String())
	}
	if !strings.Contains(out.String(), "ok: vault_path") {
		t.Errorf("doctor must honor --vault, got:\n%s", out.String())
	}
}
