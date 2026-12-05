package search

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// Query is one SearXNG search request. Category is a SearXNG category name
// ("general", "news", "images", "it", ...); the CLI maps agent-friendly
// names before they get here.
type Query struct {
	Text      string
	Category  string
	Language  string
	TimeRange string // day | week | month | year
	Page      int
}

// Result is one SearXNG search result.
type Result struct {
	URL      string   `json:"url"`
	Title    string   `json:"title"`
	Content  string   `json:"content"`
	Engine   string   `json:"engine"`
	Engines  []string `json:"engines"`
	Score    float64  `json:"score"`
	Category string   `json:"category"`
}

// Results is the parsed SearXNG response.
type Results struct {
	Query               string   `json:"query"`
	NumberOfResults     int      `json:"number_of_results"`
	Results             []Result `json:"results"`
	Answers             []string `json:"answers"`
	Suggestions         []string `json:"suggestions"`
	UnresponsiveEngines []any    `json:"unresponsive_engines"`
}

// Client talks to a SearXNG instance's JSON API.
type Client struct {
	instance string
	http     *http.Client
}

// NewClient builds a client for an instance root (e.g. http://127.0.0.1:8888).
func NewClient(instance string) *Client {
	return &Client{instance: instance, http: &http.Client{Timeout: 30 * time.Second}}
}

// Search runs one query against the instance. A 403 means the instance has
// not enabled the JSON output format; anything connection-shaped is
// transient (self-hosted instances restart; public instances rate-limit).
func (c *Client) Search(q Query) (*Results, error) {
	params := url.Values{}
	params.Set("q", q.Text)
	params.Set("format", "json")
	if q.Category != "" {
		params.Set("categories", q.Category)
	}
	if q.Language != "" {
		params.Set("language", q.Language)
	}
	if q.TimeRange != "" {
		params.Set("time_range", q.TimeRange)
	}
	if q.Page > 1 {
		params.Set("pageno", strconv.Itoa(q.Page))
	}
	resp, err := c.http.Get(c.instance + "/search?" + params.Encode())
	if err != nil {
		return nil, &coscore.CLIError{Code: "network", ExitCode: coscore.ExitTransient,
			Message: "cannot reach the search instance: " + err.Error(), Retryable: true}
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusForbidden:
		return nil, &coscore.CLIError{Code: "formats_disabled", ExitCode: coscore.ExitError,
			Message: "the search instance refused the JSON format (HTTP 403)",
			Hint:    "enable json in the instance's settings.yml: search: formats: [html, json]"}
	case resp.StatusCode != http.StatusOK:
		return nil, &coscore.CLIError{Code: "api_error", ExitCode: coscore.ExitError,
			Message: "search instance returned " + resp.Status}
	}
	var out Results
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&out); err != nil {
		return nil, &coscore.CLIError{Code: "protocol", ExitCode: coscore.ExitError,
			Message: "search response is not valid JSON: " + err.Error()}
	}
	return &out, nil
}

// instanceURL reads the configured instance; empty when unconfigured.
func instanceURL(rc *coscore.RunContext) string {
	if rc != nil && rc.Config != nil {
		return rc.Config.GetString("instance")
	}
	return ""
}

// requireInstance returns the configured instance or a truthful error that
// teaches the fix.
func requireInstance(rc *coscore.RunContext) (string, error) {
	inst := instanceURL(rc)
	if inst == "" {
		return "", &coscore.CLIError{Code: "config_missing", ExitCode: coscore.ExitError,
			Message: "no search instance configured",
			Hint:    "cos-search config set instance http://<host>:<port> — see local-docs/cos-search-LOCAL.md for the shape"}
	}
	return inst, nil
}

// categoryAliases maps agent-friendly category names onto SearXNG's.
var categoryAliases = map[string]string{
	"web": "general",
}

func normalizeCategory(name string) string {
	if mapped, ok := categoryAliases[name]; ok {
		return mapped
	}
	return name
}

var _ = fmt.Sprintf
