package fastmail

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// flowFor builds the OAuth flow for this machine's config layer. The
// client_id defaults to the kit's registered Fastmail client; setting
// "client_id" in the config switches to the fetch-at-consent metadata
// document path (or any other client). Endpoint keys exist so tests can
// point the flow at a local server; production leaves them unset and the
// Fastmail constants apply.
func flowFor(rc *coscore.RunContext) *AuthFlow {
	dir := filepath.Join(coscore.ConfigDir(), "cos-fastmail")
	authorizeURL := ProdAuthorizeURL
	tokenURL := ProdTokenURL
	revokeURL := ProdRevokeURL
	clientID := ClientID
	resources := []string{ProdJMAPResource}
	if rc != nil && rc.Config != nil {
		if v := rc.Config.GetString("authorize_url"); v != "" {
			authorizeURL = v
		}
		if v := rc.Config.GetString("token_url"); v != "" {
			tokenURL = v
		}
		if v := rc.Config.GetString("revoke_url"); v != "" {
			revokeURL = v
		}
		if v := rc.Config.GetString("client_id"); v != "" {
			clientID = v
		}
		if v := rc.Config.GetString("resource"); v != "" {
			resources = strings.Split(v, ",")
		}
	}
	return NewAuthFlow(dir, authorizeURL, tokenURL, revokeURL).WithClientID(clientID).WithResources(resources...)
}

// serverFor is the JMAP session host; tests override it with "server".
func serverFor(rc *coscore.RunContext) string {
	if rc != nil && rc.Config != nil {
		if v := rc.Config.GetString("server"); v != "" {
			return v
		}
	}
	return "https://api.fastmail.com"
}

// liveSession returns a JMAP client with a working token plus the fetched
// session. A 401 on the first probe forces one refresh (the cached access
// token can outlive a server-side revocation) before it reports an honest
// auth failure.
func liveSession(rc *coscore.RunContext) (*Client, *Session, error) {
	flow := flowFor(rc)
	token, err := flow.LoadAccessToken()
	if err != nil {
		return nil, nil, err
	}
	client := NewClient(serverFor(rc), token)
	sess, err := client.FetchSession()
	if errors.Is(err, ErrUnauthorized) {
		if token, err = flow.refresh(); err != nil {
			return nil, nil, err
		}
		client = NewClient(serverFor(rc), token)
		if sess, err = client.FetchSession(); err != nil {
			return nil, nil, mapUnauthorized(err)
		}
	} else if err != nil {
		return nil, nil, mapUnauthorized(err)
	}
	return client, sess, nil
}

// mapUnauthorized keeps ErrUnauthorized honest: from the outside it is an
// auth_required failure (exit 3), the same contract error gog's façade
// reports.
func mapUnauthorized(err error) error {
	if errors.Is(err, ErrUnauthorized) {
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: "Fastmail rejected the stored grant",
			Hint:    "run cos-fastmail auth login to reconnect"}
	}
	return err
}

// runAuthStatus truthfully reports credential health for the active
// profile: it loads the grant, probes the live session resource, and says
// what it found — never an optimistic pass-through.
func runAuthStatus(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	_, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	return rc.EmitEnvelope(map[string]any{
		"profile":    profile.Name,
		"account":    profile.Account,
		"tier":       profile.Tier,
		"authorized": true,
		"username":   sess.Username,
	}, nil)
}

// runAuthLogin drives the split connect flow: --step 1 prints the consent
// URL for a human to open; --step 2 exchanges the redirect URL they paste
// back. The state between the steps lives 10 minutes.
func runAuthLogin(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	flow := flowFor(rc)
	switch rc.FlagOnce("--step") {
	case "1":
		authURL, err := flow.Step1BuildAuthorizeURL(ScopesForTier(profile.Tier))
		if err != nil {
			return err
		}
		return rc.EmitEnvelope(map[string]any{
			"profile":   profile.Name,
			"auth_url":  authURL,
			"next_step": "open the URL, approve, then rerun with --step 2 --auth-url '<the full 127.0.0.1 callback URL you land on>'",
		}, nil)
	case "2":
		authURL := rc.FlagOnce("--auth-url")
		if authURL == "" {
			return coscore.UsageError("auth login --step 2 needs --auth-url '<the full redirect URL pasted back from the browser>'")
		}
		if err := flow.Step2ExchangeCode(authURL); err != nil {
			return err
		}
		return rc.EmitEnvelope(map[string]any{
			"profile":   profile.Name,
			"account":   profile.Account,
			"connected": true,
		}, nil)
	default:
		return coscore.UsageError("auth login drives the split connect: run with --step 1 (prints the consent URL to open), then --step 2 --auth-url '<pasted redirect URL>' (the exchange state lives 10 minutes)")
	}
}

// runAuthLogout revokes the stored grant at Fastmail and removes the local
// copy. A network failure keeps the file: deleting a still-live refresh
// token from disk while it works at the server would be a silent leak.
func runAuthLogout(rc *coscore.RunContext, _ []string) error {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return err
	}
	flow := flowFor(rc)
	doc, err := readTokenFile(flow)
	if err != nil {
		ce, ok := err.(*coscore.CLIError)
		if !ok || ce.Code != "auth_required" {
			return err
		}
		// Nothing stored: logout is idempotent success.
		_ = os.Remove(flow.statePath())
		return rc.EmitEnvelope(map[string]any{"profile": profile.Name, "revoked": false,
			"detail": "no stored grant"}, nil)
	}
	if err := flow.Revoke(doc.RefreshToken); err != nil {
		return err
	}
	if err := os.Remove(flow.tokenPath()); err != nil {
		return err
	}
	_ = os.Remove(flow.statePath())
	return rc.EmitEnvelope(map[string]any{"profile": profile.Name, "revoked": true,
		"account": profile.Account}, nil)
}
