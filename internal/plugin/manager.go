package plugin

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"sync"

	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/tool"
)

// Plugin represents a running plugin subprocess.
type Plugin struct {
	Name     string
	Path     string
	Cmd      *exec.Cmd
	Stdin    io.WriteCloser
	Stdout   io.ReadCloser
	Reader   *bufio.Scanner
	mu       sync.Mutex

	Tools    []tool.ToolSpec
	Commands []CommandSpec
	Events   []string
}

// Manager handles plugin discovery, lifecycle, and message routing.
type Manager struct {
	dirs     []string
	plugins  map[string]*Plugin
	mu       sync.RWMutex
	toolReg  *tool.Registry
	cmdReg   *command.Registry
}

// NewManager creates a plugin manager that scans the given directories.
func NewManager(dirs []string, toolReg *tool.Registry, cmdReg *command.Registry) *Manager {
	return &Manager{
		dirs:    dirs,
		plugins: make(map[string]*Plugin),
		toolReg: toolReg,
		cmdReg:  cmdReg,
	}
}

// Discover scans plugin directories for executable files and returns their names.
func (m *Manager) Discover() []string {
	var found []string

	for _, dir := range m.dirs {
		entries, err := os.ReadDir(dir)
		if err != nil {
			if !os.IsNotExist(err) {
				slog.Warn("plugin dir read", "dir", dir, "err", err)
			}
			continue
		}

		for _, e := range entries {
			// Must be executable
			info, err := e.Info()
			if err != nil {
				continue
			}

			// Check executable bit
			if info.Mode()&0111 == 0 {
				continue
			}

			path := filepath.Join(dir, e.Name())
			found = append(found, path)
		}
	}

	return found
}

// LoadPlugin starts a plugin and processes its registration message.
func (m *Manager) LoadPlugin(path string) error {
	name := filepath.Base(path)

	cmd := exec.Command(path)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("stdout pipe: %w", err)
	}
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start plugin %s: %w", name, err)
	}

	plugin := &Plugin{
		Name:   name,
		Path:   path,
		Cmd:    cmd,
		Stdin:  stdin,
		Stdout: stdout,
		Reader: bufio.NewScanner(stdout),
	}

	// Read registration message
	if plugin.Reader.Scan() {
		line := plugin.Reader.Text()
		var msg PluginMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			stdin.Close()
			cmd.Process.Kill()
			return fmt.Errorf("plugin %s: invalid registration: %w", name, err)
		}

		if msg.Type != MsgTypeRegister {
			stdin.Close()
			cmd.Process.Kill()
			return fmt.Errorf("plugin %s: expected register message, got %s", name, msg.Type)
		}

		var reg RegisterMessage
		if err := json.Unmarshal(msg.Data, &reg); err != nil {
			stdin.Close()
			cmd.Process.Kill()
			return fmt.Errorf("plugin %s: invalid register data: %w", name, err)
		}

		plugin.Tools = reg.Tools
		plugin.Commands = reg.Commands
		plugin.Events = reg.Events

		slog.Info("plugin loaded", "name", name, "tools", len(reg.Tools), "commands", len(reg.Commands))
	} else {
		stdin.Close()
		cmd.Process.Kill()
		return fmt.Errorf("plugin %s: no registration message received", name)
	}

	m.mu.Lock()
	m.plugins[name] = plugin
	m.mu.Unlock()

	// Register tools
	for _, ts := range plugin.Tools {
		// Create a wrapper tool that forwards to the plugin
		t := &pluginTool{
			spec:     ts,
			plugin:   plugin,
			manager:  m,
		}
		if err := m.toolReg.Register(t); err != nil {
			slog.Warn("register plugin tool", "plugin", name, "tool", ts.Name, "err", err)
		}
	}

	// Register commands
	for _, cs := range plugin.Commands {
		// Plugins can register commands — for now, log them
		slog.Debug("plugin command", "plugin", name, "command", cs.Name)
		_ = cs
	}

	return nil
}

// SendMessage sends a JSON-LD message to a specific plugin.
func (m *Manager) SendMessage(pluginName string, msg PluginMessage) error {
	m.mu.RLock()
	plugin, ok := m.plugins[pluginName]
	m.mu.RUnlock()
	if !ok {
		return fmt.Errorf("plugin %s not loaded", pluginName)
	}

	plugin.mu.Lock()
	defer plugin.mu.Unlock()

	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = plugin.Stdin.Write(append(data, '\n'))
	return err
}

// ShutdownAll kills all running plugins.
func (m *Manager) ShutdownAll() {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for name, plugin := range m.plugins {
		plugin.Stdin.Close()
		plugin.Cmd.Process.Kill()
		slog.Debug("plugin stopped", "name", name)
	}
}

// pluginTool wraps a plugin tool spec into a Tool interface.
type pluginTool struct {
	spec    tool.ToolSpec
	plugin  *Plugin
	manager *Manager
}

func (p *pluginTool) Name() string { return p.spec.Name }
func (p *pluginTool) Description() string { return p.spec.Description }
func (p *pluginTool) Parameters() map[string]any { return p.spec.InputSchema }

func (p *pluginTool) Execute(ctx context.Context, params map[string]any) (*tool.Result, error) {
	paramsJSON, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("marshal params: %w", err)
	}

	msg := PluginMessage{
		Type: MsgTypeExecuteTool,
		ID:   p.spec.Name,
		Name: p.spec.Name,
		Data: paramsJSON,
	}

	if err := p.manager.SendMessage(p.plugin.Name, msg); err != nil {
		return nil, fmt.Errorf("send to plugin: %w", err)
	}

	// Read response (one line)
	if p.plugin.Reader.Scan() {
		line := p.plugin.Reader.Text()
		var resp PluginMessage
		if err := json.Unmarshal([]byte(line), &resp); err != nil {
			return nil, fmt.Errorf("plugin response parse: %w", err)
		}

		if resp.Type == MsgTypeError {
			return nil, fmt.Errorf("plugin error: %s", string(resp.Data))
		}

		if resp.Type == MsgTypeToolResult {
			var result ToolResultMessage
			if err := json.Unmarshal(resp.Data, &result); err != nil {
				return nil, fmt.Errorf("plugin result parse: %w", err)
			}
			if result.Error != "" {
				return nil, fmt.Errorf("plugin: %s", result.Error)
			}
			return &tool.Result{
				Content: result.Content,
			}, nil
		}
	}

	return nil, fmt.Errorf("plugin: no response")
}
