package command

import (
	"context"
	"fmt"
	"strings"

	"github.com/shubhamkirve/cog/internal/config"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/session"
)

// AgentRef provides agent access for commands that need it.
type Agent interface {
	ResetSession()
	ForkSession()
	Session() *session.Session
	Provider() llm.Provider
	SetModel(model string)
	// Config returns the agent's live config (allows runtime mutations).
	Config() *config.Config
	// Providers returns provider instances for all configured providers.
	Providers() []llm.Provider
	// RefreshAuth reloads credentials from ~/.cog-cli/agent/auth.json and returns a summary.
	RefreshAuth() string
}

var AgentRef Agent

// RegisterBuiltin registers all built-in commands.
func RegisterBuiltin(reg *Registry) error {
	cmds := []*Command{
		{
			Name:        "help",
			Description: "Show available commands",
			Handler:     helpCmd(reg),
		},
		{
			Name:        "model",
			Description: "Switch the active model: /model <name>",
			Handler:     modelCmd,
		},
		{
			Name:        "clear",
			Description: "Clear the conversation and start fresh",
			Handler:     clearCmd,
		},
		{
			Name:        "quit",
			Description: "Exit cog",
			Handler:     quitCmd,
		},
		{
			Name:        "exit",
			Description: "Exit cog",
			Handler:     quitCmd,
		},
		{
			Name:        "session",
			Description: "Show session info (id, messages, tokens)",
			Handler:     sessionCmd,
		},
		{
			Name:        "login",
			Description: "Connect to a provider: /login <provider> or /login for list",
			Handler:     loginCmd,
		},
		{
			Name:        "logout",
			Description: "Remove stored API key: /logout <provider>",
			Handler:     logoutCmd,
		},
		{
			Name:        "fork",
			Description: "Create a new session from the current point",
			Handler:     forkCmd,
		},
		{
			Name:        "compact",
			Description: "Manually compact the session context",
			Handler:     compactCmd,
		},
		{
			Name:        "thinking",
			Description: "Set thinking mode: /thinking <off|low|medium|high>",
			Handler:     thinkingCmd,
		},
		{
			Name:        "refresh",
			Description: "Reload credentials and model list from ~/.cog-cli/agent/auth.json",
			Handler:     refreshCmd,
		},
	}

	for _, c := range cmds {
		if err := reg.Register(c); err != nil {
			return err
		}
	}
	return nil
}

func helpCmd(reg *Registry) func(ctx context.Context, args string) (string, error) {
	return func(ctx context.Context, args string) (string, error) {
		var b strings.Builder
		b.WriteString("Available commands:\n\n")
		for _, cmd := range reg.List() {
			fmt.Fprintf(&b, "  /%-15s %s\n", cmd.Name, cmd.Description)
		}
		b.WriteString("\nTips:\n")
		b.WriteString("  !command    Run a shell command\n")
		b.WriteString("  !!command   Run command and send result to agent\n")
		b.WriteString("  @file       Reference a file\n")
		b.WriteString("  Tab         Auto-complete @file paths\n")
		return b.String(), nil
	}
}

func modelCmd(ctx context.Context, args string) (string, error) {
	if args != "" {
		if AgentRef != nil {
			AgentRef.SetModel(args)
		}
		return fmt.Sprintf("✓ Switched to model: %s", args), nil
	}

	// /model with no args — fetch models from all configured providers
	if AgentRef == nil {
		return "No provider configured. Use /login to set up a provider.", nil
	}

	providers := AgentRef.Providers()
	if len(providers) == 0 {
		return "No provider configured. Use /login to set up a provider.", nil
	}

	var b strings.Builder
	b.WriteString("Available models:\n\n")

	hasModels := false
	for _, provider := range providers {
		models, err := provider.Models(ctx)
		if err != nil {
			continue
		}
		if len(models) == 0 {
			continue
		}
		hasModels = true
		b.WriteString(fmt.Sprintf("  %s:\n", provider.Name()))
		for _, m := range models {
			name := m.Name
			if name == "" {
				name = m.ID
			}
			b.WriteString(fmt.Sprintf("    %-40s %s\n", m.ID, name))
		}
		b.WriteString("\n")
	}

	if !hasModels {
		return "Could not fetch models from any configured provider. Make sure your API keys are set correctly via /login.", nil
	}

	b.WriteString("Usage: /model <model-name>  to switch model\n")
	b.WriteString("  e.g. /model gpt-4o\n")
	return b.String(), nil
}

func clearCmd(ctx context.Context, args string) (string, error) {
	if AgentRef != nil {
		AgentRef.ResetSession()
		return "✓ Conversation cleared. Starting fresh.", nil
	}
	return "Conversation cleared.", nil
}

func quitCmd(ctx context.Context, args string) (string, error) {
	return "Goodbye!", nil
}

