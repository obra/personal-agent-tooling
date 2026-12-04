package vault

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
)

// Match is one search hit.
type Match struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// Search runs ripgrep over the vault and streams matches out until the
// cap, killing rg early instead of buffering the whole result. Paths come
// back relative to the vault root. max > 0 caps the result and reports
// truncation. ripgrep's exit 1 (no matches) is an empty result, not an
// error.
func (v *Vault) Search(query string, max int) ([]Match, bool, error) {
	cmd := exec.Command(v.rgBin(), "--json", "--", query, v.Root)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, false, err
	}

	var matches []Match
	truncated := false
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	for sc.Scan() {
		if max > 0 && len(matches) >= max {
			// Enough collected: stop paying for the rest of the vault.
			truncated = true
			_ = cmd.Process.Kill()
			break
		}
		var ev struct {
			Type string `json:"type"`
			Data struct {
				Path struct {
					Text string `json:"text"`
				} `json:"path"`
				LineNumber int `json:"line_number"`
				Lines      struct {
					Text string `json:"text"`
				} `json:"lines"`
			} `json:"data"`
		}
		if err := json.Unmarshal(sc.Bytes(), &ev); err != nil {
			_ = cmd.Process.Kill()
			return nil, false, fmt.Errorf("unparsable rg event: %w", err)
		}
		if ev.Type != "match" {
			continue
		}
		rel, rerr := filepath.Rel(v.Root, ev.Data.Path.Text)
		if rerr != nil {
			continue
		}
		matches = append(matches, Match{
			Path: filepath.ToSlash(rel),
			Line: ev.Data.LineNumber,
			Text: strings.TrimRight(ev.Data.Lines.Text, "\r\n"),
		})
	}
	_ = sc.Err()

	if werr := cmd.Wait(); werr != nil && !truncated {
		if exitErr, ok := werr.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			return matches, truncated, nil // rg: no matches
		}
		if strings.Contains(stderr.String(), "no files") {
			return matches, truncated, nil
		}
		return nil, false, fmt.Errorf("rg failed: %s", strings.TrimSpace(stderr.String()))
	}
	return matches, truncated, nil
}

func (v *Vault) rgBin() string {
	if v.RgBin != "" {
		return v.RgBin
	}
	return "rg"
}
