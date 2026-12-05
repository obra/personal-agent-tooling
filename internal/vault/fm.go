// Package vault is cos-obsidian-vault's domain logic: a thin layer over ripgrep and
// the vault's own conventions (YAML front matter subset, wiki-links).
package vault

import (
	"bytes"
	"strings"
)

// FrontMatter is the parsed YAML subset Obsidian vaults actually use:
// scalars, flow lists, and block lists, in their original line order.
// Untouched lines are preserved verbatim so round trips are byte-identical.
type FrontMatter struct {
	Lines []string
}

// ParseNote splits a note into its front matter and body. ok is false when
// the file has no front matter block; fm is nil then.
func ParseNote(raw []byte) (fm *FrontMatter, body []byte, ok bool) {
	s := string(raw)
	if !strings.HasPrefix(s, "---\n") {
		return nil, raw, false
	}
	rest := s[len("---\n"):]
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return nil, raw, false
	}
	fmLines := strings.Split(rest[:end], "\n")
	body = []byte(rest[end+len("\n---"):])
	if len(body) > 0 && body[0] == '\n' {
		body = body[1:]
	}
	return &FrontMatter{Lines: fmLines}, body, true
}

// RenderNote reassembles a note from its front matter and body.
func RenderNote(fm *FrontMatter, body []byte) []byte {
	if fm == nil {
		return body
	}
	var b bytes.Buffer
	b.WriteString("---\n")
	for _, l := range fm.Lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	b.WriteString("---\n")
	b.Write(body)
	return b.Bytes()
}

// keyOf returns the key of a front-matter line, "" when the line is not a
// `key:` entry or is a list child.
func keyOf(line string) string {
	if line == "" || line[0] == ' ' || line[0] == '-' {
		return ""
	}
	key, _, found := strings.Cut(line, ":")
	if !found {
		return ""
	}
	return strings.TrimSpace(key)
}

// isListChild reports whether a line is a block-list item ("- x").
func isListChild(line string) bool {
	return strings.HasPrefix(line, "- ") || strings.TrimSpace(line) == "-"
}

// Get returns a scalar value with surrounding quotes stripped.
func (fm *FrontMatter) Get(key string) string {
	for _, line := range fm.Lines {
		if keyOf(line) != key {
			continue
		}
		_, val, _ := strings.Cut(line, ":")
		val = strings.TrimSpace(val)
		return stripQuotes(val)
	}
	return ""
}

// List returns the items of a flow list (`key: [a, b]`) or block list
// (indented `- item` lines under `key:`). nil when the key is absent.
func (fm *FrontMatter) List(key string) []string {
	var items []string
	inBlock := false
	for _, line := range fm.Lines {
		if keyOf(line) == key {
			_, val, _ := strings.Cut(line, ":")
			val = strings.TrimSpace(val)
			if strings.HasPrefix(val, "[") && strings.HasSuffix(val, "]") {
				return splitFlowList(val[1 : len(val)-1])
			}
			if val != "" {
				return []string{stripQuotes(val)}
			}
			inBlock = true
			continue
		}
		if inBlock {
			if isListChild(strings.TrimSpace(line)) {
				items = append(items, stripQuotes(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "-"))))
			} else {
				inBlock = false
			}
		}
	}
	return items
}

// IsList reports whether the key holds a list (flow or block form) rather
// than a scalar.
func (fm *FrontMatter) IsList(key string) bool {
	for _, line := range fm.Lines {
		if keyOf(line) != key {
			continue
		}
		_, val, _ := strings.Cut(line, ":")
		val = strings.TrimSpace(val)
		return strings.HasPrefix(val, "[") || val == ""
	}
	return false
}

// SetScalar replaces a key's value (dropping any block children it had) or
// appends the key when absent. Other lines are untouched.
func (fm *FrontMatter) SetScalar(key, value string) {
	fm.set(key, []string{key + ": " + value})
}

// SetList replaces a key with a canonical flow list, or appends it.
// Wiki-link values are quoted so commas inside them survive.
func (fm *FrontMatter) SetList(key string, items []string) {
	quoted := make([]string, len(items))
	for i, it := range items {
		quoted[i] = quoteIfNeeded(it)
	}
	fm.set(key, []string{key + ": [" + strings.Join(quoted, ", ") + "]"})
}

// set replaces the lines belonging to key with newLines, or appends them.
func (fm *FrontMatter) set(key string, newLines []string) {
	var out []string
	replaced := false
	skipChildren := false
	for _, line := range fm.Lines {
		if keyOf(line) == key {
			out = append(out, newLines...)
			replaced = true
			skipChildren = true
			continue
		}
		if skipChildren && isListChild(strings.TrimSpace(line)) {
			continue
		}
		skipChildren = false
		out = append(out, line)
	}
	if !replaced {
		out = append(out, newLines...)
	}
	fm.Lines = out
}

// Entry is one canonical front-matter field: either a scalar or a list.
type Entry struct {
	Key    string
	Scalar string
	List   []string
	isList bool
}

// Scalar builds a scalar entry.
func Scalar(key, value string) Entry { return Entry{Key: key, Scalar: value} }

// List builds a flow-list entry.
func List(key string, items []string) Entry { return Entry{Key: key, List: items, isList: true} }

// CanonicalFrontMatter builds the canonical shape for new notes, entries in
// the given order: scalars first (title, date, type, status), then lists
// (tags, related) — matching the vault's surrounding notes.
func CanonicalFrontMatter(entries ...Entry) *FrontMatter {
	fm := &FrontMatter{}
	for _, e := range entries {
		if e.isList {
			fm.SetList(e.Key, e.List)
		} else {
			fm.SetScalar(e.Key, e.Scalar)
		}
	}
	return fm
}

// splitFlowList splits on commas outside quotes; quotes delimit, they are
// not part of the item.
func splitFlowList(s string) []string {
	var items []string
	var cur strings.Builder
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case inQuote != 0:
			if c == inQuote {
				inQuote = 0
				continue
			}
			cur.WriteByte(c)
		case c == '"' || c == '\'':
			inQuote = c
		case c == ',':
			items = append(items, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(c)
		}
	}
	if strings.TrimSpace(cur.String()) != "" || len(items) > 0 {
		items = append(items, strings.TrimSpace(cur.String()))
	}
	return items
}

func stripQuotes(s string) string {
	if len(s) >= 2 && (s[0] == '"' && s[len(s)-1] == '"' || s[0] == '\'' && s[len(s)-1] == '\'') {
		return s[1 : len(s)-1]
	}
	return s
}

func quoteIfNeeded(s string) string {
	if strings.ContainsAny(s, ",[]") && !(strings.HasPrefix(s, `"`) && strings.HasSuffix(s, `"`)) {
		return `"` + s + `"`
	}
	return s
}
