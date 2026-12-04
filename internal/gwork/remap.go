package gwork

import (
	"fmt"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// gog's documented exit codes (from `gog schema`), which must never pass
// through: its 3=empty_results and 4=auth_required collide with our
// 3=auth and the empty-result-is-ok rule.
const (
	gogExitOK        = 0
	gogExitError     = 1
	gogExitUsage     = 2
	gogExitEmpty     = 3
	gogExitAuth      = 4
	gogExitNotFound  = 5
	gogExitDenied    = 6
	gogExitRateLimit = 7
	gogExitRetryable = 8
	gogExitConfig    = 10
	gogExitOrphaned  = 11
	gogExitCancelled = 130
)

// exitTranslation is what one gog exit code becomes in our contract.
type exitTranslation struct {
	// emptyOK: gog reported empty results — success with an empty payload.
	emptyOK bool
	// cliErr: the contract error to surface (nil when emptyOK).
	cliErr *coscore.CLIError
}

// remapExit translates one gog exit code into the uniform contract.
func remapExit(gogExit int, output string) exitTranslation {
	switch gogExit {
	case gogExitOK:
		return exitTranslation{}
	case gogExitEmpty:
		return exitTranslation{emptyOK: true}
	case gogExitUsage:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "usage", ExitCode: coscore.ExitUsage, Message: firstLine(output)}}
	case gogExitAuth:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: "gog reports auth required: " + firstLine(output), Hint: "run cos-gwork auth login for the one-time connect"}}
	case gogExitNotFound:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError, Message: firstLine(output)}}
	case gogExitDenied:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "permission_denied", ExitCode: coscore.ExitAuth,
			Message: "gog reports permission denied: " + firstLine(output), Hint: "the credential's OAuth scopes do not cover this operation"}}
	case gogExitRateLimit:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "rate_limited", ExitCode: coscore.ExitTransient,
			Message: "rate limited by Google: " + firstLine(output), Retryable: true, Idempotent: false,
			Hint: "back off and retry later; narrow the query"}}
	case gogExitRetryable:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "transient_upstream", ExitCode: coscore.ExitTransient,
			Message: "trans upstream failure: " + firstLine(output), Retryable: true, Idempotent: false,
			Hint: "retry with backoff; only if the operation is idempotent (reads)"}}
	case gogExitConfig:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "config_invalid", ExitCode: coscore.ExitError,
			Message: "gog config problem: " + firstLine(output), Hint: "run gog auth doctor to diagnose"}}
	case gogExitOrphaned:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "orphaned_state", ExitCode: coscore.ExitError,
			Message: "gog reports orphaned state: " + firstLine(output), Hint: "run gog auth doctor to diagnose"}}
	case gogExitCancelled:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "cancelled", ExitCode: coscore.ExitError, Message: "cancelled"}}
	default:
		return exitTranslation{cliErr: &coscore.CLIError{Code: "upstream_error", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("gog exited %d: %s", gogExit, firstLine(output))}}
	}
}

// firstLine keeps upstream noise out of the error channel.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}
