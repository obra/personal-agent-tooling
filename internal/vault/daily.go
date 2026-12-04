package vault

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DailyNotePath returns the repo-relative path for a date's daily note.
func (v *Vault) DailyNotePath(date string) string {
	return v.dailyFolder() + "/" + date + ".md"
}

// dailyLine formats one daily append entry: "- HH:MM - text".
func dailyLine(clock, text string) string {
	return "- " + clock + " - " + text
}

// DailyAppend appends a timestamped line to a day's note in the daily
// folder, creating the note (with the vault's ## Meetings skeleton) when
// the day has no note yet. time is "HH:MM". One read, one write.
func (v *Vault) DailyAppend(date, clock, text string) (*Note, error) {
	if _, err := time.Parse("2006-01-02", date); err != nil {
		return nil, fmt.Errorf("date %q must be YYYY-MM-DD", date)
	}
	if clock == "" || text == "" {
		return nil, fmt.Errorf("daily append needs a time and text")
	}
	rel := v.DailyNotePath(date)
	line := dailyLine(clock, text)
	full := filepath.Join(v.Root, filepath.FromSlash(rel))
	raw, err := os.ReadFile(full)
	if os.IsNotExist(err) {
		body := "\n## Meetings\n" + line + "\n"
		if werr := os.MkdirAll(filepath.Dir(full), 0o755); werr != nil {
			return nil, werr
		}
		if werr := os.WriteFile(full, []byte(body), 0o644); werr != nil {
			return nil, werr
		}
		fm, parsed, _ := ParseNote([]byte(body))
		return &Note{RelPath: rel, Fm: fm, Body: parsed}, nil
	}
	if err != nil {
		return nil, err
	}

	fm, body, _ := ParseNote(raw)
	grown, aerr := appendUnderHeading(body, "## Meetings", line)
	if aerr != nil {
		if !strings.Contains(aerr.Error(), ErrHeadingNotFound.Error()) {
			return nil, aerr
		}
		// The day has no Meetings section yet: create it at the end, then
		// put the line under it — all in memory, one write.
		if len(body) > 0 && !strings.HasSuffix(string(body), "\n") {
			body = append(body, '\n')
		}
		body = append(body, []byte("\n## Meetings\n")...)
		grown, aerr = appendUnderHeading(body, "## Meetings", line)
		if aerr != nil {
			return nil, aerr
		}
	}
	note, rendered := applyEditsOnlyFm(rel, fm, grown)
	if werr := os.WriteFile(full, rendered, 0o644); werr != nil {
		return nil, werr
	}
	return note, nil
}

// applyEditsOnlyFm re-renders a note whose front matter is unchanged.
func applyEditsOnlyFm(rel string, fm *FrontMatter, body []byte) (*Note, []byte) {
	return &Note{RelPath: rel, Fm: fm, Body: body}, RenderNote(fm, body)
}
