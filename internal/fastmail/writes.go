package fastmail

import (
	"io"
	"sort"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Mutating verbs. The tier gate runs before any network call: a read-only
// profile is refused with policy_denied, exactly like cos-gwork. Sends also
// require a send policy that allows them. --dry-run (the dispatcher already
// requires --yes or --dry-run for every mutating verb) prints the intended
// JMAP patch and touches nothing.

// gateWrite refuses the operation for a read-only profile.
func gateWrite(rc *coscore.RunContext) (*Profile, error) {
	profile, err := ResolveProfile(rc, rc.ToolFlag("--profile"))
	if err != nil {
		return nil, err
	}
	if profile.ReadOnly() {
		return nil, &coscore.CLIError{Code: "policy_denied", ExitCode: coscore.ExitError,
			Message: "profile " + profile.Name + " is read-only; this operation mutates mail",
			Hint:    "use a read-write profile (--profile <name>) if this operation is approved"}
	}
	return profile, nil
}

// gateSend refuses sends for read-only tiers and never-send policies.
func gateSend(rc *coscore.RunContext) (*Profile, error) {
	profile, err := gateWrite(rc)
	if err != nil {
		return nil, err
	}
	if !profile.SendsAllowed() {
		return nil, &coscore.CLIError{Code: "policy_denied", ExitCode: coscore.ExitError,
			Message: "profile " + profile.Name + " has send_policy " + profile.SendPolicy + "; sends are refused",
			Hint:    "send_policy is a per-profile decision; change it in the cos-fastmail config if this is wrong"}
	}
	return profile, nil
}

type setResponse struct {
	Created    map[string]struct{ ID string } `json:"created"`
	NotCreated map[string]setError            `json:"notCreated"`
	Updated    map[string]any                 `json:"updated"`
	NotUpdated map[string]setError            `json:"notUpdated"`
}

type setError struct {
	Type        string `json:"type"`
	Description string `json:"description"`
}

// mapSetErrors turns a /set response's failure maps into contract errors:
// rateLimit is transient, everything else is permanent.
func mapSetErrors(notUpdated map[string]setError) error {
	if len(notUpdated) == 0 {
		return nil
	}
	var ids []string
	rate := false
	for id, se := range notUpdated {
		ids = append(ids, id)
		if se.Type == "rateLimit" {
			rate = true
		}
	}
	sort.Strings(ids)
	msg := "server refused updates for " + strings.Join(ids, ", ")
	if rate {
		return &coscore.CLIError{Code: "upstream_busy", ExitCode: coscore.ExitTransient,
			Message: msg + " (rate limited)", Retryable: true, Idempotent: true}
	}
	return &coscore.CLIError{Code: "api_error", ExitCode: coscore.ExitError, Message: msg}
}

// runMarkRead sets the $seen keyword on each message id.
func runMarkRead(rc *coscore.RunContext, _ []string) error {
	if _, err := gateWrite(rc); err != nil {
		return err
	}
	update := map[string]any{}
	for _, id := range rc.Args {
		update[id] = map[string]any{"keywords/$seen": true}
	}
	if rc.DryRun {
		return rc.EmitEnvelope(map[string]any{"would_update": update}, nil)
	}
	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	res, err := setEmails(client, sess, map[string]any{"update": update})
	if err != nil {
		return err
	}
	_ = res
	return rc.EmitEnvelope(map[string]any{"updated": len(rc.Args)}, nil)
}

// moveVerb builds archive/trash: resolve the target role mailbox and the
// messages' current mailboxes, then patch mailboxIds in one Email/set.
func moveVerb(role string) func(rc *coscore.RunContext, _ []string) error {
	return func(rc *coscore.RunContext, _ []string) error {
		if _, err := gateWrite(rc); err != nil {
			return err
		}
		client, sess, err := liveSession(rc)
		if err != nil {
			return err
		}
		emails, err := getEmails(rc, client, sess, rc.Args, []string{"id", "mailboxIds"}, false)
		if err != nil {
			return err
		}
		mailboxes, err := getMailboxes(rc, client, sess)
		if err != nil {
			return err
		}
		target, ok := mailboxByRole(mailboxes, role)
		if !ok {
			return &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError,
				Message: "this account has no mailbox with role " + role}
		}
		remove := map[string]bool{}
		if role == "archive" {
			for _, r := range []string{"inbox", "trash", "junk"} {
				if id, ok := mailboxByRole(mailboxes, r); ok {
					remove[id] = true
				}
			}
		}
		update := map[string]any{}
		for i := range emails {
			boxes := map[string]any{target: true}
			if role == "archive" {
				for id, member := range emails[i].MailboxIDs {
					if member && !remove[id] {
						boxes[id] = true
					}
				}
			}
			update[emails[i].ID] = map[string]any{"mailboxIds": boxes}
		}
		if rc.DryRun {
			return rc.EmitEnvelope(map[string]any{"would_update": update}, nil)
		}
		if _, err := setEmails(client, sess, map[string]any{"update": update}); err != nil {
			return err
		}
		return rc.EmitEnvelope(map[string]any{"moved": len(update), "role": role}, nil)
	}
}

