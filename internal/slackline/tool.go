package slackline

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// NewTool wires the cos-slackline CLI: Slack through the slackline binary,
// translated into the uniform contract. The façade adds identity profiles
// (--profile selects a slackline config file), the approval gate on
// mutations, exit-code remapping, and the envelope; slackline owns the
// Slack API and credential storage.
func NewTool() *coscore.Tool {
	tool := &coscore.Tool{
		Name:          "cos-slackline",
		About:         "Slack through the slackline binary: channels, users, messages, reactions, and files in the uniform contract.",
		MutatingAbout: "writes to Slack",
	}
	tool.GlobalFlags = []coscore.FlagSpec{{Name: "--profile", TakesValue: true}}

	channel := &coscore.Resource{Name: "channel", About: "channels"}
	channel.Verbs = []*coscore.Verb{
		{Name: "list", Class: coscore.MachineVerb, About: "list channels the bot can see",
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, []string{"channels", "--format", formatName(rc)})
			}},
	}

	user := &coscore.Resource{Name: "user", About: "workspace members"}
	user.Verbs = []*coscore.Verb{
		{Name: "list", Class: coscore.MachineVerb, About: "list users",
			Flags: []coscore.FlagSpec{{Name: "--match", TakesValue: true}},
			Run: func(rc *coscore.RunContext, _ []string) error {
				args := []string{"users", "--format", formatName(rc)}
				for _, m := range rc.FlagAll("--match") {
					args = append(args, "--match", m)
				}
				return runWrapped(rc, args)
			}},
	}

	msg := &coscore.Resource{Name: "msg", About: "messages"}
	msg.Verbs = []*coscore.Verb{
		{Name: "read", Class: coscore.ReadingVerb, About: "read messages from a channel or thread",
			Flags: []coscore.FlagSpec{
				{Name: "--channel", TakesValue: true}, {Name: "--limit", TakesValue: true},
				{Name: "--thread", TakesValue: true}, {Name: "--since", TakesValue: true},
				{Name: "--no-resolve-names"},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if err := needFlags(rc, "--channel"); err != nil {
					return err
				}
				args := []string{"read", "--channel", rc.FlagOnce("--channel")}
				args = append(args, valueArgs(rc, "--limit", "--thread", "--since")...)
				if rc.HasFlag("--no-resolve-names") {
					args = append(args, "--no-resolve-names")
				}
				if rc.Format == coscore.FormatJSON {
					args = append(args, "--format", "json")
				} // text is slackline's default: no flag
				return runWrapped(rc, args)
			}},
		{Name: "send", Class: coscore.MachineVerb, About: "send a message (--yes or --dry-run)", Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--channel", TakesValue: true}, {Name: "--text", TakesValue: true}, {Name: "--stdin"},
				{Name: "--thread", TakesValue: true}, {Name: "--attach", TakesValue: true}, {Name: "--no-link-names"},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if err := needFlags(rc, "--channel"); err != nil {
					return err
				}
				text, err := sendBody(rc)
				if err != nil {
					return err
				}
				args := []string{"send", "--channel", rc.FlagOnce("--channel")}
				args = append(args, valueArgs(rc, "--thread")...)
				args = append(args, pairs(rc, "--attach")...)
				if rc.HasFlag("--no-link-names") {
					args = append(args, "--no-link-names")
				}
				args = append(args, "--format", formatName(rc), "--message", text)
				if rc.DryRun {
					return dryRunPlan(rc, args)
				}
				return runWrapped(rc, args)
			}},
		{Name: "react", Class: coscore.MachineVerb, About: "add or remove a reaction (--yes or --dry-run)", Mutating: true,
			MinArgs: 1, MaxArgs: 1,
			Flags: []coscore.FlagSpec{
				{Name: "--channel", TakesValue: true}, {Name: "--ts", TakesValue: true}, {Name: "--emoji", TakesValue: true},
			},
			Run: func(rc *coscore.RunContext, args []string) error {
				action := args[0]
				if action != "add" && action != "remove" {
					return usageErr("msg react takes add or remove, not " + action)
				}
				if err := needFlags(rc, "--channel", "--ts", "--emoji"); err != nil {
					return err
				}
				slacklineArgs := []string{"react", action, "--channel", rc.FlagOnce("--channel"),
					"--ts", rc.FlagOnce("--ts"), "--emoji", rc.FlagOnce("--emoji"),
					"--format", formatName(rc)}
				if rc.DryRun {
					return dryRunPlan(rc, slacklineArgs)
				}
				return runWrapped(rc, slacklineArgs)
			}},
		{Name: "permalink", Class: coscore.MachineVerb, About: "get the permalink for one message",
			Flags: []coscore.FlagSpec{
				{Name: "--channel", TakesValue: true}, {Name: "--ts", TakesValue: true},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if err := needFlags(rc, "--channel", "--ts"); err != nil {
					return err
				}
				// slackline prints the bare link; the kit carries it as the
				// envelope's data rather than pretending it is JSON.
				_, stdout, _, cliErr := execSlackline(rc, []string{"permalink",
					"--channel", rc.FlagOnce("--channel"), "--ts", rc.FlagOnce("--ts")})
				if cliErr != nil {
					return cliErr
				}
				return rc.EmitEnvelope(strings.TrimSpace(stdout), nil)
			}},
	}

	file := &coscore.Resource{Name: "file", About: "files shared in Slack"}
	file.Verbs = []*coscore.Verb{
		{Name: "download", Class: coscore.MachineVerb, About: "download a file by ID to a path (or '-' for stdout)",
			Flags: []coscore.FlagSpec{
				{Name: "--file", TakesValue: true}, {Name: "--out", TakesValue: true}, {Name: "--force"},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if err := needFlags(rc, "--file", "--out"); err != nil {
					return err
				}
				out := rc.FlagOnce("--out")
				args := []string{"download", "--file", rc.FlagOnce("--file"), "--out", out}
				if rc.HasFlag("--force") {
					args = append(args, "--force")
				}
				if rc.Format == coscore.FormatJSON {
					args = append(args, "--format", "json")
				}
				_, stdout, stderr, cliErr := execSlackline(rc, args)
				if cliErr != nil {
					return cliErr
				}
				if out == "-" {
					// raw bytes are the content channel: no envelope between
					// the file and the caller's stdout.
					fmt.Fprint(rc.Stdout, stdout)
					fmt.Fprint(rc.Stderr, stderr)
					return nil
				}
				if rc.Format == coscore.FormatText {
					return rc.EmitText(strings.TrimRight(stderr, "\n"))
				}
				// slackline writes the file-write summary to stderr.
				if !json.Valid([]byte(stderr)) {
					return &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
						Message: "slackline download summary was not JSON: " + firstLine(stderr),
						Hint:    "report this with the exact command"}
				}
				return rc.EmitEnvelope(json.RawMessage(stderr), nil)
			}},
	}

	auth := &coscore.Resource{Name: "auth", About: "Slack bot credentials (owned by slackline)"}
	auth.Verbs = []*coscore.Verb{
		{Name: "status", Class: coscore.MachineVerb, About: "report the profile's credential health",
			Run: func(rc *coscore.RunContext, _ []string) error {
				// slackline auth status prints a labeled text block and
				// exits 0 even when a token is invalid: the validity lives
				// in the text. The kit parses it into the envelope.
				_, stdout, _, cliErr := execSlackline(rc, []string{"auth", "status"})
				if cliErr != nil {
					return cliErr
				}
				if rc.Format == coscore.FormatText {
					return rc.EmitText(stdout)
				}
				return rc.EmitEnvelope(parseAuthStatus(stdout), nil)
			}},
		{Name: "login", Class: coscore.MachineVerb, About: "the one-time interactive connect (slackline init)",
			Run: func(rc *coscore.RunContext, _ []string) error {
				return execInteractive(rc, []string{"init"})
			}},
	}

	tool.Resources = []*coscore.Resource{channel, user, msg, file}
	tool.Auth = auth
	tool.Doctor = runDoctor
	return tool
}

