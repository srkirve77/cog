package cmd

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/shubhamkirve/cog/internal/config"
)

var (
	cfg         *config.Config
	cfgFile     string
	continueSess bool
	resumeSess   bool
	Version     = "dev" // set via ldflags at build time
)

// rootCmd represents the base command when called without any subcommands.
var rootCmd = &cobra.Command{
	Use:     "cog-cli",
	Short:   "AI coding agent for the terminal",
	Version: Version,
	Long: `cog is a production-quality terminal-based AI coding agent.
It provides a conversational interface to LLMs with tool-calling capabilities.

Documentation: https://github.com/shubhamkirve/cog`,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		var err error
		cfg, err = config.Load()
		if err != nil {
			return fmt.Errorf("load config: %w", err)
		}
		if err := config.ApplyFlags(cfg, cmd); err != nil {
			return err
		}
		return nil
	},
	RunE: func(cmd *cobra.Command, args []string) error {
		return runInteractive(cmd, args)
	},
}

// Execute adds all child commands to the root command and sets flags appropriately.
func Execute() error { return rootCmd.Execute() }

func init() {
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "config file (default ~/.cog/config.yaml)")
	rootCmd.PersistentFlags().BoolVarP(&continueSess, "continue", "c", false, "Continue most recent session")
	rootCmd.PersistentFlags().BoolVarP(&resumeSess, "resume", "r", false, "Browse and select a session to resume")
	config.BindFlags(rootCmd)

	rootCmd.AddCommand(printCmd)
	rootCmd.AddCommand(initCmd)
	rootCmd.AddCommand(pluginCmd)
	rootCmd.AddCommand(sessionCmd)
}

// GetConfig returns the loaded configuration.
func GetConfig() *config.Config { return cfg }

// GetRootCmd returns the root command for testing.
func GetRootCmd() *cobra.Command { return rootCmd }

func initConfig() {
	if cfgFile != "" {
		return
	}
	home, err := os.UserHomeDir()
	if err == nil {
		cfgFile = home + "/.cog/config.yaml"
	}
}
