package cmd

import (
	"fmt"
	"log/slog"
	"os"

	"github.com/shubhamkirve/cog/internal/agent"
	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/plugin"
	"github.com/shubhamkirve/cog/internal/session"
	"github.com/shubhamkirve/cog/internal/tool"
	"github.com/shubhamkirve/cog/internal/ui"
	"github.com/spf13/cobra"
)

// runInteractive starts the interactive TUI session.
func runInteractive(cmd *cobra.Command, args []string) error {
	prompt := ""
	if len(args) > 0 {
		prompt = args[0]
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	})))

	// Tool registry
	toolReg := tool.NewRegistry()
	if err := registerBuiltinTools(toolReg); err != nil {
		return fmt.Errorf("register tools: %w", err)
	}

	if len(cfg.Tools) > 0 {
		allowed := make(map[string]bool)
		for _, t := range cfg.Tools {
			allowed[t] = true
		}
		for _, name := range toolReg.List() {
			if !allowed[name] {
				toolReg.Unregister(name)
			}
		}
	}

	// Session manager
	sessionDir := cfg.Session.Dir
	if err := os.MkdirAll(sessionDir, 0755); err != nil {
		return fmt.Errorf("create session dir: %w", err)
	}
	sessMgr := session.NewManager(sessionDir)

	// Session creation / resume
	var sess *session.Session
	switch {
	case resumeSess:
		sessions, err := sessMgr.List()
		if err != nil {
			return fmt.Errorf("list sessions: %w", err)
		}
		if len(sessions) == 0 {
			fmt.Println("No previous sessions found. Starting fresh.")
			sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
		} else {
			loaded, err := sessMgr.Load(sessions[0].ID)
			if err != nil {
				slog.Warn("load session", "id", sessions[0].ID, "err", err)
				sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
			} else {
				sess = loaded
				slog.Info("resumed session", "id", sess.ID, "entries", len(sess.GetEntries()))
			}
		}
	case continueSess:
		loaded, err := sessMgr.MostRecent()
		if err != nil {
			slog.Info("no session to continue, starting fresh")
			sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
		} else {
			sess = loaded
			slog.Info("continuing session", "id", sess.ID, "entries", len(sess.GetEntries()))
		}
	default:
		sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
	}

	// Command registry
	cmdReg := command.NewRegistry()
	if err := command.RegisterBuiltin(cmdReg); err != nil {
		return fmt.Errorf("register commands: %w", err)
	}

	// Provider (non-blocking in interactive mode — TUI shows setup message if missing)
	provider, providerErr := createProvider()
	if providerErr != nil {
		slog.Debug("provider not configured", "err", providerErr)
		// Auto-fallback: try GitHub Copilot when primary provider is unavailable
		if copilotProvider, cpErr := llm.NewCopilotProvider("", cfg.Model); cpErr == nil {
			slog.Info("falling back to GitHub Copilot — set " + cfg.Provider + " API key to use that provider instead")
			provider = copilotProvider
			providerErr = nil
			cfg.Provider = "copilot"
			if cfg.Model == "claude-sonnet-4-20250514" || cfg.Model == "" {
				cfg.Model = "gpt-4o-copilot"
			}
		}
	}

	// Agent
	ag := agent.New(cfg, provider, toolReg, sess, sessMgr, cmdReg)
	if err := ag.InitSystem(); err != nil {
		slog.Warn("init system", "err", err)
	}

	// Load plugins
	pluginMgr := plugin.NewManager(cfg.Plugins, toolReg, cmdReg)
	for _, path := range pluginMgr.Discover() {
		if err := pluginMgr.LoadPlugin(path); err != nil {
			slog.Warn("load plugin", "path", path, "err", err)
		}
	}
	defer pluginMgr.ShutdownAll()

	// Print mode needs a working provider
	if prompt != "" {
		if providerErr != nil {
			return fmt.Errorf("provider: %w", providerErr)
		}
		return runPrintMode(cfg, provider, toolReg, sess, sessMgr, cmdReg, prompt)
	}

	return ui.StartInteractive(ag, cfg, cmdReg, providerErr)
}

func registerBuiltinTools(reg *tool.Registry) error {
	tools := []tool.Tool{
		tool.NewReadTool(),
		tool.NewWriteTool(),
		tool.NewEditTool(),
		tool.NewBashTool(),
		tool.NewGrepTool(),
		tool.NewFindTool(),
		tool.NewLsTool(),
	}
	for _, t := range tools {
		if err := reg.Register(t); err != nil {
			return err
		}
	}
	return nil
}

func createProvider() (llm.Provider, error) {
	apiKey := cfg.ResolveAPIKeyWithAuth(cfg.Provider)

	switch cfg.Provider {
	case "anthropic":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for anthropic (set ANTHROPIC_API_KEY)")
		}
		return llm.NewAnthropicProvider(apiKey, cfg.Model, cfg.Thinking), nil
	case "openai":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for openai (set OPENAI_API_KEY)")
		}
		return llm.NewOpenAIProvider(apiKey, "", cfg.Model, "openai"), nil
	case "xai":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for xai (set XAI_API_KEY)")
		}
		return llm.NewOpenAIProvider(apiKey, "https://api.x.ai/v1", cfg.Model, "xai"), nil
	case "groq":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for groq (set GROQ_API_KEY)")
		}
		return llm.NewOpenAIProvider(apiKey, "https://api.groq.com/openai/v1", cfg.Model, "groq"), nil
	case "openrouter":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for openrouter (set OPENROUTER_API_KEY)")
		}
		return llm.NewOpenAIProvider(apiKey, "https://openrouter.ai/api/v1", cfg.Model, "openrouter"), nil
	case "ollama":
		return llm.NewOpenAIProvider(apiKey, "http://localhost:11434/v1", cfg.Model, "ollama"), nil
	case "copilot":
		return llm.NewCopilotProvider(apiKey, cfg.Model)
	case "opencode-zen":
		if apiKey == "" {
			return nil, fmt.Errorf("no API key for opencode-zen (set OPENCODE_API_KEY)")
		}
		return llm.NewOpenAIProvider(apiKey, "https://opencode.ai/zen/v1", cfg.Model, "opencode-zen"), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s (supported: anthropic, openai, xai, groq, openrouter, ollama, copilot, opencode-zen)", cfg.Provider)
	}
}
