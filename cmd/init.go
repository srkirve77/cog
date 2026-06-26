package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

// initCmd represents the 'cog init' command.
var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Scaffold a .cog.yaml config file in the current directory",
	Long: `Creates a .cog.yaml file in the current directory with sensible defaults.
This file is used for project-level configuration overrides.`,
	RunE: func(cmd *cobra.Command, args []string) error {
		wd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("getwd: %w", err)
		}

		path := filepath.Join(wd, ".cog.yaml")
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("%s already exists", path)
		}

		content := `# cog project configuration
# See ~/.cog/config.yaml for global defaults

provider: anthropic   # anthropic, openai, copilot, xai, groq, openrouter, ollama
model: claude-sonnet-4-20250514
thinking: medium

tools:
  - read
  - write
  - edit
  - bash
  - grep
  - find
  - ls

theme: dark
`

		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}

		fmt.Printf("Created %s\n", path)
		return nil
	},
}
