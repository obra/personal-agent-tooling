package slackline

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"strconv"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Profile is one Slack identity: a named slackline config file. slackline
// keeps one credential set per config file (config.<name>.json); the kit
// names them so agents can pick one with --profile.
type Profile struct {
	Name   string `json:"-"`
	Config string `json:"config"`
}

type profileConfig struct {
	DefaultProfile string              `json:"default_profile"`
	Profiles        map[string]*Profile `json:"profiles"`
}

// ResolveProfile loads the tool config and returns the requested profile
// (or the default). A profile with an empty config path uses slackline's
// own default config discovery (~/.config/slackline/config.json).
func ResolveProfile(rc *coscore.RunContext, name string) (*Profile, error) {
	var raw []byte
	if rc != nil && rc.Config != nil {
		raw = rc.Config.Raw()
	}
	if raw == nil {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no cos-slackline profiles are configured",
			Hint:    "cos-slackline config set profiles '{...}' — see local-docs/cos-slackline-LOCAL.md for the shape"}
	}
	var cfg profileConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: "cos-slackline config has an unexpected shape: " + err.Error()}
	}
	if name == "" {
		name = cfg.DefaultProfile
	}
	if name == "" {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no default_profile configured and none requested",
			Hint:    "cos-slackline config set default_profile <name>"}
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "profile " + name + " is not configured",
			Hint:    "cos-slackline config show lists the configured profiles"}
	}
	p.Name = name
	return p, nil
}

// profileArgs are the global flags slackline needs to act as the profile.
func profileArgs(p *Profile) []string {
	if p.Config == "" {
		return nil
	}
	return []string{"--config", p.Config}
}

// runWrapped is the façade's core path for verbs whose output slackline
// prints on stdout (channels, users, read, send, react): resolve the
// profile, exec slackline, remap its exit code, and emit in the resolved
// format. The handler places slackline's --format flag; runWrapped only
// adds the profile's --config.
func runWrapped(rc *coscore.RunContext, args []string) error {
	profile, stdout, _, cliErr := execSlackline(rc, args)
	if cliErr != nil {
		return cliErr
	}
	rc.Account = profile.Name // the envelope carries the acting identity
	if rc.Format == coscore.FormatText {
		return rc.EmitText(stdout)
	}
	var data any = json.RawMessage(stdout)
	meta := &coscore.Meta{}
	if strings.TrimSpace(stdout) == "" {
		data = []any{}
	} else {
		var probe []json.RawMessage
		if err := json.Unmarshal([]byte(stdout), &probe); err == nil {
			meta.Count = len(probe) // array result: count without a full decode
		} else if !json.Valid([]byte(stdout)) {
			return &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
				Message: "slackline --format json output was not JSON: " + firstLine(stdout),
				Hint:    "report this with the exact command"}
		}
	}
	return rc.EmitEnvelope(data, meta)
}

// execSlackline runs the slackline binary with the profile's --config and
// captured stdio, and returns the profile plus its output. A non-nil
// CLIError is the already-remapped failure; stdout/stderr are still
// returned for callers that render partial output.
func execSlackline(rc *coscore.RunContext, args []string) (*Profile, string, string, *coscore.CLIError) {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return nil, "", "", asCLIError(err)
	}
	full := append(profileArgs(profile), args...)
	cmd := exec.Command(slacklineBin(rc), full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	runErr := cmd.Run()
	if runErr != nil {
		if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, fs.ErrNotExist) {
			return profile, "", "", &coscore.CLIError{Code: "slackline_missing", ExitCode: coscore.ExitError,
				Message: "slackline binary not found",
				Hint:    "install slackline (github.com/prime-radiant-inc/slackline) or set slackline_bin in the cos-slackline config"}
		}
		if exitErr, ok := runErr.(*exec.ExitError); ok {
			diag := firstLine(stderr.String())
			return profile, stdout.String(), stderr.String(), remapExit(exitErr.ExitCode(), diag)
		}
		return profile, "", "", &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
			Message: "failed to run slackline: " + runErr.Error()}
	}
	return profile, stdout.String(), stderr.String(), nil
}

