package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/shubhamkirve/cog/internal/agent"
	"github.com/shubhamkirve/cog/internal/command"
	"github.com/shubhamkirve/cog/internal/config"
)

// stubAgent implements a minimal agent.Agent for testing.
type stubAgent struct {
	*agent.Agent
}

// stubCmdReg creates a command registry with built-in commands.
func stubCmdReg() *command.Registry {
	reg := command.NewRegistry()
	command.RegisterBuiltin(reg)
	return reg
}

func stubModel(providerErr error) *Model {
	cfg := config.DefaultConfig()
	cmdReg := stubCmdReg()
	a := &agent.Agent{}
	vp := viewport.New(80, 20)
	vp.Style = lipgloss.NewStyle().Padding(0, 1)
	s := spinner.New()
	s.Style = styleSpinner
	return &Model{
		viewport:         vp,
		messages:         []UIMessage{},
		input:            []rune{},
		agent:            a,
		cfg:              cfg,
		cmdReg:           cmdReg,
		spinner:          s,
		providerErr:      providerErr,
		suggestionIndex:  -1,
	}
}

func TestNewModel(t *testing.T) {
	cfg := config.DefaultConfig()
	cmdReg := stubCmdReg()
	a := &agent.Agent{}
	m := NewModel(a, cfg, cmdReg, nil)
	if m == nil {
		t.Fatal("NewModel returned nil")
	}
	if m.providerErr != nil {
		t.Errorf("expected providerErr to be nil, got %v", m.providerErr)
	}
}

func TestNewModelWithProviderErr(t *testing.T) {
	cfg := config.DefaultConfig()
	cmdReg := stubCmdReg()
	a := &agent.Agent{}
	err := errors.New("no API key")
	m := NewModel(a, cfg, cmdReg, err)
	if m.providerErr != err {
		t.Errorf("expected providerErr %v, got %v", err, m.providerErr)
	}
}

func TestModelAddMessage(t *testing.T) {
	m := stubModel(nil)
	m.addMessage("user", "hello")
	if len(m.messages) != 1 {
		t.Fatalf("expected 1 message, got %d", len(m.messages))
	}
	if m.messages[0].Role != "user" || m.messages[0].Content != "hello" {
		t.Errorf("message = %+v, want {user hello}", m.messages[0])
	}
}

func TestRenderMessagesEmpty(t *testing.T) {
	m := stubModel(nil)
	rendered := m.renderMessages()
	if rendered == "" {
		t.Error("renderMessages() returned empty string")
	}
	if !strings.Contains(rendered, "Type a message") {
		t.Errorf("empty state should show welcome message, got: %s", rendered)
	}
}

func TestRenderMessagesProviderErr(t *testing.T) {
	m := stubModel(errors.New("no API key for anthropic"))
	rendered := m.renderMessages()
	if !strings.Contains(rendered, "Provider not configured") {
		t.Errorf("provider error state should show setup message, got: %s", rendered)
	}
	if !strings.Contains(rendered, "ANTHROPIC_API_KEY") {
		t.Errorf("should mention ANTHROPIC_API_KEY, got: %s", rendered)
	}
}

func TestRenderMessagesUserAndAssistant(t *testing.T) {
	m := stubModel(nil)
	m.addMessage("user", "Hello")
	m.addMessage("assistant", "Hi there!")
	rendered := m.renderMessages()
	if !strings.Contains(rendered, "You:") {
		t.Errorf("should contain 'You:', got: %s", rendered)
	}
	if !strings.Contains(rendered, "cog-cli:") {
		t.Errorf("should contain 'cog-cli:', got: %s", rendered)
	}
}

func TestRenderMessagesToolAndError(t *testing.T) {
	m := stubModel(nil)
	m.addMessage("tool", "🛠  bash(...)")
	m.addMessage("tool_result", "hello")
	m.addMessage("error", "something broke")
	rendered := m.renderMessages()
	if !strings.Contains(rendered, "🛠") {
		t.Error("should contain tool icon")
	}
	if !strings.Contains(rendered, "Error:") {
		t.Error("should contain 'Error:'")
	}
}

func TestRunShellCommand(t *testing.T) {
	output, err := runShellCommand("echo hello")
	if err != nil {
		t.Fatalf("runShellCommand: %v", err)
	}
	output = strings.TrimSpace(output)
	if output != "hello" {
		t.Errorf("output = %q, want %q", output, "hello")
	}
}

