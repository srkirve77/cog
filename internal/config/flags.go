package config

import "github.com/spf13/cobra"

// BindFlags binds CLI flags to a cobra command for config overrides.
func BindFlags(cmd *cobra.Command) {
	cmd.Flags().String("provider", "", "LLM provider (anthropic, openai, xai, groq, openrouter, ollama, copilot, opencode-zen)")
	cmd.Flags().String("model", "", "Model identifier")
	cmd.Flags().String("thinking", "", "Thinking level (off, low, medium, high)")
	cmd.Flags().String("api-key", "", "API key (overrides env var and config)")
	cmd.Flags().StringSlice("tools", nil, "Comma-separated tool allowlist")
	cmd.Flags().String("theme", "", "UI theme")
	cmd.Flags().String("session-dir", "", "Session storage directory")
	cmd.Flags().Bool("no-session", false, "Ephemeral mode (don't save session)")
	cmd.Flags().Bool("no-tools", false, "Disable all built-in tools")
	cmd.Flags().Bool("no-builtin-tools", false, "Disable built-in tools (plugins still work)")
	cmd.Flags().StringSlice("exclude-tools", nil, "Comma-separated tools to exclude")
}

// ApplyFlags applies CLI flag overrides to a Config.
func ApplyFlags(cfg *Config, cmd *cobra.Command) error {
	if v, _ := cmd.Flags().GetString("provider"); v != "" {
		cfg.Provider = v
	}
	if v, _ := cmd.Flags().GetString("model"); v != "" {
		cfg.Model = v
	}
	if v, _ := cmd.Flags().GetString("thinking"); v != "" {
		cfg.Thinking = v
	}
	if v, _ := cmd.Flags().GetString("api-key"); v != "" {
		cfg.APIKey = v
	}
	if v, _ := cmd.Flags().GetString("theme"); v != "" {
		cfg.Theme = v
	}
	if v, _ := cmd.Flags().GetString("session-dir"); v != "" {
		cfg.Session.Dir = v
	}
	if v, _ := cmd.Flags().GetStringSlice("tools"); len(v) > 0 {
		cfg.Tools = v
	}
	if v, _ := cmd.Flags().GetStringSlice("exclude-tools"); len(v) > 0 {
		exclude := make(map[string]bool)
		for _, e := range v {
			exclude[e] = true
		}
		var filtered []string
		for _, t := range cfg.Tools {
			if !exclude[t] {
				filtered = append(filtered, t)
			}
		}
		cfg.Tools = filtered
	}
	if v, _ := cmd.Flags().GetBool("no-tools"); v {
		cfg.Tools = nil
	}
	if v, _ := cmd.Flags().GetBool("no-builtin-tools"); v {
		cfg.Tools = nil
	}

	return nil
}
