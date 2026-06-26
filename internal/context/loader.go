// Package context handles loading AGENTS.md / CLAUDE.md / COG.md context files.
package context

import (
	"os"
	"path/filepath"
	"strings"
)

// Loader discovers and loads context files from standard locations.
type Loader struct {
	// Files that were loaded
	Files []string
}

// NewLoader creates a new context loader.
func NewLoader() *Loader {
	return &Loader{}
}

// Load discovers and loads context files from:
//  1. ~/.cog/COG.md (global)
//  2. Parent directories from cwd up to repo root (COG.md, AGENTS.md, CLAUDE.md)
//  3. Current directory
//
// Returns the concatenated content of all found files.
func (l *Loader) Load() (string, error) {
	var parts []string

	// 1. Global context file
	home, err := os.UserHomeDir()
	if err == nil {
		globalPath := filepath.Join(home, ".cog", "COG.md")
		content, err := os.ReadFile(globalPath)
		if err == nil {
			parts = append(parts, string(content))
			l.Files = append(l.Files, globalPath)
		}
	}

	// 2. Walk up from cwd to find project context files
	wd, err := os.Getwd()
	if err == nil {
		contextFiles := l.walkUp(wd)
		for _, path := range contextFiles {
			content, err := os.ReadFile(path)
			if err == nil {
				parts = append(parts, string(content))
				l.Files = append(l.Files, path)
			}
		}
	}

	return strings.Join(parts, "\n\n"), nil
}

// walkUp walks up from start directory to find context files.
func (l *Loader) walkUp(start string) []string {
	var found []string

	dir := start
	for {
		// Check for context files in order of precedence
		for _, name := range []string{"COG.md", "AGENTS.md", "CLAUDE.md"} {
			path := filepath.Join(dir, name)
			if _, err := os.Stat(path); err == nil {
				found = append(found, path)
				break // Only take the first match per directory
			}
		}

		// Stop at filesystem root
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent

		// Optionally stop at git repo root
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			// Don't stop — keep going to root to find global configs
			// but we've already processed this dir
		}
	}

	return found
}

// SystemPrompt builds the full system prompt from context files + defaults.
func SystemPrompt(contextContent string) string {
	var b strings.Builder

	b.WriteString(`You are cog, an AI coding agent. You have access to a set of tools to help the user fulfill their requests.

You can read files, write files, edit files, execute bash commands, search for patterns, find files, and list directories.

When the user asks you to do something:
1. Use the appropriate tools to gather information and make changes
2. Think step by step
3. Verify your work

Core rules:
- Always show the user what you're doing before doing it
- Use bash to install dependencies when needed
- Use edit for surgical changes to existing files
- Use write for new files or complete rewrites
- Read files before editing them to understand their content
- If a command fails, diagnose and retry

`)

	if contextContent != "" {
		b.WriteString("## Project Context\n\n")
		b.WriteString(contextContent)
		b.WriteString("\n\n")
	}

	b.WriteString(`## Available Tools

You have the following tools available:
- read: Read file contents
- write: Create or overwrite files
- edit: Apply search/replace edits to files
- bash: Execute shell commands
- grep: Search for patterns in files
- find: Find files matching a pattern
- ls: List directory contents

Use these tools to complete the user's requests.`)

	return b.String()
}
