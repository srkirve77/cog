// Package config provides auth credential storage.
// Credentials are stored in ~/.cog/auth.json matching pi's format:
//
//	{
//	  "anthropic": { "type": "api_key", "key": "sk-ant-..." },
//	  "openai": { "type": "api_key", "key": "sk-..." }
//	}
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
	dir := filepath.Join(home, ".cog")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", fmt.Errorf("create .cog dir: %w", err)
	}
	return filepath.Join(dir, "auth.json"), nil
}

// authEntry represents a single provider credential entry.
type authEntry struct {
	Type string `json:"type"`
	Key  string `json:"key"`
}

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
func StoreAPIKey(provider, key string) error {
	authMu.Lock()
	defer authMu.Unlock()
	auth, err := loadAuth()
	if err != nil {
		return err
	}
	auth[provider] = authEntry{Type: "api_key", Key: key}
	return saveAuth(auth)
}

// LoadAPIKey retrieves a stored API key for the given provider.
// Returns empty string if not found.
func LoadAPIKey(provider string) (string, error) {
	authMu.RLock()
	defer authMu.RUnlock()
	auth, err := loadAuth()
	if err != nil {
		return "", err
	}
	if entry, ok := auth[provider]; ok {
		return entry.Key, nil
	}
	return "", nil
}

// RemoveAPIKey deletes a stored API key.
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
		{Name: "anthropic", Description: "Anthropic Claude (requires API key)", EnvVar: "ANTHROPIC_API_KEY"},
		{Name: "openai", Description: "OpenAI GPT models (requires API key)", EnvVar: "OPENAI_API_KEY"},
		{Name: "copilot", Description: "GitHub Copilot (uses gh CLI auth)", EnvVar: "GITHUB_COPILOT_API_KEY"},
		{Name: "xai", Description: "xAI Grok (requires API key)", EnvVar: "XAI_API_KEY"},
		{Name: "groq", Description: "Groq fast inference (requires API key)", EnvVar: "GROQ_API_KEY"},
		{Name: "openrouter", Description: "OpenRouter multi-model (requires API key)", EnvVar: "OPENROUTER_API_KEY"},
		{Name: "opencode-zen", Description: "OpenCode Zen (requires API key)", EnvVar: "OPENCODE_API_KEY"},
		{Name: "ollama", Description: "Ollama local models (no API key needed)", EnvVar: ""},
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
	case "copilot":
		return os.Getenv("GITHUB_COPILOT_API_KEY")
	case "opencode-zen":
		return os.Getenv("OPENCODE_API_KEY")
	default:
		return os.Getenv(fmt.Sprintf("%s_API_KEY", provider))
	}
}
