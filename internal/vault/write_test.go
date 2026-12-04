package vault

import (
	"errors"
	"os"
	"strings"
	"testing"
)

func TestCreateNoteWritesCanonicalFile(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	note, err := v.CreateNote(CreateParams{
		RelPath: "Concepts/Fresh Concept.md",
		Title:   "Fresh Concept",
		Date:    "2026-12-04",
		Type:    "concept",
		Status:  "seedling",
		Tags:    []string{"concept", "fresh"},
		Related: []string{"[[Concepts/Widget]]"},
		Body:    "A new concept linking to [[Concepts/Widget]].",
	})
	if err != nil {
		t.Fatalf("CreateNote: %v", err)
	}
	if note.RelPath != "Concepts/Fresh Concept.md" {
		t.Errorf("RelPath = %q", note.RelPath)
	}
	raw, _ := os.ReadFile(v.Root + "/Concepts/Fresh Concept.md")
	want := "---\ntitle: Fresh Concept\ndate: 2026-12-04\ntype: concept\nstatus: seedling\n" +
		"tags: [concept, fresh]\nrelated: [\"[[Concepts/Widget]]\"]\n---\n" +
		"A new concept linking to [[Concepts/Widget]].\n"
	if string(raw) != want {
		t.Errorf("created file:\n got: %q\nwant: %q", raw, want)
	}
}

func TestCreateNoteMakesMissingFolders(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.CreateNote(CreateParams{RelPath: "Inbox/New Thing.md", Title: "New Thing", Body: "x"})
	if err != nil {
		t.Fatalf("CreateNote into new folder: %v", err)
	}
	if _, err := os.Stat(v.Root + "/Inbox/New Thing.md"); err != nil {
		t.Errorf("folder must be created on demand: %v", err)
	}
}

func TestCreateNoteRefusesExisting(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.CreateNote(CreateParams{RelPath: "Plain.md", Title: "Plain"})
	if !errors.Is(err, ErrNoteExists) {
		t.Fatalf("overwriting an existing note must fail with ErrNoteExists, got %v", err)
	}
}

func TestUpdateNoteSetsScalarPreservingEverythingElse(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	before, _ := os.ReadFile(v.Root + "/Ideas/Active Idea One.md")
	_, err := v.UpdateNote("Ideas/Active Idea One.md", UpdateParams{Sets: map[string]string{"status": "built"}})
	if err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/Ideas/Active Idea One.md")
	if !strings.Contains(string(after), "status: built") {
		t.Errorf("status must be updated, got:\n%s", after)
	}
	if strings.Count(string(after), "\n") != strings.Count(string(before), "\n") {
		t.Errorf("line count must not change.\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if !strings.Contains(string(after), "An active idea about [[Concepts/Widget]].") {
		t.Errorf("body must be untouched:\n%s", after)
	}
}

func TestUpdateNoteSetsList(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("Concepts/Widget.md", UpdateParams{SetLists: map[string][]string{"tags": {"concept", "updated"}}})
	if err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/Concepts/Widget.md")
	if !strings.Contains(string(after), "tags: [concept, updated]") {
		t.Errorf("tags list must be rewritten, got:\n%s", after)
	}
	if !strings.Contains(string(after), "aliases:") {
		t.Errorf("unrelated fields must survive, got:\n%s", after)
	}
}

func TestUpdateNoteCreatesFrontMatterWhenAbsent(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("Plain.md", UpdateParams{Sets: map[string]string{"type": "reference"}})
	if err != nil {
		t.Fatalf("UpdateNote on a note without front matter: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/Plain.md")
	if !strings.HasPrefix(string(after), "---\ntype: reference\n---\n") {
		t.Errorf("front matter must be created at top, got:\n%s", after)
	}
	if !strings.Contains(string(after), "Just text.") {
		t.Errorf("body must survive, got:\n%s", after)
	}
}

func TestUpdateNoteAppendsUnderHeading(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("People/Jane Doe.md", UpdateParams{AppendHeading: "## Mentions", AppendLine: "- 2026-12-04 - said hello"})
	if err != nil {
		t.Fatalf("UpdateNote append: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/People/Jane Doe.md")
	if !strings.Contains(string(after), "- 2026-01-10 - introduced at [[Concepts/Widget]] review\n- 2026-12-04 - said hello\n") {
		t.Errorf("line must append at section end, got:\n%s", after)
	}
}

func TestUpdateNoteAppendsUnderHeadingBeforeNextHeading(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("People/Jane Doe.md", UpdateParams{AppendHeading: "## Context", AppendLine: "- more context"})
	if err != nil {
		t.Fatalf("UpdateNote append: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/People/Jane Doe.md")
	if !strings.Contains(string(after), "Met at a conference.\n- more context\n\n## Mentions") {
		t.Errorf("append must land inside the section, got:\n%s", after)
	}
}

func TestUpdateNoteAppendMissingHeadingErrors(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("Plain.md", UpdateParams{AppendHeading: "## No Such Heading", AppendLine: "x"})
	if err == nil || !errors.Is(err, ErrHeadingNotFound) {
		t.Fatalf("missing heading must fail with ErrHeadingNotFound, got %v", err)
	}
}

func TestUpdateNoteAddToListAppendsUnique(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("Ideas/Active Idea One.md", UpdateParams{
		AddToList: map[string][]string{"related": {"[[Concepts/Widget]]", "[[Concepts/New Link]]"}},
	})
	if err != nil {
		t.Fatalf("UpdateNote AddToList: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/Ideas/Active Idea One.md")
	// existing link kept once, new one appended, order preserved
	var relatedLine string
	for _, l := range strings.Split(string(after), "\n") {
		if strings.HasPrefix(l, "related:") {
			relatedLine = l
		}
	}
	if relatedLine != `related: ["[[Concepts/Widget]]", "[[Concepts/New Link]]"]` {
		t.Errorf("AddToList must append-unique, got: %s", relatedLine)
	}
}

func TestUpdateNoteAddToListCreatesKey(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.UpdateNote("Concepts/Widget.md", UpdateParams{
		AddToList: map[string][]string{"related": {"[[Ideas/Active Idea One]]"}},
	})
	if err != nil {
		t.Fatalf("UpdateNote AddToList new key: %v", err)
	}
	after, _ := os.ReadFile(v.Root + "/Concepts/Widget.md")
	if !strings.Contains(string(after), `related: ["[[Ideas/Active Idea One]]"]`) {
		t.Errorf("AddToList must create the key when absent: %s", after)
	}
}
