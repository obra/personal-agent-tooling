package vault

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/obra/personal-agent-tooling/internal/coscore"
)

// runDoctor checks the vault's health: config, vault dir, local facts doc,
// ripgrep, obsidian-headless, the daily folder, and a live sync probe.
func runDoctor(rc *coscore.RunContext) ([]coscore.Check, error) {
	var checks []coscore.Check
	add := func(c coscore.Check) { checks = append(checks, c) }

	root, cerr := resolveVaultRoot(rc)
	if cerr != nil {
		add(coscore.Check{Name: "vault_path", Status: coscore.CheckFail,
			Detail: "vault path is not configured",
			Fix:    cerr.Hint})
		return checks, nil
	}
	add(coscore.Check{Name: "vault_path", Status: coscore.CheckOK, Detail: root})

	st, err := os.Stat(root)
	switch {
	case err != nil:
		add(coscore.Check{Name: "vault_dir", Status: coscore.CheckFail,
			Detail: "does not exist", Fix: "check the vault path"})
	case !st.IsDir():
		add(coscore.Check{Name: "vault_dir", Status: coscore.CheckFail,
			Detail: "not a directory", Fix: "check the vault path"})
	default:
		add(coscore.Check{Name: "vault_dir", Status: coscore.CheckOK})
	}

	localDoc := filepath.Join(coscore.ConfigDir(), "cos-obsidian-vault", "LOCAL.md")
	if _, err := os.Stat(localDoc); err != nil {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckWarn,
			Detail: "local facts document missing at " + localDoc,
			Fix:    "cp local-docs/cos-obsidian-vault-LOCAL.md " + localDoc + " and fill it in"})
	} else {
		add(coscore.Check{Name: "local_doc", Status: coscore.CheckOK})
	}

	v := &Vault{
		Root:        root,
		DailyFolder: rc.Config.GetString("daily_folder"),
		ObBin:       rc.Config.GetString("ob_bin"),
		RgBin:       rc.Config.GetString("rg_bin"),
	}

	if _, err := exec.LookPath(v.rgBin()); err != nil {
		add(coscore.Check{Name: "ripgrep", Status: coscore.CheckFail,
			Detail: "rg not found on PATH", Fix: "install ripgrep"})
	} else {
		add(coscore.Check{Name: "ripgrep", Status: coscore.CheckOK})
	}

	if _, err := exec.LookPath(v.obBin()); err != nil {
		add(coscore.Check{Name: "ob", Status: coscore.CheckWarn,
			Detail: "obsidian-headless (ob) not found; sync unavailable",
			Fix:    "npm i -g obsidian-headless"})
	} else {
		add(coscore.Check{Name: "ob", Status: coscore.CheckOK})
		if out, serr := v.SyncStatus(); serr != nil {
			add(coscore.Check{Name: "sync_status", Status: coscore.CheckWarn,
				Detail: "sync-status probe failed: " + serr.Error()})
		} else {
			add(coscore.Check{Name: "sync_status", Status: coscore.CheckOK, Detail: out})
		}
	}

	if st, err := os.Stat(filepath.Join(root, v.dailyFolder())); err != nil || !st.IsDir() {
		add(coscore.Check{Name: "daily_folder", Status: coscore.CheckWarn,
			Detail: v.dailyFolder() + "/ does not exist; created on first daily append"})
	} else {
		add(coscore.Check{Name: "daily_folder", Status: coscore.CheckOK})
	}

	return checks, nil
}
