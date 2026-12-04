package coscore

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigDirHonorsOverride(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", "/custom/cos")
	if got := ConfigDir(); got != "/custom/cos" {
		t.Errorf("ConfigDir() = %q, want /custom/cos", got)
	}
}

func TestConfigLoadMissingIsEmpty(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	cfg, err := LoadConfig("cos-test")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.Exists {
		t.Error("Exists must be false when the file is absent")
	}
	if v, ok := cfg.Get("vault_path"); ok {
		t.Errorf("Get on empty config = (%v, true), want absent", v)
	}
}

func TestConfigSetPersistsAndReloads(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	cfg, err := LoadConfig("cos-test")
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if err := cfg.Set("vault_path", "/tmp/vault"); err != nil {
		t.Fatalf("Set: %v", err)
	}
	reloaded, err := LoadConfig("cos-test")
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !reloaded.Exists {
		t.Fatal("Exists must be true after Set")
	}
	if v, ok := reloaded.Get("vault_path"); !ok || v != "/tmp/vault" {
		t.Errorf("Get(vault_path) = (%v, %v), want (/tmp/vault, true)", v, ok)
	}
	// The file must be plain JSON at the documented path.
	raw, err := os.ReadFile(filepath.Join(ConfigDir(), "cos-test", "config.json"))
	if err != nil {
		t.Fatalf("config file missing: %v", err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("config file is not JSON: %v", err)
	}
	if doc["vault_path"] != "/tmp/vault" {
		t.Errorf("config file content wrong: %s", raw)
	}
}

func TestConfigSetJSONValueAndGetString(t *testing.T) {
	t.Setenv("COS_CONFIG_DIR", t.TempDir())
	cfg, _ := LoadConfig("cos-test")
	if err := cfg.Set("max_results", 50); err != nil {
		t.Fatalf("Set int: %v", err)
	}
	if err := cfg.Set("folder_map", map[string]string{"people": "People"}); err != nil {
		t.Fatalf("Set map: %v", err)
	}
	re, _ := LoadConfig("cos-test")
	if v, _ := re.Get("max_results"); v != float64(50) {
		t.Errorf("max_results = %T %v, want 50", v, v)
	}
	if v, _ := re.Get("folder_map"); v.(map[string]any)["people"] != "People" {
		t.Errorf("folder_map wrong: %v", v)
	}
}
