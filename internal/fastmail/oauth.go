package fastmail

import (
	crand "crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// ClientID is the OAuth client identifier. Fastmail's live AS accepts open
// dynamic registration (RFC 7591, registration_endpoint in its RFC 8414
// metadata), so this is a REGISTERED client — oauth/registered-client.json
// holds the full registration response; no client secret exists (public
// client, token_endpoint_auth_method none). The committed client-id
// metadata document (oauth/client-metadata.json) documents the client and
// remains a config-selectable alternative: set "client_id" in the
// cos-fastmail config to its raw URL to use the fetch-at-consent path
// instead. Fastmail rejected urn:ietf:params:oauth:scope:offline_access
// as invalid client metadata (2026-12-05), so the grant requests only
// urn:ietf:params:oauth:scope:mail.
const ClientID = "f3f641ac"

// MetadataDocClientID is the client-id metadata document URL (the
// fetch-at-consent alternative to the registered client).
const MetadataDocClientID = "https://raw.githubusercontent.com/obra/personal-agent-tooling/main/oauth/client-metadata.json"

// Fastmail's OAuth endpoints. The token endpoint is literally /oauth/refresh.
const (
	ProdAuthorizeURL = "https://api.fastmail.com/oauth/authorize"
	ProdTokenURL     = "https://api.fastmail.com/oauth/refresh"
	ProdRevokeURL    = "https://api.fastmail.com/oauth/revoke"

	redirectPath     = "/oauth/callback"
	ProdJMAPResource = "https://api.fastmail.com/jmap/session"
	authStateTTL     = 10 * time.Minute
	accessSkew       = time.Minute // treat access tokens as expiring a minute early
	defaultLockAge   = 30 * time.Second
)

// authState is the pending split-flow state persisted between
// Step1BuildAuthorizeURL and Step2ExchangeCode.
type authState struct {
	State        string    `json:"state"`
	CodeVerifier string    `json:"code_verifier"`
	RedirectURI  string    `json:"redirect_uri"`
	CreatedAt    time.Time `json:"created_at"`
}

// tokenFile is the stored OAuth grant. It holds secrets and is mode 0600;
// it is never printed.
type tokenFile struct {
	RefreshToken string `json:"refresh_token"`
	AccessToken  string `json:"access_token"`
	Scope        string `json:"scope"`
	ExpiresAt    int64  `json:"expires_at"` // unix seconds
}

// AuthFlow drives the OAuth connect and the token lifecycle. Fastmail
// rotates refresh tokens single-use: every refresh invalidates the refresh
// token it used, so refreshes serialize under a lockfile and the rotated
// token is persisted atomically before anything else runs.
type AuthFlow struct {
	dir          string
	authorizeURL string
	tokenURL     string
	revokeURL    string
	clientID     string
	resources    []string
	http         *http.Client
	lockAge      time.Duration
}

// NewAuthFlow builds a flow storing state and tokens under dir.
func NewAuthFlow(dir, authorizeURL, tokenURL, revokeURL string) *AuthFlow {
	return &AuthFlow{dir: dir, authorizeURL: authorizeURL, tokenURL: tokenURL, revokeURL: revokeURL,
		clientID: ClientID, http: &http.Client{Timeout: 30 * time.Second},
		lockAge: defaultLockAge}
}

// WithClientID overrides the OAuth client (the registered client is the
// default; the config layer selects the metadata-document path with this).
func (f *AuthFlow) WithClientID(id string) *AuthFlow {
	f.clientID = id
	return f
}

// WithResources sets the RFC 8707 resource indicators the authorize request
// targets. Fastmail's AS enforces them for the mail scope (error
// invalid_target without one); the JMAP session resource is the target for
// mail access over JMAP.
func (f *AuthFlow) WithResources(resources ...string) *AuthFlow {
	f.resources = resources
	return f
}

// NewFastmailAuthFlow builds the production flow for a config directory.
func NewFastmailAuthFlow(dir string) *AuthFlow {
	return NewAuthFlow(dir, ProdAuthorizeURL, ProdTokenURL, ProdRevokeURL)
}

// Dir is the flow's storage directory.
func (f *AuthFlow) Dir() string { return f.dir }

func (f *AuthFlow) statePath() string { return filepath.Join(f.dir, "auth-state.json") }
func (f *AuthFlow) tokenPath() string { return filepath.Join(f.dir, "token.json") }
func (f *AuthFlow) lockPath() string  { return filepath.Join(f.dir, "token.lock") }

func randomToken(n int) (string, error) {
	b := make([]byte, n)
	if _, err := crand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// randomPort picks a loopback port for the dead-callback redirect URI.
func randomPort() (int, error) {
	n, err := crand.Int(crand.Reader, big.NewInt(64512))
	if err != nil {
		return 0, err
	}
	return 1024 + int(n.Int64()), nil
}

// writeAuthState persists the pending flow state (mode 0600).
func writeAuthState(f *AuthFlow, st authState) error {
	raw, err := json.Marshal(st)
	if err != nil {
		return err
	}
	return writeFileAtomic(f.statePath(), raw, 0o600)
}

func readAuthState(f *AuthFlow) (authState, error) {
	raw, err := os.ReadFile(f.statePath())
	if err != nil {
		if os.IsNotExist(err) {
			return authState{}, &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
				Message: "no pending connect",
				Hint:    "run auth login --remote --step 1 to get a consent URL"}
		}
		return authState{}, err
	}
	var st authState
	if err := json.Unmarshal(raw, &st); err != nil {
		return authState{}, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "pending connect state is unreadable: " + err.Error(),
			Hint:    "run auth login --remote --step 1 to start over"}
	}
	return st, nil
}

