package tool

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// BashTool executes shell commands.
type BashTool struct {
	timeout time.Duration
}

func NewBashTool() *BashTool {
	return &BashTool{timeout: 30 * time.Second}
}

func (t *BashTool) Name() string { return "bash" }

func (t *BashTool) Description() string {
	return "Execute a bash command in the current working directory. Returns stdout and stderr. Output is truncated to last 50KB."
}

func (t *BashTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"command": map[string]any{
				"type":        "string",
				"description": "The bash command to execute",
			},
			"timeout": map[string]any{
				"type":        "integer",
				"description": "Timeout in seconds (default: 30)",
				"default":     30,
			},
			"workdir": map[string]any{
				"type":        "string",
				"description": "Working directory (default: current directory)",
			},
		},
		"required": []string{"command"},
	}
}

func (t *BashTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	command, _ := params["command"].(string)
	if command == "" {
		return nil, fmt.Errorf("command is required")
	}

	timeout := t.timeout
	if v, ok := params["timeout"]; ok {
		switch n := v.(type) {
		case int:
			timeout = time.Duration(n) * time.Second
		case float64:
			timeout = time.Duration(n) * time.Second
		}
	}

	workdir := ""
	if v, ok := params["workdir"]; ok {
		workdir, _ = v.(string)
	}

	ctx, cancel := context.WithTimeoutCause(ctx, timeout, fmt.Errorf("command timed out after %v", timeout))
	defer cancel()

	cmd := exec.CommandContext(ctx, "bash", "-c", command)
	if workdir != "" {
		cmd.Dir = workdir
	}

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()

	exitCode := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			exitCode = exitErr.ExitCode()
		} else {
			// Timeout or other error
			return &Result{
				Content: []ContentBlock{{Type: "text", Text: fmt.Sprintf("Error: %v\nStderr: %s", err, truncate(stderr.String(), 50000))}},
				Details: map[string]any{"exit_code": -1, "error": err.Error()},
			}, nil
		}
	}

	out := stdout.String()
	errOut := stderr.String()

	// Build result text
	var result strings.Builder
	if out != "" {
		result.WriteString(truncate(out, 50000))
	}
	if errOut != "" {
		if result.Len() > 0 {
			result.WriteString("\n")
		}
		result.WriteString(truncate(errOut, 50000))
	}
	if exitCode != 0 {
		if result.Len() > 0 {
			result.WriteString("\n")
		}
		fmt.Fprintf(&result, "Exit code: %d", exitCode)
	}

	return &Result{
		Content: []ContentBlock{{Type: "text", Text: result.String()}},
		Details: map[string]any{"exit_code": exitCode},
	}, nil
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return "[Output truncated]\n" + s[len(s)-max:]
}
