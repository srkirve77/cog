// Package ui implements the terminal user interface using Bubble Tea.
package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shubhamkirve/cog/internal/agent"
	"github.com/shubhamkirve/cog/internal/config"
	"github.com/shubhamkirve/cog/internal/llm"
	"github.com/shubhamkirve/cog/internal/tool"
)

// Styles
var (
	styleHeader = lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#7C3AED")).
			Padding(0, 1)

	styleUser = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#10B981")).
			Bold(true)

	styleAssistant = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#60A5FA")).
			Bold(true)

	styleToolCall = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#F59E0B"))

	styleToolResult = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#6B7280"))

	styleError = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#EF4444"))

	styleFooter = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#9CA3AF")).
			Padding(0, 1)

	styleInput = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("#374151")).
			Padding(0, 1)

	styleSpinner = lipgloss.NewStyle().
			Foreground(lipgloss.Color("#7C3AED"))
)

// UIMessage represents a rendered message in the UI.
type UIMessage struct {
	Role    string
	Content string
}

// --- Bubble Tea message types for streaming ---
type streamTextMsg struct {
	text string
}

type streamToolCallMsg struct {
	id   string
	name string
}

type streamToolResultMsg struct {
	id   string
	text string
}

type streamDoneMsg struct {
	content string
	usage   llm.Usage
}

type streamErrorMsg struct {
	err error
}

// Model is the main Bubble Tea model.
type Model struct {
	width       int
	height      int
	viewport    viewport.Model
	messages    []UIMessage
	input       []rune
	inputPos    int
	agent       *agent.Agent
	cfg         *config.Config
	processing  bool
	currentResponse strings.Builder
	spinner     spinner.Model
	toolCalls   int
	usage       llm.Usage
	cancel      context.CancelFunc
	program     *tea.Program
	quitting    bool
	doneCh      chan struct{} // closed when agent finishes
}

// NewModel creates a new UI model.
func NewModel(a *agent.Agent, cfg *config.Config) *Model {
	vp := viewport.New(80, 20)
	vp.Style = lipgloss.NewStyle().Padding(0, 1)
	s := spinner.New()
	s.Style = styleSpinner
	return &Model{
		viewport: vp,
		messages: []UIMessage{},
		input:    []rune{},
		agent:    a,
		cfg:      cfg,
		spinner:  s,
	}
}

