// Package command provides the built-in /command system.
package command

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// Command is a handler for a /command.
type Command struct {
	// Name is the command name (without the /)
	Name string
	// Description shown in help
	Description string
	// Handler is called when the command is invoked
	Handler func(ctx context.Context, args string) (string, error)
}

// Registry manages command registration and dispatch.
type Registry struct {
	mu   sync.RWMutex
	cmds map[string]*Command
}

// NewRegistry creates an empty command registry.
func NewRegistry() *Registry {
	return &Registry{
		cmds: make(map[string]*Command),
	}
}

// Register adds a command to the registry.
func (r *Registry) Register(cmd *Command) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := strings.ToLower(cmd.Name)
	if _, ok := r.cmds[name]; ok {
		return fmt.Errorf("command /%s already registered", name)
	}
	r.cmds[name] = cmd
	return nil
}

// Dispatch parses a line and dispatches to the matching command.
// Returns (handled, output, error).
func (r *Registry) Dispatch(ctx context.Context, line string) (bool, string, error) {
	if !strings.HasPrefix(line, "/") {
		return false, "", nil
	}

	parts := strings.SplitN(line[1:], " ", 2)
	name := strings.ToLower(parts[0])
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}

	r.mu.RLock()
	cmd, ok := r.cmds[name]
	r.mu.RUnlock()

	if !ok {
		return false, "", nil
	}

	output, err := cmd.Handler(ctx, args)
	if err != nil {
		return true, "", fmt.Errorf("command /%s: %w", name, err)
	}
	return true, output, nil
}

// List returns all registered commands.
func (r *Registry) List() []*Command {
	r.mu.RLock()
	defer r.mu.RUnlock()
	cmds := make([]*Command, 0, len(r.cmds))
	for _, c := range r.cmds {
		cmds = append(cmds, c)
	}
	return cmds
}

// ListNames returns all registered command names sorted alphabetically.
func (r *Registry) ListNames() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.cmds))
	for name := range r.cmds {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// Suggest returns commands that start with the given prefix.
func (r *Registry) Suggest(prefix string) []string {
	if prefix == "" {
		return r.ListNames()
	}
	prefix = strings.ToLower(prefix)
	r.mu.RLock()
	defer r.mu.RUnlock()
	var matches []string
	for name := range r.cmds {
		if strings.HasPrefix(name, prefix) {
			matches = append(matches, name)
		}
	}
	sort.Strings(matches)
	return matches
}

// SuggestWithDescriptions returns up to maxCount commands matching the prefix,
// each formatted as "/name  description".
func (r *Registry) SuggestWithDescriptions(prefix string, maxCount int) []string {
	names := r.Suggest(prefix)
	if len(names) > maxCount {
		names = names[:maxCount]
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	suggestions := make([]string, 0, len(names))
	for _, n := range names {
		if cmd, ok := r.cmds[n]; ok {
			suggestions = append(suggestions, fmt.Sprintf("/%-12s %s", cmd.Name, cmd.Description))
		}
	}
	return suggestions
}
