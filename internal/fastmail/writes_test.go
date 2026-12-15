package fastmail

import (
	"encoding/json"
	"strings"
	"testing"
)

// Mutating verbs: the tier gate refuses read-only profiles before any
// network call; the kit contract gates every mutation behind --yes or
// --dry-run; sends additionally require a send policy that allows them.

const cliProfilesRW = `{
  "server": "%s",
  "token_url": "%s",
  "revoke_url": "%s",
  "default_profile": "rw",
  "profiles": {
    "ro":     {"account": "jesse@fastmail.example", "tier": "read-only"},
    "rw":     {"account": "jesse@fastmail.example", "tier": "read-write", "send_policy": "as-account"},
    "nosend": {"account": "jesse@fastmail.example", "tier": "read-write", "send_policy": "never-send"}
  }
}`

func TestMutatingVerbsRefusedForReadOnly(t *testing.T) {
	srv, rec := newTestServer(t)
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "ro", "mail", "mark-read", "e2", "--yes")
	if exit != 1 {
		t.Fatalf("read-only mutation must exit 1, got %d", exit)
	}
	if rec.findCall("Email/set") != nil {
		t.Error("a refused mutation must not reach the wire")
	}
}

func TestMutatingVerbsRequireApproval(t *testing.T) {
	srv, rec := newTestServer(t)
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw", "mail", "mark-read", "e2")
	if exit != 2 && exit != 1 {
		t.Fatalf("unapproved mutation exit = %d", exit)
	}
	if rec.findCall("Email/set") != nil {
		t.Error("an unapproved mutation must not reach the wire")
	}
}

func TestMutatingDryRunMakesNoCalls(t *testing.T) {
	srv, rec := newTestServer(t)
	stdout, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw", "mail", "mark-read", "e2", "--dry-run")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	if rec.findCall("Email/set") != nil {
		t.Error("dry-run must not reach the wire")
	}
	if !strings.Contains(stdout, "keywords/$seen") {
		t.Errorf("dry-run should print the intended patch: %q", stdout)
	}
}

func TestMarkReadPatchesSeenKeyword(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(call map[string]any) any {
		if call["name"] == "Email/set" {
			return map[string]any{"oldState": "s1", "newState": "s2", "created": map[string]any{}, "notUpdated": map[string]any{}}
		}
		return nil
	}
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw", "mail", "mark-read", "e2", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	set := rec.findCall("Email/set")
	if set == nil {
		t.Fatal("mark-read must post Email/set")
	}
	args, _ := set["args"].(map[string]any)
	update, _ := args["update"].(map[string]any)
	patch, _ := update["e2"].(map[string]any)
	if patch["keywords/$seen"] != true {
		t.Errorf("update patch = %#v, want keywords/$seen true", update)
	}
}

func TestArchivePreservesYearMailboxAndDropsInboxAndTrash(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(call map[string]any) any {
		switch call["name"] {
		case "Email/get":
			return map[string]any{"accountId": "u123",
				"list": []any{map[string]any{
					"id": "e2",
					"mailboxIds": map[string]any{
						"mb-in": true, "mb-y2026": true, "mb-sent": true, "mb-tr": true,
					},
				}}, "notFound": []string{}}
		case "Mailbox/get":
			return map[string]any{"accountId": "u123", "list": []any{
				map[string]any{"id": "mb-in", "name": "Inbox", "role": "inbox"},
				map[string]any{"id": "mb-ar", "name": "Archive", "role": "archive"},
				map[string]any{"id": "mb-tr", "name": "Trash", "role": "trash"},
				map[string]any{"id": "mb-sent", "name": "Sent", "role": "sent"},
				map[string]any{"id": "mb-y2026", "name": "2026", "role": ""},
			}}
		case "Email/set":
			return map[string]any{"oldState": "s1", "newState": "s2",
				"created": map[string]any{}, "notUpdated": map[string]any{}}
		}
		return nil
	}
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw", "mail", "archive", "e2", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	set := rec.findCall("Email/set")
	args, _ := set["args"].(map[string]any)
	update, _ := args["update"].(map[string]any)
	patch, _ := update["e2"].(map[string]any)
	boxes, _ := patch["mailboxIds"].(map[string]any)
	if boxes["mb-ar"] != true {
		t.Errorf("archive must add the archive mailbox: %#v", patch)
	}
	if boxes["mb-y2026"] != true {
		t.Errorf("archive must preserve the year mailbox: %#v", boxes)
	}
	if boxes["mb-sent"] != true {
		t.Errorf("archive must preserve other non-inbox mailboxes: %#v", boxes)
	}
	for _, dropped := range []string{"mb-in", "mb-tr"} {
		if boxes[dropped] != nil {
			t.Errorf("archive must remove %s: %#v", dropped, boxes)
		}
	}
}