func (m *Model) Init() tea.Cmd {
	return tea.Batch(
		m.spinner.Tick,
		tea.SetWindowTitle("cog — AI Coding Agent"),
	)
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.viewport.Width = msg.Width - 2
		m.viewport.Height = msg.Height - 5
		return m, nil

	case tea.KeyMsg:
		if m.quitting {
			return m, tea.Quit
		}

		switch msg.String() {
		case "ctrl+c":
			if m.processing {
				if m.cancel != nil {
					m.cancel()
				}
				m.processing = false
				m.addMessage("system", "Cancelled")
				return m, nil
			}
			m.quitting = true
			return m, tea.Quit

		case "enter":
			if m.processing {
				return m, nil
			}
			text := string(m.input)
			m.input = []rune{}
			m.inputPos = 0
			if text == "" {
				return m, nil
			}
			if text == "/quit" || text == "/exit" {
				m.quitting = true
				return m, tea.Quit
			}

			// Handle !commands (bash execution)
			if strings.HasPrefix(text, "!!") {
				// Run command AND send result to agent
				cmdText := strings.TrimSpace(text[2:])
				output, err := runShellCommand(cmdText)
				result := cmdText + "\n" + output
				if err != nil {
					result += "\nError: " + err.Error()
				}
				m.addMessage("user", "!"+cmdText+" (result sent to agent)")
				m.processing = true
				m.currentResponse.Reset()
				m.toolCalls = 0
				m.usage = llm.Usage{}
				return m, m.runAgentStream(result)
			}
			if strings.HasPrefix(text, "!") && !strings.HasPrefix(text, "!!") {
				// Run command, show output, don't send to agent
				cmdText := strings.TrimSpace(text[1:])
				output, err := runShellCommand(cmdText)
				if err != nil {
					m.addMessage("error", fmt.Sprintf("command failed: %v\n%s", err, output))
				} else {
					m.addMessage("tool_result", output)
				}
				return m, nil
			}

			m.addMessage("user", text)
			m.processing = true
			m.currentResponse.Reset()
			m.toolCalls = 0
			m.usage = llm.Usage{}
			m.doneCh = make(chan struct{})

			return m, m.runAgentStream(text)

		case "backspace":
			if m.inputPos > 0 {
				m.input = append(m.input[:m.inputPos-1], m.input[m.inputPos:]...)
				m.inputPos--
			}
		case "delete":
			if m.inputPos < len(m.input) {
				m.input = append(m.input[:m.inputPos], m.input[m.inputPos+1:]...)
			}
		case "left":
			if m.inputPos > 0 {
				m.inputPos--
			}
		case "right":
			if m.inputPos < len(m.input) {
				m.inputPos++
			}
		case "tab":
			return m, m.handleTabCompletion()
		case "home":
			m.inputPos = 0
		case "end":
			m.inputPos = len(m.input)
		case "ctrl+u":
			m.input = []rune{}
			m.inputPos = 0
		default:
			if len(msg.String()) == 1 {
				r := []rune(msg.String())[0]
				m.input = append(m.input[:m.inputPos], append([]rune{r}, m.input[m.inputPos:]...)...)
				m.inputPos++
			}
		}

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case streamTextMsg:
		m.currentResponse.WriteString(msg.text)
		return m, nil

	case streamToolCallMsg:
		m.addMessage("tool", fmt.Sprintf("🛠  %s(...)", msg.name))
		return m, nil

	case streamToolResultMsg:
		m.addMessage("tool_result", truncateString(msg.text, 200))
		return m, nil

	case streamDoneMsg:
		if msg.content != "" {
			m.addMessage("assistant", msg.content)
		}
		m.usage = msg.usage
		m.processing = false
		return m, nil

	case streamErrorMsg:
		m.addMessage("error", msg.err.Error())
		m.processing = false
		return m, nil
	}

	return m, nil
}

func (m *Model) View() string {
	if m.quitting {
		return "Goodbye!\n"
	}

	var b strings.Builder
	b.WriteString(styleHeader.Render(" cog — AI Coding Agent"))
	b.WriteString("\n\n")

	m.viewport.SetContent(m.renderMessages())
	b.WriteString(m.viewport.View())
	b.WriteString("\n")

	footerText := fmt.Sprintf(" %s | %s | ↑↓ scroll",
		m.cfg.Model, m.cfg.Provider,
	)
	if m.processing {
		footerText = fmt.Sprintf("%s %s", m.spinner.View(), footerText)
	}
	if m.usage.InputTokens > 0 {
		footerText += fmt.Sprintf(" | ↑%d ↓%d", m.usage.InputTokens, m.usage.OutputTokens)
	}
	b.WriteString(styleFooter.Render(strings.Repeat("─", m.width-1)))
	b.WriteString("\n")
	b.WriteString(styleFooter.Render(footerText))
	b.WriteString("\n")

	inputText := string(m.input)
	if m.inputPos <= len(inputText) {
		inputText = inputText[:m.inputPos] + "│" + inputText[m.inputPos:]
	}
	if m.processing {
		b.WriteString(styleInput.Render("[processing... press Ctrl+C to cancel]"))
	} else {
		b.WriteString(styleInput.Render("> " + inputText))
	}

	return b.String()
}

func (m *Model) renderMessages() string {
	if len(m.messages) == 0 {
		return styleToolResult.Render("Type a message and press Enter to start.\nType /help for commands, /quit to exit.")
	}

	var b strings.Builder
	for _, msg := range m.messages {
		switch msg.Role {
		case "user":
			b.WriteString(styleUser.Render("You:") + " " + msg.Content + "\n\n")
		case "assistant":
			b.WriteString(styleAssistant.Render("cog:") + " " + msg.Content + "\n\n")
		case "tool":
			b.WriteString(styleToolCall.Render(msg.Content) + "\n\n")
		case "tool_result":
			b.WriteString(styleToolResult.Render(msg.Content) + "\n\n")
		case "system":
			b.WriteString(styleToolResult.Render("─ " + msg.Content) + "\n\n")
		case "error":
			b.WriteString(styleError.Render("Error: " + msg.Content) + "\n\n")
		}
	}
	if m.processing && m.currentResponse.Len() > 0 {
		b.WriteString(styleAssistant.Render("cog:") + " " + m.currentResponse.String() + "\n")
	}
	return b.String()
}