func sessionCmd(ctx context.Context, args string) (string, error) {
	if AgentRef != nil {
		s := AgentRef.Session()
		entries := s.GetEntries()
		return fmt.Sprintf("Session ID: %s\nModel: %s\nMessages: %d\nFile: %s\n",
			s.ID, s.Model, len(entries), s.FilePath), nil
	}
	return "Session info not available.", nil
}

// loginCmd shows provider info. In interactive mode, the model intercepts /login
// before dispatch and handles the multi-step flow. Here we show the list + hints
// for use in print mode or as a fallback.
func loginCmd(ctx context.Context, args string) (string, error) {
	providers := config.KnownProviders()

	var b strings.Builder

	if args == "" {
		b.WriteString("Available providers:\n\n")
		for i, p := range providers {
			b.WriteString(fmt.Sprintf("  %d. %-12s %s\n", i+1, p.Name, p.Description))
			if p.EnvVar != "" {
				b.WriteString(fmt.Sprintf("     Env: %s\n", p.EnvVar))
			}
		}
		b.WriteString("\nExamples:\n")
		b.WriteString("  /login github-copilot  (uses gh CLI OAuth)\n")
		b.WriteString("  /login opencode        (then paste your API key)\n")
		b.WriteString("  /login ollama          (local, no API key needed)\n")
		return b.String(), nil
	}

	// /login <provider> — try to find and store
	for _, p := range providers {
		if strings.EqualFold(p.Name, args) {
			if p.Name == "github-copilot" || p.Name == "copilot" {
				if err := config.StoreAPIKey("github-copilot", "gh_cli"); err != nil {
					return "", fmt.Errorf("store auth: %w", err)
				}
				return "✓ GitHub Copilot configured. Make sure `gh` is authenticated (`gh auth login`).", nil
			}
			if p.Name == "ollama" {
				if err := config.StoreAPIKey("ollama", "local"); err != nil {
					return "", fmt.Errorf("store auth: %w", err)
				}
				return "✓ Ollama configured. Make sure ollama is running on localhost:11434.", nil
			}
			return fmt.Sprintf("In interactive mode, type /login %s to enter your API key. Or set %s.",
				p.Name, p.EnvVar), nil
		}
	}

	return "", fmt.Errorf("unknown provider: %s. Use /login to see the list.", args)
}

func logoutCmd(ctx context.Context, args string) (string, error) {
	if args == "" {
		providers, err := config.ListStoredProviders()
		if err != nil {
			return "", fmt.Errorf("list providers: %w", err)
		}
		if len(providers) == 0 {
			return "No stored credentials found.", nil
		}
		return fmt.Sprintf("Stored providers: %s\nUse /logout <provider> to remove.", strings.Join(providers, ", ")), nil
	}

	args = strings.ToLower(args)
	if err := config.RemoveAPIKey(args); err != nil {
		return "", fmt.Errorf("remove auth: %w", err)
	}
	return fmt.Sprintf("✓ Removed stored key for %s", args), nil
}

func forkCmd(ctx context.Context, args string) (string, error) {
	if AgentRef == nil {
		return "No active session to fork.", nil
	}
	AgentRef.ForkSession()
	return "✓ Session forked. New session created from current state.", nil
}

func compactCmd(ctx context.Context, args string) (string, error) {
	if AgentRef == nil {
		return "No active session to compact.", nil
	}
	s := AgentRef.Session()
	if s.CompactMessages(32000) {
		return "✓ Session compacted. Older messages summarized.", nil
	}
	return "Session is small enough, no compaction needed.", nil
}

var thinkingCmd = func(ctx context.Context, args string) (string, error) {
	if AgentRef == nil {
		return "", fmt.Errorf("no agent available")
	}
	cfg := AgentRef.Config()
	level := strings.ToLower(strings.TrimSpace(args))
	switch level {
	case "off", "low", "medium", "high":
		cfg.Thinking = level
		// Persist to settings.json
		if s, err := config.LoadSettings(); err == nil {
			s.ThinkingMode = level
			config.SaveSettings(s)
		}
		return fmt.Sprintf("✓ Thinking mode set to: %s", level), nil
	case "":
		cur := cfg.Thinking
		if cur == "" {
			cur = "off"
		}
		return fmt.Sprintf("Thinking mode: %s\n\nUsage: /thinking <off|low|medium|high>\n\n  off    — no extended thinking (default)\n  low    — brief reasoning (~1k tokens)\n  medium — moderate reasoning (~5k tokens)\n  high   — deep reasoning (~10k tokens)\n\nNote: only supported by models with extended thinking (e.g. claude-3-7-sonnet).", cur), nil
	default:
		return "", fmt.Errorf("invalid level %q — use: off, low, medium, or high", level)
	}
}

var refreshCmd = func(ctx context.Context, args string) (string, error) {
	if AgentRef == nil {
		return "", fmt.Errorf("no agent available")
	}
	return AgentRef.RefreshAuth(), nil
}
