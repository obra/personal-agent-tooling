package fastmail

import (
	"os"
	"path/filepath"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runDoctor checks the fastmail surface: profiles resolve, the local facts
// doc exists, a grant is stored, and the live session resource answers.
func runDoctor(rc *coscore.RunContext) ([]coscore.Check, error) {
	var checks []coscore.Check
	add := func(c coscore.Check) { checks = append(checks, c) }

	profile, perr := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if perr != nil {
		if ce, ok := perr.(*coscore.CLIError); ok && ce.Code == "config_missing" {
			add(coscore.Check{Name: "profiles", Status: coscore.CheckFail,
				Detail: "no cos-fastmail profiles configured",
				Fix:    "see local-docs/cos-fastmail-LOCAL.md for the config shape"})
			return checks, nil
		}
		add(coscore.Check{Name: "profiles", Status: coscore.CheckFail, Detail: perr.Error()})
		return checks, nil
	}
	add(coscore.Check{Name: "profiles", Status: coscore.CheckOK,
		Detail: "default " + profile.Name + " (" + profile.Tier + ")"})

	localDoc := filepath.Join(coscore.ConfigDir(), "cos-fastmail", "LOCAL.md")
	if _, err := os.Stat(localDoc); err != nil {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckWarn,
			Detail: "local facts document missing at " + localDoc,
			Fix:    "cp local-docs/cos-fastmail-LOCAL.md " + localDoc + " and fill it in"})
	} else {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckOK})
	}

	flow := flowFor(rc)
	doc, terr := readTokenFile(flow)
	if terr != nil {
		add(coscore.Check{Name: "token", Status: coscore.CheckWarn,
			Detail: "no stored grant",
			Fix:    "run cos-fastmail auth login once (the split flow: --step 1, then --step 2 --auth-url)"})
		add(coscore.Check{Name: "session", Status: coscore.CheckWarn,
			Detail: "cannot probe without a grant"})
		return checks, nil
	}
	add(coscore.Check{Name: "token", Status: coscore.CheckOK, Detail: "grant stored (scope: " + doc.Scope + ")"})

	if _, _, serr := liveSession(rc); serr != nil {
		add(coscore.Check{Name: "session", Status: coscore.CheckWarn,
			Detail: serr.Error(), Fix: "run cos-fastmail auth status for the honest probe, or auth login to reconnect"})
	} else {
		add(coscore.Check{Name: "session", Status: coscore.CheckOK, Detail: "session resource answers"})
	}
	return checks, nil
}
