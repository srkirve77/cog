package config

// DefaultToolDescriptions maps tool names to their descriptions for the LLM.
var DefaultToolDescriptions = map[string]string{
	"read":  "Read the contents of a file. Supports text files and images (jpg, png, gif, webp).",
	"write": "Create or overwrite a file with the given content.",
	"edit":  "Apply a search/replace diff to a file. Each edit must match exactly once.",
	"bash":  "Execute a bash command. Returns stdout and stderr.",
	"grep":  "Search for patterns in files using grep-like syntax.",
	"find":  "Find files matching a glob pattern.",
	"ls":    "List directory contents.",
}
