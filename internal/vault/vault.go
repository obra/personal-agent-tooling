package vault

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoteNotFound is returned when a note does not exist.
var ErrNoteNotFound = errors.New("note not found")

// AmbiguityError reports multiple notes matching one bare name.
type AmbiguityError struct{ Candidates []string }

func (e *AmbiguityError) Error() string {
	return "multiple notes match: " + strings.Join(e.Candidates, ", ")
}

// Vault is a handle on one Obsidian vault root.
type Vault struct {
	Root        string
	DailyFolder string // default "Daily Notes"
	ObBin       string // default "ob"
	RgBin       string // default "rg"
}

func (v *Vault) dailyFolder() string {
	if v.DailyFolder != "" {
		return v.DailyFolder
	}
	return "Daily Notes"
}

// ResolveNote maps a path, basename, or wiki-link target ([[Name]],
// [[path/Name]], [[Name|display]]) to one note's repo-relative path.
func (v *Vault) ResolveNote(nameOrPath string) (string, error) {
	name := strings.TrimSpace(nameOrPath)
	// wiki-link syntax: strip [[ ]], drop the |display part
	name = strings.TrimSuffix(strings.TrimPrefix(name, "[["), "]]")
	if i := strings.Index(name, "|"); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	name = strings.TrimSpace(name)
	if strings.Contains(name, "/") || strings.Contains(name, string(filepath.Separator)) {
		for _, cand := range []string{name, name + ".md"} {
			if v.noteExists(cand) {
				return filepath.ToSlash(filepath.Clean(cand)), nil
			}
		}
		return "", fmt.Errorf("%q: %w", name, ErrNoteNotFound)
	}
	var matches []string
	err := v.walkNotes(func(rel string) {
		base := filepath.Base(rel)
		if base == name || strings.TrimSuffix(base, ".md") == name {
			matches = append(matches, rel)
		}
	})
	if err != nil {
		return "", err
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("%q: %w", name, ErrNoteNotFound)
	case 1:
		return matches[0], nil
	default:
		return "", &AmbiguityError{Candidates: matches}
	}
}

func (v *Vault) noteExists(rel string) bool {
	st, err := os.Stat(filepath.Join(v.Root, rel))
	return err == nil && !st.IsDir()
}

// walkNotes visits every .md file under the vault root (skipping hidden and
// .obsidian directories). filepath.WalkDir yields lexical order, which keeps
// resolution stable.
func (v *Vault) walkNotes(visit func(rel string)) error {
	return filepath.WalkDir(v.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != v.Root && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(d.Name(), ".md") {
			rel, rerr := filepath.Rel(v.Root, path)
			if rerr != nil {
				return rerr
			}
			visit(filepath.ToSlash(rel))
		}
		return nil
	})
}

// Note is one parsed vault note.
type Note struct {
	RelPath string
	Fm      *FrontMatter
	Body    []byte
}

// ReadNote loads and parses a note by its repo-relative path.
func (v *Vault) ReadNote(rel string) (*Note, error) {
	raw, err := os.ReadFile(filepath.Join(v.Root, rel))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("%q: %w", rel, ErrNoteNotFound)
		}
		return nil, err
	}
	fm, body, _ := ParseNote(raw)
	return &Note{RelPath: rel, Fm: fm, Body: body}, nil
}

// RenderText renders the note for the text channel: stable field labels,
// present fields only, then a separator and the body verbatim.
func (n *Note) RenderText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "path: %s\n", n.RelPath)
	if n.Fm != nil {
		for _, key := range n.Fm.Keys() {
			fmt.Fprintf(&b, "%s: %s\n", key, n.FieldValue(key))
		}
	}
	b.WriteString("---\n")
	b.Write(n.Body)
	return b.String()
}

// EnvelopeData is the JSON shape of a note for the machine channel.
func (n *Note) EnvelopeData() map[string]any {
	data := map[string]any{"path": n.RelPath}
	if n.Fm != nil {
		fm := map[string]any{}
		for _, key := range n.Fm.Keys() {
			if n.Fm.IsList(key) {
				fm[key] = n.Fm.List(key)
			} else {
				fm[key] = n.Fm.Get(key)
			}
		}
		data["front_matter"] = fm
	}
	data["body"] = string(n.Body)
	return data
}

// FieldValue renders one front-matter field for text output.
func (n *Note) FieldValue(key string) string {
	if list := n.Fm.List(key); list != nil {
		return strings.Join(list, ", ")
	}
	return n.Fm.Get(key)
}

// Keys returns the front-matter keys in file order, nil without front matter.
func (fm *FrontMatter) Keys() []string {
	var keys []string
	for _, line := range fm.Lines {
		if k := keyOf(line); k != "" {
			keys = append(keys, k)
		}
	}
	return keys
}
