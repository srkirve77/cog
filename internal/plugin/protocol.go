// Package plugin implements the subprocess plugin system.
// Plugins are executables that communicate over stdin/stdout using JSON-LD framing.
package plugin

import (
	"encoding/json"

	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/tool"
)

// Message types for the plugin protocol.
const (
	MsgTypeRegister     = "register"
	MsgTypeExecuteTool  = "execute_tool"
	MsgTypeToolResult   = "tool_result"
	MsgTypeEvent        = "event"
	MsgTypeBlockEvent   = "block_event"
	MsgTypeLog          = "log"
	MsgTypeError        = "error"
)

// PluginMessage is a single JSON-LD message between cog and a plugin.
type PluginMessage struct {
	Type string          `json:"type"`
	ID   string          `json:"id,omitempty"`
	Name string          `json:"name,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// RegisterMessage is sent by the plugin on startup to announce its capabilities.
type RegisterMessage struct {
	Tools    []tool.ToolSpec `json:"tools"`
	Commands []CommandSpec   `json:"commands"`
	Events   []string        `json:"events"`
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

// ToolResultMessage is sent by the plugin with the result of a tool execution.
type ToolResultMessage struct {
	ID      string           `json:"id"`
	Content []tool.ContentBlock `json:"content"`
	Error   string           `json:"error,omitempty"`
}

// EventMessage is sent by cog to notify the plugin of an event.
type EventMessage struct {
	Name string          `json:"name"`
	Data json.RawMessage `json:"data"`
}

// BlockEventMessage is sent by the plugin to block an event.
type BlockEventMessage struct {
	Reason string `json:"reason"`
}

// ToCommand converts a CommandSpec to the internal Command type.
func (s CommandSpec) ToCommand() *command.Command {
	return &command.Command{
		Name:        s.Name,
		Description: s.Description,
	}
}
