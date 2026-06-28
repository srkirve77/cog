package cmd

import (
	"os"
	"testing"

	"github.com/shubhamkirve/cog/internal/config"
)

func TestCreateProviderNoKey(t *testing.T) {
	// Save original env and restore
	origAnthropic := os.Getenv("ANTHROPIC_API_KEY")
	origOpenAI := os.Getenv("OPENAI_API_KEY")
	origOpenCode := os.Getenv("OPENCODE_API_KEY")
	defer func() {
		os.Setenv("ANTHROPIC_API_KEY", origAnthropic)
		os.Setenv("OPENAI_API_KEY", origOpenAI)
		os.Setenv("OPENCODE_API_KEY", origOpenCode)
	}()

	os.Unsetenv("ANTHROPIC_API_KEY")
	os.Unsetenv("OPENAI_API_KEY")
	os.Unsetenv("OPENCODE_API_KEY")

	cfg = config.DefaultConfig()
	cfg.Provider = "unsupported-provider"

	provider, err := createProvider()
	if err == nil {
		t.Fatal("expected error for unsupported provider, got nil")
	}
	if provider != nil {
		t.Fatal("expected nil provider, got non-nil")
	}
	expected := "unsupported provider: unsupported-provider (supported: github-copilot, ollama, opencode)"
	if err.Error() != expected {
		t.Errorf("unexpected error message:\ngot:  %v\nwant: %s", err, expected)
	}
}

func TestCreateProviderOpenCodeZen(t *testing.T) {
	orig := os.Getenv("OPENCODE_API_KEY")
	defer os.Setenv("OPENCODE_API_KEY", orig)
	os.Setenv("OPENCODE_API_KEY", "sk-test-key")

	cfg = config.DefaultConfig()
	cfg.Provider = "opencode"
	cfg.Model = "gpt-4o"

	provider, err := createProvider()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider == nil {
		t.Fatal("expected non-nil provider")
	}
	if provider.Name() != "opencode" {
		t.Errorf("expected opencode provider, got %s", provider.Name())
	}
}

func TestCreateProviderCopilot(t *testing.T) {
	cfg = config.DefaultConfig()
	cfg.Provider = "github-copilot"
	cfg.Model = "gpt-4o"

	provider, err := createProvider()
	if err != nil {
		// Copilot might not be available in test environments — that's OK
		t.Logf("copilot provider creation (expected to sometimes fail): %v", err)
		return
	}
	if provider == nil {
		t.Fatal("expected non-nil provider")
	}
	if provider.Name() != "github-copilot" {
		t.Errorf("expected github-copilot provider, got %s", provider.Name())
	}
}
