package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// EditTool applies search/replace diffs to files.
type EditTool struct{}

func NewEditTool() *EditTool { return &EditTool{} }

func (t *EditTool) Name() string { return "edit" }

func (t *EditTool) Description() string {
	return "Apply a search/replace diff to a file. The oldText must match exactly once in the file. For multiple changes, call this tool multiple times."
}

func (t *EditTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path to the file to edit (relative or absolute)",
			},
			"oldText": map[string]any{
				"type":        "string",
				"description": "Exact text to find and replace (must match exactly once)",
			},
			"newText": map[string]any{
				"type":        "string",
				"description": "Replacement text",
			},
		},
		"required": []string{"path", "oldText", "newText"},
	}
}

func (t *EditTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	path, _ := params["path"].(string)
	if path == "" {
		return nil, fmt.Errorf("path is required")
	}
	oldText, _ := params["oldText"].(string)
	newText, _ := params["newText"].(string)

	// Resolve relative paths
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("getwd: %w", err)
		}
		path = filepath.Join(wd, path)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	content := string(data)

	// Count occurrences
	count := strings.Count(content, oldText)
	if count == 0 {
		return nil, fmt.Errorf("oldText not found in %s", path)
	}
	if count > 1 {
		return nil, fmt.Errorf("oldText matches %d times in %s (must match exactly once)", count, path)
	}

	newContent := strings.ReplaceAll(content, oldText, newText)

	if err := os.WriteFile(path, []byte(newContent), 0644); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}

	return &Result{
		Content: []ContentBlock{{
			Type: "text",
			Text: fmt.Sprintf("Applied edit to %s (%d bytes changed)", path, len(newContent)-len(content)),
		}},
		Details: map[string]any{
			"path":        path,
			"old_size":    len(content),
			"new_size":    len(newContent),
			"diff_length": len(newContent) - len(content),
		},
	}, nil
}
