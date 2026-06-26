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

	// Provider
	provider, err := createProvider()
	if err != nil {
		return fmt.Errorf("create provider: %w", err)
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
		// List sessions for the user (we'll let the TUI handle selection later)
		sessions, err := sessMgr.List()
		if err != nil {
			return fmt.Errorf("list sessions: %w", err)
		}
		if len(sessions) == 0 {
			fmt.Println("No previous sessions found. Starting fresh.")
			sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
		} else {
			// Use the most recent session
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

	// If prompt provided, run in print mode
	if prompt != "" {
		return runPrintMode(cfg, provider, toolReg, sess, sessMgr, cmdReg, prompt)
	}

	return ui.StartInteractive(ag, cfg)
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
	apiKey := cfg.ResolveAPIKey(cfg.Provider)
	if apiKey == "" {
		return nil, fmt.Errorf("no API key found for provider %q (set %s_API_KEY env var)", cfg.Provider, cfg.Provider)
	}

	switch cfg.Provider {
	case "anthropic":
		return llm.NewAnthropicProvider(apiKey, cfg.Model, cfg.Thinking), nil
	case "openai":
		return llm.NewOpenAIProvider(apiKey, "", cfg.Model), nil
	case "xai":
		return llm.NewOpenAIProvider(apiKey, "https://api.x.ai/v1", cfg.Model), nil
	case "groq":
		return llm.NewOpenAIProvider(apiKey, "https://api.groq.com/openai/v1", cfg.Model), nil
	case "openrouter":
		return llm.NewOpenAIProvider(apiKey, "https://openrouter.ai/api/v1", cfg.Model), nil
	case "ollama":
		return llm.NewOpenAIProvider(apiKey, "http://localhost:11434/v1", cfg.Model), nil
	default:
		return nil, fmt.Errorf("unsupported provider: %s", cfg.Provider)
	}
}