func TestRunShellCommandError(t *testing.T) {
	output, err := runShellCommand("exit 42")
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	if err.Error() != "exit status 42" {
		t.Errorf("err = %v, want exit status 42", err)
	}
	_ = output // output may contain stderr
}

func TestRunShellCommandAsync(t *testing.T) {
	m := stubModel(nil)
	cmd := m.runShellCommandAsync("echo async-test")
	if cmd == nil {
		t.Fatal("runShellCommandAsync returned nil")
	}

	// Execute the tea.Cmd and check the returned message
	msg := cmd()
	if msg == nil {
		t.Fatal("expected non-nil message from async command")
	}

	result, ok := msg.(shellResultMsg)
	if !ok {
		t.Fatalf("expected shellResultMsg, got %T", msg)
	}
	if result.cmdText != "echo async-test" {
		t.Errorf("cmdText = %q, want %q", result.cmdText, "echo async-test")
	}
	output := strings.TrimSpace(result.output)
	if output != "async-test" {
		t.Errorf("output = %q, want %q", output, "async-test")
	}
	if result.err != nil {
		t.Errorf("unexpected error: %v", result.err)
	}
}

func TestRunShellCommandAsyncError(t *testing.T) {
	m := stubModel(nil)
	cmd := m.runShellCommandAsync("exit 1")

	msg := cmd()
	result, ok := msg.(shellResultMsg)
	if !ok {
		t.Fatalf("expected shellResultMsg, got %T", msg)
	}
	if result.err == nil {
		t.Fatal("expected error for exit 1, got nil")
	}
}

