package fastmail

import (
	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// NewTool wires the cos-fastmail CLI: Fastmail mail over JMAP, with
// per-profile read-only and read-write credential tiers.
func NewTool() *coscore.Tool {
	tool := &coscore.Tool{
		Name:          "cos-fastmail",
		About:         "Fastmail mail over JMAP, with per-profile read-only and read-write credential tiers.",
		MutatingAbout: "modifies mail",
	}
	tool.GlobalFlags = []coscore.FlagSpec{{Name: "--profile", TakesValue: true}}

	mail := &coscore.Resource{Name: "mail", About: "Fastmail mail"}
	mail.Verbs = []*coscore.Verb{
		{Name: "search", Class: coscore.MachineVerb, About: "search mail (words, from:, to:, subject:, after:, before:)", MinArgs: 1,
			Flags: []coscore.FlagSpec{{Name: "--max", TakesValue: true}},
			Run:   runMailSearch},
		{Name: "read", Class: coscore.ReadingVerb, About: "read one message", MinArgs: 1, MaxArgs: 1,
			Run: runMailRead},
		{Name: "thread", Class: coscore.ReadingVerb, About: "read a whole thread", MinArgs: 1, MaxArgs: 1,
			Run: runMailThread},
		{Name: "mailboxes", Class: coscore.MachineVerb, About: "list mailboxes with roles",
			Run: runMailMailboxes},
		{Name: "mark-read", Class: coscore.MachineVerb, About: "mark messages read (--yes or --dry-run)", MinArgs: 1,
			Mutating: true, Run: runMarkRead},
		{Name: "archive", Class: coscore.MachineVerb, About: "move messages to the archive mailbox (--yes or --dry-run)", MinArgs: 1,
			Mutating: true, Run: runArchive},
		{Name: "trash", Class: coscore.MachineVerb, About: "move messages to trash (--yes or --dry-run)", MinArgs: 1,
			Mutating: true, Run: runTrash},
		{Name: "send", Class: coscore.MachineVerb, About: "send mail (--yes or --dry-run)",
			Mutating: true,
			Flags: []coscore.FlagSpec{
				{Name: "--to", TakesValue: true}, {Name: "--cc", TakesValue: true}, {Name: "--subject", TakesValue: true},
				{Name: "--body", TakesValue: true}, {Name: "--stdin"},
			},
			Run: runSend},
	}

	auth := &coscore.Resource{Name: "auth", About: "Fastmail OAuth credentials"}
	auth.Verbs = []*coscore.Verb{
		{Name: "status", Class: coscore.MachineVerb, About: "report the profile's credential health",
			Run: runAuthStatus},
		{Name: "login", Class: coscore.MachineVerb, About: "the one-time OAuth connect (split flow)",
			Flags: []coscore.FlagSpec{
				{Name: "--remote"}, {Name: "--step", TakesValue: true}, {Name: "--auth-url", TakesValue: true},
			},
			Run: runAuthLogin},
		{Name: "logout", Class: coscore.MachineVerb, About: "revoke and remove stored credentials",
			Run: runAuthLogout},
	}

	tool.Resources = []*coscore.Resource{mail}
	tool.Auth = auth
	tool.Doctor = runDoctor
	return tool
}
