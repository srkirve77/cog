// Package config provides auth credential storage and global settings.
// Credentials are stored in ~/.cog-cli/agent/auth.json:
//
//	{
//	  "github-copilot": {
//	    "type": "oauth",
//	    "refresh": "ghu_...",
//	    "access": "tid=...",
//	    "expires": 1782653402000,
//	    "availableModelIds": ["claude-sonnet-4.6", ...]
//	  },
//	  "openai": {
//	    "type": "api_key",
//	    "key": "sk-proj-..."
//	  },
//	  "opencode": {
//	    "type": "api_key",
//	    "key": "sk-..."
//	  }
//	}
//
// Global settings (shared across providers/models) are stored in
// ~/.cog-cli/agent/settings.json.

package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// authFilePath returns the path to the auth file.
func authFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dir := filepath.Join(home, ".cog-cli", "agent")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create .cog-cli/agent dir: %w", err)
	}
	return filepath.Join(dir, "auth.json"), nil
}

// authEntry can hold either an api_key entry or an oauth entry.
// It uses a dynamic map to support both formats.
type authEntry map[string]any

// authFile is the on-disk structure.
type authFile map[string]authEntry

var (
	authMu sync.RWMutex
)

// loadAuth reads the auth file.
func loadAuth() (authFile, error) {
	path, err := authFilePath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return make(authFile), nil
		}
		return nil, fmt.Errorf("read auth: %w", err)
	}
	var auth authFile
	if err := json.Unmarshal(data, &auth); err != nil {
		// Corrupt file — start fresh
		return make(authFile), nil
	}
	return auth, nil
}

// saveAuth writes the auth file.
func saveAuth(auth authFile) error {
	path, err := authFilePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(auth, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal auth: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write auth: %w", err)
	}
	return nil
}

// StoreAPIKey saves an API key for the given provider.
// The provider name is the key in the auth JSON (e.g. "github-copilot", "opencode").
func StoreAPIKey(provider, key string) error {
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := loadAuth()
	if err != nil {
		return err
	}
	auth[provider] = authEntry{"type": "api_key", "key": key}
	return saveAuth(auth)
}

// StoreOAuthTokens saves OAuth tokens for a provider (e.g. github-copilot).
func StoreOAuthTokens(provider, refreshToken, accessToken string, expires int64, modelIDs []string) error {
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := loadAuth()
	if err != nil {
		return err
	}
	entry := authEntry{
		"type":    "oauth",
		"refresh": refreshToken,
		"access":  accessToken,
		"expires": expires,
	}
	if len(modelIDs) > 0 {
		entry["availableModelIds"] = modelIDs
	}
	auth[provider] = entry
	return saveAuth(auth)
}

// LoadAPIKey retrieves a stored API key for the given provider.
// Returns empty string if not found or not an api_key type.
func LoadAPIKey(provider string) (string, error) {
	authMu.RLock()
	defer authMu.RUnlock()
	auth, err := loadAuth()
	if err != nil {
		return "", err
	}
	if entry, ok := auth[provider]; ok {
		if t, _ := entry["type"].(string); t == "api_key" {
			if k, _ := entry["key"].(string); k != "" {
				return k, nil
			}
		}
	}
	return "", nil
}

// LoadOAuthTokens retrieves stored OAuth tokens for a provider.
func LoadOAuthTokens(provider string) (refresh, access string, expires int64, modelIDs []string, ok bool) {
	authMu.RLock()
	defer authMu.RUnlock()
	auth, err := loadAuth()
	if err != nil {
		return "", "", 0, nil, false
	}
	entry, found := auth[provider]
	if !found {
		return "", "", 0, nil, false
	}
	if t, _ := entry["type"].(string); t != "oauth" {
		return "", "", 0, nil, false
	}
	refresh, _ = entry["refresh"].(string)
	access, _ = entry["access"].(string)
	expiresF, _ := entry["expires"].(float64)
	expires = int64(expiresF)
	if mids, ok := entry["availableModelIds"].([]any); ok {
		for _, m := range mids {
			if s, ok := m.(string); ok {
				modelIDs = append(modelIDs, s)
			}
		}
	}
	return refresh, access, expires, modelIDs, true
}

// RemoveAPIKey deletes a stored credential entry.
func RemoveAPIKey(provider string) error {
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := loadAuth()
	if err != nil {
		return err
	}
	delete(auth, provider)
	return saveAuth(auth)
}

// ListStoredProviders returns all providers with stored credentials.
func ListStoredProviders() ([]string, error) {
	authMu.RLock()
	defer authMu.RUnlock()
	auth, err := loadAuth()
	if err != nil {
		return nil, err
	}
	providers := make([]string, 0, len(auth))
	for p := range auth {
		providers = append(providers, p)
	}
	return providers, nil
}

// KnownProviders returns the list of all supported providers with descriptions.
type ProviderInfo struct {
	Name        string
	Description string
	EnvVar      string
}

func KnownProviders() []ProviderInfo {
	return []ProviderInfo{
		{Name: "github-copilot", Description: "GitHub Copilot (uses OAuth)", EnvVar: "GITHUB_COPILOT_API_KEY"},
		{Name: "ollama", Description: "Ollama local models (no API key needed)", EnvVar: ""},
		{Name: "opencode", Description: "OpenCode Zen (requires API key)", EnvVar: "OPENCODE_API_KEY"},
	}
}

// ResolveAPIKeyWithAuth tries env vars first, then auth.json.
func (c *Config) ResolveAPIKeyWithAuth(provider string) string {
	// 1. Config inline key
	if c.APIKey != "" {
		return c.APIKey
	}
	// 2. Environment variable
	key := resolveEnvKey(provider)
	if key != "" {
		return key
	}
	// 3. Auth file
	stored, _ := LoadAPIKey(provider)
	return stored
}

func resolveEnvKey(provider string) string {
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
		return os.Getenv("GITHUB_COPILOT_API_KEY")
	case "opencode", "opencode-zen":
		return os.Getenv("OPENCODE_API_KEY")
	default:
		return os.Getenv(fmt.Sprintf("%s_API_KEY", provider))
	}
}

// SettingsFilePath returns the path to the settings file.
func SettingsFilePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home dir: %w", err)
	}
	dir := filepath.Join(home, ".cog-cli", "agent")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create .cog-cli/agent dir: %w", err)
	}
	return filepath.Join(dir, "settings.json"), nil
}

// Settings holds global settings shared across providers and models.
type Settings struct {
	ThinkingMode string `json:"thinkingMode"`
}

// LoadSettings reads global settings from ~/.cog-cli/agent/settings.json.
// Returns default settings if the file doesn't exist or is corrupt.
func LoadSettings() (*Settings, error) {
	path, err := SettingsFilePath()
	if err != nil {
		return &Settings{}, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &Settings{}, nil
		}
		return &Settings{}, nil
	}
	var s Settings
	if err := json.Unmarshal(data, &s); err != nil {
		return &Settings{}, nil
	}
	return &s, nil
}

// SaveSettings persists global settings to ~/.cog-cli/agent/settings.json.
func SaveSettings(s *Settings) error {
	path, err := SettingsFilePath()
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal settings: %w", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}
