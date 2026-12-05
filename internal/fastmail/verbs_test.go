package fastmail

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// jsonRaw lets fixtures embed whole RFC 8621 objects without re-typing
// them as Go maps.
func jsonRaw(s string) json.RawMessage { return json.RawMessage(s) }

// Query translator: `mail search` speaks a small Gmail-ish syntax mapped
// onto RFC 8621 EmailFilterCondition. Dates are UTCDate (ISO 8601).

func TestParseSearchQueryMapsPrefixes(t *testing.T) {
	f, err := ParseSearchQuery("from:amy to:jesse subject:report hello after:2026-12-01")
	if err != nil {
		t.Fatalf("ParseSearchQuery: %v", err)
	}
	oper, ok := f.(map[string]any)
	if !ok || oper["operator"] != "AND" {
		t.Fatalf("multi-token query should be an AND filter, got %#v", f)
	}
	conds, _ := oper["conditions"].([]any)
	if len(conds) != 5 {
		t.Fatalf("conditions = %#v, want 5", conds)
	}
	want := map[string]string{
		"from":    "amy",
		"to":      "jesse",
		"subject": "report",
		"after":   "2026-12-01T00:00:00Z",
	}
	for _, c := range conds {
		m, _ := c.(map[string]any)
		for k, v := range m {
			if w, ok := want[k]; ok && v != w {
				t.Errorf("%s = %v, want %v", k, v, w)
			}
		}
	}
	var textSeen bool
	for _, c := range conds {
		if m, _ := c.(map[string]any); m["text"] == "hello" {
			textSeen = true
		}
	}
	if !textSeen {
		t.Errorf("free word should become a text condition: %#v", conds)
	}
}

func TestParseSearchQueryBareTextStaysText(t *testing.T) {
	f, err := ParseSearchQuery("quarterly update")
	if err != nil {
		t.Fatal(err)
	}
	m, ok := f.(map[string]any)
	if !ok {
		t.Fatalf("bare text = %#v", f)
	}
	if m["text"] != "quarterly update" || m["operator"] != nil {
		t.Errorf("bare text should be a single text condition, got %#v", m)
	}
}

func TestParseSearchQueryRejectsBadDate(t *testing.T) {
	_, err := ParseSearchQuery("after:not-a-date")
	if err == nil {
		t.Error("an unparseable date must be a usage error")
	}
	ce, ok := err.(*coscore.CLIError)
	if !ok || ce.ExitCode != coscore.ExitUsage {
		t.Errorf("bad date error = %v, want a usage error", err)
	}
}

// The mail verbs run against the in-process JMAP server. Fixtures are
// RFC 8621 shapes; the api handler answers each methodCall by name.

const emailE1 = `{
  "id": "e1", "threadId": "t1", "mailboxIds": {"mb-in": true},
  "keywords": {"$seen": true},
  "from": [{"name": "Amy", "email": "amy@example.com"}],
  "to": [{"email": "jesse@fastmail.example"}],
  "subject": "hello", "sentAt": "2026-12-04T10:00:00Z",
  "preview": "a friendly hello",
  "textBody": [{"partId": "p1", "type": "text/plain"}],
  "bodyValues": {"p1": {"value": "Hello there.\nSecond line.\n"}}
}`

const emailE2 = `{
  "id": "e2", "threadId": "t1", "mailboxIds": {"mb-in": true},
  "keywords": {},
  "from": [{"email": "bob@example.com"}],
  "to": [{"email": "jesse@fastmail.example"}],
  "subject": "RE: hello", "sentAt": "2026-12-04T12:00:00Z",
  "preview": "the reply",
  "textBody": [{"partId": "p1", "type": "text/plain"}],
  "bodyValues": {"p1": {"value": "Replying now.\n"}}
}`

