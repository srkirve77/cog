package tool

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// GrepTool searches file contents using grep.
type GrepTool struct{}

func NewGrepTool() *GrepTool { return &GrepTool{} }

func (t *GrepTool) Name() string { return "grep" }

func (t *GrepTool) Description() string {
	return "Search for patterns in files using ripgrep (rg) or grep. Supports regex and glob patterns."
}

func (t *GrepTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Search pattern (regex supported)",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "File or directory to search (default: current directory)",
			},
			"glob": map[string]any{
				"type":        "string",
				"description": "Glob pattern to filter files (e.g., '*.go')",
			},
			"fixed": map[string]any{
				"type":        "boolean",
				"description": "Treat pattern as fixed string, not regex",
				"default":     false,
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "Maximum number of results",
				"default":     100,
			},
		},
		"required": []string{"pattern"},
	}
}

func (t *GrepTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	pattern, _ := params["pattern"].(string)
	if pattern == "" {
		return nil, fmt.Errorf("pattern is required")
	}
	path, _ := params["path"].(string)
	glob, _ := params["glob"].(string)
	fixed, _ := params["fixed"].(bool)
	maxResults := 100
	if v, ok := params["max_results"]; ok {
		switch n := v.(type) {
		case int:
			maxResults = n
		case float64:
			maxResults = int(n)
		}
	}

	// Prefer rg (ripgrep) for performance, fall back to grep
	args := []string{"--no-heading", "--line-number", "--color", "never"}
	if fixed {
		args = append(args, "--fixed-strings")
	}
	if glob != "" {
		args = append(args, "--glob", glob)
	}
	args = append(args, pattern)
	if path != "" {
		args = append(args, path)
	}

	var cmd *exec.Cmd
	if _, err := exec.LookPath("rg"); err == nil {
		cmd = exec.CommandContext(ctx, "rg", args...)
	} else {
		// Fallback to grep -rn
		grepArgs := []string{"-rn", "--color=never"}
		if fixed {
			grepArgs = append(grepArgs, "-F")
		}
		if glob != "" {
			grepArgs = append(grepArgs, "--include="+glob)
		}
		grepArgs = append(grepArgs, pattern)
		if path != "" {
			grepArgs = append(grepArgs, path)
		}
		cmd = exec.CommandContext(ctx, "grep", grepArgs...)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok && exitErr.ExitCode() == 1 {
			// Exit code 1 means no matches — not an error
			return &Result{
				Content: []ContentBlock{{Type: "text", Text: "No matches found"}},
				Details: map[string]any{"match_count": 0},
			}, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
	}

	output := stdout.String()
	lines := strings.Split(strings.TrimRight(output, "\n"), "\n")

	if len(lines) > maxResults {
		lines = lines[:maxResults]
		lines = append(lines, fmt.Sprintf("... and %d more results", len(lines)-maxResults))
	}

	text := strings.Join(lines, "\n")
	if text == "" {
		text = "No matches found"
	}

	return &Result{
		Content: []ContentBlock{{Type: "text", Text: text}},
		Details: map[string]any{"match_count": len(lines)},
	}, nil
}
