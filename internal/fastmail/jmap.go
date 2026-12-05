package fastmail

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// JMAP capability URIs the client uses.
const (
	CapCore       = "urn:ietf:params:jmap:core"
	CapMail       = "urn:ietf:params:jmap:mail"
	CapSubmission = "urn:ietf:params:jmap:submission"
)

// ErrUnauthorized reports the server refused the bearer token (HTTP 401):
// the caller should refresh the access token and retry once.
var ErrUnauthorized = errors.New("fastmail: token not accepted (401)")

// MethodCall is one JMAP method invocation in a request batch.
type MethodCall struct {
	Name string
	Args map[string]any
	ID   string
}

// MethodResponse is one parsed entry of a JMAP methodResponses batch.
type MethodResponse struct {
	Name string
	Args any
	ID   string
}

// Session is the parsed JMAP session resource. Fastmail serves the pre-RFC
// field name apiUrl (their own sample code reads apiUrl); baseUrl, the RFC
// 8620 spelling, is accepted for other JMAP servers.
type Session struct {
	Username        string
	APIURL          string
	PrimaryAccounts map[string]string
	Capabilities    map[string]bool
}

// AccountID returns the account the mail capability acts on.
func (s *Session) AccountID() string { return s.PrimaryAccounts[CapMail] }

// HasCapability reports whether the session advertises a capability.
func (s *Session) HasCapability(uri string) bool { return s.Capabilities[uri] }

// Client talks JMAP to a Fastmail-style server.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// NewClient builds a client for a session host (e.g. https://api.fastmail.com).
func NewClient(baseURL, token string) *Client {
	return &Client{baseURL: strings.TrimSuffix(baseURL, "/"), token: token, http: &http.Client{Timeout: 60 * time.Second}}
}

type sessionDoc struct {
	Username        string                     `json:"username"`
	APIURL          string                     `json:"apiUrl"`
	BaseURL         string                     `json:"baseUrl"`
	PrimaryAccounts map[string]string          `json:"primaryAccounts"`
	Capabilities    map[string]json.RawMessage `json:"capabilities"`
}

// FetchSession loads the JMAP session resource via /.well-known/jmap.
func (c *Client) FetchSession() (*Session, error) {
	req, err := http.NewRequest(http.MethodGet, c.baseURL+"/.well-known/jmap", nil)
	if err != nil {
		return nil, &coscore.CLIError{Code: "bad_config", ExitCode: coscore.ExitError, Message: "session URL: " + err.Error()}
	}
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, httpProblem(resp)
	}
	var doc sessionDoc
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "session resource is not valid JSON: " + err.Error()}
	}
	sess := &Session{
		Username:        doc.Username,
		PrimaryAccounts: doc.PrimaryAccounts,
		Capabilities:    make(map[string]bool, len(doc.Capabilities)),
	}
	for cap := range doc.Capabilities {
		sess.Capabilities[cap] = true
	}
	// Fastmail's apiUrl is what their samples read; RFC 8620 spells it
	// baseUrl. Either is fine; take whichever the server speaks.
	sess.APIURL = doc.APIURL
	if sess.APIURL == "" {
		sess.APIURL = doc.BaseURL
	}
	if sess.AccountID() == "" {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "session resource has no primaryAccounts entry for the mail capability",
			Hint:    "the account may not have JMAP mail access"}
	}
	return sess, nil
}

// apiURL resolves where batch requests go: absolute URLs pass through,
// relative ones resolve against the session host.
func (c *Client) apiURL(sess *Session) string {
	u := sess.APIURL
	if strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	return c.baseURL + "/" + strings.TrimPrefix(u, "/")
}

type batchRequest struct {
	Using       []string  `json:"using"`
	MethodCalls [][]any   `json:"methodCalls"`
}

