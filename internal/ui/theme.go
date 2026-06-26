package ui

import "github.com/charmbracelet/lipgloss"

// Theme defines colors and styles for the UI.
type Theme struct {
	Primary   lipgloss.Color
	Success   lipgloss.Color
	Warning   lipgloss.Color
	Error     lipgloss.Color
	Info      lipgloss.Color
	Muted     lipgloss.Color
	Accent    lipgloss.Color
}

// DefaultDarkTheme is the default dark theme.
var DefaultDarkTheme = Theme{
	Primary: lipgloss.Color("#7C3AED"),
	Success: lipgloss.Color("#10B981"),
	Warning: lipgloss.Color("#F59E0B"),
	Error:   lipgloss.Color("#EF4444"),
	Info:    lipgloss.Color("#60A5FA"),
	Muted:   lipgloss.Color("#6B7280"),
	Accent:  lipgloss.Color("#8B5CF6"),
}

// DefaultLightTheme is a light theme.
var DefaultLightTheme = Theme{
	Primary: lipgloss.Color("#7C3AED"),
	Success: lipgloss.Color("#059669"),
	Warning: lipgloss.Color("#D97706"),
	Error:   lipgloss.Color("#DC2626"),
	Info:    lipgloss.Color("#2563EB"),
	Muted:   lipgloss.Color("#9CA3AF"),
	Accent:  lipgloss.Color("#7C3AED"),
}

// GetTheme returns the theme for the given name.
func GetTheme(name string) Theme {
	switch name {
	case "light":
		return DefaultLightTheme
	default:
		return DefaultDarkTheme
	}
}