func (m *Model) addMessage(role, content string) {
	m.messages = append(m.messages, UIMessage{Role: role, Content: content})
	m.viewport.GotoBottom()
}

// runAgentStream starts a goroutine that runs the agent and sends stream events
// back to the Bubble Tea event loop via program.Send().
func (m *Model) runAgentStream(prompt string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithCancel(context.Background())
		m.cancel = cancel
		prog := m.program

		// Set up callbacks that push messages to the Bubble Tea event loop
		m.agent.OnStream = func(event llm.StreamEvent) {
			if prog == nil {
				return
			}
			switch event.Type {
			case "text":
				prog.Send(streamTextMsg{text: event.Content})
			case "tool_use":
				if event.ToolCall != nil {
					prog.Send(streamToolCallMsg{id: event.ToolCall.ID, name: event.ToolCall.Name})
				}
			}
		}

		m.agent.OnToolUse = func(toolCallID, name string, _ json.RawMessage) {
			if prog != nil {
				prog.Send(streamToolCallMsg{id: toolCallID, name: name})
			}
		}

		m.agent.OnToolResult = func(toolCallID string, result *tool.Result, err error) {
			if prog == nil {
				return
			}
			text := ""
			if err != nil {
				text = fmt.Sprintf("Error: %v", err)
			} else if result != nil {
				for _, block := range result.Content {
					if block.Type == "text" {
						text += block.Text
					}
				}
			}
			prog.Send(streamToolResultMsg{id: toolCallID, text: text})
		}

		m.agent.OnDone = func(usage llm.Usage) {
			// Final usage is reported via the return value
		}

		m.agent.OnError = func(err error) {
			if prog != nil {
				prog.Send(streamErrorMsg{err: err})
			}
		}

		// Run the agent in a goroutine — the callbacks will push messages to the TUI
		go func() {
			content, err := m.agent.RunStream(ctx, prompt)
			if err != nil {
				if prog != nil {
					prog.Send(streamErrorMsg{err: err})
				}
				return
			}

			if err := m.agent.Save(); err != nil {
				// Non-fatal
			}

			if prog != nil {
				prog.Send(streamDoneMsg{content: content, usage: m.usage})
			}
		}()

		return nil
	}
}

func truncateString(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max]) + "..."
}

type jsonMsg = json.RawMessage

// StartInteractive runs the TUI.
func StartInteractive(a *agent.Agent, cfg *config.Config) error {
	m := NewModel(a, cfg)
	p := tea.NewProgram(m, tea.WithAltScreen())
	m.program = p
	_, err := p.Run()
	return err
}

// handleTabCompletion provides basic @file path completion.
func (m *Model) handleTabCompletion() tea.Cmd {
	input := string(m.input)
	// Check if we're typing an @file reference
	if idx := strings.LastIndex(input[:m.inputPos], "@"); idx >= 0 {
		prefix := input[idx+1 : m.inputPos]
		// Look for matching files in current directory
		matches, _ := filepath.Glob(prefix + "*")
		if len(matches) == 1 {
			// Replace from @ to cursor with the completion
			rest := input[m.inputPos:]
			newInput := input[:idx] + "@" + matches[0] + " " + rest
			m.input = []rune(newInput)
			m.inputPos = len([]rune(input[:idx] + "@" + matches[0] + " "))
		}
	}
	return nil
}

// runShellCommand executes a bash command and returns the output.
func runShellCommand(cmd string) (string, error) {
	execCmd := exec.Command("bash", "-c", cmd)
	out, err := execCmd.CombinedOutput()
	output := string(out)
	if err != nil {
		return output, err
	}
	return output, nil
}

var ( _ = time.Now; _ = jsonMsg(nil) )