// Request posts one JMAP batch and parses the methodResponses. A batch
// that carries an "error" method response fails whole: JMAP has no
// per-call error channel for top-level errors.
func (c *Client) Request(sess *Session, using []string, calls []MethodCall) ([]MethodResponse, error) {
	if len(calls) == 0 {
		return nil, coscore.UsageError("a JMAP request needs at least one method call")
	}
	methodCalls := make([][]any, len(calls))
	for i, m := range calls {
		args := m.Args
		if args == nil {
			args = map[string]any{}
		}
		methodCalls[i] = []any{m.Name, args, m.ID}
	}
	body, err := json.Marshal(batchRequest{Using: using, MethodCalls: methodCalls})
	if err != nil {
		return nil, &coscore.CLIError{Code: "internal", ExitCode: coscore.ExitError, Message: err.Error()}
	}
	req, err := http.NewRequest(http.MethodPost, c.apiURL(sess), bytes.NewReader(body))
	if err != nil {
		return nil, &coscore.CLIError{Code: "bad_config", ExitCode: coscore.ExitError, Message: "api URL: " + err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, httpProblem(resp)
	}
	var out struct {
		MethodResponses [][]any `json:"methodResponses"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "api response is not valid JSON: " + err.Error()}
	}
	results := make([]MethodResponse, 0, len(out.MethodResponses))
	for _, triple := range out.MethodResponses {
		if len(triple) != 3 {
			return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
				Message: fmt.Sprintf("method response has %d fields, want [name, args, id]", len(triple))}
		}
		name, _ := triple[0].(string)
		id, _ := triple[2].(string)
		if name == "error" {
			// RFC 8620 §3.6.1: a top-level problem is reported as
			// ["error", {type}, callID] and the whole request failed.
			args, _ := triple[1].(map[string]any)
			etype, _ := args["type"].(string)
			if etype == "" {
				etype = "unknown"
			}
			switch etype {
			case "serverTooBusy", "requestTooLarge":
				return nil, &coscore.CLIError{Code: "upstream_busy", ExitCode: coscore.ExitTransient,
					Message: "JMAP server is busy (" + etype + ")", Retryable: true, Idempotent: true}
			default:
				return nil, &coscore.CLIError{Code: "jmap_error", ExitCode: coscore.ExitError,
					Message: "JMAP error: " + etype}
			}
		}
		results = append(results, MethodResponse{Name: name, Args: triple[1], ID: id})
	}
	return results, nil
}

// do sends a request with the bearer token attached.
func (c *Client) do(req *http.Request) (*http.Response, error) {
	req.Header.Set("Authorization", "Bearer "+c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, &coscore.CLIError{Code: "network", ExitCode: coscore.ExitTransient,
			Message: "cannot reach Fastmail: " + err.Error(), Retryable: true}
	}
	if resp.StatusCode == http.StatusUnauthorized {
		resp.Body.Close()
		return nil, ErrUnauthorized
	}
	return resp, nil
}

// httpProblem turns a non-200 HTTP response into a CLIError, reading an
// RFC 7807 problem document when the server sent one.
func httpProblem(resp *http.Response) error {
	if resp.StatusCode == http.StatusUnauthorized {
		return ErrUnauthorized
	}
	detail := ""
	var prob struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Detail string `json:"detail"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&prob); err == nil && (prob.Title != "" || prob.Detail != "") {
		detail = prob.Title
		if prob.Detail != "" {
			detail = prob.Detail
		}
	}
	if detail == "" {
		detail = resp.Status
	}
	switch resp.StatusCode {
	case http.StatusTooManyRequests, http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout:
		return &coscore.CLIError{Code: "upstream_busy", ExitCode: coscore.ExitTransient,
			Message: "Fastmail API: " + detail, Retryable: true, Idempotent: true}
	default:
		return &coscore.CLIError{Code: "api_error", ExitCode: coscore.ExitError,
			Message: fmt.Sprintf("Fastmail API returned %s: %s", resp.Status, detail)}
	}
}
