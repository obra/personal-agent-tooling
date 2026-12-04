package coscore

import (
	"strings"
	"testing"
)

func testTool() *Tool {
	return &Tool{
		Name:  "cos-test",
		About: "test tool",
		Resources: []*Resource{
			{
				Name:  "note",
				About: "notes",
				Verbs: []*Verb{
					{Name: "search", Class: MachineVerb, About: "search notes",
						Run: func(rc *RunContext, args []string) error {
							return rc.EmitEnvelope([]string{"hit"}, &Meta{Count: 1})
						}},
					{Name: "read", Class: ReadingVerb, About: "read a note",
						Run: func(rc *RunContext, args []string) error {
							return rc.EmitText("body of " + strings.Join(args, " "))
						}},
					{Name: "create", Class: MachineVerb, About: "create a note",
						Run: func(rc *RunContext, args []string) error {
							if rc.DryRun {
								return rc.EmitEnvelope(map[string]string{"dry_run": "true"}, nil)
							}
							if !rc.Yes {
								return &CLIError{Code: "approval_required", ExitCode: ExitError, Message: "refusing to write without --yes"}
							}
							return rc.EmitEnvelope(map[string]string{"account": rc.Account}, nil)
						}},
				},
			},
		},
	}
}

func runTool(t *testing.T, args ...string) (stdout, stderr string, exit int) {
	t.Helper()
	var out, errb strings.Builder
	exit = testTool().Run(&RunIO{Stdout: &out, Stderr: &errb}, args...)
	return out.String(), errb.String(), exit
}

func TestDispatchMachineVerbDefaultsToJSON(t *testing.T) {
	stdout, stderr, exit := runTool(t, "note", "search", "query")
	if exit != ExitOK {
		t.Fatalf("exit = %d (%s), want 0; stderr: %s", exit, stdout, stderr)
	}
	if !strings.HasPrefix(stdout, `{"ok":true`) {
		t.Errorf("machine verb must default to JSON envelope, got: %q", stdout)
	}
	if stderr != "" {
		t.Errorf("stderr must be empty on success, got %q", stderr)
	}
}

