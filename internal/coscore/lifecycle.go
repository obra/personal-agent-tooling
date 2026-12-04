package coscore

import (
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

func timeNowNanos() int64 { return time.Now().UnixNano() }

func sortStrings(s []string) { sort.Strings(s) }

// Check is one doctor finding. Status is "ok", "warn", or "fail".
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
	Fix    string `json:"fix,omitempty"`
}

// Check statuses, ordered by severity.
const (
	CheckOK   = "ok"
	CheckWarn = "warn"
	CheckFail = "fail"
)

// runDoctor renders the tool's health checks: one labeled line per check in
// text mode, a JSON envelope in json mode. Any failed check exits 1.
func (t *Tool) runDoctor(rc *RunContext) int {
	rc.Command = t.Name + " doctor"
	if rc.Format < 0 {
		rc.Format = FormatText
	}
	if t.Doctor == nil {
		return rc.failNow(&CLIError{Code: "not_implemented", ExitCode: ExitError, Message: t.Name + " has no doctor"})
	}
	checks, err := t.Doctor(rc)
	if err != nil {
		return rc.failNow(&CLIError{Code: "doctor_failed", ExitCode: ExitError, Message: err.Error()})
	}
	if rc.Format == FormatJSON {
		if err := rc.EmitEnvelope(checks, &Meta{Count: len(checks)}); err != nil {
			return rc.failNow(err)
		}
		return ExitOK
	}
	worst := CheckOK
	for _, c := range checks {
		fmt.Fprintf(rc.Stdout, "%s: %s", c.Status, c.Name)
		if c.Detail != "" {
			fmt.Fprintf(rc.Stdout, " — %s", c.Detail)
		}
		if c.Fix != "" {
			fmt.Fprintf(rc.Stdout, " (fix: %s)", c.Fix)
		}
		fmt.Fprintln(rc.Stdout)
		if c.Status == CheckFail {
			worst = CheckFail
		} else if c.Status == CheckWarn && worst == CheckOK {
			worst = CheckWarn
		}
	}
	if worst == CheckFail {
		return ExitError
	}
	return ExitOK
}

// failNow routes an error through the same translation verbs use.
func (rc *RunContext) failNow(err error) int {
	return rc.Tool.fail(rc, err)
}

// runConfig implements the standard config show|get|set lifecycle.
func (t *Tool) runConfig(rc *RunContext, args []string) int {
	if len(args) == 0 {
		fmt.Fprintf(rc.Stderr, "usage: %s config show|get|set\n", t.Name)
		return ExitUsage
	}
	verb := args[0]
	rc.Command = t.Name + " config " + verb
	if rc.Format < 0 {
		rc.Format = FormatJSON
	}
	switch verb {
	case "show":
		data := map[string]any{}
		for _, k := range rc.Config.SortedKeys() {
			v, _ := rc.Config.Get(k)
			data[k] = v
		}
		return t.emit(rc, data, nil)
	case "get":
		if len(args) != 2 {
			fmt.Fprintf(rc.Stderr, "usage: %s config get <key>\n", t.Name)
			return ExitUsage
		}
		v, ok := rc.Config.Get(args[1])
		if !ok {
			return rc.failNow(&CLIError{Code: "config_key_missing", ExitCode: ExitError,
				Message: fmt.Sprintf("config key %q is not set", args[1]),
				Hint:    fmt.Sprintf("set it: %s config set %s <value>", t.Name, args[1])})
		}
		return t.emit(rc, v, nil)
	case "set":
		if len(args) != 3 {
			fmt.Fprintf(rc.Stderr, "usage: %s config set <key> <value>\n", t.Name)
			return ExitUsage
		}
		value := parseConfigValue(args[2])
		if err := rc.Config.Set(args[1], value); err != nil {
			return rc.failNow(&CLIError{Code: "config_write_failed", ExitCode: ExitError, Message: err.Error()})
		}
		return t.emit(rc, map[string]any{"key": args[1], "value": value}, nil)
	default:
		fmt.Fprintf(rc.Stderr, "unknown config verb %q (show|get|set)\n", verb)
		return ExitUsage
	}
}

// emit routes a successful lifecycle payload through the format machinery,
// mapping emit failures to exit codes.
func (t *Tool) emit(rc *RunContext, data any, meta *Meta) int {
	if err := rc.EmitEnvelope(data, meta); err != nil {
		return rc.failNow(err)
	}
	return ExitOK
}

// parseConfigValue stores the raw string unless it parses as JSON, in which
// case the typed value is kept (so `config set max 50` stores a number).
func parseConfigValue(s string) any {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err == nil {
		return v
	}
	return s
}

// runSchema prints the tool's machine-readable grammar.
func (t *Tool) runSchema(rc *RunContext) int {
	rc.Command = t.Name + " schema"
	if rc.Format < 0 {
		rc.Format = FormatJSON
	}
	type verbSchema struct {
		Name  string `json:"name"`
		Class string `json:"class"`
		About string `json:"about,omitempty"`
	}
	type resSchema struct {
		Name  string       `json:"name"`
		About string       `json:"about,omitempty"`
		Verbs []verbSchema `json:"verbs"`
	}
	var res []resSchema
	for _, r := range t.Resources {
		rs := resSchema{Name: r.Name, About: r.About}
		for _, v := range r.Verbs {
			class := "machine"
			if v.Class == ReadingVerb {
				class = "reading"
			}
			rs.Verbs = append(rs.Verbs, verbSchema{Name: v.Name, Class: class, About: v.About})
		}
		res = append(res, rs)
	}
	data := map[string]any{
		"tool":            t.Name,
		"exit_codes":      map[string]int{"ok": ExitOK, "error": ExitError, "usage": ExitUsage, "auth": ExitAuth, "transient": ExitTransient, "partial": ExitPartial},
		"envelope_schema": SchemaVersion,
		"resources":       res,
	}
	if t.Auth != nil {
		var verbs []string
		for _, v := range t.Auth.Verbs {
			verbs = append(verbs, v.Name)
		}
		data["auth"] = verbs
	}
	return t.emit(rc, data, nil)
}
