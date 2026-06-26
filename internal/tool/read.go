package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// ReadTool implements file reading with offset/limit support.
type ReadTool struct{}

func NewReadTool() *ReadTool { return &ReadTool{} }

func (t *ReadTool) Name() string { return "read" }

func (t *ReadTool) Description() string {
	return "Read the contents of a file. Supports text files and images (jpg, png, gif, webp). Output is limited. Use offset/limit for large files."
}

func (t *ReadTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Path to the file to read (relative or absolute)",
			},
			"offset": map[string]any{
				"type":        "integer",
				"description": "Line number to start reading from (1-indexed)",
				"default":     1,
			},
			"limit": map[string]any{
				"type":        "integer",
				"description": "Maximum number of lines to read",
			},
		},
		"required": []string{"path"},
	}
}

func (t *ReadTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	path, _ := params["path"].(string)
	if path == "" {
		return nil, fmt.Errorf("path is required")
	}

	// Resolve relative paths
	if !filepath.IsAbs(path) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("getwd: %w", err)
		}
		path = filepath.Join(wd, path)
	}

	// Check file exists
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("stat %s: %w", path, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%s is a directory, not a file", path)
	}

	// Handle images
	ext := filepath.Ext(path)
	switch ext {
	case ".jpg", ".jpeg", ".png", ".gif", ".webp":
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read image %s: %w", path, err)
		}
		return &Result{
			Content: []ContentBlock{
				{
					Type:      "image",
					ImageData: string(data),
					MediaType: mimeType(ext),
				},
			},
			Details: map[string]any{"size": info.Size()},
		}, nil
	}

	// Text file
	offset := 1
	if v, ok := params["offset"]; ok {
		switch n := v.(type) {
		case int:
			offset = n
		case float64:
			offset = int(n)
		}
	}
	if offset < 1 {
		offset = 1
	}

	limit := 0
	if v, ok := params["limit"]; ok {
		switch n := v.(type) {
		case int:
			limit = n
		case float64:
			limit = int(n)
		}
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	content := string(data)
	lines := splitLines(content)

	start := offset - 1
	if start >= len(lines) {
		return &Result{
			Content: []ContentBlock{{Type: "text", Text: "[File is empty or offset beyond end]"}},
			Details: map[string]any{"total_lines": len(lines), "size": info.Size()},
		}, nil
	}

	var out string
	if limit > 0 {
		end := start + limit
		if end > len(lines) {
			end = len(lines)
		}
		out = joinLines(lines[start:end])
	} else {
		out = joinLines(lines[start:])
	}

	return &Result{
		Content: []ContentBlock{{Type: "text", Text: out}},
		Details: map[string]any{"total_lines": len(lines), "size": info.Size()},
	}, nil
}

func mimeType(ext string) string {
	switch ext {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "application/octet-stream"
	}
}

func splitLines(s string) []string {
	var lines []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			lines = append(lines, s[start:i])
			start = i + 1
		}
	}
	if start < len(s) {
		lines = append(lines, s[start:])
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func joinLines(lines []string) string {
	out := ""
	for i, l := range lines {
		if i > 0 {
			out += "\n"
		}
		out += l
	}
	return out
}