// execInteractive wires the kit's stdio straight through to slackline, for
// the one-time interactive setup verbs (auth login wraps `slackline init`).
func execInteractive(rc *coscore.RunContext, args []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	full := append(profileArgs(profile), args...)
	cmd := exec.Command(slacklineBin(rc), full...)
	cmd.Stdin = rc.Stdin
	cmd.Stdout = rc.Stdout
	cmd.Stderr = rc.Stderr
	runErr := cmd.Run()
	if runErr == nil {
		return nil
	}
	if errors.Is(runErr, exec.ErrNotFound) || errors.Is(runErr, fs.ErrNotExist) {
		return &coscore.CLIError{Code: "slackline_missing", ExitCode: coscore.ExitError,
			Message: "slackline binary not found",
			Hint:    "install slackline (github.com/prime-radiant-inc/slackline) or set slackline_bin in the cos-slackline config"}
	}
	if exitErr, ok := runErr.(*exec.ExitError); ok {
		return remapExit(exitErr.ExitCode(), "slackline "+strings.Join(args, " ")+" failed")
	}
	return &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
		Message: "failed to run slackline: " + runErr.Error()}
}

// remapExit translates slackline's exit codes (0 Success, 1 SlackAPI,
// 2 Auth, 3 Config, 4 Usage, 5 Timeout) into the kit contract.
func remapExit(exit int, diag string) *coscore.CLIError {
	if diag == "" {
		diag = "slackline exited " + strconv.Itoa(exit)
	}
	switch exit {
	case 1:
		return &coscore.CLIError{Code: "slack_api", ExitCode: coscore.ExitError,
			Message: diag, Hint: "slackline reported a Slack API error"}
	case 2:
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: diag, Hint: "run: cos-slackline auth login (interactive, once per profile)"}
	case 3:
		return &coscore.CLIError{Code: "slackline_config", ExitCode: coscore.ExitError,
			Message: diag, Hint: "run: cos-slackline auth login (interactive, once per profile)"}
	case 4:
		return &coscore.CLIError{Code: "usage", ExitCode: coscore.ExitUsage,
			Message: diag, Hint: "check the verb's flags: cos-slackline schema"}
	case 5:
		return &coscore.CLIError{Code: "timeout", ExitCode: coscore.ExitTransient,
			Message: diag, Hint: "Slack did not answer in time; safe to retry after a pause"}
	default:
		return &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError, Message: diag}
	}
}

// dryRunPlan prints the slackline command a mutating verb would run,
// without running it. Values are joined unquoted: this is a preview for a
// human or agent to approve, not a copy-pasteable command line.
func dryRunPlan(rc *coscore.RunContext, args []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	plan := append([]string{"slackline"}, profileArgs(profile)...)
	plan = append(plan, args...)
	return rc.EmitEnvelope(map[string]any{"dry_run": strings.Join(plan, " ")}, nil)
}

// parseAuthStatus turns slackline auth status's labeled text block into
// the envelope's data: "Bot Token: x (valid)" becomes bot_token.
func parseAuthStatus(out string) map[string]any {
	data := map[string]any{}
	for _, line := range strings.Split(out, "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		k := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(key), " ", "_"))
		if k == "" {
			continue
		}
		data[k] = strings.TrimSpace(value)
	}
	return data
}

// asCLIError narrows ResolveProfile's error to the concrete type
// execSlackline returns; anything unexpected is translated rather than
// crashing the CLI.
func asCLIError(err error) *coscore.CLIError {
	if cliErr, ok := err.(*coscore.CLIError); ok {
		return cliErr
	}
	return &coscore.CLIError{Code: "internal_error", ExitCode: coscore.ExitError, Message: err.Error()}
}

func slacklineBin(rc *coscore.RunContext) string {
	if bin := rc.Config.GetString("slackline_bin"); bin != "" {
		return bin
	}
	return "slackline"
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

// formatName maps the kit's resolved format onto slackline's --format
// values, which share the contract's names.
func formatName(rc *coscore.RunContext) string {
	if rc.Format == coscore.FormatText {
		return "text"
	}
	return "json"
}
