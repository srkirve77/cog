package tool

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
)

// FindTool finds files matching patterns.
type FindTool struct{}

func NewFindTool() *FindTool { return &FindTool{} }

func (t *FindTool) Name() string { return "find" }

func (t *FindTool) Description() string {
	return "Find files matching a glob pattern. Uses fd if available, falls back to find."
}

func (t *FindTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pattern": map[string]any{
				"type":        "string",
				"description": "Glob pattern to match (e.g., '*.go', '**/*.ts')",
			},
			"path": map[string]any{
				"type":        "string",
				"description": "Directory to search (default: current directory)",
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "Maximum number of results",
				"default":     100,
			},
			"type": map[string]any{
				"type":        "string",
				"description": "File type: 'f' for files, 'd' for directories",
				"enum":        []string{"f", "d"},
			},
		},
		"required": []string{"pattern"},
	}
}

func (t *FindTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	pattern, _ := params["pattern"].(string)
	if pattern == "" {
		return nil, fmt.Errorf("pattern is required")
	}
	path, _ := params["path"].(string)
	maxResults := 100
	if v, ok := params["max_results"]; ok {
		switch n := v.(type) {
		case int:
			maxResults = n
		case float64:
			maxResults = int(n)
		}
	}
	fileType, _ := params["type"].(string)

	// Prefer fd, fall back to find
	var cmd *exec.Cmd
	if _, err := exec.LookPath("fd"); err == nil {
		args := []string{"--color", "never"}
		if maxResults > 0 {
			args = append(args, "--max-results", fmt.Sprintf("%d", maxResults))
		}
		if fileType == "f" {
			args = append(args, "--type", "f")
		} else if fileType == "d" {
			args = append(args, "--type", "d")
		}
		args = append(args, "--glob", pattern)
		if path != "" {
			args = append(args, path)
		}
		cmd = exec.CommandContext(ctx, "fd", args...)
	} else {
		// find -name "pattern"
		findArgs := []string{"."}
		if path != "" {
			findArgs = []string{path}
		}
		findArgs = append(findArgs, "-name", pattern)
		if fileType == "f" {
			findArgs = append(findArgs, "-type", "f")
		} else if fileType == "d" {
			findArgs = append(findArgs, "-type", "d")
		}
		cmd = exec.CommandContext(ctx, "find", findArgs...)
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, fmt.Errorf("find: %w\n%s", err, stderr.String())
	}

	output := strings.TrimRight(stdout.String(), "\n")
	if output == "" {
		return &Result{
			Content: []ContentBlock{{Type: "text", Text: "No files found"}},
			Details: map[string]any{"count": 0},
		}, nil
	}

	lines := strings.Split(output, "\n")
	if len(lines) > maxResults {
		lines = lines[:maxResults]
		lines = append(lines, fmt.Sprintf("... and %d more results", len(lines)-maxResults))
	}

	return &Result{
		Content: []ContentBlock{{Type: "text", Text: strings.Join(lines, "\n")}},
		Details: map[string]any{"count": len(lines)},
	}, nil
}
