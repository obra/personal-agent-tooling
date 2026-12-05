package slackline

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runDoctor checks the slackline surface: profiles resolve, the slackline
// binary runs, the local facts doc exists, and the profile's credential
// answers an auth probe.
func runDoctor(rc *coscore.RunContext) ([]coscore.Check, error) {
	var checks []coscore.Check
	add := func(c coscore.Check) { checks = append(checks, c) }

	profile, perr := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if perr != nil {
		add(coscore.Check{Name: "profiles", Status: coscore.CheckFail,
			Detail: perr.Error(), Fix: "see local-docs/cos-slackline-LOCAL.md for the config shape"})
		return checks, nil
	}
	add(coscore.Check{Name: "profiles", Status: coscore.CheckOK, Detail: "default " + profile.Name})

	bin := slacklineBin(rc)
	if _, err := exec.LookPath(bin); err != nil {
		add(coscore.Check{Name: "slackline", Status: coscore.CheckFail,
			Detail: bin + " not found", Fix: "install slackline or set slackline_bin in the cos-slackline config"})
		return checks, nil
	}
	add(coscore.Check{Name: "slackline", Status: coscore.CheckOK, Detail: bin})

	localDoc := filepath.Join(coscore.ConfigDir(), "cos-slackline", "LOCAL.md")
	if _, err := os.Stat(localDoc); err != nil {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckWarn,
			Detail: "local facts document missing at " + localDoc,
			Fix:    "cp local-docs/cos-slackline-LOCAL.md " + localDoc + " and fill it in"})
	} else {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckOK})
	}

	_, stdout, _, cliErr := execSlackline(rc, []string{"auth", "status"})
	switch {
	case cliErr != nil:
		add(coscore.Check{Name: "auth", Status: coscore.CheckWarn,
			Detail: cliErr.Message, Fix: "run: cos-slackline auth login (interactive, once per profile)"})
	default:
		status := parseAuthStatus(stdout)
		detail := "credential answers"
		if bot, ok := status["bot"].(string); ok && bot != "" {
			detail = "bot " + bot
		}
		add(coscore.Check{Name: "auth", Status: coscore.CheckOK, Detail: detail})
	}

	return checks, nil
}
