package command

import (
	"context"
	"fmt"
	"strings"
)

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
			Description: "Switch the active model",
			Handler:     modelCmd,
		},
		{
			Name:        "clear",
			Description: "Clear the conversation",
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
			Description: "Show session info",
			Handler:     sessionCmd,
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
		return b.String(), nil
	}
}

func modelCmd(ctx context.Context, args string) (string, error) {
	if args == "" {
		return "Usage: /model <model-name> (e.g., /model claude-sonnet-4-20250514)", nil
	}
	return fmt.Sprintf("Model switched to: %s (handled by agent)", args), nil
}

func clearCmd(ctx context.Context, args string) (string, error) {
	return "Conversation cleared (handled by agent)", nil
}

func quitCmd(ctx context.Context, args string) (string, error) {
	return "Goodbye!", nil
}

func sessionCmd(ctx context.Context, args string) (string, error) {
	return "Session info (handled by agent)", nil
}
