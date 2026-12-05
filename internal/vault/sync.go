package vault

import (
	"bytes"
	"errors"
	"io/fs"
	"os/exec"
	"strings"
)

// SyncKind classifies a sync failure for the contract's exit-code mapping.
const (
	SyncLocked    = "locked"     // vault lock held: read-only session or another sync
	SyncTransient = "transient"  // upstream hiccup: retry later
	SyncObMissing = "ob-missing" // obsidian-headless not installed
)

// SyncResult reports what ob sync did.
type SyncResult struct {
	Synced bool   `json:"synced"`
	Output string `json:"output"`
}

// SyncFailure is a translated ob failure. Locked and missing-ob are
// permanent for this session; anything else is transient.
type SyncFailure struct {
	Kind   string
	Output string
	Hint   string
}

func (e *SyncFailure) Error() string {
	return "sync failed (" + e.Kind + "): " + e.Output
}

// Permanent reports whether retrying in this session can help.
func (e *SyncFailure) Permanent() bool {
	return e.Kind == SyncLocked || e.Kind == SyncObMissing
}

func (v *Vault) obBin() string {
	if v.ObBin != "" {
		return v.ObBin
	}
	return "ob"
}

// runOb execs ob with the vault path and returns its stdout and stderr
// (trimmed) plus the raw nonzero-exit error, if any. A missing binary maps
// to SyncObMissing here, once, instead of in every caller.
func (v *Vault) runOb(args ...string) (string, string, error) {
	cmd := exec.Command(v.obBin(), args...)
	cmd.Args = append(cmd.Args, "--path", v.Root)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return "", "", &SyncFailure{Kind: SyncObMissing, Output: "ob not found",
				Hint: "install obsidian-headless (npm i -g obsidian-headless) or set ob_bin in cos-obsidian-vault config"}
		}
	}
	return strings.TrimSpace(stdout.String()), strings.TrimSpace(stderr.String()), err
}

// Sync runs the vault's sync (ob sync --path <root>) and translates the
// outcome; ob's raw exit codes never pass through.
func (v *Vault) Sync() (*SyncResult, error) {
	stdout, stderr, runErr := v.runOb("sync")
	if runErr != nil {
		if sf, ok := runErr.(*SyncFailure); ok {
			return nil, sf // already translated (missing ob)
		}
		out := stderr + " " + stdout
		if strings.Contains(out, "Another sync instance is already running") {
			return nil, &SyncFailure{Kind: SyncLocked, Output: out,
				Hint: "sync needs write access to the vault; it fails from read-only or sandboxed sessions — run it from a writable session"}
		}
		return nil, &SyncFailure{Kind: SyncTransient, Output: out,
			Hint: "retry later; if it keeps failing, check the sync log for errors"}
	}
	return &SyncResult{Synced: true, Output: stdout}, nil
}

// SyncStatus runs ob sync-status and passes its configuration output
// through. It is safe in read-only sessions.
func (v *Vault) SyncStatus() (string, error) {
	stdout, stderr, runErr := v.runOb("sync-status")
	if runErr != nil {
		if _, ok := runErr.(*SyncFailure); ok {
			return "", runErr
		}
		return "", &SyncFailure{Kind: SyncTransient, Output: stderr}
	}
	return stdout, nil
}