func TestDispatchReadingVerbDefaultsToText(t *testing.T) {
	stdout, _, exit := runTool(t, "note", "read", "foo")
	if exit != ExitOK {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if stdout != "body of foo\n" {
		t.Errorf("reading verb must default to text, got %q", stdout)
	}
}

func TestDispatchFormatOverridesVerbDefault(t *testing.T) {
	stdout, _, exit := runTool(t, "--format", "json", "note", "read", "foo")
	if exit != ExitOK {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if !strings.HasPrefix(stdout, `{"ok":true`) {
		t.Errorf("--format json on reading verb must emit envelope, got %q", stdout)
	}
	stdout, _, _ = runTool(t, "--format", "text", "note", "search")
	if strings.HasPrefix(stdout, "{") {
		t.Errorf("--format text on machine verb must not emit JSON, got %q", stdout)
	}
}

func TestDispatchJSONAliasForcesEnvelope(t *testing.T) {
	stdout, _, exit := runTool(t, "--json", "note", "read", "foo")
	if exit != ExitOK {
		t.Fatalf("exit = %d, want 0", exit)
	}
	if !strings.HasPrefix(stdout, `{"ok":true`) {
		t.Errorf("--json must force envelope, got %q", stdout)
	}
}

func TestDispatchBadFormatIsUsageError(t *testing.T) {
	_, stderr, exit := runTool(t, "--format", "yaml", "note", "read")
	if exit != ExitUsage {
		t.Errorf("exit = %d, want 2", exit)
	}
	if !strings.Contains(stderr, "--format json|text") {
		t.Errorf("stderr should explain valid formats, got %q", stderr)
	}
}

func TestDispatchUnknownResourceIsUsageError(t *testing.T) {
	_, stderr, exit := runTool(t, "nose", "verb")
	if exit != ExitUsage {
		t.Errorf("exit = %d, want 2", exit)
	}
	if !strings.Contains(stderr, "unknown resource") || !strings.Contains(stderr, "cos-test") {
		t.Errorf("usage error should name the tool and resource, got %q", stderr)
	}
}

func TestDispatchUnknownVerbIsUsageError(t *testing.T) {
	_, stderr, exit := runTool(t, "note", "explode")
	if exit != ExitUsage {
		t.Errorf("exit = %d, want 2", exit)
	}
	if !strings.Contains(stderr, `unknown verb "explode"`) || !strings.Contains(stderr, `"note"`) {
		t.Errorf("usage error should name resource and verb, got %q", stderr)
	}
}

func TestDispatchNoArgsIsUsageError(t *testing.T) {
	_, stderr, exit := runTool(t)
	if exit != ExitUsage {
		t.Errorf("exit = %d, want 2", exit)
	}
	if !strings.Contains(stderr, "Usage:") || !strings.Contains(stderr, "note search") {
		t.Errorf("usage text should list verbs, got %q", stderr)
	}
}

func TestDispatchHelpExitsZero(t *testing.T) {
	stdout, stderr, exit := runTool(t, "help")
	if exit != ExitOK {
		t.Errorf("exit = %d, want 0 (stderr %q)", exit, stderr)
	}
	if !strings.Contains(stdout, "note read") || strings.Contains(stderr, "Usage") {
		t.Errorf("help goes to stdout, got %q / %q", stdout, stderr)
	}
}

func TestDispatchParsesGlobalMutationFlags(t *testing.T) {
	stdout, _, exit := runTool(t, "note", "create")
	if exit != ExitError || !strings.Contains(stdout, `"approval_required"`) {
		t.Fatalf("create without --yes must fail with approval_required, got exit %d stdout %q", exit, stdout)
	}
	stdout, _, exit = runTool(t, "--yes", "--account", "a@x.com", "note", "create")
	if exit != ExitOK || !strings.Contains(stdout, `"account":"a@x.com"`) {
		t.Errorf("create with --yes --account: exit %d stdout %q", exit, stdout)
	}
	stdout, _, exit = runTool(t, "--dry-run", "note", "create")
	if exit != ExitOK || !strings.Contains(stdout, `"dry_run":"true"`) {
		t.Errorf("create --dry-run: exit %d stdout %q", exit, stdout)
	}
}

func TestDispatchCLIErrorHonorsExitCode(t *testing.T) {
	tool := &Tool{
		Name: "cos-test",
		Resources: []*Resource{{Name: "mail", Verbs: []*Verb{
			{Name: "list", Class: MachineVerb, Run: func(rc *RunContext, _ []string) error {
				return &CLIError{Code: "auth_required", ExitCode: ExitAuth, Message: "no credentials", Hint: "run auth login"}
			}},
		}}},
	}
	var out, errb strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &errb}, "mail", "list")
	if exit != ExitAuth {
		t.Fatalf("exit = %d, want 3", exit)
	}
	if !strings.HasPrefix(out.String(), `{"ok":false`) || !strings.Contains(out.String(), `"auth_required"`) {
		t.Errorf("json mode failure must be error envelope on stdout, got %q", out.String())
	}
	if errb.Len() != 0 {
		t.Errorf("json mode failure writes nothing to stderr, got %q", errb.String())
	}

	var out2, err2 strings.Builder
	exit = tool.Run(&RunIO{Stdout: &out2, Stderr: &err2}, "--format", "text", "mail", "list")
	if exit != ExitAuth {
		t.Fatalf("text mode exit = %d, want 3", exit)
	}
	if out2.Len() != 0 {
		t.Errorf("text mode failure writes nothing to stdout, got %q", out2.String())
	}
	if !strings.Contains(err2.String(), "no credentials") || !strings.Contains(err2.String(), "auth login") {
		t.Errorf("text mode failure prose on stderr must carry message and hint, got %q", err2.String())
	}
}

