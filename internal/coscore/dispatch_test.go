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
