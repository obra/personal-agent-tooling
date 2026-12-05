package search

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

func writeConfig(t *testing.T, instance string) string {
	t.Helper()
	dir := coscore.ConfigDir() + "/cos-search"
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.json"),
		[]byte(`{"instance": "`+instance+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func osDiscard() *os.File { return os.NewFile(0, os.DevNull) }

// Fixtures mirror the SearXNG JSON API shape (docs.searxng.org dev/search_api):
// query, number_of_results, results[], answers[], infoboxes[], suggestions[],
// unresponsive_engines[]. JSON output is disabled by default and must be
// enabled in the instance's settings.yml (search.formats).

const searxngFixture = `{
  "query": "obsidian notes",
  "number_of_results": 250,
  "results": [
    {"url": "https://obsidian.md/", "title": "Obsidian — Sharpen your thinking",
     "content": "A second brain for you.", "engine": "google", "engines": ["google", "bing"],
     "score": 4.2, "category": "general", "publishedDate": null},
    {"url": "https://example.com/guide", "title": "A guide",
     "content": "Thinking in notes.", "engine": "duckduckgo", "score": 1.0, "category": "general"}
  ],
  "answers": ["Obsidian is a note-taking app"],
  "infoboxes": [],
  "suggestions": ["obsidian app"],
  "unresponsive_engines": []
}`

func TestClientSearchSendsFormatAndParsesResults(t *testing.T) {
	var gotQuery url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %q, want /search", r.URL.Path)
		}
		gotQuery = r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(searxngFixture))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL)
	res, err := c.Search(Query{Text: "obsidian notes", Category: "general",
		Language: "en-US", TimeRange: "week"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery.Get("q") != "obsidian notes" || gotQuery.Get("format") != "json" {
		t.Errorf("query params = %v", gotQuery)
	}
	if gotQuery.Get("categories") != "general" || gotQuery.Get("language") != "en-US" ||
		gotQuery.Get("time_range") != "week" {
		t.Errorf("category/language/time_range params = %v", gotQuery)
	}
	if len(res.Results) != 2 || res.Results[0].URL != "https://obsidian.md/" ||
		res.Results[0].Engines[0] != "google" {
		t.Errorf("results = %+v", res.Results)
	}
	if len(res.Answers) != 1 || res.Answers[0] != "Obsidian is a note-taking app" {
		t.Errorf("answers = %v", res.Answers)
	}
}

func TestClientSearchJSONDisabledIsActionable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	t.Cleanup(srv.Close)

	_, err := NewClient(srv.URL).Search(Query{Text: "x"})
	if err == nil {
		t.Fatal("403 must fail")
	}
	ce, ok := err.(*coscore.CLIError)
	if !ok || ce.Code != "formats_disabled" || !strings.Contains(ce.Hint, "settings.yml") {
		t.Errorf("error = %v, want formats_disabled with a settings.yml hint", err)
	}
}

func TestClientSearchNetworkIsTransient(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close() // port gone: connection refused
	_, err := NewClient(srv.URL).Search(Query{Text: "x"})
	ce, ok := err.(*coscore.CLIError)
	if !ok || ce.ExitCode != coscore.ExitTransient {
		t.Errorf("network error = %v, want transient", err)
	}
}

func TestRunCLISearchEmitsEnvelope(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(searxngFixture))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	writeConfig(t, srv.URL)

	var out, errb strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: &errb},
		"web", "search", "obsidian notes", "--category", "web", "--max", "1")
	if exit != 0 || errb.String() != "" {
		t.Fatalf("exit %d stderr %q", exit, errb.String())
	}
	var env struct {
		OK   bool `json:"ok"`
		Data struct {
			Results []map[string]any `json:"results"`
			Answers []string         `json:"answers"`
		} `json:"data"`
		Meta struct{ Count int } `json:"meta"`
	}
	if err := json.Unmarshal([]byte(out.String()), &env); err != nil {
		t.Fatalf("search must be an envelope: %v (%q)", err, out.String())
	}
	if !env.OK || env.Meta.Count != 1 || len(env.Data.Results) != 1 {
		t.Errorf("envelope = %q", out.String())
	}
	if env.Data.Results[0]["url"] != "https://obsidian.md/" {
		t.Errorf("result = %v", env.Data.Results[0])
	}
	if len(env.Data.Answers) != 1 {
		t.Errorf("answers = %v", env.Data.Answers)
	}
}

func TestRunCLISearchWithoutInstanceIsConfigMissing(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: osDiscard()}, "web", "search", "x")
	if exit != coscore.ExitError {
		t.Fatalf("exit %d", exit)
	}
	if !strings.Contains(out.String(), "config_missing") {
		t.Errorf("stdout = %q", out.String())
	}
}

func TestDoctorReportsInstanceAndDoc(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(searxngFixture))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	dir := writeConfig(t, srv.URL)
	if err := os.WriteFile(filepath.Join(dir, "LOCAL.md"), []byte("# local\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	exit := NewTool().Run(&coscore.RunIO{Stdout: &out, Stderr: osDiscard()}, "doctor")
	if exit != 0 {
		t.Fatalf("doctor exit %d: %s", exit, out.String())
	}
	for _, want := range []string{"instance", "local_doc"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("doctor should name the %s check: %q", want, out.String())
		}
	}
}
