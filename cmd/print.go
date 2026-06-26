package cmd

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/shubhamkirve/cog/internal/agent"
	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/config"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/session"
	"github.com/shubhamkirve/cog/internal/tool"
	"github.com/spf13/cobra"
)

// printCmd represents the print mode command.
var printCmd = &cobra.Command{
	Use:   "print [prompt]",
	Short: "Print mode — send a prompt and print the response",
	Long: `Run the agent in print mode (non-interactive).
Sends a prompt to the LLM, processes any tool calls, and prints the final response.

If no prompt is provided as an argument, reads from stdin.`,
	Aliases: []string{"p"},
	Args:    cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		prompt := ""
		if len(args) > 0 {
			prompt = args[0]
		}

		// If no args, read from stdin
		if prompt == "" {
			stat, _ := os.Stdin.Stat()
			if (stat.Mode() & os.ModeCharDevice) == 0 {
				// stdin is a pipe
				data, err := readStdin()
				if err != nil {
					return fmt.Errorf("read stdin: %w", err)
				}
				prompt = string(data)
			}
		}

		if prompt == "" {
			return fmt.Errorf("no prompt provided: use cog -p \"your prompt\" or pipe input")
		}

		return runPrintMode(cfg, nil, nil, nil, nil, nil, prompt)
	},
}

// runPrintMode executes the agent in print mode.
func runPrintMode(
	cfg *config.Config,
	provider llm.Provider,
	toolReg *tool.Registry,
	sess *session.Session,
	sessMgr *session.Manager,
	cmdReg *command.Registry,
	prompt string,
) error {
	// Set up resources if not passed in
	if toolReg == nil {
		toolReg = tool.NewRegistry()
		if err := registerBuiltinTools(toolReg); err != nil {
			return fmt.Errorf("register tools: %w", err)
		}
	}

	if provider == nil {
		var err error
		provider, err = createProvider()
		if err != nil {
			return fmt.Errorf("create provider: %w", err)
		}
	}

	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{
		Level: slog.LevelWarn,
	})))

	if sessMgr == nil {
		sessionDir := cfg.Session.Dir
		if err := os.MkdirAll(sessionDir, 0755); err != nil {
			return fmt.Errorf("create session dir: %w", err)
		}
		sessMgr = session.NewManager(sessionDir)
	}

	if sess == nil {
		sess = sessMgr.Create(cfg.Model, cfg.Provider, "")
	}

	if cmdReg == nil {
		cmdReg = command.NewRegistry()
		command.RegisterBuiltin(cmdReg)
	}

	ag := agent.New(cfg, provider, toolReg, sess, sessMgr, cmdReg)
	if err := ag.InitSystem(); err != nil {
		slog.Warn("init system", "err", err)
	}

	// Print mode: show tool calls as they happen
	ag.OnToolUse = func(toolCallID, name string, input jsonMsg) {
		fmt.Fprintf(os.Stderr, "🛠  %s(...)\n", name)
	}

	content, err := ag.Run(context.Background(), prompt)
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}

	// Save session
	if err := ag.Save(); err != nil {
		slog.Warn("save session", "err", err)
	}

	fmt.Println(content)
	return nil
}

func readStdin() ([]byte, error) {
	stat, _ := os.Stdin.Stat()
	size := stat.Size()
	if size <= 0 {
		size = 4096
	}
	data := make([]byte, size)
	n, err := os.Stdin.Read(data)
	if err != nil {
		return nil, err
	}
	return data[:n], nil
}

// jsonMsg aliases json.RawMessage for the callback.
type jsonMsg = json.RawMessage
