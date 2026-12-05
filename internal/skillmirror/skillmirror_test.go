package skillmirror

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// The .agents/skills directory is a real-file mirror of skills/: evener's
// plugin installer copies every path in a plugin repo and fails on
// symlinks ("not a regular file"), while homedir-manager's
// `merge-children .agents/skills` deploys these children into
// ~/.agents/skills. scripts/bootstrap re-syncs the mirror; these tests
// catch a mirror left stale or symlinked.

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "skills")); err != nil {
		t.Fatalf("repository root not found at %s: %v", root, err)
	}
	return root
}

func TestSkillMirrorHasNoSymlinks(t *testing.T) {
	root := repoRoot(t)
	err := filepath.WalkDir(filepath.Join(root, ".agents", "skills"), func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type()&os.ModeSymlink != 0 {
			t.Errorf("symlink in skill mirror (must be real files): %s", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestSkillMirrorMatchesSkills(t *testing.T) {
	root := repoRoot(t)
	skills := filepath.Join(root, "skills")
	entries, err := os.ReadDir(skills)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if err := equalTrees(filepath.Join(skills, e.Name()), filepath.Join(root, ".agents", "skills", e.Name())); err != nil {
			t.Errorf("mirror of skills/%s is stale (run scripts/bootstrap): %v", e.Name(), err)
		}
	}
}

// equalTrees reports the first way dst differs from src, nil when identical.
func equalTrees(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			if _, err := os.Stat(target); err != nil {
				return err
			}
			return nil
		}
		want, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		got, err := os.ReadFile(target)
		if err != nil {
			return err
		}
		if string(want) != string(got) {
			return fmt.Errorf("content differs at %s", rel)
		}
		return nil
	})
}
