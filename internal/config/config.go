// Package config provides layered configuration loading for cog.
// Precedence: CLI flags > .cog.yaml (project) > ~/.cog/config.yaml (global)
package config

import (
	"fmt"
	"os"
	"path/filepath"

	"gopkg.in/yaml.v3"
)

// Config represents the full cog configuration.
type Config struct {
	// Provider is the LLM provider name (anthropic, openai, google, etc.)
	Provider string `yaml:"provider" json:"provider"`

	// Model is the model identifier (e.g., claude-sonnet-4-20250514)
	Model string `yaml:"model" json:"model"`

	// Thinking level for supported models (off, low, medium, high)
	Thinking string `yaml:"thinking" json:"thinking"`

	// APIKey inline (supports $ENV_VAR expansion). Prefer env vars.
	APIKey string `yaml:"api_key,omitempty" json:"api_key,omitempty"`

	// Tools is the list of built-in tools to enable
	Tools []string `yaml:"tools" json:"tools"`

	// Plugin directories to scan for plugins
	Plugins []string `yaml:"plugins" json:"plugins"`

	// Theme name
	Theme string `yaml:"theme" json:"theme"`

	// Session configuration
	Session SessionConfig `yaml:"session" json:"session"`
}

// SessionConfig controls session persistence behavior.
type SessionConfig struct {
	Dir            string  `yaml:"dir" json:"dir"`
	AutoCompact    bool    `yaml:"auto_compact" json:"auto_compact"`
	CompactThreshold float64 `yaml:"compact_threshold" json:"compact_threshold"`
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	return &Config{
		Provider: "opencode",
		Model:    "big-pickle",
		Thinking: "medium",
		Tools:    []string{"read", "write", "edit", "bash", "grep", "find", "ls"},
		Plugins:  []string{filepath.Join(home, ".cog", "plugins"), ".cog/plugins"},
		Theme:    "dark",
		Session: SessionConfig{
			Dir:              filepath.Join(home, ".cog", "sessions"),
			AutoCompact:      true,
			CompactThreshold: 0.85,
		},
	}
}

// Load loads and merges config from global and project files.
// Returns the merged config, with project overriding global.
func Load() (*Config, error) {
	cfg := DefaultConfig()

	// 1. Load global config
	home, err := os.UserHomeDir()
	if err == nil {
		globalPath := filepath.Join(home, ".cog", "config.yaml")
		if err := loadFile(globalPath, cfg); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("global config: %w", err)
		}
	}

	// 2. Load project config
	wd, err := os.Getwd()
	if err == nil {
		projectPath := filepath.Join(wd, ".cog.yaml")
		if err := loadFile(projectPath, cfg); err != nil && !os.IsNotExist(err) {
			return nil, fmt.Errorf("project config: %w", err)
		}
	}

	// 3. Expand env vars in API key
	if cfg.APIKey != "" {
		cfg.APIKey = os.ExpandEnv(cfg.APIKey)
	}

	// 4. Load persistent settings from ~/.cog-cli/agent/settings.json
	//    (applied here so CLI flags in ApplyFlags can override)
	if s, err := LoadSettings(); err == nil && s.ThinkingMode != "" {
		cfg.Thinking = s.ThinkingMode
	}

	// 4. Resolve plugin dirs
	var resolved []string
	for _, d := range cfg.Plugins {
		d = os.ExpandEnv(d)
		if len(d) > 0 && d[0] == '~' {
			home, _ := os.UserHomeDir()
			d = filepath.Join(home, d[1:])
		}
		resolved = append(resolved, d)
	}
	cfg.Plugins = resolved

	return cfg, nil
}

// loadFile reads a YAML file into the config, merging with existing values.
func loadFile(path string, cfg *Config) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	dec := yaml.NewDecoder(f)
	dec.KnownFields(false)
	return dec.Decode(cfg)
}

// ResolveAPIKey returns the API key from config or environment.
func (c *Config) ResolveAPIKey(provider string) string {
	if c.APIKey != "" {
		return c.APIKey
	}
	switch provider {
	case "anthropic":
		return os.Getenv("ANTHROPIC_API_KEY")
	case "openai":
		return os.Getenv("OPENAI_API_KEY")
	case "google":
		return os.Getenv("GOOGLE_API_KEY")
	case "groq":
		return os.Getenv("GROQ_API_KEY")
	case "xai":
		return os.Getenv("XAI_API_KEY")
	case "github-copilot", "copilot":
		// Copilot can auth via gh CLI — env var is optional
		return os.Getenv("GITHUB_COPILOT_API_KEY")
	case "opencode", "opencode-zen":
		return os.Getenv("OPENCODE_API_KEY")
	default:
		return os.Getenv(fmt.Sprintf("%s_API_KEY", provider))
	}
}