func TestShellResultMsgHandling(t *testing.T) {
	m := stubModel(nil)
	m.shellCmd = "echo test"

	// Simulate receiving a shellResultMsg via the Update function
	msg := shellResultMsg{
		cmdText: "echo test",
		output:  "test output",
		err:     nil,
	}

	updated, cmd := m.Update(msg)
	if cmd != nil {
		t.Errorf("expected nil cmd, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.shellCmd != "" {
		t.Errorf("shellCmd should be cleared after result, got %q", model.shellCmd)
	}
	if len(model.messages) == 0 {
		t.Fatal("expected at least one message")
	}
	lastMsg := model.messages[len(model.messages)-1]
	if lastMsg.Role != "tool_result" {
		t.Errorf("expected tool_result role, got %q", lastMsg.Role)
	}
	if lastMsg.Content != "test output" {
		t.Errorf("expected content 'test output', got %q", lastMsg.Content)
	}
}

func TestShellResultMsgHandlingError(t *testing.T) {
	m := stubModel(nil)
	m.shellCmd = "bad command"
	m.addMessage("system", "Running: bad command...")

	msg := shellResultMsg{
		cmdText: "bad command",
		output:  "not found",
		err:     errors.New("exit status 127"),
	}

	updated, cmd := m.Update(msg)
	if cmd != nil {
		t.Errorf("expected nil cmd, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.shellCmd != "" {
		t.Errorf("shellCmd should be cleared, got %q", model.shellCmd)
	}
	if len(model.messages) < 2 {
		t.Fatal("expected at least 2 messages")
	}
	lastMsg := model.messages[len(model.messages)-1]
	if lastMsg.Role != "error" {
		t.Errorf("expected error role, got %q", lastMsg.Role)
	}
	if !strings.Contains(lastMsg.Content, "exit status 127") {
		t.Errorf("error content should mention exit status, got: %q", lastMsg.Content)
	}
}

func TestKeyUpScrolling(t *testing.T) {
	m := stubModel(nil)
	initialY := m.viewport.YOffset

	// Send up key
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if cmd != nil {
		t.Errorf("expected nil cmd for up key, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	// LineUp should decrease YOffset (or keep at 0 if already at top)
	if model.viewport.YOffset > initialY && initialY > 0 {
		t.Errorf("up arrow should scroll up (decrease offset), went from %d to %d", initialY, model.viewport.YOffset)
	}
}

func TestKeyDownScrolling(t *testing.T) {
	m := stubModel(nil)
	// First add many messages so there's something to scroll
	for i := 0; i < 50; i++ {
		m.addMessage("user", "message")
	}
	initialY := m.viewport.YOffset

	// Send down key
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if cmd != nil {
		t.Errorf("expected nil cmd for down key, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	// YOffset should increase or stay same
	if model.viewport.YOffset < initialY {
		t.Errorf("down arrow should not scroll up, went from %d to %d", initialY, model.viewport.YOffset)
	}
}

func TestCtrlCCancelsProcessing(t *testing.T) {
	m := stubModel(nil)
	m.processing = true
	m.cancel = nil // no cancel func set

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd != nil {
		t.Errorf("expected nil cmd for ctrl+c, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.processing {
		t.Error("processing should be false after ctrl+c")
	}
	if len(model.messages) == 0 || model.messages[len(model.messages)-1].Content != "Cancelled" {
		t.Errorf("expected 'Cancelled' message, got %v", model.messages)
	}
}

func TestCtrlCClearsInputWhenNotProcessing(t *testing.T) {
	m := stubModel(nil)
	m.processing = false
	m.input = []rune("some text")
	m.inputPos = 4

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.quitting {
		t.Error("ctrl+c should not set quitting")
	}
	if len(model.input) != 0 {
		t.Error("ctrl+c should clear input")
	}
	if model.inputPos != 0 {
		t.Error("ctrl+c should reset inputPos")
	}
}

func TestEnterWithEmptyInput(t *testing.T) {
	m := stubModel(nil)
	m.input = []rune{}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Errorf("expected nil cmd for empty enter, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.processing {
		t.Error("should not start processing with empty input")
	}
}

func TestEnterQuitAndExit(t *testing.T) {
	tests := []string{"/quit", "/exit"}
	for _, input := range tests {
		m := stubModel(nil)
		m.input = []rune(input)

		updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
		model, ok := updated.(*Model)
		if !ok {
			t.Fatalf("expected *Model, got %T", updated)
		}
		if !model.quitting {
			t.Errorf("enter with %q should set quitting", input)
		}
	}
}

func TestEnterCommand(t *testing.T) {
	m := stubModel(nil)
	m.input = []rune("/help")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Errorf("expected nil cmd for /help, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	// Should show help output as a navigable overlay
	if len(model.outputLines) == 0 {
		t.Fatal("expected outputLines for /help")
	}
	// Verify it contains the expected text
	found := false
	for _, line := range model.outputLines {
		if strings.Contains(line, "Available commands") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected help content in outputLines, got: %v", model.outputLines)
	}
	// Dismiss the overlay
	model.dismissOutput(true)
	if len(model.messages) == 0 {
		t.Fatal("expected at least one message after dismiss")
	}
	lastMsg := model.messages[len(model.messages)-1]
	if lastMsg.Role != "system" {
		t.Errorf("expected system role for /help, got %q", lastMsg.Role)
	}
	if !strings.Contains(lastMsg.Content, "Available commands") {
		t.Errorf("expected help content, got: %q", lastMsg.Content)
	}
}

func TestEnterShellCmd(t *testing.T) {
	m := stubModel(nil)
	m.input = []rune("!echo shell-test")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected non-nil cmd for !cmd")
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.shellCmd != "echo shell-test" {
		t.Errorf("shellCmd = %q, want %q", model.shellCmd, "echo shell-test")
	}

	// Execute the returned command
	msg := cmd()
	result, ok := msg.(shellResultMsg)
	if !ok {
		t.Fatalf("expected shellResultMsg, got %T", msg)
	}
	if strings.TrimSpace(result.output) != "shell-test" {
		t.Errorf("output = %q, want %q", result.output, "shell-test")
	}
}

func TestEnterProviderErrorBlocksAgentMessages(t *testing.T) {
	m := stubModel(errors.New("no API key"))
	m.input = []rune("Hello, how are you?")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Errorf("expected nil cmd when provider error and no shell, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.providerErrShown != true {
		t.Error("providerErrShown should be true after first block")
	}
	if len(model.messages) == 0 {
		t.Fatal("expected at least one message")
	}
	lastMsg := model.messages[len(model.messages)-1]
	if !strings.Contains(lastMsg.Content, "Provider not configured") {
		t.Errorf("expected provider error message, got: %q", lastMsg.Content)
	}
}

func TestEnterProviderErrorAllowsShellCmd(t *testing.T) {
	m := stubModel(errors.New("no API key"))
	m.input = []rune("!echo still-works")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("expected non-nil cmd for !cmd even with provider error")
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.shellCmd != "echo still-works" {
		t.Errorf("shellCmd = %q, want %q", model.shellCmd, "echo still-works")
	}

	// Execute the command
	msg := cmd()
	result, ok := msg.(shellResultMsg)
	if !ok {
		t.Fatalf("expected shellResultMsg, got %T", msg)
	}
	if strings.TrimSpace(result.output) != "still-works" {
		t.Errorf("output = %q, want %q", result.output, "still-works")
	}
}

func TestEnterProviderErrorAllowsCommands(t *testing.T) {
	m := stubModel(errors.New("no API key"))
	m.input = []rune("/help")

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Errorf("expected nil cmd for /help, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if len(model.outputLines) == 0 {
		t.Fatal("expected outputLines for /help")
	}
	// Dismiss to verify messages are populated
	model.dismissOutput(true)
	if len(model.messages) == 0 {
		t.Fatal("expected at least one message after dismiss")
	}
	lastMsg := model.messages[len(model.messages)-1]
	if lastMsg.Role != "system" {
		t.Errorf("expected system role, got %q", lastMsg.Role)
	}
}

func TestEnterProviderErrorAllowsQuit(t *testing.T) {
	m := stubModel(errors.New("no API key"))
	m.input = []rune("/quit")

	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if !model.quitting {
		t.Error("/quit should work even with provider error")
	}
}

func TestViewShowsGoodbyeOnQuit(t *testing.T) {
	m := stubModel(nil)
	m.quitting = true

	view := m.View()
	if !strings.Contains(view, "Goodbye") {
		t.Errorf("quitting View should show Goodbye, got: %s", view)
	}
}

func TestViewShowsProviderErrorOnStartup(t *testing.T) {
	m := stubModel(errors.New("no API key"))
	view := m.View()
	if !strings.Contains(view, "Provider not configured") {
		t.Errorf("View with provider error should show setup screen, got: %s", view)
	}
}

func TestViewShowsCommandSuggestions(t *testing.T) {
	m := stubModel(nil)
	m.input = []rune("/h")

	view := m.View()
	if !strings.Contains(view, "Available commands:") {
		t.Errorf("View with /h input should show suggestions, got: %s", view)
	}
	if !strings.Contains(view, "/help") {
		t.Errorf("suggestions should include /help, got: %s", view)
	}
}

func TestViewShowsShellRunning(t *testing.T) {
	m := stubModel(nil)
	m.shellCmd = "sleep 10"

	view := m.View()
	if !strings.Contains(view, "running: sleep 10") {
		t.Errorf("View should show running command, got: %s", view)
	}
	if !strings.Contains(view, "processing...") {
		t.Errorf("View should show processing state when shell running, got: %s", view)
	}
}

func TestTruncateString(t *testing.T) {
	tests := []struct {
		input string
		max   int
		want  string
	}{
		{"hello", 10, "hello"},
		{"hello world", 5, "hello..."},
		{"", 5, ""},
		{"short", 10, "short"},
	}

	for _, tt := range tests {
		got := truncateString(tt.input, tt.max)
		if got != tt.want {
			t.Errorf("truncateString(%q, %d) = %q, want %q", tt.input, tt.max, got, tt.want)
		}
	}
}

func TestInitCommand(t *testing.T) {
	m := stubModel(nil)
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init() returned nil")
	}
}

func TestWindowSizeMsg(t *testing.T) {
	m := stubModel(nil)
	m.width = 0
	m.height = 0

	updated, cmd := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if cmd != nil {
		t.Errorf("expected nil cmd, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	if model.width != 120 {
		t.Errorf("width = %d, want 120", model.width)
	}
	if model.height != 40 {
		t.Errorf("height = %d, want 40", model.height)
	}
	if model.viewport.Width != 118 {
		t.Errorf("viewport.Width = %d, want 118", model.viewport.Width)
	}
	if model.viewport.Height != 35 {
		t.Errorf("viewport.Height = %d, want 35", model.viewport.Height)
	}
}

func TestSuggestionAutoCompleteDispatches(t *testing.T) {
	m := stubModel(nil)
	// Simulate typing "/mo" and suggestions showing "model"
	m.input = []rune("/mo")
	m.inputPos = 3
	m.suggestionPrefix = "mo"
	m.suggestionIndex = 0
	m.suggestionsList = []string{"/model       Switch the active model", "/help        Show available commands"}

	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if cmd != nil {
		t.Errorf("expected nil cmd for suggestion auto-complete, got %v", cmd)
	}
	model, ok := updated.(*Model)
	if !ok {
		t.Fatalf("expected *Model, got %T", updated)
	}
	// Input should be command + space (auto-complete filled, no dispatch)
	expected := "/model "
	if string(model.input) != expected {
		t.Errorf("input should be %q after auto-complete, got %q", expected, string(model.input))
	}
	// Suggestion state should be cleared
	if model.suggestionIndex != -1 {
		t.Error("suggestionIndex should be -1")
	}
	if model.suggestionsList != nil {
		t.Error("suggestionsList should be nil")
	}
}
