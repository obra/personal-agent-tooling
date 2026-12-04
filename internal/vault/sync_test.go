package vault

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeOb writes a script that behaves like obsidian-headless according to
// FAKE_OB_MODE, and points the vault at it.
func fakeOb(t *testing.T, v *Vault) {
	t.Helper()
	dir := t.TempDir()
	script := filepath.Join(dir, "ob")
	content := `#!/bin/sh
case "${FAKE_OB_MODE:-ok}" in
  ok)     echo "Fully synced"; exit 0 ;;
  locked) echo "Another sync instance is already running" >&2; exit 3 ;;
  fail)   echo "connection refused" >&2; exit 1 ;;
  status) echo "Sync configured: remote vault"; exit 0 ;;
esac
`
	if err := os.WriteFile(script, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	v.ObBin = script
}

func TestSyncSuccess(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	fakeOb(t, v)
	res, err := v.Sync()
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !res.Synced || res.Output != "Fully synced" {
		t.Errorf("SyncResult = %+v, want synced with ob's output", res)
	}
}

func TestSyncPassesVaultPath(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	dir := t.TempDir()
	script := filepath.Join(dir, "ob")
	if err := os.WriteFile(script, []byte(`#!/bin/sh
echo "path=$1 pathflag=$2" 
exit 0
`), 0o755); err != nil {
		t.Fatal(err)
	}
	v.ObBin = script
	res, err := v.Sync()
	if err != nil {
		t.Fatalf("Sync: %v", err)
	}
	if !strings.Contains(res.Output, "path=sync pathflag=--path") {
		t.Errorf("ob must be invoked as: ob sync --path <vault>, got %q", res.Output)
	}
}

func TestSyncLockFailureIsPermanent(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	fakeOb(t, v)
	t.Setenv("FAKE_OB_MODE", "locked")
	_, err := v.Sync()
	if err == nil {
		t.Fatal("locked sync must fail")
	}
	sf, ok := err.(*SyncFailure)
	if !ok {
		t.Fatalf("error type = %T, want *SyncFailure", err)
	}
	if sf.Kind != SyncLocked || !sf.Permanent() {
		t.Errorf("lock failure must be kind=locked, permanent, got %+v", sf)
	}
	if !strings.Contains(sf.Hint, "writable") {
		t.Errorf("lock failure hint must explain the writable-session cause, got %q", sf.Hint)
	}
}

func TestSyncGenericFailureIsTransient(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	fakeOb(t, v)
	t.Setenv("FAKE_OB_MODE", "fail")
	_, err := v.Sync()
	sf, ok := err.(*SyncFailure)
	if !ok {
		t.Fatalf("error type = %T, want *SyncFailure", err)
	}
	if sf.Kind != SyncTransient || sf.Permanent() {
		t.Errorf("upstream failure must be kind=transient, not permanent, got %+v", sf)
	}
}

func TestSyncMissingObIsPermanent(t *testing.T) {
	v := &Vault{Root: fixtureVault(t), ObBin: "/nonexistent/ob-xyz"}
	_, err := v.Sync()
	sf, ok := err.(*SyncFailure)
	if !ok {
		t.Fatalf("error type = %T, want *SyncFailure", err)
	}
	if sf.Kind != SyncObMissing || !sf.Permanent() {
		t.Errorf("missing ob must be kind=ob-missing, permanent, got %+v", sf)
	}
}

func TestSyncStatusPassesThrough(t *testing.T) {
	v := &Vault{Root: fixtureVault(t)}
	fakeOb(t, v)
	t.Setenv("FAKE_OB_MODE", "status")
	out, err := v.SyncStatus()
	if err != nil {
		t.Fatalf("SyncStatus: %v", err)
	}
	if !strings.Contains(out, "Sync configured") {
		t.Errorf("sync-status output must pass through, got %q", out)
	}
}
