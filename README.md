# cog — AI Coding Agent

A production-quality terminal-based AI coding agent in Go. Alternative to opencode-ai/opencode with a modular subprocess plugin architecture.

## Quick Start

```bash
# Install
go install github.com/shubhamkirve/cog@latest

# Authenticate
export ANTHROPIC_API_KEY=sk-ant-...

# Run
cog "List the files in the current directory"
```

## Features

- **Multi-provider**: Anthropic, OpenAI, Google Gemini, xAI Grok, Ollama, OpenRouter
- **Tool system**: read, write, edit, bash, grep, find, ls
- **Plugin architecture**: Language-agnostic subprocess plugins (like pi extensions)
- **Session management**: JSONL persistence with tree/branch support
- **Terminal UI**: Bubble Tea TUI with messages, input, model picker, sessions
- **Diff editing**: Search/replace edit tool
- **Session branching**: /tree, /fork, /clone
- **Context compaction**: Automatic summarization when context window fills
- **Git integration**: Plugin-based auto-stash/commit
- **MCP bridge**: Use MCP servers as tools (plugin)

## Commands

| Command | Description |
|---------|-------------|
| `cog` | Interactive mode |
| `cog -p "prompt"` | Print mode (one-shot) |
| `cog init` | Scaffold project config |
| `cog plugin install <source>` | Install a plugin |
| `cog plugin list` | List installed plugins |
| `cog session` | List/resume sessions |

## Configuration

Config is loaded from (in order of precedence):

1. CLI flags
2. `.cog.yaml` (project directory)
3. `~/.cog/config.yaml` (global)

## Plugin System

Plugins are subprocesses that communicate over stdin/stdout using JSON-LD framing.
Write plugins in any language. See `plugins/git/` for a reference implementation.

## License

MIT
