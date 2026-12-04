// Package coscore implements the uniform CLI contract shared by every
// cos CLI tool: the JSON envelope/payload split, exit codes, error shapes,
// output formats, the config layer, and doctor rendering.
package coscore

// Exit codes of the uniform CLI contract. Usage matches argparse/cobra so
// wrapped parser conventions do not collide with our own.
const (
	ExitOK        = 0 // ok
	ExitError     = 1 // permanent error: do not retry
	ExitUsage     = 2 // usage
	ExitAuth      = 3 // auth required / expired / insufficient scope
	ExitTransient = 4 // transient upstream: retry only if idempotent-safe
	ExitPartial   = 5 // partial: use what worked, report errors[]
)

// SchemaVersion is the envelope format version.
const SchemaVersion = 1

// Envelope is the JSON document machine verbs emit. Fields are omitted when
// empty so text-channel payloads never carry JSON noise and vice versa.
type Envelope struct {
	OK            bool   `json:"ok"`
	SchemaVersion int    `json:"schema_version"`
	Command       string `json:"command"`
	Account       string `json:"account,omitempty"`
	Meta          *Meta  `json:"meta,omitempty"`
	Data          any    `json:"data,omitempty"`
}

// Meta carries pagination and spill facts an agent needs to continue.
type Meta struct {
	Count      int    `json:"count,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	NextCursor string `json:"next_cursor,omitempty"`
	OutputFile string `json:"output_file,omitempty"`
}

// ErrorEnvelope is the failure shape of the contract.
type ErrorEnvelope struct {
	OK    bool       `json:"ok"`
	Error *ErrorBody `json:"error"`
}

// ErrorBody is the structured failure an agent can act on.
type ErrorBody struct {
	Code                  string `json:"code"`
	Message               string `json:"message"`
	Retryable             bool   `json:"retryable"`
	IdempotentSafeToRetry bool   `json:"idempotent_safe_to_retry"`
	Hint                  string `json:"hint,omitempty"`
	ActionURL             string `json:"action_url,omitempty"`
}

// CLIError is an error that carries its contract code, exit code, and agent
// guidance. Any verb returning a *CLIError gets its exit code honored.
type CLIError struct {
	Code       string // machine code, e.g. "auth_required"
	ExitCode   int    // contract exit code
	Message    string
	Hint       string
	ActionURL  string
	Retryable  bool
	Idempotent bool
}

func (e *CLIError) Error() string { return e.Code + ": " + e.Message }

// NewEnvelope builds a success envelope for a command.
func NewEnvelope(command string, data any, meta *Meta) *Envelope {
	return &Envelope{
		OK:            true,
		SchemaVersion: SchemaVersion,
		Command:       command,
		Meta:          meta,
		Data:          data,
	}
}

// NewErrorEnvelope builds the failure shape for a command.
func NewErrorEnvelope(command string, e *CLIError) *ErrorEnvelope {
	return &ErrorEnvelope{
		OK: false,
		Error: &ErrorBody{
			Code:                  e.Code,
			Message:               e.Message,
			Retryable:             e.Retryable,
			IdempotentSafeToRetry: e.Idempotent,
			Hint:                  e.Hint,
			ActionURL:             e.ActionURL,
		},
	}
}

// UsageError builds the standard usage error (exit 2).
func UsageError(msg string) *CLIError {
	return &CLIError{Code: "usage", ExitCode: ExitUsage, Message: msg}
}
