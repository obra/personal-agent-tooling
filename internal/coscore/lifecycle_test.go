package coscore

import (
	"encoding/json"
	"strings"
	"testing"
)

func cfgTool() *Tool {
	return &Tool{
		Name:  "cos-test",
		About: "test tool",
		Resources: []*Resource{
			{Name: "note", About: "notes", Verbs: []*Verb{
				{Name: "search", Class: MachineVerb, About: "search notes",
					Run: func(rc *RunContext, args []string) error {
						return rc.EmitEnvelope([]string{"hit"}, &Meta{Count: 1})
					}},
			}},
		},
	}
}

// runSeq runs a sequence of invocations against one shared config dir,
// returning the stdout of the last one.
func runSeq(t *testing.T, seq [][]string) (string, int) {
	t.Helper()
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	tool := cfgTool()
	var out strings.Builder
	exit := ExitOK
	for _, args := range seq {
		out.Reset()
		exit = tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, args...)
	}
	return out.String(), exit
}

func TestConfigShowGetSetLifecycle(t *testing.T) {
	// show on an empty config is an ok envelope
	stdout, exit := runSeq(t, [][]string{{"config", "show"}})
	if exit != ExitOK {
		t.Fatalf("config show on empty config must exit 0, got %d (%s)", exit, stdout)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("config show must be an envelope: %v (%q)", err, stdout)
	}

	// set then get round-trips through the shared config file
	stdout, exit = runSeq(t, [][]string{
		{"config", "set", "vault_path", "/tmp/v"},
		{"config", "get", "vault_path"},
	})
	if exit != ExitOK {
		t.Fatalf("config get exit %d (%s)", exit, stdout)
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("config get must be an envelope: %v (%q)", err, stdout)
	}
	if env["data"] != "/tmp/v" {
		t.Errorf("config get data = %v, want /tmp/v", env["data"])
	}

	// get of a missing key fails with the contract code
	stdout, exit = runSeq(t, [][]string{{"config", "get", "missing_key"}})
	if exit != ExitError || !strings.Contains(stdout, `"config_key_missing"`) {
		t.Errorf("config get missing key must fail with config_key_missing, exit %d stdout %q", exit, stdout)
	}

	// JSON-typed values survive a round trip
	stdout, exit = runSeq(t, [][]string{
		{"config", "set", "limit", "50"},
		{"config", "get", "limit"},
	})
	if exit != ExitOK {
		t.Fatalf("config get numeric exit %d (%s)", exit, stdout)
	}
	json.Unmarshal([]byte(stdout), &env)
	if env["data"] != float64(50) {
		t.Errorf("config set 50 must store a number, got %v (%T)", env["data"], env["data"])
	}
}

func TestConfigShowTextMode(t *testing.T) {
	stdout, exit := runSeq(t, [][]string{
		{"--format", "text", "config", "set", "vault_path", "/tmp/v"},
		{"--format", "text", "config", "show"},
	})
	if exit != ExitOK {
		t.Fatalf("config show text exit %d", exit)
	}
	if !strings.Contains(stdout, "vault_path: /tmp/v") {
		t.Errorf("config show text mode must print labeled lines, got %q", stdout)
	}
}

func TestSchemaLifecycle(t *testing.T) {
	stdout, exit := runSeq(t, [][]string{{"schema"}})
	if exit != ExitOK {
		t.Fatalf("schema exit %d", exit)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("schema must be an envelope: %v", err)
	}
	data := env["data"].(map[string]any)
	if data["tool"] != "cos-test" {
		t.Errorf("schema tool = %v", data["tool"])
	}
	res := data["resources"].([]any)
	if len(res) != 1 || res[0].(map[string]any)["name"] != "note" {
		t.Errorf("schema resources wrong: %v", res)
	}
	codes := data["exit_codes"].(map[string]any)
	if codes["auth"] != float64(ExitAuth) || codes["partial"] != float64(ExitPartial) {
		t.Errorf("schema exit codes wrong: %v", codes)
	}
}
