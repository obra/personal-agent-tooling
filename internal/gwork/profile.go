package gwork

import (
	"encoding/json"
	"fmt"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Capability tiers. Both are selected per credential/profile in the local
// config layer — never hardcoded — because the tier is a property of which
// OAuth grant the account carries.
const (
	TierReadOnly  = "read-only"  // read-only scopes + runtime enforcement
	TierReadWrite = "read-write" // full scopes; mutations gated by --yes
)

// Send policies. The design's open decision (always send from an assistant
// alias, never as the owner) is configurable here, not decided in code:
// "as-account" sends as the profile's authenticated account (set the
// profile's account to the alias to enforce alias-only), "never-send"
// blocks mail sends entirely.
const (
	SendAsAccount  = "as-account"  // send as the profile's authenticated account
	SendFixedAlias = "fixed-alias" // force gog --from <send_from> on every send
	SendNever      = "never-send"  // block mail sends for this profile
)

// Profile is one credential identity the agent may act as.
type Profile struct {
	Name       string `json:"-"`
	Account    string `json:"account"`
	Client     string `json:"client,omitempty"`
	Tier       string `json:"tier"`
	SendPolicy string `json:"send_policy,omitempty"`
	SendFrom   string `json:"send_from,omitempty"`
}

// ReadOnly reports whether this profile's credential is the read-only tier.
func (p *Profile) ReadOnly() bool { return p.Tier == TierReadOnly }

// SendsAllowed reports whether mail send verbs are permitted for this
// profile: tier read-write and a policy other than never-send.
func (p *Profile) SendsAllowed() bool {
	return p.Tier == TierReadWrite && p.SendPolicy != SendNever
}

type profileConfig struct {
	DefaultProfile string              `json:"default_profile"`
	Profiles       map[string]*Profile `json:"profiles"`
}

// ResolveProfile loads the tool config and returns the requested profile
// (or the default). A global --account on the RunContext overrides the
// profile's account; everything else comes from the profile.
func ResolveProfile(rc *coscore.RunContext, name string) (*Profile, error) {
	if rc == nil {
		rc = &coscore.RunContext{}
	}
	// The dispatcher already loaded (and validated) the config file; parse
	// the same bytes into the profile shape instead of re-reading the file.
	var raw []byte
	if rc.Config != nil {
		raw = rc.Config.Raw()
	}
	if raw == nil {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no cos-gwork profiles are configured",
			Hint:    "cos-gwork config set profiles '{...}' — see local-docs/cos-gwork-LOCAL.md for the shape"}
	}
	var cfg profileConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: "cos-gwork config has an unexpected shape: " + err.Error()}
	}
	if name == "" {
		name = cfg.DefaultProfile
	}
	if name == "" {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no default_profile configured and none requested",
			Hint:    "cos-gwork config set default_profile <name>"}
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("profile %q is not configured", name),
			Hint:    "cos-gwork config show lists the configured profiles"}
	}
	p.Name = name
	if p.Tier != TierReadOnly && p.Tier != TierReadWrite {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("profile %q has invalid tier %q (want %s or %s)", name, p.Tier, TierReadOnly, TierReadWrite)}
	}
	if p.SendPolicy == "" {
		p.SendPolicy = SendAsAccount
	}
	if p.SendPolicy != SendAsAccount && p.SendPolicy != SendFixedAlias && p.SendPolicy != SendNever {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("profile %q has invalid send_policy %q (want %s, %s, or %s)", name, p.SendPolicy, SendAsAccount, SendFixedAlias, SendNever)}
	}
	if p.SendPolicy == SendFixedAlias && p.SendFrom == "" {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("profile %q uses send_policy fixed-alias without send_from", name),
			Hint:    "set send_from to the verified send-as alias address"}
	}
	// A global --account (email address) overrides the profile's account.
	// Passing a profile NAME there is the plausible mistake: refuse it
	// rather than silently acting as a different account.
	if rc.Account != "" {
		if _, isProfile := cfg.Profiles[rc.Account]; isProfile {
			return nil, &coscore.CLIError{Code: "usage", ExitCode: coscore.ExitUsage,
				Message: "--account got the profile name " + rc.Account,
				Hint:    "select profiles with --profile; --account takes an email address"}
		}
		p.Account = rc.Account
	}
	return p, nil
}
