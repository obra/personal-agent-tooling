package gwork

import (
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// The design's wrapper-hygiene rule: gog's raw exit codes must never pass
// through. Its 3=empty_results would collide with our 3=auth.
func TestRemapGogExitCodes(t *testing.T) {
	// wantCode "" means success: no CLIError; emptyOK is only for gog's 3.
	cases := []struct {
		gogExit     int
		wantExit    int
		wantCode    string
		wantEmptyOK bool
	}{
		{0, coscore.ExitOK, "", false},
		{1, coscore.ExitError, "upstream_error", false},
		{2, coscore.ExitUsage, "usage", false},
		{3, coscore.ExitOK, "", true},
		{4, coscore.ExitAuth, "auth_required", false},
		{5, coscore.ExitError, "not_found", false},
		{6, coscore.ExitAuth, "permission_denied", false},
		{7, coscore.ExitTransient, "rate_limited", false},
		{8, coscore.ExitTransient, "transient_upstream", false},
		{10, coscore.ExitError, "config_invalid", false},
		{11, coscore.ExitError, "orphaned_state", false},
		{130, coscore.ExitError, "cancelled", false},
		{99, coscore.ExitError, "upstream_error", false}, // unknown code: permanent
	}
	for _, c := range cases {
		tr := remapExit(c.gogExit, "")
		if c.wantCode == "" {
			if tr.cliErr != nil {
				t.Errorf("gog exit %d: must be success, got error %+v", c.gogExit, tr.cliErr)
			}
			if tr.emptyOK != c.wantEmptyOK {
				t.Errorf("gog exit %d: emptyOK = %v, want %v", c.gogExit, tr.emptyOK, c.wantEmptyOK)
			}
			continue
		}
		if tr.cliErr == nil || tr.cliErr.ExitCode != c.wantExit || tr.cliErr.Code != c.wantCode {
			t.Errorf("gog exit %d: got %+v, want exit %d code %s", c.gogExit, tr.cliErr, c.wantExit, c.wantCode)
		}
	}
}

func TestRemapTransientIsRetryableNotIdempotent(t *testing.T) {
	for _, gog := range []int{7, 8} {
		tr := remapExit(gog, "upstream hiccup")
		if tr.cliErr == nil || !tr.cliErr.Retryable || tr.cliErr.Idempotent {
			t.Errorf("gog exit %d must map to retryable, not idempotent-safe (writes), got %+v", gog, tr.cliErr)
		}
	}
}

func TestRemapCarriesUpstreamOutput(t *testing.T) {
	tr := remapExit(4, "no refresh token for account")
	if tr.cliErr == nil || tr.cliErr.Message == "" {
		t.Fatal("auth failure must carry the upstream message")
	}
}