func TestMailSearchQueriesThenFetchesSummaries(t *testing.T) {
	srv, rec := newTestServer(t)
	// Re-arm the api handler with method-aware fixtures.
	rec.apiHandler = func(w map[string]any) any {
		switch w["name"] {
		case "Email/query":
			return map[string]any{"accountId": "u123", "ids": []string{"e1", "e2"}, "state": "s1"}
		case "Email/get":
			return map[string]any{"accountId": "u123",
				"list":  []any{jsonRaw(emailE1), jsonRaw(emailE2)},
				"state": "s2", "notFound": []string{}}
		}
		return nil
	}
	stdout, stderr, exit := runCLI(t, srv, "mail", "search", "from:amy", "--max", "10")
	if exit != 0 || stderr != "" {
		t.Fatalf("exit %d stderr %q", exit, stderr)
	}

	// The posted batch must carry the translated filter and a back-referenced
	// Email/get (one round trip, RFC 8620 §3.7 result references).
	query := rec.findCall("Email/query")
	if query == nil {
		t.Fatal("no Email/query in the posted batch")
	}
	args, _ := query["args"].(map[string]any)
	filter, _ := args["filter"].(map[string]any)
	if filter["from"] != "amy" {
		t.Errorf("filter = %#v, want from=amy", filter)
	}
	if args["limit"] != float64(10) {
		t.Errorf("limit = %#v, want 10", args["limit"])
	}
	get := rec.findCall("Email/get")
	if get == nil {
		t.Fatal("search must fetch the matched emails in the same batch")
	}
	gargs, _ := get["args"].(map[string]any)
	idsRef, _ := gargs["#ids"].(map[string]any)
	if idsRef["resultOf"] != "c1" || idsRef["path"] != "/ids" {
		t.Errorf("Email/get ids reference = %#v, want the query result", idsRef)
	}

	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("search must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || env.Meta.Count != 2 || len(env.Data) != 2 {
		t.Fatalf("envelope = %q", stdout)
	}
	// Newest first (client-side sort: Fastmail's Email/query rejects sort).
	first := env.Data[0]
	if first["id"] != "e2" || first["subject"] != "RE: hello" || first["from"] == "" {
		t.Errorf("summary[0] = %#v", first)
	}
	if first["unread"] != true {
		t.Errorf("e2 lacks $seen, unread should be true: %#v", first)
	}
	if env.Data[1]["id"] != "e1" || env.Data[1]["unread"] != false {
		t.Errorf("summary[1] = %#v", env.Data[1])
	}
}

func TestMailReadRendersStableText(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(w map[string]any) any {
		if w["name"] == "Email/get" {
			return map[string]any{"accountId": "u123",
				"list": []any{jsonRaw(emailE1)}, "state": "s2", "notFound": []string{}}
		}
		return nil
	}
	stdout, _, exit := runCLI(t, srv, "mail", "read", "e1")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	for _, want := range []string{"From: Amy <amy@example.com>", "Subject: hello", "Date: 2026-12-04T10:00:00Z", "Hello there."} {
		if !strings.Contains(stdout, want) {
			t.Errorf("read output should contain %q:\n%s", want, stdout)
		}
	}
	get := rec.findCall("Email/get")
	gargs, _ := get["args"].(map[string]any)
	if gargs["fetchTextBodyValues"] != true {
		t.Errorf("read must fetch text body values: %#v", gargs)
	}
}

func TestMailThreadRendersChronologically(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(w map[string]any) any {
		switch w["name"] {
		case "Thread/get":
			return map[string]any{"accountId": "u123",
				"list": []any{map[string]any{"id": "t1", "emailIds": []string{"e1", "e2"}}}, "state": "s"}
		case "Email/get":
			return map[string]any{"accountId": "u123",
				"list": []any{jsonRaw(emailE2), jsonRaw(emailE1)}, "state": "s2", "notFound": []string{}}
		}
		return nil
	}
	stdout, _, exit := runCLI(t, srv, "mail", "thread", "t1")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	amsterdam := strings.Index(stdout, "hello")
	reply := strings.Index(stdout, "RE: hello")
	if !(strings.Contains(stdout, "From: Amy <amy@example.com>") && strings.Contains(stdout, "From: bob@example.com")) {
		t.Fatalf("thread must render both messages:\n%s", stdout)
	}
	if reply < amsterdam {
		// "RE: hello" (12:00) must come after "hello" (10:00) in the render.
		t.Errorf("thread should render oldest first:\n%s", stdout)
	}
}

func TestMailMailboxesListsRoles(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(w map[string]any) any {
		if w["name"] == "Mailbox/get" {
			return map[string]any{"accountId": "u123",
				"list": []any{
					map[string]any{"id": "mb-in", "name": "Inbox", "role": "inbox", "totalEmails": 42, "unreadEmails": 7},
					map[string]any{"id": "mb-ar", "name": "Archive", "role": "archive", "totalEmails": 100, "unreadEmails": 0},
				},
				"state": "s"}
		}
		return nil
	}
	stdout, _, exit := runCLI(t, srv, "mail", "mailboxes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data []map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("mailboxes must be an envelope: %v (%q)", err, stdout)
	}
	if !env.OK || len(env.Data) != 2 || env.Data[0]["role"] != "inbox" {
		t.Errorf("mailboxes envelope = %q", stdout)
	}
}
