// Package plugin provides the SDK for building cog plugins.
// Plugin authors can use this package to build plugins in Go,
// or use the protocol directly from any language.
package plugin

import (
	"encoding/json"
)

// Message types for the plugin protocol.
const (
	MsgTypeRegister    = "register"
	MsgTypeExecuteTool = "execute_tool"
	MsgTypeToolResult  = "tool_result"
	MsgTypeEvent       = "event"
	MsgTypeBlockEvent  = "block_event"
)

// PluginMessage is a message between cog and a plugin.
type PluginMessage struct {
	Type string          `json:"type"`
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// RegisterMessage is sent by the plugin on startup.
type RegisterMessage struct {
	Tools    []ToolSpec    `json:"tools"`
	Commands []CommandSpec `json:"commands"`
	Events   []string      `json:"events"`
}

// ToolSpec describes a tool for LLM function calling.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

// CommandSpec describes a /command provided by a plugin.
type CommandSpec struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

// ToolExecuteMessage is sent by cog to execute a tool.
type ToolExecuteMessage struct {
	ID     string          `json:"id"`
	Name   string          `json:"name"`
	Params json.RawMessage `json:"params"`
}

// ToolResultMessage is sent by the plugin with the result.
type ToolResultMessage struct {
	ID      string         `json:"id"`
	Content []ContentBlock `json:"content,omitempty"`
	Error   string         `json:"error,omitempty"`
}

// EventMessage is sent by cog to notify the plugin.
type EventMessage struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

// BlockEventMessage is sent by the plugin to block an event.
type BlockEventMessage struct {
	Reason string `json:"reason"`
}

// ContentBlock represents a piece of content in a tool result.
type ContentBlock struct {
	Type string `json:"type"`
	Text string `json:"text,omitempty"`
}