// Step1BuildAuthorizeURL starts the split flow: it generates the PKCE pair
// and state, persists them, and returns the consent URL a human opens.
func (f *AuthFlow) Step1BuildAuthorizeURL(scopes []string) (string, error) {
	verifier, err := randomToken(32) // 43 chars, RFC 7636's minimum
	if err != nil {
		return "", &coscore.CLIError{Code: "internal", ExitCode: coscore.ExitError, Message: err.Error()}
	}
	state, err := randomToken(24)
	if err != nil {
		return "", &coscore.CLIError{Code: "internal", ExitCode: coscore.ExitError, Message: err.Error()}
	}
	port, err := randomPort()
	if err != nil {
		return "", &coscore.CLIError{Code: "internal", ExitCode: coscore.ExitError, Message: err.Error()}
	}
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d%s", port, redirectPath)
	if err := writeAuthState(f, authState{State: state, CodeVerifier: verifier,
		RedirectURI: redirectURI, CreatedAt: time.Now()}); err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	q := url.Values{}
	q.Set("client_id", f.clientID)
	q.Set("redirect_uri", redirectURI)
	q.Set("response_type", "code")
	q.Set("scope", strings.Join(scopes, " "))
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	q.Set("state", state)
	for _, r := range f.resources {
		q.Add("resource", r)
	}
	return f.authorizeURL + "?" + q.Encode(), nil
}

// Step2ExchangeCode completes the split flow: it takes the full redirect URL
// the human pasted back (the dead loopback page is expected — that IS the
// result), validates state and freshness, and exchanges the code for a
// stored grant.
func (f *AuthFlow) Step2ExchangeCode(authURL string) error {
	u, err := url.Parse(authURL)
	if err != nil {
		return coscore.UsageError("the pasted redirect URL could not be parsed: " + err.Error())
	}
	q := u.Query()
	code, state := q.Get("code"), q.Get("state")
	if code == "" {
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: "the redirect URL carries no code",
			Hint:    "open the consent URL, approve, and paste the FULL address of the page you land on"}
	}
	st, err := readAuthState(f)
	if err != nil {
		return err
	}
	if st.State != state {
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: "state mismatch: this redirect URL is not from the pending connect",
			Hint:    "run auth login --remote --step 1 again for a fresh URL"}
	}
	if time.Since(st.CreatedAt) > authStateTTL {
		return &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
			Message: fmt.Sprintf("the connect state expired (it lives %s)", authStateTTL),
			Hint:    "run auth login --remote --step 1 again for a fresh URL"}
	}
	form := url.Values{}
	form.Set("client_id", f.clientID)
	form.Set("redirect_uri", st.RedirectURI)
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("code_verifier", st.CodeVerifier)
	tr, err := f.postToken(form)
	if err != nil {
		return err
	}
	if err := f.storeToken(tr); err != nil {
		return err
	}
	if err := os.Remove(f.statePath()); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	Scope        string `json:"scope"`
	RefreshToken string `json:"refresh_token"`
}

