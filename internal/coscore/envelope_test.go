package coscore

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSuccessEnvelopeShape(t *testing.T) {
	env := NewEnvelope("cos-obsidian-vault note search", []map[string]string{{"path": "a.md"}}, &Meta{Count: 1})
	out, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if raw["ok"] != true {
		t.Errorf("ok = %v, want true", raw["ok"])
	}
	if raw["schema_version"] != float64(1) {
		t.Errorf("schema_version = %v, want 1", raw["schema_version"])
	}
	if raw["command"] != "cos-obsidian-vault note search" {
		t.Errorf("command = %v, want cos-obsidian-vault note search", raw["command"])
	}
	meta, ok := raw["meta"].(map[string]any)
	if !ok {
		t.Fatalf("meta missing or wrong type: %T", raw["meta"])
	}
	if meta["count"] != float64(1) {
		t.Errorf("meta.count = %v, want 1", meta["count"])
	}
	data, ok := raw["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("data = %v, want one element", raw["data"])
	}
	if data[0].(map[string]any)["path"] != "a.md" {
		t.Errorf("data[0].path = %v, want a.md", data[0])
	}
}

func TestSuccessEnvelopeOmitsEmptyFields(t *testing.T) {
	env := NewEnvelope("cos-obsidian-vault doctor", []string{}, nil)
	out, err := json.Marshal(env)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, absent := range []string{`"account"`, `"meta"`, `"next_cursor"`, `"truncated"`, `"output_file"`} {
		if strings.Contains(string(out), absent) {
			t.Errorf("envelope %s should omit %s: %s", out, absent, out)
		}
	}
}

func TestErrorEnvelopeShape(t *testing.T) {
	e := &CLIError{
		Code:       "auth_required",
		ExitCode:   ExitAuth,
		Message:    "no stored credentials",
		Hint:       "run cos-gwork auth login",
		ActionURL:  "https://example.com/connect",
		Retryable:  false,
		Idempotent: false,
	}
	out, err := json.Marshal(NewErrorEnvelope("cos-gwork mail list", e))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var raw map[string]any
	if err := json.Unmarshal(out, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if raw["ok"] != false {
		t.Errorf("ok = %v, want false", raw["ok"])
	}
	body, ok := raw["error"].(map[string]any)
	if !ok {
		t.Fatalf("error missing: %v", raw)
	}
	for _, want := range []struct{ key, val string }{
		{"code", "auth_required"},
		{"message", "no stored credentials"},
		{"hint", "run cos-gwork auth login"},
		{"action_url", "https://example.com/connect"},
	} {
		if body[want.key] != want.val {
			t.Errorf("error.%s = %v, want %q", want.key, body[want.key], want.val)
		}
	}
	if body["retryable"] != false || body["idempotent_safe_to_retry"] != false {
		t.Errorf("retryable flags wrong: %v", body)
	}
}

func TestErrorEnvelopeOmitsOptionalFields(t *testing.T) {
	e := &CLIError{Code: "not_found", ExitCode: ExitError, Message: "no such note"}
	out, err := json.Marshal(NewErrorEnvelope("cos-obsidian-vault note read x", e))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	for _, absent := range []string{`"hint"`, `"action_url"`} {
		if strings.Contains(string(out), absent) {
			t.Errorf("error envelope should omit %s: %s", absent, out)
		}
	}
}

func TestCLIErrorMessage(t *testing.T) {
	e := &CLIError{Code: "not_found", ExitCode: ExitError, Message: "no such note"}
	if e.Error() != "not_found: no such note" {
		t.Errorf("Error() = %q, want not_found: no such note", e.Error())
	}
}
