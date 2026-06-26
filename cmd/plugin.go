package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/shubhamkirve/cog/internal/plugin"
	"github.com/spf13/cobra"
)

// pluginCmd represents the 'cog plugin' command.
var pluginCmd = &cobra.Command{
	Use:   "plugin",
	Short: "Manage plugins",
	Long:  `Install, list, and remove cog plugins.`,
}

func init() {
	pluginCmd.AddCommand(pluginInstallCmd)
	pluginCmd.AddCommand(pluginListCmd)
	pluginCmd.AddCommand(pluginRemoveCmd)
}

var pluginInstallCmd = &cobra.Command{
	Use:   "install <source>",
	Short: "Install a plugin from a path, URL, or git repo",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		source := args[0]

		// Determine install directory
		pluginDir := filepath.Join(os.ExpandEnv("$HOME"), ".cog", "plugins")
		local, _ := cmd.Flags().GetBool("local")
		if local {
			wd, err := os.Getwd()
			if err != nil {
				return fmt.Errorf("getwd: %w", err)
			}
			pluginDir = filepath.Join(wd, ".cog", "plugins")
		}

		inst := plugin.NewInstaller(pluginDir)
		if err := inst.Install(source); err != nil {
			return fmt.Errorf("install: %w", err)
		}

		fmt.Printf("Plugin installed to %s\n", pluginDir)
		return nil
	},
}

var pluginListCmd = &cobra.Command{
	Use:   "list",
	Short: "List installed plugins",
	RunE: func(cmd *cobra.Command, args []string) error {
		dirs := []string{
			filepath.Join(os.ExpandEnv("$HOME"), ".cog", "plugins"),
		}

		wd, _ := os.Getwd()
		projectDir := filepath.Join(wd, ".cog", "plugins")
		if _, err := os.Stat(projectDir); err == nil {
			dirs = append(dirs, projectDir)
		}

		// Use the manager's discover logic
		for _, dir := range dirs {
			entries, err := os.ReadDir(dir)
			if os.IsNotExist(err) {
				continue
			}
			if err != nil {
				return fmt.Errorf("read %s: %w", dir, err)
			}

			if len(entries) > 0 {
				fmt.Printf("Plugins in %s:\n", dir)
				for _, e := range entries {
					info, err := e.Info()
					if err != nil {
						continue
					}
					if info.Mode()&0111 != 0 {
						fmt.Printf("  %s\n", e.Name())
					}
				}
				fmt.Println()
			}
		}

		return nil
	},
}

var pluginRemoveCmd = &cobra.Command{
	Use:   "remove <name>",
	Short: "Remove a plugin by name",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		name := args[0]

		dirs := []string{
			filepath.Join(os.ExpandEnv("$HOME"), ".cog", "plugins"),
		}

		wd, _ := os.Getwd()
		projectDir := filepath.Join(wd, ".cog", "plugins")
		if _, err := os.Stat(projectDir); err == nil {
			dirs = append(dirs, projectDir)
		}

		for _, dir := range dirs {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				if err := os.Remove(path); err != nil {
					return fmt.Errorf("remove %s: %w", path, err)
				}
				fmt.Printf("Removed %s\n", path)
				return nil
			}

			// Try with common extensions
			for _, ext := range []string{"", ".go", ".py", ".sh", ".ts"} {
				path := filepath.Join(dir, name+ext)
				if _, err := os.Stat(path); err == nil {
					if err := os.Remove(path); err != nil {
						return fmt.Errorf("remove %s: %w", path, err)
					}
					fmt.Printf("Removed %s\n", path)
					return nil
				}
			}
		}

		return fmt.Errorf("plugin %q not found in any plugin directory", name)
	},
}

func init() {
	pluginInstallCmd.Flags().BoolP("local", "l", false, "Install in project .cog/plugins/ instead of global")
}

// Ensure these don't trigger unused import errors
var _ = strings.TrimSpace
