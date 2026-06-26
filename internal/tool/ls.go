package tool

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// LsTool lists directory contents.
type LsTool struct{}

func NewLsTool() *LsTool { return &LsTool{} }

func (t *LsTool) Name() string { return "ls" }

func (t *LsTool) Description() string {
	return "List directory contents with file sizes, permissions, and modification times."
}

func (t *LsTool) Parameters() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{
				"type":        "string",
				"description": "Directory path (default: current directory)",
			},
			"long": map[string]any{
				"type":        "boolean",
				"description": "Show detailed listing (permissions, size, mod time)",
				"default":     false,
			},
			"show_hidden": map[string]any{
				"type":        "boolean",
				"description": "Show hidden files (those starting with .)",
				"default":     false,
			},
			"max_results": map[string]any{
				"type":        "integer",
				"description": "Maximum number of entries",
				"default":     100,
			},
		},
	}
}

type dirEntry struct {
	name    string
	isDir   bool
	size    int64
	mode    os.FileMode
	modTime string
}

func (t *LsTool) Execute(ctx context.Context, params map[string]any) (*Result, error) {
	dir := "."
	if v, ok := params["path"]; ok {
		dir, _ = v.(string)
	}
	long, _ := params["long"].(bool)
	showHidden, _ := params["show_hidden"].(bool)
	maxResults := 100
	if v, ok := params["max_results"]; ok {
		switch n := v.(type) {
		case int:
			maxResults = n
		case float64:
			maxResults = int(n)
		}
	}

	if !filepath.IsAbs(dir) {
		wd, err := os.Getwd()
		if err != nil {
			return nil, fmt.Errorf("getwd: %w", err)
		}
		dir = filepath.Join(wd, dir)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", dir, err)
	}

	var listing []dirEntry
	for _, e := range entries {
		if !showHidden && strings.HasPrefix(e.Name(), ".") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		listing = append(listing, dirEntry{
			name:    e.Name(),
			isDir:   e.IsDir(),
			size:    info.Size(),
			mode:    info.Mode(),
			modTime: info.ModTime().Format("Jan 02 15:04"),
		})
	}

	sort.Slice(listing, func(i, j int) bool {
		return listing[i].name < listing[j].name
	})

	if len(listing) > maxResults {
		listing = listing[:maxResults]
	}

	var result strings.Builder
	for _, e := range listing {
		if long {
			prefix := "-"
			if e.isDir {
				prefix = "d"
			}
			result.WriteString(fmt.Sprintf("%s%s %8d %s %s\n",
				prefix, e.mode.Perm(), e.size, e.modTime, e.name))
		} else {
			if e.isDir {
				result.WriteString(e.name + "/\n")
			} else {
				result.WriteString(e.name + "\n")
			}
		}
	}

	return &Result{
		Content: []ContentBlock{{Type: "text", Text: strings.TrimRight(result.String(), "\n")}},
		Details: map[string]any{"count": len(listing)},
	}, nil
}
