package llm

import (
	"testing"
)

func TestThinkingBudget(t *testing.T) {
	tests := []struct {
		level  string
		expect int
	}{
		{"low", 2048},
		{"medium", 8192},
		{"high", 16384},
		{"off", 4096},
		{"unknown", 4096},
	}

	for _, tt := range tests {
		got := thinkingBudget(tt.level)
		if got != tt.expect {
			t.Errorf("thinkingBudget(%q) = %d, want %d", tt.level, got, tt.expect)
		}
	}
}
