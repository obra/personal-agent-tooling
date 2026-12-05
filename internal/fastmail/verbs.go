package fastmail

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// RFC 8621 email shapes the verbs decode.

type EmailAddress struct {
	Name  string `json:"name,omitempty"`
	Email string `json:"email"`
}

type EmailBodyPart struct {
	PartID string `json:"partId,omitempty"`
	Type   string `json:"type"`
}

type EmailBodyValue struct {
	Value string `json:"value"`
}

type Email struct {
	ID         string                    `json:"id"`
	ThreadID   string                    `json:"threadId"`
	MailboxIDs map[string]bool           `json:"mailboxIds"`
	Keywords   map[string]bool           `json:"keywords"`
	From       []EmailAddress            `json:"from"`
	To         []EmailAddress            `json:"to"`
	Cc         []EmailAddress            `json:"cc"`
	Subject    string                    `json:"subject"`
	SentAt     string                    `json:"sentAt"`
	Preview    string                    `json:"preview"`
	TextBody   []EmailBodyPart           `json:"textBody"`
	BodyValues map[string]EmailBodyValue `json:"bodyValues"`
}

// unread reports whether the message lacks the $seen keyword.
func (e *Email) unread() bool { return !e.Keywords["$seen"] }

// summaryEmailProperties are the fields a search result needs.
var summaryEmailProperties = []string{
	"id", "threadId", "mailboxIds", "keywords", "from", "to", "subject", "sentAt", "preview",
}

var readEmailProperties = append(append([]string{}, summaryEmailProperties...),
	"cc", "textBody", "bodyValues")

type getEmailResponse struct {
	List     []Email  `json:"list"`
	NotFound []string `json:"notFound"`
}

type getThreadResponse struct {
	List []struct {
		ID       string   `json:"id"`
		EmailIDs []string `json:"emailIds"`
	} `json:"list"`
}

type getMailboxResponse struct {
	List []Mailbox `json:"list"`
}

// Mailbox is one RFC 8621 mailbox (folder).
type Mailbox struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	Role         string `json:"role,omitempty"`
	TotalEmails  int    `json:"totalEmails"`
	UnreadEmails int    `json:"unreadEmails"`
}

// decodeInto marshals a parsed JMAP response payload back through JSON into
// a typed view.
func decodeInto(args any, v any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

// limitFrom reads --max with a sensible default.
func limitFrom(rc *coscore.RunContext) (int, error) {
	if !rc.HasFlag("--max") {
		return 25, nil
	}
	n, err := strconv.Atoi(rc.FlagOnce("--max"))
	if err != nil || n < 1 {
		return 0, coscore.UsageError("--max needs a positive integer")
	}
	return n, nil
}

func (e *Email) summary() map[string]any {
	return map[string]any{
		"id":        e.ID,
		"thread_id": e.ThreadID,
		"from":      displayAddresses(e.From),
		"to":        displayAddresses(e.To),
		"subject":   e.Subject,
		"date":      e.SentAt,
		"preview":   e.Preview,
		"unread":    e.unread(),
	}
}

func displayAddresses(addrs []EmailAddress) string {
	var parts []string
	for _, a := range addrs {
		parts = append(parts, displayAddress(a))
	}
	return strings.Join(parts, ", ")
}

// displayAddress renders "Name <email>" or just the address.
func displayAddress(a EmailAddress) string {
	if a.Name == "" {
		return a.Email
	}
	return a.Name + " <" + a.Email + ">"
}

func runMailSearch(rc *coscore.RunContext, _ []string) error {
	if _, err := ResolveProfile(rc, rc.ToolFlag("--profile")); err != nil {
		return err
	}
	filter, err := ParseSearchQuery(strings.Join(rc.Args, " "))
	if err != nil {
		return err
	}
	limit, err := limitFrom(rc)
	if err != nil {
		return err
	}
	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	accountID := sess.AccountID()
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Email/query", Args: map[string]any{
			"accountId": accountID,
			"filter":    filter,
			"limit":     limit,
		}, ID: "c1"},
		{Name: "Email/get", Args: map[string]any{
			"accountId":  accountID,
			"#ids":       map[string]any{"resultOf": "c1", "name": "Email/query", "path": "/ids"},
			"properties": summaryEmailProperties,
		}, ID: "c2"},
	})
	if err != nil {
		return err
	}
	var got getEmailResponse
	if len(res) < 2 {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "search response is missing the Email/get result"}
	}
	if err := decodeInto(res[1].Args, &got); err != nil {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Email/get response could not be decoded: " + err.Error()}
	}
	if len(got.NotFound) > 0 {
		return &coscore.CLIError{Code: "partial", ExitCode: coscore.ExitPartial,
			Message: "some matched emails vanished before they could be read: " + strings.Join(got.NotFound, ", ")}
	}
	summaries := make([]map[string]any, 0, len(got.List))
	// Fastmail's Email/query does not implement server-side sort
	// (RFC 8621 leaves it optional; the live server answers
	// unsupportedSort), so newest-first is a client-side decision.
	sort.SliceStable(got.List, func(i, j int) bool { return got.List[i].SentAt > got.List[j].SentAt })
	for i := range got.List {
		summaries = append(summaries, got.List[i].summary())
	}
	return rc.EmitEnvelope(summaries, &coscore.Meta{Count: len(summaries)})
}

