package fastmail

import (
	"encoding/json"
	"fmt"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Capability tiers, mirroring cos-gwork: the tier is a property of which
// OAuth grant the profile carries — a read-only Fastmail grant requests
// only core+mail scopes, so Fastmail itself enforces cannot-send.
const (
	TierReadOnly  = "read-only"
	TierReadWrite = "read-write"
)

// Send policies, mirroring cos-gwork (the send-as ruling is a human decision
// recorded in config, never decided in code).
const (
	SendAsAccount  = "as-account"
	SendFixedAlias = "fixed-alias"
	SendNever      = "never-send"
)

// Profile is one credential identity the agent may act as.
type Profile struct {
	Name       string `json:"-"`
	Account    string `json:"account"`
	Tier       string `json:"tier"`
	SendPolicy string `json:"send_policy,omitempty"`
	SendFrom   string `json:"send_from,omitempty"`
}

// ReadOnly reports whether this profile's credential is the read-only tier.
func (p *Profile) ReadOnly() bool { return p.Tier == TierReadOnly }

// SendsAllowed reports whether mail sends are permitted for this profile:
// tier read-write and a policy other than never-send.
func (p *Profile) SendsAllowed() bool {
	return p.Tier == TierReadWrite && p.SendPolicy != SendNever
}

type profileConfig struct {
	DefaultProfile string              `json:"default_profile"`
	Profiles       map[string]*Profile `json:"profiles"`
}

// ResolveProfile loads the tool config and returns the requested profile
// (or the default).
func ResolveProfile(rc *coscore.RunContext, name string) (*Profile, error) {
	// The dispatcher loads the config before any verb runs; direct callers
	// pass their own. A missing or empty config is config_missing, the
	// shape doctor and the skills teach, never a parse error.
	var raw []byte
	if rc != nil && rc.Config != nil {
		raw = rc.Config.Raw()
	}
	if raw == nil {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no cos-fastmail profiles are configured",
			Hint:    "cos-fastmail config set profiles '{...}' — see local-docs/cos-fastmail-LOCAL.md for the shape"}
	}
	var cfg profileConfig
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return nil, &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: "cos-fastmail config has an unexpected shape: " + err.Error()}
	}
	if name == "" {
		name = cfg.DefaultProfile
	}
	if name == "" {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no default_profile configured and none requested",
			Hint:    "cos-fastmail config set default_profile <name>"}
	}
	p, ok := cfg.Profiles[name]
	if !ok {
		return nil, &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("profile %q is not configured", name),
			Hint:    "cos-fastmail config show lists the configured profiles"}
	}
	p.Name = name
	return p, nil
}

// ScopesForTier maps a profile's tier to the OAuth scopes its grant
// requests. Fastmail's live authorization server (per its RFC 8414
// metadata) accepts the mailmaint mail scope — one scope covering all of
// mail, including send — plus offline_access for refresh tokens; it does
// not accept JMAP-URN scopes and offers no separate submission scope. So
// both tiers request the same grant and the tier gates POLICY in the CLI:
// a read-only profile refuses every mutating method client-side, honestly
// labeled as policy rather than server enforcement.
func ScopesForTier(tier string) []string {
	_ = tier
	return []string{
		"urn:ietf:params:oauth:scope:mail",
		"urn:ietf:params:oauth:scope:offline_access",
	}
}