func runArchive(rc *coscore.RunContext, args []string) error { return moveVerb("archive")(rc, args) }
func runTrash(rc *coscore.RunContext, args []string) error   { return moveVerb("trash")(rc, args) }

// runSend creates the draft and its submission exactly the way Fastmail's
// own sample does: Email/set with $draft in the drafts mailbox, then
// EmailSubmission/set with onSuccessDestroyEmail, in one batch.
func runSend(rc *coscore.RunContext, _ []string) error {
	profile, err := gateSend(rc)
	if err != nil {
		return err
	}
	if !rc.HasFlag("--to") || !rc.HasFlag("--subject") {
		return coscore.UsageError("mail send needs --to and --subject")
	}
	body, err := bodyArg(rc)
	if err != nil {
		return err
	}

	if rc.DryRun {
		return rc.EmitEnvelope(map[string]any{
			"would_send": map[string]any{
				"to":      rc.FlagAll("--to"),
				"cc":      rc.FlagAll("--cc"),
				"subject": rc.FlagOnce("--subject"),
				"from":    profile.Account,
				"policy":  profile.SendPolicy,
			},
		}, nil)
	}

	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	accountID := sess.AccountID()

	// Identity (for the From line) and the drafts mailbox, in one batch.
	res, err := client.Request(sess, []string{CapCore, CapMail, CapSubmission}, []MethodCall{
		{Name: "Identity/get", Args: map[string]any{
			"accountId":  accountID,
			"properties": []string{"id", "email", "name"},
		}, ID: "c1"},
		{Name: "Mailbox/get", Args: map[string]any{
			"accountId":  accountID,
			"ids":        nil,
			"properties": []string{"id", "name", "role"},
		}, ID: "c2"},
	})
	if err != nil {
		return err
	}
	if len(res) < 2 {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "identity/mailbox response is missing results"}
	}
	var identities struct {
		List []struct {
			ID    string `json:"id"`
			Email string `json:"email"`
			Name  string `json:"name"`
		} `json:"list"`
	}
	if err := decodeInto(res[0].Args, &identities); err != nil || len(identities.List) == 0 {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "no sending identity on this account"}
	}
	identity := identities.List[0]
	for _, idn := range identities.List {
		if idn.Email == profile.Account {
			identity = idn
			break
		}
	}
	var boxes struct {
		List []Mailbox `json:"list"`
	}
	if err := decodeInto(res[1].Args, &boxes); err != nil {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "mailbox response could not be decoded"}
	}
	drafts, ok := mailboxByRole(boxes.List, "drafts")
	if !ok {
		return &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError,
			Message: "this account has no drafts mailbox"}
	}

	to := addressList(rc.FlagAll("--to"))
	cc := addressList(rc.FlagAll("--cc"))
	draft := map[string]any{
		"from":       []any{map[string]any{"email": profile.Account, "name": identity.Name}},
		"to":         to,
		"subject":    rc.FlagOnce("--subject"),
		"keywords":   map[string]any{"$draft": true},
		"mailboxIds": map[string]any{drafts: true},
		"bodyValues": map[string]any{"body": map[string]any{"value": body, "charset": "utf-8"}},
		"textBody":   []any{map[string]any{"partId": "body", "type": "text/plain"}},
	}
	if len(cc) > 0 {
		draft["cc"] = cc
	}

	res2, err := client.Request(sess, []string{CapCore, CapMail, CapSubmission}, []MethodCall{
		{Name: "Email/set", Args: map[string]any{
			"accountId": accountID,
			"create":    map[string]any{"d1": draft},
		}, ID: "c1"},
		{Name: "EmailSubmission/set", Args: map[string]any{
			"accountId":             accountID,
			"onSuccessDestroyEmail": []string{"#s1"},
			"create": map[string]any{
				"s1": map[string]any{"emailId": "#d1", "identityId": identity.ID},
			},
		}, ID: "c2"},
	})
	if err != nil {
		return err
	}
	var emailSet, subSet setResponse
	if len(res2) < 2 {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "send response is missing the EmailSubmission result"}
	}
	if err := decodeInto(res2[0].Args, &emailSet); err != nil {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Email/set response could not be decoded"}
	}
	if err := mapSetErrors(emailSet.NotCreated); err != nil {
		return err
	}
	if len(emailSet.Created) == 0 {
		return &coscore.CLIError{Code: "api_error", ExitCode: coscore.ExitError,
			Message: "the draft was not created"}
	}
	if err := decodeInto(res2[1].Args, &subSet); err != nil {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "EmailSubmission/set response could not be decoded"}
	}
	if err := mapSetErrors(subSet.NotCreated); err != nil {
		return err
	}
	return rc.EmitEnvelope(map[string]any{
		"sent": true, "to": rc.FlagAll("--to"), "from": profile.Account,
	}, nil)
}

