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

	"github.com/shubhamkirve/cog/internal/command"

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

type shellResultMsg struct {
	cmdText string
	output  string
	err     error
}

type ghAuthResultMsg struct {
	step   string // "check", "login", "verify"
	output string
	err    error
}

// Login state machine constants
const (
	loginNone      = iota // not in login flow
	loginSelect           // waiting for provider selection (number or name)
	loginEnterKey         // waiting for API key input
	loginGhAuthWait       // waiting for Enter to start gh auth login --web
)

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
	cmdReg      *command.Registry
	processing  bool
	currentResponse strings.Builder
	spinner     spinner.Model
	toolCalls   int
	usage       llm.Usage
	cancel      context.CancelFunc
	program     *tea.Program
	quitting    bool
	doneCh      chan struct{}
	shellCmd    string // non-empty when a !cmd is running
	// Provider configuration state
	providerErr       error
	providerErrShown  bool
	// Login state machine (multi-step /login flow without blocking stdin)
	loginState            int
	loginProvider         string // provider being configured
	loginProviderDesc     string // for display
}

// NewModel creates a new UI model.
func NewModel(a *agent.Agent, cfg *config.Config, cmdReg *command.Registry, providerErr error) *Model {
	vp := viewport.New(80, 20)
	vp.Style = lipgloss.NewStyle().Padding(0, 1)
	s := spinner.New()
	s.Style = styleSpinner
	// Wire agent ref for /commands
	command.AgentRef = a
	return &Model{
		viewport:    vp,
		messages:    []UIMessage{},
		input:       []rune{},
		agent:       a,
		cfg:         cfg,
		cmdReg:      cmdReg,
		spinner:     s,
		providerErr: providerErr,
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

		case "up":
			m.viewport.LineUp(1)
			return m, nil

		case "down":
			m.viewport.LineDown(1)
			return m, nil

		case "pgup":
			m.viewport.HalfViewUp()
			return m, nil

		case "pgdown":
			m.viewport.HalfViewDown()
			return m, nil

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

			// === Login state machine ===
			if m.loginState == loginSelect {
				return m.handleLoginSelect(text)
			}
			if m.loginState == loginEnterKey {
				return m.handleLoginEnterKey(text)
			}
			// /quit and /exit always work
			if text == "/quit" || text == "/exit" {
				m.quitting = true
				return m, tea.Quit
			}

			// Handle /login specially (multi-step, can't block stdin in TUI)
			if strings.HasPrefix(text, "/login") {
				return m.handleLoginCommand(text)
			}

			// /commands: dispatch via registry
			if strings.HasPrefix(text, "/") && m.cmdReg != nil {
				ctx := context.Background()
				handled, output, err := m.cmdReg.Dispatch(ctx, text)
				if handled {
					if err != nil {
						m.addMessage("error", err.Error())
					} else {
						m.addMessage("system", output)
					}
					return m, nil
				}
			}

			// !cmd: run shell async (non-blocking)
			if strings.HasPrefix(text, "!") && !strings.HasPrefix(text, "!!") {
				cmdText := strings.TrimSpace(text[1:])
				m.shellCmd = cmdText
				m.addMessage("system", fmt.Sprintf("Running: %s...", cmdText))
				return m, m.runShellCommandAsync(cmdText)
			}

			// Everything below needs the LLM — block if no provider
			if m.providerErr != nil {
				if !m.providerErrShown {
					m.addMessage("error", "Provider not configured. "+m.providerErr.Error()+"\nSet the appropriate API key env var and restart cog.")
					m.providerErrShown = true
				}
				return m, nil
			}

			// !!cmd: run shell and send result to agent
			if strings.HasPrefix(text, "!!") {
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

			// Plain text or unhandled /command → send to agent
			m.addMessage("user", text)
			m.processing = true
			m.currentResponse.Reset()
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
			// Handle typed characters and paste events (bracketed paste mode).
			// When pasting, all runes arrive in one KeyMsg with msg.Runes populated.
			if len(msg.Runes) > 0 {
				runes := msg.Runes
				m.input = append(m.input[:m.inputPos], append(runes, m.input[m.inputPos:]...)...)
				m.inputPos += len(runes)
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

	case shellResultMsg:
		m.shellCmd = ""
		if msg.err != nil {
			m.addMessage("error", fmt.Sprintf("command %q failed: %v\n%s", msg.cmdText, msg.err, msg.output))
		} else {
			m.addMessage("tool_result", msg.output)
		}
		return m, nil

	case ghAuthResultMsg:
		return m.handleGhAuthResult(msg)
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

	footerText := fmt.Sprintf(" %s | %s",
		m.cfg.Model, m.cfg.Provider,
	)
	if m.shellCmd != "" {
		footerText = fmt.Sprintf("%s running: %s", m.spinner.View(), m.shellCmd)
	} else if m.processing {
		footerText = fmt.Sprintf("%s %s", m.spinner.View(), footerText)
	}
	if m.usage.InputTokens > 0 && m.shellCmd == "" {
		footerText += fmt.Sprintf(" | ↑%d ↓%d", m.usage.InputTokens, m.usage.OutputTokens)
	} else if m.shellCmd != "" {
		// no token info while running shell
	} else {
		footerText += " | ↑↓ scroll"
	}
	b.WriteString(styleFooter.Render(strings.Repeat("─", max(0, m.width-1))))
	b.WriteString("\n")
	b.WriteString(styleFooter.Render(footerText))
	b.WriteString("\n")

	// Command suggestions when typing /
	inputStr := string(m.input)
	if !m.processing && m.shellCmd == "" && strings.HasPrefix(inputStr, "/") && !strings.Contains(inputStr, " ") && m.cmdReg != nil {
		prefix := strings.ToLower(strings.TrimPrefix(inputStr, "/"))
		suggestions := m.cmdReg.SuggestWithDescriptions(prefix, 10)
		if len(suggestions) > 0 {
			b.WriteString(styleToolResult.Render("Available commands:"))
			b.WriteString("\n")
			for _, s := range suggestions {
				b.WriteString(styleToolResult.Render("  " + s))
				b.WriteString("\n")
			}
		}
	}

	inputText := inputStr
	if m.inputPos <= len(inputText) {
		inputText = inputText[:m.inputPos] + "│" + inputText[m.inputPos:]
	}
	if m.processing || m.shellCmd != "" {
		b.WriteString(styleInput.Render("[processing... press Ctrl+C to cancel]"))
	} else {
		b.WriteString(styleInput.Render("> " + inputText))
	}

	return b.String()
}

func (m *Model) renderMessages() string {
	// Show welcome/setup screen when no messages yet
	if len(m.messages) == 0 {
		if m.providerErr != nil {
			var b strings.Builder
			b.WriteString(styleHeader.Render(" Welcome to cog!"))
			b.WriteString("\n\n")
			b.WriteString(styleError.Render("⚠  Provider not configured"))
			b.WriteString("\n\n")
			b.WriteString(styleToolResult.Render(m.providerErr.Error()))
			b.WriteString("\n\n")
			b.WriteString(styleToolResult.Render("To get started, set your API key as an environment variable:\n"))
			b.WriteString(styleToolCall.Render("  export ANTHROPIC_API_KEY=sk-ant-..."))
			b.WriteString("\n")
			b.WriteString(styleToolResult.Render("Or use GitHub Copilot (no API key needed with gh CLI):\n"))
			b.WriteString(styleToolCall.Render("  export COG_PROVIDER=copilot"))
			b.WriteString("\n  gh auth login")
			b.WriteString("\n\n")
			b.WriteString(styleToolResult.Render("Other providers: export OPENAI_API_KEY, XAI_API_KEY, GROQ_API_KEY, etc."))
			b.WriteString("\n\n")
			b.WriteString(styleToolResult.Render("Type /help for commands, /quit to exit."))
			return b.String()
		}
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

// handleLoginCommand processes /login and /login <provider>.
func (m *Model) handleLoginCommand(text string) (tea.Model, tea.Cmd) {
	parts := strings.SplitN(text, " ", 2)
	args := ""
	if len(parts) > 1 {
		args = strings.TrimSpace(parts[1])
	}

	providers := config.KnownProviders()

	if args == "" {
		// Show provider list and enter selection state
		msg := "Select a provider:\n\n"
		for i, p := range providers {
			msg += fmt.Sprintf("  %d. %-12s %s\n", i+1, p.Name, p.Description)
		}
		msg += "\n[Type a provider name or number]"
		m.addMessage("system", msg)
		m.loginState = loginSelect
		return m, nil
	}

	// /login <provider> — skip selection, go to key entry
	for _, p := range providers {
		if strings.EqualFold(p.Name, args) {
			return m.startKeyEntry(p.Name, p.Description)
		}
	}
	m.addMessage("error", fmt.Sprintf("Unknown provider: %s. Use /login to see the list.", args))
	return m, nil
}

// handleLoginSelect processes user input during provider selection.
func (m *Model) handleLoginSelect(text string) (tea.Model, tea.Cmd) {
	providers := config.KnownProviders()

	// Try matching by number or name
	for i, p := range providers {
		if text == fmt.Sprintf("%d", i+1) || strings.EqualFold(text, p.Name) {
			m.loginState = loginNone
			return m.startKeyEntry(p.Name, p.Description)
		}
	}

	// If they typed a /command, pass through
	if strings.HasPrefix(text, "/") {
		m.loginState = loginNone
		if m.cmdReg != nil {
			ctx := context.Background()
			handled, output, err := m.cmdReg.Dispatch(ctx, text)
			if handled {
				if err != nil {
					m.addMessage("error", err.Error())
				} else {
					m.addMessage("system", output)
				}
				return m, nil
			}
		}
	}

	m.addMessage("error", fmt.Sprintf("Invalid selection: %s. Type a number or name from the list.", text))
	// Stay in selection state
	return m, nil
}

// startKeyEntry enters key-entry mode for the given provider.
func (m *Model) startKeyEntry(name, desc string) (tea.Model, tea.Cmd) {
	// Copilot uses gh CLI auth — run the full auth flow asynchronously
	if name == "copilot" {
		m.addMessage("system", "Setting up GitHub Copilot...")
		return m, m.runGhAuthFlow()
	}
	if name == "ollama" {
		if err := config.StoreAPIKey("ollama", "local"); err != nil {
			m.addMessage("error", fmt.Sprintf("Failed to store auth: %v", err))
		} else {
			m.addMessage("system", "✓ Ollama configured. Make sure ollama is running on localhost:11434.")
		}
		return m, nil
	}

	m.loginState = loginEnterKey
	m.loginProvider = name
	m.loginProviderDesc = desc
	m.addMessage("system", fmt.Sprintf("Paste your %s API key and press Enter (or type 'cancel' to skip):", name))
	return m, nil
}

// handleLoginEnterKey processes user input during API key entry.
func (m *Model) handleLoginEnterKey(text string) (tea.Model, tea.Cmd) {
	defer func() {
		m.loginState = loginNone
		m.loginProvider = ""
		m.loginProviderDesc = ""
	}()

	key := strings.TrimSpace(text)
	if key == "" || strings.ToLower(key) == "cancel" || strings.ToLower(key) == "skip" {
		m.addMessage("system", "API key entry cancelled.")
		return m, nil
	}

	if err := config.StoreAPIKey(m.loginProvider, key); err != nil {
		m.addMessage("error", fmt.Sprintf("Failed to store API key: %v", err))
		return m, nil
	}
	m.addMessage("system", fmt.Sprintf("✓ API key for %s saved to ~/.cog/auth.json.", m.loginProvider))
	// Also clear the provider error so the TUI works immediately
	m.providerErr = nil
	return m, nil
}

// runGhAuthFlow runs the full GitHub Copilot auth flow asynchronously.
func (m *Model) runGhAuthFlow() tea.Cmd {
	return func() tea.Msg {
		// Step 1: Check if gh CLI exists
		_, err := exec.Command("gh", "--version").CombinedOutput()
		if err != nil {
			return ghAuthResultMsg{
				step: "check",
				output: "gh CLI not found. Install it:\n" +
					"  brew install gh          (macOS)\n" +
					"  sudo apt install gh       (Debian/Ubuntu)\n" +
					"  sudo dnf install gh       (Fedora)\n" +
					"Or visit: https://cli.github.com/",
				err: err,
			}
		}

		// Step 2: Check current auth status (informational only)
		statusOutput, _ := exec.Command("gh", "auth", "status").CombinedOutput()
		msg := "A browser window will open with a device code.\n" +
			"Complete the authentication in the browser, then return here."
		if len(statusOutput) > 0 {
			// Already authenticated — let them re-authenticate anyway (e.g. switch accounts)
			msg = "Opening browser to re-authenticate with GitHub..."
		}
		return ghAuthResultMsg{
			step:   "login",
			output: msg,
			err:    nil,
		}
	}
}

// runGhAuthLoginStream executes gh auth login --web using tea.ExecProcess.
// This suspends the TUI temporarily so gh can access the real terminal,
// open the browser, and show the device code. The TUI resumes when done.
func (m *Model) runGhAuthLoginStream() tea.Cmd {
	return tea.ExecProcess(exec.Command("gh", "auth", "login", "--web"), func(err error) tea.Msg {
		if err != nil {
			return ghAuthResultMsg{step: "login_done", err: fmt.Errorf("gh auth login failed: %w", err)}
		}
		return ghAuthResultMsg{step: "login_done"}
	})
}

// runGhVerify checks that gh auth token works and stores config.
func (m *Model) runGhVerify() tea.Cmd {
	return func() tea.Msg {
		tokenOut, err := exec.Command("gh", "auth", "token").CombinedOutput()
		token := strings.TrimSpace(string(tokenOut))
		if err != nil || token == "" {
			return ghAuthResultMsg{
				step:   "verify",
				output: fmt.Sprintf("Failed to get token: %v\n%s", err, string(tokenOut)),
				err:    fmt.Errorf("token retrieval failed"),
			}
		}

		if storeErr := config.StoreAPIKey("copilot", "gh_cli"); storeErr != nil {
			return ghAuthResultMsg{
				step:   "verify",
				output: fmt.Sprintf("Token retrieved but failed to save config: %v", storeErr),
				err:    storeErr,
			}
		}

		return ghAuthResultMsg{
			step:   "verify",
			output: fmt.Sprintf("GitHub authentication successful (token: %s…)", token[:min(8, len(token))]),
			err:    nil,
		}
	}
}

// handleGhAuthResult processes the result of each gh auth step.
func (m *Model) handleGhAuthResult(msg ghAuthResultMsg) (tea.Model, tea.Cmd) {
	switch msg.step {
	case "check":
		if msg.err != nil {
			m.addMessage("error", msg.output)
			return m, nil
		}
		// Already authenticated — proceed to login flow
		m.addMessage("system", "GitHub CLI is available.")
		m.loginProvider = "copilot"
		m.addMessage("system", "Starting GitHub authentication...")
		return m, m.runGhAuthLoginStream()

	case "login":
		m.addMessage("system", msg.output)
		m.loginProvider = "copilot"
		m.addMessage("system", "Starting GitHub authentication...")
		return m, m.runGhAuthLoginStream()

	case "login_done":
		if msg.err != nil {
			m.addMessage("error", "GitHub authentication failed. Try running 'gh auth login --web' manually in another terminal.")
			return m, nil
		}
		m.addMessage("system", "✓ Browser authentication completed. Verifying...")
		return m, m.runGhVerify()

	case "verify":
		if msg.err != nil {
			m.addMessage("error", msg.output)
			return m, nil
		}
		m.addMessage("system", "✓ "+msg.output)
		m.providerErr = nil
		return m, nil
	}

	return m, nil
}

// min returns the smaller of two ints.
func min(a, b int) int {
	if a < b {
		return a
	}
	return b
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
func StartInteractive(a *agent.Agent, cfg *config.Config, cmdReg *command.Registry, providerErr error) error {
	m := NewModel(a, cfg, cmdReg, providerErr)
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

// runShellCommandAsync runs a bash command asynchronously and sends the result
// back to the Bubble Tea event loop.
func (m *Model) runShellCommandAsync(cmdText string) tea.Cmd {
	return func() tea.Msg {
		output, err := runShellCommand(cmdText)
		return shellResultMsg{
			cmdText: cmdText,
			output:  output,
			err:     err,
		}
	}
}

var ( _ = time.Now; _ = jsonMsg(nil) )
