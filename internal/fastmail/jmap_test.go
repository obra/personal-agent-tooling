package fastmail

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The JMAP fixtures mirror the shapes Fastmail's own sample code consumes
// (JMAP-Samples/python3/tiny_jmap_library.py): the session resource
// advertises apiUrl (Fastmail kept the pre-RFC name; baseUrl is the RFC
// 8620 spelling, accepted too) and primaryAccounts keyed by capability.

const sessionFixture = `{
  "username": "jesse@fastmail.example",
  "apiUrl": "/jmap/api/",
  "accounts": {
    "u123": {
      "name": "jesse@fastmail.example",
      "isPersonal": true,
      "isReadOnly": false,
      "accountId": "u123"
    }
  },
  "primaryAccounts": {
    "urn:ietf:params:jmap:mail": "u123",
    "urn:ietf:params:jmap:submission": "u123"
  },
  "capabilities": {
    "urn:ietf:params:jmap:core": {},
    "urn:ietf:params:jmap:mail": {},
    "urn:ietf:params:jmap:submission": {}
  }
}`

func newTestClient(t *testing.T, handler http.Handler) (*Client, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewClient(srv.URL, "test-token"), srv
}

func TestFetchSessionParsesAccountAndAPIURL(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Bearer test-token" {
			t.Errorf("Authorization = %q, want Bearer test-token", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(sessionFixture))
	})
	c, srv := newTestClient(t, mux)

	sess, err := c.FetchSession()
	if err != nil {
		t.Fatalf("FetchSession: %v", err)
	}
	if sess.Username != "jesse@fastmail.example" {
		t.Errorf("Username = %q", sess.Username)
	}
	if sess.AccountID() != "u123" {
		t.Errorf("AccountID() = %q, want u123 (from primaryAccounts)", sess.AccountID())
	}
	if want := srv.URL + "/jmap/api/"; c.apiURL(sess) != want {
		t.Errorf("apiURL = %q, want %q", c.apiURL(sess), want)
	}
	if !sess.HasCapability("urn:ietf:params:jmap:mail") {
		t.Error("session should advertise the mail capability")
	}
}

func TestFetchSessionMapsUnauthorized(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/jmap", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type": "about:blank", "status": 401}`))
	})
	c, _ := newTestClient(t, mux)

	if _, err := c.FetchSession(); err != ErrUnauthorized {
		t.Errorf("FetchSession error = %v, want ErrUnauthorized", err)
	}
}

func TestRequestPostsBatchAndParsesResponses(t *testing.T) {
	var gotBody string
	mux := http.NewServeMux()
	mux.HandleFunc("/jmap/api/", func(w http.ResponseWriter, r *http.Request) {
		buf := make([]byte, r.ContentLength)
		_, _ = r.Body.Read(buf)
		gotBody = string(buf)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
		  "methodResponses": [
		    ["Email/query", {"accountId": "u123", "ids": ["e1", "e2"], "state": "s1"}, "c1"]
		  ]
		}`))
	})
	c, srv := newTestClient(t, mux)
	sess := &Session{APIURL: "/jmap/api/"}

	res, err := c.Request(sess, []string{"urn:ietf:params:jmap:core", "urn:ietf:params:jmap:mail"},
		[]MethodCall{{Name: "Email/query", Args: map[string]any{"accountId": "u123", "filter": map[string]any{"text": "hello"}}, ID: "c1"}})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !strings.Contains(gotBody, `"urn:ietf:params:jmap:mail"`) {
		t.Errorf("request body missing mail capability: %s", gotBody)
	}
	if !strings.Contains(gotBody, `"Email/query"`) || !strings.Contains(gotBody, `"c1"`) {
		t.Errorf("request body missing methodCall: %s", gotBody)
	}
	if len(res) != 1 || res[0].Name != "Email/query" || res[0].ID != "c1" {
		t.Fatalf("parsed responses = %+v", res)
	}
	args, ok := res[0].Args.(map[string]any)
	if !ok {
		t.Fatalf("response args type %T", res[0].Args)
	}
	if ids, _ := args["ids"].([]any); len(ids) != 2 || ids[0] != "e1" {
		t.Errorf("ids = %v", args["ids"])
	}
	_ = srv
}

func TestRequestMethodErrorBecomesCLIError(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/jmap/api/", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{
		  "methodResponses": [["error", {"type": "serverTooBusy"}, "c1"]]
		}`))
	})
	c, _ := newTestClient(t, mux)
	sess := &Session{APIURL: "/jmap/api/"}

	_, err := c.Request(sess, nil, []MethodCall{{Name: "Email/query", Args: map[string]any{}, ID: "c1"}})
	if err == nil {
		t.Fatal("Request should fail on an error method response")
	}
	if !strings.Contains(err.Error(), "serverTooBusy") {
		t.Errorf("error should carry the JMAP error type: %v", err)
	}
}
