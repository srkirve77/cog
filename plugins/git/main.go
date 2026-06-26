// Git integration plugin for cog.
// Provides git-aware tools: commit, diff, status, log, and auto-stash.
//
// Build:  go build -o ~/.cog/plugins/cog-git .
// Usage:  cog plugin install ./plugins/git
package main

import (
	"fmt"
	"os/exec"
	"strings"

	"github.com/shubhamkirve/cog/pkg/plugin"
)

func main() {
	srv := &plugin.Server{
		Tools: []plugin.ToolSpec{
			{
				Name:        "git_status",
				Description: "Show the working tree status (git status --short)",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{
							"type":        "string",
							"description": "Git repository path (default: current directory)",
						},
					},
				},
			},
			{
				Name:        "git_diff",
				Description: "Show unstaged diff (git diff)",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"path": map[string]any{
							"type":        "string",
							"description": "Git repository path",
						},
						"staged": map[string]any{
							"type":        "boolean",
							"description": "Show staged diff (--staged)",
						},
					},
				},
			},
			{
				Name:        "git_commit",
				Description: "Commit staged changes with a message",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"message": map[string]any{
							"type":        "string",
							"description": "Commit message",
						},
						"auto_add": map[string]any{
							"type":        "boolean",
							"description": "Auto-add all changes before committing",
						},
					},
					"required": []string{"message"},
				},
			},
			{
				Name:        "git_log",
				Description: "Show recent commit log",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"count": map[string]any{
							"type":        "integer",
							"description": "Number of commits to show",
							"default":     10,
						},
						"path": map[string]any{
							"type":        "string",
							"description": "Git repository path",
						},
					},
				},
			},
			{
				Name:        "git_checkpoint",
				Description: "Auto-stash and commit checkpoint. Stashes all changes, creates a WIP commit, and returns the stash reference.",
				InputSchema: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"message": map[string]any{
							"type":        "string",
							"description": "Checkpoint message (default: 'cog checkpoint')",
						},
					},
				},
			},
		},
		Commands: []plugin.CommandSpec{
			{Name: "diff", Description: "Show git diff"},
			{Name: "status", Description: "Show git status"},
			{Name: "commit", Description: "Commit changes"},
		},
		Events: []string{"session_start", "session_end"},
		ExecuteTool: func(id, name string, params map[string]any) (string, error) {
			return executeGitTool(name, params)
		},
	}

	if err := srv.Run(); err != nil {
		fmt.Printf("Error: %v\n", err)
	}
}

func executeGitTool(name string, params map[string]any) (string, error) {
	path, _ := params["path"].(string)

	switch name {
	case "git_status":
		return gitExec(path, "status", "--short")
	case "git_diff":
		args := []string{"diff"}
		if staged, ok := params["staged"]; ok {
			if s, ok := staged.(bool); ok && s {
				args = append(args, "--staged")
			}
		}
		return gitExec(path, args...)
	case "git_commit":
		msg, _ := params["message"].(string)
		autoAdd, _ := params["auto_add"].(bool)
		if autoAdd {
			if _, err := gitExec(path, "add", "-A"); err != nil {
				return "", fmt.Errorf("git add: %w", err)
			}
		}
		return gitExec(path, "commit", "-m", msg)
	case "git_log":
		count := 10
		if c, ok := params["count"]; ok {
			switch v := c.(type) {
			case int:
				count = v
			case float64:
				count = int(v)
			}
		}
		return gitExec(path, "log", "--oneline", fmt.Sprintf("-%d", count))
	case "git_checkpoint":
		msg, _ := params["message"].(string)
		if msg == "" {
			msg = "cog checkpoint"
		}
		// Stash first
		stashOut, stashErr := gitExec(path, "stash", "push", "-m", msg)
		if stashErr != nil {
			// No changes to stash, that's fine
		}
		_ = stashOut

		// Create WIP commit
		gitExec(path, "add", "-A")
		commitOut, err := gitExec(path, "commit", "--allow-empty", "-m", msg)
		if err != nil {
			return "", fmt.Errorf("checkpoint commit: %w", err)
		}
		return commitOut, nil
	default:
		return "", fmt.Errorf("unknown tool: %s", name)
	}
}

func gitExec(path string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if path != "" {
		cmd.Dir = path
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %w\n%s", strings.Join(args, " "), err, string(out))
	}
	return strings.TrimSpace(string(out)), nil
}
