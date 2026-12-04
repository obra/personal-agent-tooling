package gwork

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runDoctor checks the gwork surface: profiles resolve, the gog binary
// runs, the local facts doc exists, and the active profile's account is
// stored in gog.
func runDoctor(rc *coscore.RunContext) ([]coscore.Check, error) {
	var checks []coscore.Check
	add := func(c coscore.Check) { checks = append(checks, c) }

	profile, perr := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if perr != nil {
		if ce, ok := perr.(*coscore.CLIError); ok && ce.Code == "config_missing" {
			add(coscore.Check{Name: "profiles", Status: coscore.CheckFail,
				Detail: "no cos-gwork profiles configured", Fix: "see local-docs/cos-gwork-LOCAL.md for the config shape"})
			return checks, nil
		}
		add(coscore.Check{Name: "profiles", Status: coscore.CheckFail, Detail: perr.Error()})
		return checks, nil
	}
	add(coscore.Check{Name: "profiles", Status: coscore.CheckOK,
		Detail: "default " + profile.Name + " (" + profile.Tier + ")"})

	bin := rc.Config.GetString("gog_bin")
	if bin == "" {
		bin = "gog"
	}
	if _, err := exec.LookPath(bin); err != nil {
		add(coscore.Check{Name: "gog", Status: coscore.CheckFail,
			Detail: bin + " not found", Fix: "install gogcli or set gog_bin in the cos-gwork config"})
		return checks, nil
	}
	add(coscore.Check{Name: "gog", Status: coscore.CheckOK, Detail: bin})

	localDoc := filepath.Join(coscore.ConfigDir(), "cos-gwork", "LOCAL.md")
	if _, err := os.Stat(localDoc); err != nil {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckWarn,
			Detail: "local facts document missing at " + localDoc,
			Fix:    "cp local-docs/cos-gwork-LOCAL.md " + localDoc + " and fill it in"})
	} else {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckOK})
	}

	authorized, _, perr := probeAuthorized(rc, profile)
	switch {
	case perr != nil:
		add(coscore.Check{Name: "auth_list", Status: coscore.CheckWarn,
			Detail: "gog auth list failed: " + perr.Error(),
			Fix:    "run cos-gwork auth login once, interactively"})
	case authorized:
		add(coscore.Check{Name: "auth_list", Status: coscore.CheckOK,
			Detail: "account stored in gog"})
	default:
		add(coscore.Check{Name: "auth_list", Status: coscore.CheckWarn,
			Detail: "profile account is not in gog's stored accounts",
			Fix:    "run cos-gwork auth login once, interactively"})
	}

	return checks, nil
}