func TestDispatchTopLevelCommands(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test tool",
		Commands: []*Verb{
			{Name: "sync", Class: MachineVerb, About: "run the sync",
				Run: func(rc *RunContext, args []string) error {
					return rc.EmitEnvelope(map[string]string{"synced": "yes"}, nil)
				}},
		},
		Resources: []*Resource{{Name: "note", Verbs: []*Verb{
			{Name: "search", Class: MachineVerb, Run: func(rc *RunContext, _ []string) error { return nil }},
		}}},
	}
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "sync")
	if exit != ExitOK || !strings.Contains(out.String(), `"synced":"yes"`) {
		t.Errorf("top-level command must dispatch, exit %d out %q", exit, out.String())
	}
	// a top-level command must not shadow resources
	exit = tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "note", "search")
	if exit != ExitOK {
		t.Errorf("resources still dispatch after adding commands, exit %d", exit)
	}
	// usage lists top-level commands
	_, stderr, _ := runToolArgs(tool, "bogus")
	if !strings.Contains(stderr, "sync") {
		t.Errorf("usage must list top-level commands, got %q", stderr)
	}
}

func runToolArgs(tool *Tool, args ...string) (string, string, int) {
	var out, errb strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &errb}, args...)
	return out.String(), errb.String(), exit
}

func TestDispatchToolGlobalFlags(t *testing.T) {
	tool := &Tool{
		Name:        "cos-test",
		About:       "test",
		GlobalFlags: []FlagSpec{{Name: "--vault", TakesValue: true}},
		Resources: []*Resource{{Name: "note", Verbs: []*Verb{
			{Name: "read", Class: ReadingVerb, Run: func(rc *RunContext, args []string) error {
				return rc.EmitText("vault=" + rc.ToolFlag("--vault") + " args=" + strings.Join(args, ","))
			}},
		}}},
	}
	var out strings.Builder
	// tool-global flag may appear before the resource, after the verb, or inline
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"--vault", "/tmp/myvault", "note", "read", "Name")
	if exit != ExitOK {
		t.Fatalf("exit %d, want 0", exit)
	}
	if out.String() != "vault=/tmp/myvault args=Name\n" {
		t.Errorf("tool global flag must be captured and removed from verb args, got %q", out.String())
	}
	out.Reset()
	exit = tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"note", "read", "--vault=/tmp/other", "Name")
	if exit != ExitOK || out.String() != "vault=/tmp/other args=Name\n" {
		t.Errorf("inline form must work too, exit %d out %q", exit, out.String())
	}
}

func TestDispatchMutatingVerbsAreGatedInDispatcher(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Resources: []*Resource{{Name: "note", Verbs: []*Verb{
			{Name: "create", Class: MachineVerb, Mutating: true,
				Run: func(rc *RunContext, _ []string) error {
					return rc.EmitEnvelope(map[string]bool{"wrote": true}, nil)
				}},
		}}},
	}
	// no --yes and no --dry-run: refused before the verb runs
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "note", "create", "X.md")
	if exit != ExitError || !strings.Contains(out.String(), `"approval_required"`) {
		t.Fatalf("mutating verb without --yes/--dry-run must be gated, exit %d out %q", exit, out.String())
	}
	if strings.Contains(out.String(), `"wrote"`) {
		t.Error("the verb must not have run")
	}
	// --dry-run runs
	out.Reset()
	exit = tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "--dry-run", "note", "create", "X.md")
	if exit != ExitOK {
		t.Fatalf("--dry-run must run the verb, exit %d", exit)
	}
	// --yes runs
	out.Reset()
	exit = tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "--yes", "note", "create", "X.md")
	if exit != ExitOK || !strings.Contains(out.String(), `"wrote":true`) {
		t.Fatalf("--yes must run the verb, exit %d out %q", exit, out.String())
	}
}

