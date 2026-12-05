package search

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// NewTool wires the cos-search CLI: web search through a SearXNG instance
// (open source, self-hosted — no API keys, no paid backends).
func NewTool() *coscore.Tool {
	tool := &coscore.Tool{
		Name:  "cos-search",
		About: "Web search through a self-hosted SearXNG instance (open, free, no API keys).",
	}
	web := &coscore.Resource{Name: "web", About: "web search"}
	web.Verbs = []*coscore.Verb{
		{Name: "search", Class: coscore.MachineVerb, About: "search the web (envelope out)",
			MinArgs: 1,
			Flags: []coscore.FlagSpec{
				{Name: "--max", TakesValue: true},
				{Name: "--category", TakesValue: true},
				{Name: "--language", TakesValue: true},
				{Name: "--time-range", TakesValue: true},
				{Name: "--page", TakesValue: true},
			},
			Run: runSearch},
	}
	tool.Resources = []*coscore.Resource{web}
	tool.Doctor = runDoctor
	return tool
}

// runSearch executes one query and emits the envelope: results plus any
// instant answers the engines produced, with the count in meta.
func runSearch(rc *coscore.RunContext, _ []string) error {
	inst, err := requireInstance(rc)
	if err != nil {
		return err
	}
	q := Query{Text: strings.Join(rc.Args, " ")}
	if rc.HasFlag("--category") {
		q.Category = normalizeCategory(rc.FlagOnce("--category"))
	}
	q.Language = rc.FlagOnce("--language")
	q.TimeRange = rc.FlagOnce("--time-range")
	if rc.HasFlag("--page") {
		p, perr := strconv.Atoi(rc.FlagOnce("--page"))
		if perr != nil || p < 1 {
			return coscore.UsageError("--page needs a positive integer")
		}
		q.Page = p
	}
	res, err := NewClient(inst).Search(q)
	if err != nil {
		return err
	}
	results := res.Results
	if rc.HasFlag("--max") {
		n, merr := strconv.Atoi(rc.FlagOnce("--max"))
		if merr != nil || n < 1 {
			return coscore.UsageError("--max needs a positive integer")
		}
		if n < len(results) {
			results = results[:n]
		}
	}
	return rc.EmitEnvelope(map[string]any{
		"results": results,
		"answers": res.Answers,
	}, &coscore.Meta{Count: len(results)})
}

// runDoctor checks the instance config, a live probe, and the local doc.
func runDoctor(rc *coscore.RunContext) ([]coscore.Check, error) {
	var checks []coscore.Check
	add := func(c coscore.Check) { checks = append(checks, c) }

	inst := instanceURL(rc)
	if inst == "" {
		add(coscore.Check{Name: "instance", Status: coscore.CheckFail,
			Detail: "no search instance configured",
			Fix:    "cos-search config set instance http://<host>:<port> — see local-docs/cos-search-LOCAL.md"})
		return checks, nil
	}
	add(coscore.Check{Name: "instance", Status: coscore.CheckOK, Detail: inst})

	if res, err := NewClient(inst).Search(Query{Text: "searxng health probe"}); err != nil {
		add(coscore.Check{Name: "probe", Status: coscore.CheckWarn,
			Detail: err.Error(), Fix: "check the instance is running and has json in settings.yml formats"})
	} else {
		add(coscore.Check{Name: "probe", Status: coscore.CheckOK,
			Detail: strconv.Itoa(len(res.Results)) + " results for a probe query"})
	}

	localDoc := filepath.Join(coscore.ConfigDir(), "cos-search", "LOCAL.md")
	if _, err := os.Stat(localDoc); err != nil {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckWarn,
			Detail: "local facts document missing at " + localDoc,
			Fix:    "cp local-docs/cos-search-LOCAL.md " + localDoc + " and fill it in"})
	} else {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckOK})
	}
	return checks, nil
}
