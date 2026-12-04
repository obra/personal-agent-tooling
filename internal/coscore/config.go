package coscore

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// ConfigDir is the kit's configuration root: $COS_CONFIG_DIR, else
// $XDG_CONFIG_HOME/cos, else ~/.config/cos.
func ConfigDir() string {
	if d := os.Getenv("COS_CONFIG_DIR"); d != "" {
		return d
	}
	if x := os.Getenv("XDG_CONFIG_HOME"); x != "" {
		return filepath.Join(x, "cos")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(".config", "cos")
	}
	return filepath.Join(home, ".config", "cos")
}

// Config is one tool's JSON config layer at <ConfigDir>/<tool>/config.json.
// A missing file is an empty config, not an error: doctor reports it.
type Config struct {
	Tool   string
	Path   string
	Exists bool

	data map[string]any
	raw  []byte
}

// LoadConfig reads the tool's config. Absent files yield an empty Config.
func LoadConfig(tool string) (*Config, error) {
	path := filepath.Join(ConfigDir(), tool, "config.json")
	cfg := &Config{Tool: tool, Path: path, data: map[string]any{}}
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &cfg.data); err != nil {
		return nil, fmt.Errorf("%s is not valid JSON: %w", path, err)
	}
	cfg.raw = raw
	cfg.Exists = true
	return cfg, nil
}

// Raw returns the config file's bytes as loaded (nil when absent), so
// domain layers can unmarshal their own structs without re-reading the
// file or re-parsing invalid JSON the dispatcher already rejected.
func (c *Config) Raw() []byte { return c.raw }

// Get returns a config value and whether the key was present.
func (c *Config) Get(key string) (any, bool) {
	v, ok := c.data[key]
	return v, ok
}

// GetString returns a string config value, "" when unset or not a string.
func (c *Config) GetString(key string) string {
	v, ok := c.data[key]
	if !ok {
		return ""
	}
	s, ok := v.(string)
	if !ok {
		return ""
	}
	return s
}

// Set stores a value and persists the whole config as JSON.
func (c *Config) Set(key string, value any) error {
	c.data[key] = value
	if err := os.MkdirAll(filepath.Dir(c.Path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(c.data, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(c.Path, raw, 0o644)
}

// SortedKeys returns the config keys in stable order (for `config show`).
func (c *Config) SortedKeys() []string {
	keys := make([]string, 0, len(c.data))
	for k := range c.data {
		keys = append(keys, k)
	}
	sortStrings(keys)
	return keys
}

// OutputDir is the directory where oversized payloads spill.
func OutputDir(tool string) string {
	return filepath.Join(ConfigDir(), tool, "outputs")
}