func TestDispatchVerbValueFlagsAndUnknownFlagRejection(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Resources: []*Resource{{Name: "note", Verbs: []*Verb{
			{Name: "create", Class: MachineVerb,
				Flags: []FlagSpec{{Name: "--title", TakesValue: true}},
				Run: func(rc *RunContext, args []string) error {
					return rc.EmitEnvelope(map[string]any{
						"title":      rc.FlagOnce("--title"),
						"positional": strings.Join(args, ","),
					}, nil)
				}},
		}}},
	}
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}},
		"note", "create", "A.md", "--title", "Hello", "B.md")
	if exit != ExitOK {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(out.String(), `"title":"Hello"`) || !strings.Contains(out.String(), `"positional":"A.md,B.md"`) {
		t.Errorf("value flags and positionals must parse: %q", out.String())
	}
	// unknown flags are usage errors, never silently absorbed
	var out2, errb2 strings.Builder
	exit = tool.Run(&RunIO{Stdout: &out2, Stderr: &errb2},
		"note", "create", "--titel", "X", "A.md")
	if exit != ExitUsage {
		t.Fatalf("unknown --flag must be a usage error, exit %d", exit)
	}
	if !strings.Contains(errb2.String(), "--titel") {
		t.Errorf("usage error should name the unknown flag, got %q", errb2.String())
	}
}

func TestGateWordingIsPerTool(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		// a non-vault tool must not print vault vocabulary in the gate
		MutatingAbout: "modifies mail",
		Resources: []*Resource{{Name: "mail", Verbs: []*Verb{
			{Name: "send", Class: MachineVerb, Mutating: true, Run: func(*RunContext, []string) error { return nil }},
		}}},
	}
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "mail", "send")
	if exit != ExitError {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(out.String(), "modifies mail") || strings.Contains(out.String(), "vault") {
		t.Errorf("gate message must use the tool's own wording, got %q", out.String())
	}
}

func TestUsageRendersToolGlobalFlags(t *testing.T) {
	tool := &Tool{
		Name:        "cos-test",
		About:       "test",
		GlobalFlags: []FlagSpec{{Name: "--profile", TakesValue: true}},
		Resources: []*Resource{{Name: "mail", Verbs: []*Verb{
			{Name: "list", Class: MachineVerb, Run: func(*RunContext, []string) error { return nil }},
		}}},
	}
	_, stderr, _ := runToolArgs(tool, "bogus")
	if !strings.Contains(stderr, "--profile") {
		t.Errorf("usage must list tool global flags, got %q", stderr)
	}
}

func TestVerbArityEnforced(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Resources: []*Resource{{Name: "mail", Verbs: []*Verb{
			{Name: "read", Class: MachineVerb, MinArgs: 1, MaxArgs: 1, Run: func(*RunContext, []string) error { return nil }},
		}}},
	}
	var out, errb strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &errb}, "mail", "read")
	if exit != ExitUsage || !strings.Contains(errb.String(), "needs 1 argument") {
		t.Errorf("too few args must be a usage error on stderr, exit %d err %q", exit, errb.String())
	}
	out.Reset()
	errb.Reset()
	exit = tool.Run(&RunIO{Stdout: &out, Stderr: &errb}, "mail", "read", "a", "b")
	if exit != ExitUsage || !strings.Contains(errb.String(), "takes 1 argument") {
		t.Errorf("too many args must be a usage error, exit %d err %q", exit, errb.String())
	}
}

func TestTextModeNeverPrintsRawJSONArrays(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Resources: []*Resource{{Name: "note", Verbs: []*Verb{
			{Name: "search", Class: MachineVerb, Run: func(rc *RunContext, _ []string) error {
				// a TYPED slice, like []vault.Match — not []any
				type m struct {
					Path string `json:"path"`
					Line int    `json:"line"`
				}
				return rc.EmitEnvelope([]m{{Path: "a.md", Line: 3}}, &Meta{Count: 1})
			}},
		}}},
	}
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "--format", "text", "note", "search")
	if exit != ExitOK {
		t.Fatalf("exit %d", exit)
	}
	if strings.HasPrefix(strings.TrimSpace(out.String()), "[") || strings.HasPrefix(strings.TrimSpace(out.String()), "{") {
		t.Errorf("text mode must never print raw JSON, got %q", out.String())
	}
	if !strings.Contains(out.String(), "path=a.md") || !strings.Contains(out.String(), "line=3") {
		t.Errorf("typed slices must render as labeled lines, got %q", out.String())
	}
}