// needFlags rejects invocations missing required flags before slackline
// sees them (slackline would fail too, but with its own usage error).
func needFlags(rc *coscore.RunContext, names ...string) *coscore.CLIError {
	for _, n := range names {
		if !rc.HasFlag(n) {
			return usageErr("missing required flag " + n)
		}
	}
	return nil
}

// sendBody maps the contract's message channel to slackline's --message:
// --text inline, or --stdin read fully (slackline itself would read stdin
// when --message is absent; reading it here keeps dry-run plans truthful).
func sendBody(rc *coscore.RunContext) (string, *coscore.CLIError) {
	switch {
	case rc.HasFlag("--text"):
		return rc.FlagOnce("--text"), nil
	case rc.HasFlag("--stdin"):
		raw, err := io.ReadAll(rc.Stdin)
		if err != nil {
			return "", &coscore.CLIError{Code: "stdin_failed", ExitCode: coscore.ExitError,
				Message: "reading message from stdin: " + err.Error()}
		}
		return string(raw), nil
	default:
		return "", usageErr("msg send needs --text or --stdin")
	}
}

// valueArgs passes declared flags that were given straight through to
// slackline (the kit shares slackline's names for these).
func valueArgs(rc *coscore.RunContext, names ...string) []string {
	var args []string
	for _, n := range names {
		args = append(args, pairs(rc, n)...)
	}
	return args
}

// pairs renders one flag/value pair for every value the flag was given
// (repeatable flags like --attach pass every copy through).
func pairs(rc *coscore.RunContext, name string) []string {
	var args []string
	for _, v := range rc.FlagAll(name) {
		args = append(args, name, v)
	}
	return args
}

func usageErr(msg string) *coscore.CLIError {
	return coscore.UsageError(msg)
}