// bodyArg maps the contract's body channel: --body inline or --stdin.
func bodyArg(rc *coscore.RunContext) (string, error) {
	switch {
	case rc.HasFlag("--stdin"):
		raw, err := io.ReadAll(rc.Stdin)
		if err != nil {
			return "", &coscore.CLIError{Code: "input", ExitCode: coscore.ExitError, Message: err.Error()}
		}
		return string(raw), nil
	case rc.HasFlag("--body"):
		return rc.FlagOnce("--body"), nil
	default:
		return "", coscore.UsageError("mail send needs --body or --stdin")
	}
}

// addressList turns comma-separated --to/--cc values into JMAP addresses.
func addressList(values []string) []any {
	var out []any
	for _, group := range values {
		for _, addr := range strings.Split(group, ",") {
			addr = strings.TrimSpace(addr)
			if addr != "" {
				out = append(out, map[string]any{"email": addr})
			}
		}
	}
	return out
}

// setEmails posts one Email/set and checks its failure maps.
func setEmails(client *Client, sess *Session, set map[string]any) (*setResponse, error) {
	args := map[string]any{"accountId": sess.AccountID()}
	for k, v := range set {
		args[k] = v
	}
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Email/set", Args: args, ID: "c1"},
	})
	if err != nil {
		return nil, err
	}
	if len(res) < 1 {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "response is missing the Email/set result"}
	}
	var sr setResponse
	if err := decodeInto(res[0].Args, &sr); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Email/set response could not be decoded: " + err.Error()}
	}
	if err := mapSetErrors(sr.NotUpdated); err != nil {
		return nil, err
	}
	if err := mapSetErrors(sr.NotCreated); err != nil {
		return nil, err
	}
	return &sr, nil
}

// getMailboxes lists all mailboxes (role resolution for moves).
func getMailboxes(_ *coscore.RunContext, client *Client, sess *Session) ([]Mailbox, error) {
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Mailbox/get", Args: map[string]any{
			"accountId":  sess.AccountID(),
			"ids":        nil,
			"properties": []string{"id", "name", "role"},
		}, ID: "c1"},
	})
	if err != nil {
		return nil, err
	}
	var got getMailboxResponse
	if len(res) < 1 || decodeInto(res[0].Args, &got) != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Mailbox/get response could not be decoded"}
	}
	return got.List, nil
}

func mailboxByRole(list []Mailbox, role string) (string, bool) {
	for _, mb := range list {
		if mb.Role == role {
			return mb.ID, true
		}
	}
	return "", false
}
