package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/shubhamkirve/cog/internal/session"
	"github.com/spf13/cobra"
)

// sessionCmd represents the 'cog session' command.
var sessionCmd = &cobra.Command{
	Use:   "session",
	Short: "Manage sessions",
	Long:  `List, view, and resume previous sessions.`,
}

func init() {
	sessionCmd.AddCommand(sessionListCmd)
	sessionCmd.AddCommand(sessionShowCmd)
	sessionCmd.AddCommand(sessionDeleteCmd)
}

var sessionListCmd = &cobra.Command{
	Use:   "list",
	Short: "List all sessions",
	RunE: func(cmd *cobra.Command, args []string) error {
		// Load config to get session dir
		mgr := session.NewManager(cfg.Session.Dir)

		sessions, err := mgr.List()
		if err != nil {
			return fmt.Errorf("list sessions: %w", err)
		}

		if len(sessions) == 0 {
			fmt.Println("No sessions found.")
			return nil
		}

		fmt.Printf("%-40s %-30s %-20s %s\n", "ID", "Name", "Modified", "Size")
		fmt.Println(string(repeatChar('-', 100)))

		for _, s := range sessions {
			name := s.Name
			if name == "" {
				name = "(unnamed)"
			}
			fmt.Printf("%-40s %-30s %-20s %d\n",
				s.ID,
				name,
				s.Modified.Format(time.RFC3339),
				s.Size)
		}

		return nil
	},
}

var sessionShowCmd = &cobra.Command{
	Use:   "show <id>",
	Short: "Show details of a specific session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr := session.NewManager(cfg.Session.Dir)

		s, err := mgr.Load(args[0])
		if err != nil {
			return fmt.Errorf("load session: %w", err)
		}

		entries := s.GetEntries()
		fmt.Printf("Session ID:   %s\n", s.ID)
		fmt.Printf("Name:         %s\n", s.Name)
		fmt.Printf("Model:        %s\n", s.Model)
		fmt.Printf("Provider:     %s\n", s.Provider)
		fmt.Printf("Created:      %s\n", s.CreatedAt.Format(time.RFC3339))
		fmt.Printf("Updated:      %s\n", s.UpdatedAt.Format(time.RFC3339))
		fmt.Printf("File:         %s\n", s.FilePath)
		fmt.Printf("Entries:      %d\n", len(entries))
		fmt.Println()

		if len(entries) > 0 {
			fmt.Println("Recent messages:")
			start := 0
			if len(entries) > 10 {
				start = len(entries) - 10
			}
			for _, e := range entries[start:] {
				content := e.Content
				if len([]rune(content)) > 80 {
					content = string([]rune(content)[:80]) + "..."
				}
				fmt.Printf("  [%s] %s\n", e.Type, content)
			}
		}

		return nil
	},
}

var sessionDeleteCmd = &cobra.Command{
	Use:   "delete <id>",
	Short: "Delete a session",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		mgr := session.NewManager(cfg.Session.Dir)

		if err := mgr.Delete(args[0]); err != nil {
			if os.IsNotExist(err) {
				return fmt.Errorf("session %q not found", args[0])
			}
			return fmt.Errorf("delete: %w", err)
		}

		fmt.Printf("Deleted session %s\n", args[0])
		return nil
	},
}

func repeatChar(c byte, n int) string {
	b := make([]byte, n)
	for i := range b {
		b[i] = c
	}
	return string(b)
}
