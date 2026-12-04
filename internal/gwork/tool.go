package gwork

import (
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// NewTool wires the cos-gwork CLI: Gmail and Google Calendar through gog,
// with read-only and read-write credential tiers selected per profile.
func NewTool() *coscore.Tool {
	tool := &coscore.Tool{
		Name:          "cos-gwork",
		About:         "Gmail and Google Calendar through gog, with per-profile read-only and read-write credential tiers.",
		MutatingAbout: "modifies mail or calendar",
	}
	tool.GlobalFlags = []coscore.FlagSpec{{Name: "--profile", TakesValue: true}}

	mail := &coscore.Resource{Name: "mail", About: "Gmail"}
	mail.Verbs = []*coscore.Verb{
		{Name: "search", Class: coscore.MachineVerb, About: "search mail (Gmail query syntax)", MinArgs: 1,
			Flags: []coscore.FlagSpec{{Name: "--max", TakesValue: true}, {Name: "--page", TakesValue: true}},
			Run: func(rc *coscore.RunContext, _ []string) error {
				args := []string{"gmail", "search", strings.Join(rc.Args, " ")}
				args = append(args, valueArgs(rc, "--max", "--page")...)
				return runWrapped(rc, readPolicy, args)
			}},
		{Name: "read", Class: coscore.ReadingVerb, About: "read one message", MinArgs: 1, MaxArgs: 1,
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, readPolicy, []string{"gmail", "get", rc.Args[0]})
			}},
		{Name: "thread", Class: coscore.ReadingVerb, About: "read a whole thread", MinArgs: 1, MaxArgs: 1,
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, readPolicy, []string{"gmail", "thread", "get", rc.Args[0]})
			}},
		{Name: "labels", Class: coscore.MachineVerb, About: "list labels",
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, readPolicy, []string{"gmail", "labels", "list"})
			}},
		{Name: "send", Class: coscore.MachineVerb, About: "send mail (--yes or --dry-run)", MaxArgs: 0,
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--to", TakesValue: true}, {Name: "--cc", TakesValue: true}, {Name: "--bcc", TakesValue: true},
				{Name: "--subject", TakesValue: true}, {Name: "--body", TakesValue: true}, {Name: "--stdin"},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if !rc.HasFlag("--to") || !rc.HasFlag("--subject") {
					return usageErr("mail send needs --to and --subject")
				}
				body, err := bodyArg(rc)
				if err != nil {
					return err
				}
				args := []string{"gmail", "send"}
				args = append(args, valueArgs(rc, "--to", "--cc", "--bcc", "--subject")...)
				args = append(args, body...)
				return runWrapped(rc, sendPolicy, args)
			}},
		{Name: "reply", Class: coscore.MachineVerb, About: "reply to a message (--yes or --dry-run)", MinArgs: 1, MaxArgs: 1,
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--body", TakesValue: true}, {Name: "--stdin"}, {Name: "--all"},
				{Name: "--to", TakesValue: true}, {Name: "--cc", TakesValue: true},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				cmd := "reply"
				if rc.HasFlag("--all") {
					cmd = "reply-all"
				}
				body, err := bodyArg(rc)
				if err != nil {
					return err
				}
				args := []string{"gmail", cmd, rc.Args[0]}
				args = append(args, valueArgs(rc, "--to", "--cc")...)
				args = append(args, body...)
				return runWrapped(rc, sendPolicy, args)
			}},
		{Name: "forward", Class: coscore.MachineVerb, About: "forward a message (--yes or --dry-run)", MinArgs: 1, MaxArgs: 1,
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--to", TakesValue: true}, {Name: "--note", TakesValue: true}, {Name: "--stdin"},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if !rc.HasFlag("--to") {
					return usageErr("mail forward needs --to")
				}
				args := []string{"gmail", "forward", rc.Args[0], "--to", rc.FlagOnce("--to")}
				if rc.HasFlag("--note") {
					args = append(args, "--note", rc.FlagOnce("--note"))
				}
				if rc.HasFlag("--stdin") {
					args = append(args, "--note-file", "-")
				}
				return runWrapped(rc, sendPolicy, args)
			}},
		{Name: "mark-read", Class: coscore.MachineVerb, About: "mark messages read (--yes or --dry-run)",
			Mutating: true, MinArgs: 1, Run: idsVerb("mark-read")},
		{Name: "archive", Class: coscore.MachineVerb, About: "archive messages (--yes or --dry-run)",
			Mutating: true, MinArgs: 1, Run: idsVerb("archive")},
		{Name: "trash", Class: coscore.MachineVerb, About: "trash messages (--yes or --dry-run)",
			Mutating: true, MinArgs: 1, Run: idsVerb("trash")},
	}

	cal := &coscore.Resource{Name: "cal", About: "Google Calendar"}
	cal.Verbs = []*coscore.Verb{
		{Name: "events", Class: coscore.MachineVerb, About: "list events in a window",
			Flags: calendarWindowFlags,
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, readPolicy, calendarArgs(rc, "events"))
			}},
		{Name: "agenda", Class: coscore.ReadingVerb, About: "render an agenda for a window",
			Flags: calendarWindowFlags,
			Run: func(rc *coscore.RunContext, _ []string) error {
				return runWrapped(rc, readPolicy, calendarArgs(rc, "events"))
			}},
		{Name: "event", Class: coscore.ReadingVerb, About: "read one event", MinArgs: 2, MaxArgs: 2,
			Run: func(rc *coscore.RunContext, _ []string) error {
				if len(rc.Args) != 2 {
					return usageErr("cal event needs <calendarId> <eventId>")
				}
				return runWrapped(rc, readPolicy, []string{"calendar", "event", rc.Args[0], rc.Args[1]})
			}},
		{Name: "create", Class: coscore.MachineVerb, About: "create an event (--yes or --dry-run)", MinArgs: 1, MaxArgs: 1,
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--summary", TakesValue: true}, {Name: "--from", TakesValue: true}, {Name: "--to", TakesValue: true},
				{Name: "--timezone", TakesValue: true}, {Name: "--description", TakesValue: true}, {Name: "--location", TakesValue: true},
			},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if len(rc.Args) == 0 {
					return usageErr("cal create needs a calendar id")
				}
				if !rc.HasFlag("--summary") || !rc.HasFlag("--from") || !rc.HasFlag("--to") {
					return usageErr("cal create needs --summary, --from, and --to")
				}
				args := append([]string{"calendar", "create", rc.Args[0]}, valueArgs(rc, "--summary", "--from", "--to", "--timezone", "--description", "--location")...)
				return runWrapped(rc, writePolicy, args)
			}},
		{Name: "rsvp", Class: coscore.MachineVerb, About: "respond to an invitation (--yes or --dry-run)", MinArgs: 2, MaxArgs: 2,
			Mutating: true,
			Flags:    []coscore.FlagSpec{{Name: "--status", TakesValue: true}, {Name: "--comment", TakesValue: true}},
			Run: func(rc *coscore.RunContext, _ []string) error {
				if len(rc.Args) != 2 {
					return usageErr("cal rsvp needs <calendarId> <eventId>")
				}
				status := rc.FlagOnce("--status")
				switch status {
				case "accepted", "declined", "tentative":
				default:
					return usageErr("--status must be accepted, declined, or tentative")
				}
				args := []string{"calendar", "respond", rc.Args[0], rc.Args[1], "--status", status}
				args = append(args, valueArgs(rc, "--comment")...)
				return runWrapped(rc, writePolicy, args)
			}},
	}

	auth := &coscore.Resource{Name: "auth", About: "Google account credentials"}
	auth.Verbs = []*coscore.Verb{
		{Name: "status", Class: coscore.MachineVerb, About: "report the profile's credential health",
			Run: runAuthStatus},
		{Name: "login", Class: coscore.MachineVerb, About: "the one-time interactive connect",
			Run: runAuthLogin},
		{Name: "logout", Class: coscore.MachineVerb, About: "remove stored credentials",
			Run: runAuthLogout},
	}

	tool.Resources = []*coscore.Resource{mail, cal}
	tool.Auth = auth
	tool.Doctor = runDoctor
	return tool
}

