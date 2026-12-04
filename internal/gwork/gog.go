package gwork

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os/exec"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// verbPolicy marks what a verb does, for tier and send-policy enforcement.
type verbPolicy struct {
	mutating bool
	sending  bool
}

// runWrapped is the façade's core: resolve the profile, enforce tier and
// send policy, exec gog with the contract's flags, remap its exit code,
// and emit the result in the resolved format. gogArgs are the gog command
// and its specific arguments; the wrapper adds the global layer.
func runWrapped(rc *coscore.RunContext, policy verbPolicy, gogArgs []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	if policy.mutating && profile.ReadOnly() {
		return &coscore.CLIError{Code: "policy_denied", ExitCode: coscore.ExitError,
			Message: "profile " + profile.Name + " is read-only; " + strings.Join(gogArgs, " ") + " is a mutation",
			Hint:    "use a read-write profile (--profile <name>) if this operation is approved"}
	}
	if policy.sending && !profile.SendsAllowed() {
		return &coscore.CLIError{Code: "policy_denied", ExitCode: coscore.ExitError,
			Message: "profile " + profile.Name + " has send_policy " + profile.SendPolicy + "; sends are refused",
			Hint:    "send_policy is a per-profile decision; change it in the cos-gwork config if this is wrong"}
	}

	// The contract's output flags pick gog's stable channel: --json for the
	// machine channel, --plain (TSV, stable) for the text channel.
	outFlag := "--json"
	if rc.Format == coscore.FormatText {
		outFlag = "--plain"
	}
	args := []string{outFlag, "--color=never", "--no-input"}
	if profile.Account != "" {
		args = append(args, "--account", profile.Account)
	}
	if profile.Client != "" {
		args = append(args, "--client", profile.Client)
	}
	if profile.ReadOnly() {
		// belt and suspenders: the credential's scopes are read-only AND
		// gog blocks mutations at runtime.
		args = append(args, "--readonly", "--gmail-no-send")
	}
	if policy.sending && profile.SendPolicy == SendFixedAlias {
		args = append(args, "--from", profile.SendFrom)
	}
	args = append(args, gogArgs...)
	if policy.mutating {
		if rc.DryRun {
			args = append(args, "--dry-run")
		} else {
			args = append(args, "--force") // our --yes; --no-input already forbids prompts
		}
	}

	stdout, stderr, exitCode, runErr := execGog(rc, args)
	if runErr != nil {
		return runErr
	}

	diag := firstLine(stderr)
	if diag == "" {
		diag = firstLine(stdout)
	}
	tr := remapExit(exitCode, diag)
	if tr.emptyOK {
		if rc.Format == coscore.FormatText {
			return rc.EmitText("")
		}
		return rc.EmitEnvelope([]any{}, &coscore.Meta{Count: 0})
	}
	if tr.cliErr != nil {
		return tr.cliErr
	}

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
			meta.Count = len(probe) // array result: count without full decode
		} else if !json.Valid([]byte(stdout)) {
			return &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
				Message: "gog --json output was not JSON: " + firstLine(stdout), Hint: "report this with the exact command"}
		}
	}
	rc.Account = profile.Account // envelope carries the acting identity
	return rc.EmitEnvelope(data, meta)
}

// execGog runs the gog binary and returns raw stdout, stderr, and its exit
// code. runErr is a translated CLIError for setup failures (binary missing).
// When gog will read the body from stdin (--body-file - / --note-file -),
// the caller's stdin is wired through.
func execGog(rc *coscore.RunContext, args []string) (string, string, int, error) {
	cmd := gogCommand(rc, args)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	for i, a := range args {
		if (a == "--body-file" || a == "--note-file") && i+1 < len(args) && args[i+1] == "-" {
			cmd.Stdin = rc.Stdin
			break
		}
	}
	err := cmd.Run()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return "", "", 0, &coscore.CLIError{Code: "gog_missing", ExitCode: coscore.ExitError,
				Message: "gog binary not found",
				Hint:    "install gogcli (github.com/openclaw/gogcli) or set gog_bin in the cos-gwork config"}
		}
		if exitErr, ok := err.(*exec.ExitError); ok {
			return stdout.String(), stderr.String(), exitErr.ExitCode(), nil
		}
		return "", "", 0, &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
			Message: "failed to run gog: " + err.Error()}
	}
	return stdout.String(), stderr.String(), 0, nil
}

// probeAuthorized answers truthfully whether the profile's account is one
// of gog's stored accounts: it runs gog through the shared exec/remap path
// and requires an exact token match (substring matching would authorize
// lookalike addresses).
func probeAuthorized(rc *coscore.RunContext, profile *Profile) (authorized bool, listing string, err error) {
	stdout, stderr, exitCode, runErr := execGog(rc, []string{"auth", "list"})
	if runErr != nil {
		return false, "", runErr
	}
	listing = stdout + " " + stderr
	tr := remapExit(exitCode, stderr)
	if tr.cliErr != nil {
		return false, strings.TrimSpace(listing), tr.cliErr
	}

	for _, tok := range strings.FieldsFunc(listing, func(r rune) bool {
		return r == ' ' || r == '\n' || r == '\t' || r == ',' || r == '"' || r == '[' || r == ']' || r == ':' || r == '{' || r == '}'
	}) {
		if tok == profile.Account {
			return true, strings.TrimSpace(listing), nil
		}
	}
	return false, strings.TrimSpace(listing), nil
}

// gogBin resolves the configured gog binary path.
func gogBin(rc *coscore.RunContext) string {
	if bin := rc.Config.GetString("gog_bin"); bin != "" {
		return bin
	}
	return "gog"
}

func gogCommand(rc *coscore.RunContext, args []string) *exec.Cmd {
	return exec.Command(gogBin(rc), args...)
}
