package vault

import (
	"os"
	"strings"
	"testing"
)

func TestDailyAppendToExistingNote(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	note, err := v.DailyAppend("2026-12-04", "13:45", "Coffee with the team")
	if err != nil {
		t.Fatalf("DailyAppend: %v", err)
	}
	if note.RelPath != "Daily Notes/2026-12-04.md" {
		t.Errorf("RelPath = %q, want Daily Notes/2026-12-04.md", note.RelPath)
	}
	raw, _ := os.ReadFile(v.Root + "/Daily Notes/2026-12-04.md")
	want := "\n## Meetings\n- 11:01 - [[Granola/2026-12-04 - Standup|Standup]]\n- 13:45 - Coffee with the team\n"
	if string(raw) != want {
		t.Errorf("daily note after append:\n got: %q\nwant: %q", raw, want)
	}
}

func TestDailyAppendCreatesMissingNote(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	_, err := v.DailyAppend("2026-12-05", "09:00", "First thing")
	if err != nil {
		t.Fatalf("DailyAppend to a new day: %v", err)
	}
	raw, _ := os.ReadFile(v.Root + "/Daily Notes/2026-12-05.md")
	want := "\n## Meetings\n- 09:00 - First thing\n"
	if string(raw) != want {
		t.Errorf("new daily note:\n got: %q\nwant: %q", raw, want)
	}
}

func TestDailyAppendRespectsConfiguredFolder(t *testing.T) {
	root := fixtureVault(t)
	if err := os.MkdirAll(root+"/Journal", 0o755); err != nil {
		t.Fatal(err)
	}
	v := &Vault{Root: root, DailyFolder: "Journal"}
	if _, err := v.DailyAppend("2026-12-05", "09:00", "x"); err != nil {
		t.Fatalf("DailyAppend with custom folder: %v", err)
	}
	if _, err := os.Stat(root + "/Journal/2026-12-05.md"); err != nil {
		t.Errorf("daily note must land in the configured folder: %v", err)
	}
}

func TestDailyAppendAddsMeetingsHeadingWhenMissing(t *testing.T) {
	root := fixtureVault(t)
	writeFile(t, root, "Daily Notes/2026-12-06.md", "# A day with other sections\n\n## Tasks\n- stuff\n")
	v := &Vault{Root: root}
	_, err := v.DailyAppend("2026-12-06", "10:00", "Later meeting")
	if err != nil {
		t.Fatalf("DailyAppend: %v", err)
	}
	raw, _ := os.ReadFile(root + "/Daily Notes/2026-12-06.md")
	if !strings.Contains(string(raw), "## Tasks\n- stuff\n\n## Meetings\n- 10:00 - Later meeting\n") {
		t.Errorf("missing ## Meetings must be appended at end, got:\n%s", raw)
	}
}

func TestDailyAppendRejectsBadDate(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	if _, err := v.DailyAppend("not-a-date", "10:00", "x"); err == nil {
		t.Error("a malformed date must be rejected before any file is touched")
	}
	if _, err := v.DailyAppend("2026-13-45", "10:00", "x"); err == nil {
		t.Error("an invalid calendar date must be rejected")
	}
}
