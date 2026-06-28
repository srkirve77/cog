// Package tool defines the Tool interface and manages built-in + plugin tool registration.
package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
)

// Result is the standard result returned by a tool execution.
type Result struct {
	Content []ContentBlock `json:"content"`
	Details map[string]any `json:"details,omitempty"`
}

// ContentBlock represents a piece of content in a tool result.
type ContentBlock struct {
	Type string `json:"type"` // "text" or "image"
	Text string `json:"text,omitempty"`
	// Image data (base64 + media_type) for image results
	ImageData string `json:"source,omitempty"`
	MediaType string `json:"media_type,omitempty"`
}

// ToolSpec describes a tool for LLM function calling.
type ToolSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	// InputSchema is a JSON Schema object defining the tool's parameters
	InputSchema map[string]any `json:"input_schema"`
}

// Tool is the interface every built-in and plugin tool must implement.
type Tool interface {
	// Name returns the tool's unique name.
	Name() string
	// Description returns a human-readable description.
	Description() string
	// Parameters returns a JSON Schema describing the tool's input.
	Parameters() map[string]any
	// Execute runs the tool with the given JSON-decoded parameters.
	Execute(ctx context.Context, params map[string]any) (*Result, error)
}

// Registry manages tool registration and dispatch.
type Registry struct {
	mu    sync.RWMutex
	tools map[string]Tool
}

// NewRegistry creates an empty tool registry.
func NewRegistry() *Registry {
	return &Registry{
		tools: make(map[string]Tool),
	}
}

// Register adds a tool to the registry.
func (r *Registry) Register(t Tool) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	name := t.Name()
	if _, ok := r.tools[name]; ok {
		return fmt.Errorf("tool %q already registered", name)
	}
	r.tools[name] = t
	return nil
}

// Unregister removes a tool from the registry.
func (r *Registry) Unregister(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.tools, name)
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.tools[name]
	return t, ok
}

// List returns all registered tool names.
func (r *Registry) List() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	names := make([]string, 0, len(r.tools))
	for n := range r.tools {
		names = append(names, n)
	}
	return names
}

// Specs returns all tool specifications for LLM function calling.
func (r *Registry) Specs() []ToolSpec {
	r.mu.RLock()
	defer r.mu.RUnlock()
	specs := make([]ToolSpec, 0, len(r.tools))
	for _, t := range r.tools {
		specs = append(specs, ToolSpec{
			Name:        t.Name(),
			Description: t.Description(),
			InputSchema: t.Parameters(),
		})
	}
	return specs
}

// Execute dispatches a tool call by name.
func (r *Registry) Execute(ctx context.Context, name string, paramsJSON json.RawMessage) (*Result, error) {
	t, ok := r.Get(name)
	if !ok {
		return nil, fmt.Errorf("tool %q not found", name)
	}
	var params map[string]any
	if len(paramsJSON) > 0 {
		if err := json.Unmarshal(paramsJSON, &params); err != nil {
			// Malformed JSON — fall back to empty params (tools use their own defaults)
			params = make(map[string]any)
		}
	} else {
		params = make(map[string]any)
	}
	return t.Execute(ctx, params)
}
