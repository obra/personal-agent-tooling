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

	tool.Auth = auth
	tool.Doctor = runDoctor
	return tool
}
