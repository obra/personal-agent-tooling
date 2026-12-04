package vault

import (
	"os"
	"path/filepath"
	"testing"
)

// fixtureVault writes a small representative vault into a temp dir and
// returns its root. Mirrors the real vault's conventions: People/Concepts
// front-matter shapes, README-first folders, Daily Notes with ## Meetings.
func fixtureVault(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"README.md":       "# Test Vault\n",
		"Ideas/README.md": "# Ideas Index\n\n## Active\n\n- [[Active Idea One]]\n",
		"Ideas/Active Idea One.md": `---
title: Active Idea One
date: 2026-03-18
type: idea
status: active
tags: [idea, active]
related: ["[[Concepts/Widget]]"]
---

# Active Idea One

An active idea about [[Concepts/Widget]].
`,
		"Concepts/Widget.md": `---
title: Widget
date: 2026-02-06
type: concept
status: seedling
tags: [concept]
aliases:
  - widget
---

# Widget

A widget concept.
`,
		"People/Jane Doe.md": `---
title: Jane Doe
type: person
status: active
tags: [person]
aliases: [jane@example.com]
---

# Jane Doe

## Context

Met at a conference.

## Mentions

- 2026-01-10 - introduced at [[Concepts/Widget]] review
`,
		"Daily Notes/2026-12-04.md": "\n## Meetings\n- 11:01 - [[Granola/2026-12-04 - Standup|Standup]]\n",
		"Plain.md":                  "# No front matter here\n\nJust text.\n",
		"Subdir/Deep Note.md":       "Deep content\n",
	}
	for rel, content := range files {
		full := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestResolveNoteExactPath(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	rel, err := v.ResolveNote("Concepts/Widget.md")
	if err != nil || rel != "Concepts/Widget.md" {
		t.Fatalf("ResolveNote(exact) = %q, %v", rel, err)
	}
}

func TestResolveNoteByBasename(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	rel, err := v.ResolveNote("Widget")
	if err != nil || rel != "Concepts/Widget.md" {
		t.Fatalf("ResolveNote(basename) = %q, %v; want Concepts/Widget.md", rel, err)
	}
}

func TestResolveNoteByBasenameWithExtension(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	rel, err := v.ResolveNote("Widget.md")
	if err != nil || rel != "Concepts/Widget.md" {
		t.Fatalf("ResolveNote(Widget.md) = %q, %v", rel, err)
	}
}

func TestResolveNoteAmbiguousIsErrorWithCandidates(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.ResolveNote("README")
	if err == nil {
		t.Fatal("ambiguous basename must error")
	}
	if got := err.Error(); !contains(got, "Ideas/README.md") || !contains(got, "README.md") {
		t.Errorf("ambiguity error should list candidates, got %q", got)
	}
}

func TestResolveNoteMissingIsNotFound(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.ResolveNote("Does Not Exist")
	if err == nil || err.Error() == "" {
		t.Fatal("missing note must error")
	}
}

func TestReadNoteRendersLabeledFieldsAndBody(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	note, err := v.ReadNote("Ideas/Active Idea One.md")
	if err != nil {
		t.Fatalf("ReadNote: %v", err)
	}
	text := note.RenderText()
	for _, want := range []string{
		"path: Ideas/Active Idea One.md",
		"title: Active Idea One",
		"date: 2026-03-18",
		"type: idea",
		"status: active",
		"tags: idea, active",
		"related: [[Concepts/Widget]]",
	} {
		if !contains(text, want) {
			t.Errorf("render missing %q in:\n%s", want, text)
		}
	}
	if !contains(text, "An active idea about [[Concepts/Widget]].") {
		t.Errorf("render must include the body verbatim:\n%s", text)
	}
}

func TestEnvelopeDataDistinguishesScalarsFromLists(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	note, err := v.ReadNote("Ideas/Active Idea One.md")
	if err != nil {
		t.Fatalf("ReadNote: %v", err)
	}
	data := note.EnvelopeData()
	fm := data["front_matter"].(map[string]any)
	if fm["title"] != "Active Idea One" {
		t.Errorf("scalar keys must stay scalars in the envelope, title = %v", fm["title"])
	}
	if fm["status"] != "active" {
		t.Errorf("status = %v, want scalar \"active\"", fm["status"])
	}
	tags, ok := fm["tags"].([]string)
	if !ok || len(tags) != 2 {
		t.Errorf("list keys must stay lists, tags = %v (%T)", fm["tags"], fm["tags"])
	}
}

func TestReadNoteWithoutFrontMatter(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	note, err := v.ReadNote("Plain.md")
	if err != nil {
		t.Fatalf("ReadNote: %v", err)
	}
	text := note.RenderText()
	if !contains(text, "path: Plain.md") || !contains(text, "Just text.") {
		t.Errorf("front-matter-less note renders path and body:\n%s", text)
	}
	for _, absent := range []string{"title:", "tags:"} {
		if contains(text, absent) {
			t.Errorf("render should omit absent fields, found %s", absent)
		}
	}
}

func contains(s, sub string) bool {
	return len(s) >= len(sub) && (s == sub || len(s) > 0 && stringsIndex(s, sub) >= 0)
}

func stringsIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func TestResolveNoteAcceptsWikiLinkSyntax(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	for _, input := range []string{
		"[[Widget]]",
		"[[Concepts/Widget]]",
		"[[Concepts/Widget|display name]]",
	} {
		rel, err := v.ResolveNote(input)
		if err != nil || rel != "Concepts/Widget.md" {
			t.Errorf("ResolveNote(%q) = %q, %v; want Concepts/Widget.md", input, rel, err)
		}
	}
}
