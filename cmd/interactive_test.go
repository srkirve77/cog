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
	defer func() {
		os.Setenv("ANTHROPIC_API_KEY", origAnthropic)
		os.Setenv("OPENAI_API_KEY", origOpenAI)
	}()

	os.Unsetenv("ANTHROPIC_API_KEY")
	os.Unsetenv("OPENAI_API_KEY")

	cfg = config.DefaultConfig()
	cfg.Provider = "anthropic"
	cfg.Model = "claude-sonnet-4-20250514"

	provider, err := createProvider()
	if err == nil {
		t.Fatal("expected error for anthropic with no API key, got nil")
	}
	if provider != nil {
		t.Fatal("expected nil provider, got non-nil")
	}
	if err.Error() != "no API key for anthropic (set ANTHROPIC_API_KEY)" {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestCreateProviderAnthropic(t *testing.T) {
	orig := os.Getenv("ANTHROPIC_API_KEY")
	defer os.Setenv("ANTHROPIC_API_KEY", orig)
	os.Setenv("ANTHROPIC_API_KEY", "sk-test-key")

	cfg = config.DefaultConfig()
	cfg.Provider = "anthropic"
	cfg.Model = "claude-sonnet-4-20250514"

	provider, err := createProvider()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if provider == nil {
		t.Fatal("expected non-nil provider")
	}
	if provider.Name() != "anthropic" {
		t.Errorf("expected anthropic provider, got %s", provider.Name())
	}
}

func TestCreateProviderCopilot(t *testing.T) {
	cfg = config.DefaultConfig()
	cfg.Provider = "copilot"
	cfg.Model = "gpt-4o-copilot"

	provider, err := createProvider()
	if err != nil {
		// Copilot might not be available in test environments — that's OK
		t.Logf("copilot provider creation (expected to sometimes fail): %v", err)
		return
	}
	if provider == nil {
		t.Fatal("expected non-nil provider")
	}
	if provider.Name() != "copilot" {
		t.Errorf("expected copilot provider, got %s", provider.Name())
	}
}