func TestTrashMovesToTrashRole(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(call map[string]any) any {
		switch call["name"] {
		case "Email/get":
			return map[string]any{"accountId": "u123",
				"list": []any{jsonRaw(emailE2)}, "notFound": []string{}}
		case "Mailbox/get":
			return map[string]any{"accountId": "u123", "list": []any{
				map[string]any{"id": "mb-in", "name": "Inbox", "role": "inbox"},
				map[string]any{"id": "mb-tr", "name": "Trash", "role": "trash"},
			}}
		case "Email/set":
			return map[string]any{"oldState": "s1", "newState": "s2",
				"created": map[string]any{}, "notUpdated": map[string]any{}}
		}
		return nil
	}
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw", "mail", "trash", "e2", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}
	set := rec.findCall("Email/set")
	args, _ := set["args"].(map[string]any)
	update, _ := args["update"].(map[string]any)
	patch, _ := update["e2"].(map[string]any)
	boxes, _ := patch["mailboxIds"].(map[string]any)
	if boxes["mb-tr"] != true || len(boxes) != 1 {
		t.Errorf("trash must replace mailboxIds with only the trash mailbox: %#v", patch)
	}
}

func TestSendCreatesDraftAndSubmission(t *testing.T) {
	srv, rec := newTestServer(t)
	rec.apiHandler = func(call map[string]any) any {
		switch call["name"] {
		case "Identity/get":
			return map[string]any{"accountId": "u123",
				"list": []any{map[string]any{"id": "id1", "email": "jesse@fastmail.example", "name": "Jesse"}}}
		case "Mailbox/get":
			return map[string]any{"accountId": "u123", "list": []any{
				map[string]any{"id": "mb-in", "name": "Inbox", "role": "inbox"},
				map[string]any{"id": "mb-drafts", "name": "Drafts", "role": "drafts"},
			}}
		case "Email/set":
			return map[string]any{"oldState": "s1", "newState": "s2",
				"created": map[string]any{"d1": map[string]any{"id": "e9"}}, "notUpdated": map[string]any{}}
		case "EmailSubmission/set":
			return map[string]any{"oldState": "s1", "newState": "s2",
				"created": map[string]any{"s1": map[string]any{"id": "sub1"}}, "notCreated": map[string]any{}}
		}
		return nil
	}
	stdout, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "rw",
		"mail", "send", "--to", "dest@example.com", "--subject", "hi", "--body", "yo", "--yes")
	if exit != 0 {
		t.Fatalf("exit %d", exit)
	}

	emailSet := rec.findCall("Email/set")
	if emailSet == nil {
		t.Fatal("send must post Email/set")
	}
	args, _ := emailSet["args"].(map[string]any)
	create, _ := args["create"].(map[string]any)
	draft, _ := create["d1"].(map[string]any)
	if draft["subject"] != "hi" || draft["mailboxIds"].(map[string]any)["mb-drafts"] != true {
		t.Errorf("draft = %#v", draft)
	}
	if draft["keywords"].(map[string]any)["$draft"] != true {
		t.Errorf("draft must carry $draft: %#v", draft["keywords"])
	}
	to, _ := draft["to"].([]any)
	if len(to) != 1 || to[0].(map[string]any)["email"] != "dest@example.com" {
		t.Errorf("draft to = %#v", draft["to"])
	}

	sub := rec.findCall("EmailSubmission/set")
	sargs, _ := sub["args"].(map[string]any)
	if sargs["onSuccessDestroyEmail"] == nil {
		t.Errorf("submission must destroy the sent draft: %#v", sargs)
	}
	screate, _ := sargs["create"].(map[string]any)
	sendIt, _ := screate["s1"].(map[string]any)
	if sendIt["emailId"] != "#d1" || sendIt["identityId"] != "id1" {
		t.Errorf("submission = %#v", screate)
	}
	var env struct {
		OK   bool `json:"ok"`
		Data map[string]any
	}
	if err := json.Unmarshal([]byte(stdout), &env); err != nil || !env.OK {
		t.Errorf("send envelope = %q", stdout)
	}
}

func TestSendRefusedByPolicy(t *testing.T) {
	srv, rec := newTestServer(t)
	_, _, exit := runCLIWithProfile(t, srv, cliProfilesRW, "nosend",
		"mail", "send", "--to", "dest@example.com", "--subject", "hi", "--body", "yo", "--yes")
	if exit != 1 {
		t.Fatalf("never-send must refuse, exit %d", exit)
	}
	if rec.findCall("Email/set") != nil {
		t.Error("a refused send must not reach the wire")
	}

	_, _, exit = runCLIWithProfile(t, srv, cliProfilesRW, "ro",
		"mail", "send", "--to", "dest@example.com", "--subject", "hi", "--body", "yo", "--yes")
	if exit != 1 {
		t.Fatalf("read-only tier must refuse sends, exit %d", exit)
	}
}
