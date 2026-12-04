package gwork

import (
	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runAuthStatus reports credential health for the active profile WITHOUT
// trusting gog's own status command (the design measured it exiting 0 while
// unhealthy): it runs `gog auth list` and checks the profile's account is
// actually present in the stored accounts.
func runAuthStatus(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	authorized, listing, perr := probeAuthorized(rc, profile)
	if perr != nil {
		return perr
	}
	data := map[string]any{
		"profile":    profile.Name,
		"account":    profile.Account,
		"tier":       profile.Tier,
		"authorized": authorized,
		"detail":     listing,
	}
	if !authorized {
		// Truthful failure: the account this profile acts as is not one of
		// gog's stored accounts.
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: "account " + profile.Account + " is not in gog's stored accounts",
			Hint:    "run cos-gwork auth login for the one-time connect"}
	}
	return rc.EmitEnvelope(data, nil)
}

func runAuthLogin(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	cmd := "gog auth add " + profile.Account + " --services gmail,calendar"
	if profile.Client != "" {
		cmd += " --client " + profile.Client
	}
	if profile.ReadOnly() {
		cmd += " --readonly"
	}
	return &coscore.CLIError{Code: "auth_login_interactive", ExitCode: coscore.ExitAuth,
		Message: "the Google OAuth connect is interactive; a human runs it once",
		Hint:    "run in a terminal: " + cmd}
}

// runAuthLogout points at the interactive removal command.
func runAuthLogout(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	return &coscore.CLIError{Code: "auth_logout_interactive", ExitCode: coscore.ExitAuth,
		Message: "removing stored credentials is interactive",
		Hint:    "run in a terminal: gog auth remove " + profile.Account}
}
