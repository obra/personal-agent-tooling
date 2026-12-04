package vault

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ErrNoteExists is returned when create would overwrite an existing note.
var ErrNoteExists = errors.New("note already exists")

// ErrHeadingNotFound is returned when an append targets a missing section.
var ErrHeadingNotFound = errors.New("heading not found")

// CreateParams describes a note to create.
type CreateParams struct {
	RelPath string
	Title   string
	Date    string
	Type    string
	Status  string
	Tags    []string
	Related []string
	Body    string
}

// CreateNote writes a new note with canonical front matter. The body's
// wiki-links pass through verbatim.
func (v *Vault) CreateNote(p CreateParams) (*Note, error) {
	fm, body, rel, err := v.buildCreate(p)
	if err != nil {
		return nil, err
	}
	full := filepath.Join(v.Root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return nil, err
	}
	if err := os.WriteFile(full, RenderNote(fm, body), 0o644); err != nil {
		return nil, err
	}
	return &Note{RelPath: rel, Fm: fm, Body: body}, nil
}

// DryRunCreate renders what CreateNote would write, without writing.
func (v *Vault) DryRunCreate(p CreateParams) ([]byte, error) {
	fm, body, _, err := v.buildCreate(p)
	if err != nil {
		return nil, err
	}
	return RenderNote(fm, body), nil
}

// buildCreate validates the target and builds the note content.
func (v *Vault) buildCreate(p CreateParams) (*FrontMatter, []byte, string, error) {
	rel := filepath.ToSlash(strings.TrimSpace(p.RelPath))
	full := filepath.Join(v.Root, filepath.FromSlash(rel))
	if _, err := os.Stat(full); err == nil {
		return nil, nil, "", fmt.Errorf("%s: %w", rel, ErrNoteExists)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, nil, "", err
	}
	entries := []Entry{}
	if p.Title != "" {
		entries = append(entries, Scalar("title", p.Title))
	}
	if p.Date != "" {
		entries = append(entries, Scalar("date", p.Date))
	}
	if p.Type != "" {
		entries = append(entries, Scalar("type", p.Type))
	}
	if p.Status != "" {
		entries = append(entries, Scalar("status", p.Status))
	}
	if len(p.Tags) > 0 {
		entries = append(entries, List("tags", p.Tags))
	}
	if len(p.Related) > 0 {
		entries = append(entries, List("related", p.Related))
	}
	fm := CanonicalFrontMatter(entries...)
	body := []byte(p.Body)
	if len(body) > 0 && !bytes.HasSuffix(body, []byte("\n")) {
		body = append(body, '\n')
	}
	return fm, body, rel, nil
}

// UpdateParams describes a note update: front-matter assignments and/or one
// appended line under a heading.
type UpdateParams struct {
	Sets          map[string]string   // scalar keys
	SetLists      map[string][]string // list keys (replaced wholesale)
	AddToList     map[string][]string // list keys (existing kept, new appended once)
	AppendHeading string
	AppendLine    string
}

// UpdateNote applies edits to a note and writes it, preserving every
// front-matter line and body byte it does not touch.
func (v *Vault) UpdateNote(rel string, p UpdateParams) (*Note, error) {
	note, raw, err := v.applyUpdate(rel, p)
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(v.Root, filepath.FromSlash(rel)), raw, 0o644); err != nil {
		return nil, err
	}
	return note, nil
}

// DryRunUpdate renders what UpdateNote would write, without writing.
func (v *Vault) DryRunUpdate(rel string, p UpdateParams) ([]byte, error) {
	_, raw, err := v.applyUpdate(rel, p)
	return raw, err
}

// applyUpdate loads a note, applies the edits, and renders the result.
func (v *Vault) applyUpdate(rel string, p UpdateParams) (*Note, []byte, error) {
	rel = filepath.ToSlash(rel)
	raw, err := os.ReadFile(filepath.Join(v.Root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, nil, err
	}
	fm, body, ok := ParseNote(raw)

	if len(p.Sets) > 0 || len(p.SetLists) > 0 || len(p.AddToList) > 0 {
		if !ok {
			fm = &FrontMatter{}
		}
		for _, k := range sortedKeysOf(p.Sets) {
			fm.SetScalar(k, p.Sets[k])
		}
		for _, k := range sortedKeysOf(p.SetLists) {
			fm.SetList(k, p.SetLists[k])
		}
		for _, k := range sortedKeysOf(p.AddToList) {
			items := fm.List(k)
			seen := map[string]bool{}
			for _, it := range items {
				seen[it] = true
			}
			for _, add := range p.AddToList[k] {
				if !seen[add] {
					items = append(items, add)
					seen[add] = true
				}
			}
			fm.SetList(k, items)
		}
	}

	if p.AppendLine != "" {
		updatedBody, err := appendUnderHeading(body, p.AppendHeading, p.AppendLine)
		if err != nil {
			return nil, nil, err
		}
		body = updatedBody
	}

	return &Note{RelPath: rel, Fm: fm, Body: body}, RenderNote(fm, body), nil
}

// appendUnderHeading inserts line at the end of the section under heading,
// before the next heading or EOF. Empty sections get the line right under
// the heading.
func appendUnderHeading(body []byte, heading, line string) ([]byte, error) {
	if heading == "" {
		return nil, errors.New("append needs --under <heading>")
	}
	lines := strings.SplitAfter(string(body), "\n")
	// lines[i] includes its newline; the last element is "" when body ends in \n
	headingIdx := -1
	for i, l := range lines {
		if strings.TrimRight(l, "\n") == heading {
			headingIdx = i
			break
		}
	}
	if headingIdx < 0 {
		return nil, fmt.Errorf("%q: %w", heading, ErrHeadingNotFound)
	}
	insertAt := headingIdx + 1
	lastNonBlank := -1
	for i := headingIdx + 1; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(strings.TrimSpace(l), "#") {
			break
		}
		if strings.TrimSpace(l) != "" {
			lastNonBlank = i
		}
		insertAt = i + 1
	}
	if lastNonBlank >= 0 {
		insertAt = lastNonBlank + 1
	}
	newLine := line
	if !strings.HasSuffix(newLine, "\n") {
		newLine += "\n"
	}
	lines = append(lines, "")
	copy(lines[insertAt+1:], lines[insertAt:])
	lines[insertAt] = newLine
	return []byte(strings.Join(lines, "")), nil
}

func sortedKeysOf[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
