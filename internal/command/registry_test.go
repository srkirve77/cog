package command

import (
	"context"
	"testing"
)

func TestRegisterAndList(t *testing.T) {
	reg := NewRegistry()

	if err := reg.Register(&Command{Name: "test", Description: "A test command", Handler: func(ctx context.Context, args string) (string, error) {
		return "ok", nil
	}}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Duplicate registration
	err := reg.Register(&Command{Name: "test", Description: "duplicate", Handler: nil})
	if err == nil {
		t.Fatal("expected error for duplicate registration, got nil")
	}

	names := reg.ListNames()
	if len(names) != 1 || names[0] != "test" {
		t.Errorf("ListNames() = %v, want [test]", names)
	}
}

func TestDispatch(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&Command{
		Name:        "echo",
		Description: "Echo back args",
		Handler: func(ctx context.Context, args string) (string, error) {
			return args, nil
		},
	})
	reg.Register(&Command{
		Name:        "fail",
		Description: "Always fails",
		Handler: func(ctx context.Context, args string) (string, error) {
			return "", nil
		},
	})

	tests := []struct {
		line       string
		wantHandled bool
		wantOutput string
		wantErr    bool
	}{
		{"/echo hello", true, "hello", false},
		{"/echo", true, "", false},
		{"/fail", true, "", false},
		{"/unknown", false, "", false},
		{"no slash", false, "", false},
		{"/ECHO test", true, "test", false}, // case insensitive
	}

	for _, tt := range tests {
		handled, output, err := reg.Dispatch(context.Background(), tt.line)
		if handled != tt.wantHandled {
			t.Errorf("Dispatch(%q) handled = %v, want %v", tt.line, handled, tt.wantHandled)
		}
		if output != tt.wantOutput {
			t.Errorf("Dispatch(%q) output = %q, want %q", tt.line, output, tt.wantOutput)
		}
		if (err != nil) != tt.wantErr {
			t.Errorf("Dispatch(%q) err = %v, wantErr = %v", tt.line, err, tt.wantErr)
		}
	}
}

func TestSuggest(t *testing.T) {
	reg := NewRegistry()
	names := []string{"help", "history", "hello", "model", "quit", "session"}
	for _, n := range names {
		reg.Register(&Command{Name: n, Description: n, Handler: func(ctx context.Context, args string) (string, error) {
			return "", nil
		}})
	}

	tests := []struct {
		prefix string
		want   []string
	}{
		{"h", []string{"hello", "help", "history"}},
		{"he", []string{"hello", "help"}},
		{"hel", []string{"hello", "help"}},
		{"z", nil},
		{"", []string{"hello", "help", "history", "model", "quit", "session"}},
	}

	for _, tt := range tests {
		got := reg.Suggest(tt.prefix)
		if len(got) != len(tt.want) {
			t.Errorf("Suggest(%q) = %v, want %v", tt.prefix, got, tt.want)
			continue
		}
		for i := range got {
			if got[i] != tt.want[i] {
				t.Errorf("Suggest(%q)[%d] = %q, want %q", tt.prefix, i, got[i], tt.want[i])
			}
		}
	}
}

func TestSuggestWithDescriptions(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&Command{Name: "help", Description: "Show help", Handler: nil})
	reg.Register(&Command{Name: "history", Description: "Show history", Handler: nil})

	suggestions := reg.SuggestWithDescriptions("h", 5)
	if len(suggestions) != 2 {
		t.Fatalf("SuggestWithDescriptions returned %d items, want 2", len(suggestions))
	}
	if suggestions[0] != "/help         Show help" {
		t.Errorf("suggestions[0] = %q, want %q", suggestions[0], "/help         Show help")
	}
	if suggestions[1] != "/history      Show history" {
		t.Errorf("suggestions[1] = %q, want %q", suggestions[1], "/history      Show history")
	}
}

func TestSuggestWithDescriptionsMaxCount(t *testing.T) {
	reg := NewRegistry()
	reg.Register(&Command{Name: "a", Description: "a", Handler: nil})
	reg.Register(&Command{Name: "b", Description: "b", Handler: nil})
	reg.Register(&Command{Name: "c", Description: "c", Handler: nil})

	suggestions := reg.SuggestWithDescriptions("", 2)
	if len(suggestions) != 2 {
		t.Errorf("SuggestWithDescriptions with maxCount=2 returned %d items, want 2", len(suggestions))
	}
}

func TestRegisterBuiltin(t *testing.T) {
	reg := NewRegistry()
	if err := RegisterBuiltin(reg); err != nil {
		t.Fatalf("RegisterBuiltin: %v", err)
	}

	expected := []string{"clear", "compact", "exit", "fork", "help", "login", "logout", "model", "quit", "refresh", "session", "thinking"}
	names := reg.ListNames()
	if len(names) != len(expected) {
		t.Errorf("got %d commands, want %d: %v", len(names), len(expected), names)
	}
	for _, name := range expected {
		found := false
		for _, n := range names {
			if n == name {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("expected command %q not found in %v", name, names)
		}
	}
}