func runMailRead(rc *coscore.RunContext, _ []string) error {
	if _, err := ResolveProfile(rc, rc.ToolFlag("--profile")); err != nil {
		return err
	}
	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	emails, err := getEmails(rc, client, sess, []string{rc.Args[0]}, readEmailProperties, true)
	if err != nil {
		return err
	}
	if len(emails) == 0 {
		return &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError,
			Message: "no message with id " + rc.Args[0]}
	}
	return rc.EmitText(renderEmail(&emails[0]))
}

func runMailThread(rc *coscore.RunContext, _ []string) error {
	if _, err := ResolveProfile(rc, rc.ToolFlag("--profile")); err != nil {
		return err
	}
	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	accountID := sess.AccountID()
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Thread/get", Args: map[string]any{
			"accountId":  accountID,
			"ids":        []string{rc.Args[0]},
			"properties": []string{"id", "emailIds"},
		}, ID: "c1"},
	})
	if err != nil {
		return err
	}
	var got getThreadResponse
	if len(res) < 1 || decodeInto(res[0].Args, &got) != nil || len(got.List) == 0 {
		return &coscore.CLIError{Code: "not_found", ExitCode: coscore.ExitError,
			Message: "no thread with id " + rc.Args[0]}
	}
	emails, err := getEmails(rc, client, sess, got.List[0].EmailIDs, readEmailProperties, true)
	if err != nil {
		return err
	}
	// Render oldest first: a thread reads like a conversation.
	sort.SliceStable(emails, func(i, j int) bool { return emails[i].SentAt < emails[j].SentAt })
	var b strings.Builder
	for i := range emails {
		if i > 0 {
			b.WriteString("\n---\n\n")
		}
		b.WriteString(renderEmail(&emails[i]))
	}
	return rc.EmitText(b.String())
}

func runMailMailboxes(rc *coscore.RunContext, _ []string) error {
	if _, err := ResolveProfile(rc, rc.ToolFlag("--profile")); err != nil {
		return err
	}
	client, sess, err := liveSession(rc)
	if err != nil {
		return err
	}
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Mailbox/get", Args: map[string]any{
			"accountId":  sess.AccountID(),
			"ids":        nil,
			"properties": []string{"id", "name", "role", "totalEmails", "unreadEmails"},
		}, ID: "c1"},
	})
	if err != nil {
		return err
	}
	var got getMailboxResponse
	if len(res) < 1 || decodeInto(res[0].Args, &got) != nil {
		return &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Mailbox/get response could not be decoded"}
	}
	sort.Slice(got.List, func(i, j int) bool {
		// Inbox leads: it is the mailbox every agent question starts from;
		// the rest follow by name.
		rank := func(r string) int {
			if r == "inbox" {
				return 0
			}
			return 1
		}
		if rank(got.List[i].Role) != rank(got.List[j].Role) {
			return rank(got.List[i].Role) < rank(got.List[j].Role)
		}
		return got.List[i].Name < got.List[j].Name
	})
	data := make([]map[string]any, 0, len(got.List))
	for _, mb := range got.List {
		data = append(data, map[string]any{
			"id": mb.ID, "name": mb.Name, "role": mb.Role,
			"total_emails": mb.TotalEmails, "unread_emails": mb.UnreadEmails,
		})
	}
	return rc.EmitEnvelope(data, &coscore.Meta{Count: len(data)})
}

// getEmails fetches explicit email ids (two-round-trip style; no result
// references), optionally fetching text bodies.
func getEmails(_ *coscore.RunContext, client *Client, sess *Session, ids []string, properties []string, bodies bool) ([]Email, error) {
	args := map[string]any{
		"accountId":  sess.AccountID(),
		"ids":        ids,
		"properties": properties,
	}
	if bodies {
		args["fetchTextBodyValues"] = true
		args["bodyProperties"] = []string{"partId", "type"}
	}
	res, err := client.Request(sess, []string{CapCore, CapMail}, []MethodCall{
		{Name: "Email/get", Args: args, ID: "c1"},
	})
	if err != nil {
		return nil, err
	}
	var got getEmailResponse
	if len(res) < 1 {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "response is missing the Email/get result"}
	}
	if err := decodeInto(res[0].Args, &got); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "Email/get response could not be decoded: " + err.Error()}
	}
	return got.List, nil
}

// renderEmail is the stable text form of one message.
func renderEmail(e *Email) string {
	var b strings.Builder
	fmt.Fprintf(&b, "From: %s\n", displayAddresses(e.From))
	if len(e.To) > 0 {
		fmt.Fprintf(&b, "To: %s\n", displayAddresses(e.To))
	}
	if len(e.Cc) > 0 {
		fmt.Fprintf(&b, "Cc: %s\n", displayAddresses(e.Cc))
	}
	fmt.Fprintf(&b, "Date: %s\n", e.SentAt)
	fmt.Fprintf(&b, "Subject: %s\n", e.Subject)
	if e.unread() {
		b.WriteString("Unread: yes\n")
	}
	b.WriteString("\n")
	b.WriteString(e.textBody())
	return b.String()
}

// textBody joins the message's plain-text parts, first part first.
func (e *Email) textBody() string {
	var parts []string
	for _, p := range e.TextBody {
		if v, ok := e.BodyValues[p.PartID]; ok {
			parts = append(parts, v.Value)
		}
	}
	if len(parts) == 0 {
		return "(no text body)\n"
	}
	return strings.Join(parts, "")
}
