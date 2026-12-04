package vault

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSearchFindsMatchesWithRealRipgrep(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	matches, truncated, err := v.Search("Widget", 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if truncated {
		t.Error("no --max means never truncated")
	}
	var got []string
	for _, m := range matches {
		got = append(got, m.Path+":"+strconv.Itoa(m.Line))
	}
	// Line numbers counted from the fixture content: title, heading, related,
	// body link, and the People mention all contain the capital-W name.
	want := []string{
		"Concepts/Widget.md:2",
		"Concepts/Widget.md:11",
		"Ideas/Active Idea One.md:7",
		"Ideas/Active Idea One.md:12",
		"People/Jane Doe.md:17",
	}
	if len(got) != len(want) || !containsAll(got, want) {
		t.Errorf("search must find exactly the Widget mentions, got %v", got)
	}
}

func TestSearchReturnsMatchText(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	matches, _, err := v.Search("An active idea", 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 1 {
		t.Fatalf("want 1 match, got %d", len(matches))
	}
	m := matches[0]
	if m.Path != "Ideas/Active Idea One.md" || m.Text != "An active idea about [[Concepts/Widget]]." {
		t.Errorf("match wrong: %+v", m)
	}
}

func TestSearchNoMatchesIsNotAnError(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	matches, _, err := v.Search("zzz-no-such-term", 0)
	if err != nil {
		t.Fatalf("rg exits 1 on no matches; that is an empty result, not an error: %v", err)
	}
	if len(matches) != 0 {
		t.Errorf("want zero matches, got %v", matches)
	}
}

func TestSearchMaxTruncates(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	// "Widget" matches five lines across three files; a max of 2 truncates.
	matches, truncated, err := v.Search("Widget", 2)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 2 || !truncated {
		t.Errorf("want 2 matches and truncated=true, got %d matches, truncated=%v", len(matches), truncated)
	}
}

func TestSearchSkipsHiddenAndObsidianDirs(t *testing.T) {
	root := fixtureVault(t)
	writeFile(t, root, ".obsidian/app.json", `{"widget": true}`)
	writeFile(t, root, "attachments/widget.md", "widget secret")
	v := &Vault{Root: root}
	matches, _, err := v.Search("widget secret", 0)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(matches) != 1 || matches[0].Path != "attachments/widget.md" {
		t.Errorf("hidden dirs must be skipped, got %+v", matches)
	}
}

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func containsAll(haystack []string, needles []string) bool {
	for _, n := range needles {
		found := false
		for _, h := range haystack {
			if h == n {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