var calendarWindowFlags = []coscore.FlagSpec{
	{Name: "--days", TakesValue: true}, {Name: "--today"}, {Name: "--tomorrow"}, {Name: "--week"},
	{Name: "--from", TakesValue: true}, {Name: "--to", TakesValue: true},
	{Name: "--cal", TakesValue: true}, {Name: "--max", TakesValue: true}, {Name: "--query", TakesValue: true},
}

func calendarArgs(rc *coscore.RunContext, sub string) []string {
	args := []string{"calendar", sub}
	args = append(args, valueArgs(rc, "--days", "--from", "--to", "--max", "--query")...)
	for _, cal := range rc.FlagAll("--cal") {
		args = append(args, "--cal", cal)
	}
	for _, b := range []string{"--today", "--tomorrow", "--week"} {
		if rc.HasFlag(b) {
			args = append(args, b)
		}
	}
	return args
}

// valueArgs passes declared flags that were given straight through to gog
// (the window flags share gog's names).
func valueArgs(rc *coscore.RunContext, names ...string) []string {
	var args []string
	for _, n := range names {
		for _, v := range rc.FlagAll(n) {
			args = append(args, n, v)
		}
	}
	return args
}

// bodyArg maps the contract's body channel to gog's: --body inline, or
// --stdin via gog's --body-file - (stdin).
func bodyArg(rc *coscore.RunContext) ([]string, error) {
	switch {
	case rc.HasFlag("--stdin"):
		return []string{"--body-file", "-"}, nil
	case rc.HasFlag("--body"):
		return []string{"--body", rc.FlagOnce("--body")}, nil
	default:
		return nil, usageErr("needs --body or --stdin")
	}
}

// Verb policies: read operations, mutations, and sends (which add the
// send-policy check).
var (
	readPolicy  = verbPolicy{}
	writePolicy = verbPolicy{mutating: true}
	sendPolicy  = verbPolicy{mutating: true, sending: true}
)

// idsVerb builds the shared body for <ids...> verbs (mark-read, archive,
// trash): one gog subcommand applied to every positional id.
func idsVerb(gogSub string) func(rc *coscore.RunContext, _ []string) error {
	return func(rc *coscore.RunContext, _ []string) error {
		return runWrapped(rc, writePolicy, append([]string{"gmail", gogSub}, rc.Args...))
	}
}

func usageErr(msg string) *coscore.CLIError {
	return coscore.UsageError(msg)
}