// postToken calls the token endpoint and decodes its answer, mapping OAuth
// error codes per RFC 6749 §5.2 (Fastmail adds a "temporary" flag on some
// invalid_grant errors).
func (f *AuthFlow) postToken(form url.Values) (*tokenResponse, error) {
	resp, err := f.http.PostForm(f.tokenURL, form)
	if err != nil {
		return nil, &coscore.CLIError{Code: "network", ExitCode: coscore.ExitTransient,
			Message: "cannot reach Fastmail's token endpoint: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error            string `json:"error"`
			ErrorDescription string `json:"error_description"`
			Temporary        bool   `json:"temporary"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 1<<16)).Decode(&e)
		switch e.Error {
		case "invalid_grant", "invalid_client":
			msg := "the grant is no longer valid"
			if e.ErrorDescription != "" {
				msg += ": " + e.ErrorDescription
			}
			if e.Temporary {
				msg += " (Fastmail reports this as temporary — retry later)"
			}
			return nil, &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
				Message: msg, Hint: "run auth login to reconnect"}
		default:
			msg := e.Error
			if msg == "" {
				msg = resp.Status
			}
			if e.ErrorDescription != "" {
				msg += ": " + e.ErrorDescription
			}
			return nil, &coscore.CLIError{Code: "auth_failed", ExitCode: coscore.ExitAuth,
				Message: "token endpoint rejected the request: " + msg}
		}
	}
	var tr tokenResponse
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tr); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "token response is not valid JSON: " + err.Error()}
	}
	if tr.AccessToken == "" || tr.RefreshToken == "" {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "token response is missing access_token or refresh_token"}
	}
	return &tr, nil
}

func (f *AuthFlow) storeToken(tr *tokenResponse) error {
	doc := tokenFile{
		RefreshToken: tr.RefreshToken,
		AccessToken:  tr.AccessToken,
		Scope:        tr.Scope,
		ExpiresAt:    time.Now().Add(time.Duration(tr.ExpiresIn) * time.Second).Unix(),
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	return writeFileAtomic(f.tokenPath(), raw, 0o600)
}

func readTokenFile(f *AuthFlow) (tokenFile, error) {
	raw, err := os.ReadFile(f.tokenPath())
	if err != nil {
		if os.IsNotExist(err) {
			return tokenFile{}, &coscore.CLIError{Code: "auth_required", ExitCode: coscore.ExitAuth,
				Message: "no stored Fastmail grant",
				Hint:    "run auth login once to connect"}
		}
		return tokenFile{}, err
	}
	var doc tokenFile
	if err := json.Unmarshal(raw, &doc); err != nil {
		return tokenFile{}, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "stored grant is unreadable: " + err.Error()}
	}
	return doc, nil
}

func (doc tokenFile) accessLive() bool {
	return doc.AccessToken != "" && time.Until(time.Unix(doc.ExpiresAt, 0)) > accessSkew
}

// LoadAccessToken returns a live access token, refreshing the stored grant
// when the cached one is missing or stale.
func (f *AuthFlow) LoadAccessToken() (string, error) {
	doc, err := readTokenFile(f)
	if err != nil {
		return "", err
	}
	if doc.accessLive() {
		return doc.AccessToken, nil
	}
	return f.refresh()
}

// refresh rotates the grant under the lockfile: Fastmail's refresh tokens
// are single-use (the old one revokes on use), so two processes refreshing
// concurrently would destroy the grant. The lock is advisory and stolen
// when older than the stale window.
func (f *AuthFlow) refresh() (string, error) {
	unlock, err := f.lock()
	if err != nil {
		return "", err
	}
	defer unlock()
	// Re-read under the lock: another process may have rotated already.
	doc, err := readTokenFile(f)
	if err != nil {
		return "", err
	}
	if doc.accessLive() {
		return doc.AccessToken, nil
	}
	form := url.Values{}
	form.Set("client_id", f.clientID)
	form.Set("grant_type", "refresh_token")
	form.Set("refresh_token", doc.RefreshToken)
	tr, err := f.postToken(form)
	if err != nil {
		return "", err
	}
	if err := f.storeToken(tr); err != nil {
		return "", err
	}
	return tr.AccessToken, nil
}

func (f *AuthFlow) lock() (func(), error) {
	deadline := time.Now().Add(2 * f.lockAge)
	for {
		fh, err := os.OpenFile(f.lockPath(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err == nil {
			_, _ = fmt.Fprintf(fh, "%d\n", os.Getpid())
			_ = fh.Close()
			return func() { _ = os.Remove(f.lockPath()) }, nil
		}
		if !os.IsExist(err) {
			return nil, &coscore.CLIError{Code: "internal", ExitCode: coscore.ExitError,
				Message: "cannot create the token lock: " + err.Error()}
		}
		if time.Now().After(deadline) || f.lockStale() {
			_ = os.Remove(f.lockPath())
			continue
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func (f *AuthFlow) lockStale() bool {
	info, err := os.Stat(f.lockPath())
	return err != nil || time.Since(info.ModTime()) > f.lockAge
}

// Revoke invalidates a refresh token at Fastmail (RFC 7009 §2.1: the
// token parameter plus client_id for a public client). Fastmail answers
// 200 even for tokens it no longer knows, so failures here are network
// problems or real endpoint changes, not stale grants.
func (f *AuthFlow) Revoke(refreshToken string) error {
	form := url.Values{}
	form.Set("token", refreshToken)
	form.Set("client_id", f.clientID)
	resp, err := f.http.PostForm(f.revokeURL, form)
	if err != nil {
		return &coscore.CLIError{Code: "network", ExitCode: coscore.ExitTransient,
			Message: "cannot reach Fastmail's revocation endpoint: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return &coscore.CLIError{Code: "api_error", ExitCode: coscore.ExitError,
			Message: "revocation endpoint returned " + resp.Status}
	}
	return nil
}

// writeFileAtomic writes via a same-directory temp file and rename so a
// crash never leaves a truncated credential behind.
func writeFileAtomic(path string, raw []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	fh, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := fh.Write(raw); err != nil {
		_ = fh.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := fh.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}
