package coscore

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestEmitTextSpillsOversizedPayload(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	var out strings.Builder
	rc := &RunContext{Tool: &Tool{Name: "cos-test"}, Stdout: &out, Stderr: &strings.Builder{}, Format: FormatText, Command: "cos-test note read"}
	big := strings.Repeat("x", SpillThreshold+10)
	if err := rc.EmitText(big); err != nil {
		t.Fatalf("EmitText: %v", err)
	}
	stdout := out.String()
	if strings.Contains(stdout, "xxxx") {
		t.Error("oversized payload must not be written to stdout")
	}
	if !strings.HasPrefix(stdout, "output_file: ") {
		t.Errorf("stdout should carry the output_file label, got %q", stdout)
	}
	path := strings.TrimSpace(strings.TrimPrefix(stdout, "output_file: "))
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("spill file unreadable: %v", err)
	}
	if string(raw) != big {
		t.Errorf("spill file content wrong: %d bytes, want %d", len(raw), len(big))
	}
}

func TestEmitTextSmallPayloadDoesNotSpill(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	var out strings.Builder
	rc := &RunContext{Tool: &Tool{Name: "cos-test"}, Stdout: &out, Stderr: &strings.Builder{}, Format: FormatText}
	if err := rc.EmitText("small"); err != nil {
		t.Fatalf("EmitText: %v", err)
	}
	if out.String() != "small\n" {
		t.Errorf("small payload should print directly, got %q", out.String())
	}
}

func TestEmitEnvelopeSpillsOversizedJSON(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	var out strings.Builder
	rc := &RunContext{Tool: &Tool{Name: "cos-test"}, Stdout: &out, Stderr: &strings.Builder{}, Format: FormatJSON, Command: "cos-test note read"}
	big := strings.Repeat("y", SpillThreshold+100)
	if err := rc.EmitText(big); err != nil { // json mode: text payload rides in envelope
		t.Fatalf("EmitText(json): %v", err)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("output not an envelope: %v (%q)", err, out.String()[:80])
	}
	meta := env["meta"].(map[string]any)
	file, _ := meta["output_file"].(string)
	if file == "" {
		t.Fatalf("oversized json payload must set meta.output_file: %v", env)
	}
	if _, hasData := env["data"]; hasData {
		t.Error("oversized json payload must omit data")
	}
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatalf("spill file unreadable: %v", err)
	}
	if string(raw) != big {
		t.Errorf("spill file wrong: %d bytes", len(raw))
	}
}

func TestDoctorRendersTextAndExitsOnFail(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Doctor: func(rc *RunContext) ([]Check, error) {
			return []Check{
				{Name: "vault", Status: CheckOK, Detail: "exists"},
				{Name: "localdoc", Status: CheckWarn, Detail: "missing", Fix: "cp template"},
				{Name: "sync", Status: CheckFail, Detail: "not configured", Fix: "run setup"},
			}, nil
		},
	}
	var out, errb strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &errb}, "doctor")
	if exit != ExitError {
		t.Fatalf("doctor with a failing check must exit 1, got %d", exit)
	}
	text := out.String()
	for _, want := range []string{"ok: vault — exists", "warn: localdoc — missing (fix: cp template)", "fail: sync — not configured (fix: run setup)"} {
		if !strings.Contains(text, want) {
			t.Errorf("doctor text missing %q in %q", want, text)
		}
	}
}

func TestDoctorJSONEnvelope(t *testing.T) {
	tool := &Tool{
		Name:  "cos-test",
		About: "test",
		Doctor: func(rc *RunContext) ([]Check, error) {
			return []Check{{Name: "vault", Status: CheckOK}}, nil
		},
	}
	var out strings.Builder
	exit := tool.Run(&RunIO{Stdout: &out, Stderr: &strings.Builder{}}, "--format", "json", "doctor")
	if exit != ExitOK {
		t.Fatalf("doctor all-ok must exit 0, got %d", exit)
	}
	var env map[string]any
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("doctor json must be an envelope: %v", err)
	}
	if env["ok"] != true {
		t.Error("doctor ok envelope")
	}
	data := env["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["name"] != "vault" {
		t.Errorf("doctor data wrong: %v", data)
	}
	if env["meta"].(map[string]any)["count"] != float64(1) {
		t.Error("doctor meta.count missing")
	}
}
