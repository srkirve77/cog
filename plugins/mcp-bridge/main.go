// MCP bridge plugin for cog.
// Allows cog to use any MCP (Model Context Protocol) server as a tool.
//
// MCP servers are subprocesses that provide tools via the MCP protocol.
// This plugin launches an MCP server, discovers its tools, and exposes them
// as cog plugin tools.
//
// Build: go build -o ~/.cog/plugins/cog-mcp-bridge .
// Usage: cog plugin install ./plugins/mcp-bridge
//        export COG_MCP_SERVER="npx @modelcontextprotocol/server-filesystem /path"
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/shubhamkirve/cog/pkg/plugin"
)

func main() {
	mcpServerCmd := os.Getenv("COG_MCP_SERVER")
	if mcpServerCmd == "" {
		// No MCP server configured — just register nothing
		srv := &plugin.Server{
			Tools:    []plugin.ToolSpec{},
			Commands: []plugin.CommandSpec{},
			Events:   []string{},
			ExecuteTool: func(id, name string, params map[string]any) (string, error) {
				return "", fmt.Errorf("no MCP server configured: set COG_MCP_SERVER env var")
			},
		}
		if err := srv.Run(); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			os.Exit(1)
		}
		return
	}

	// Launch the MCP server
	parts := strings.Fields(mcpServerCmd)
	cmd := exec.Command(parts[0], parts[1:]...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "stdin pipe: %v\n", err)
		os.Exit(1)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		fmt.Fprintf(os.Stderr, "stdout pipe: %v\n", err)
		os.Exit(1)
	}
	cmd.Stderr = os.Stderr

	if err := cmd.Start(); err != nil {
		fmt.Fprintf(os.Stderr, "start MCP server: %v\n", err)
		os.Exit(1)
	}
	defer cmd.Process.Kill()

	// Read MCP server capabilities (tools/list)
	requestID := 1
	listToolsReq := map[string]any{
		"jsonrpc": "2.0",
		"id":      requestID,
		"method":  "tools/list",
		"params":  map[string]any{},
	}
	reqData, _ := json.Marshal(listToolsReq)
	stdin.Write(append(reqData, '\n'))

	// Read response
	scanner := bufio.NewScanner(stdout)
	var mcpTools []plugin.ToolSpec

	if scanner.Scan() {
		line := scanner.Text()
		var response struct {
			Result struct {
				Tools []struct {
					Name        string `json:"name"`
					Description string `json:"description"`
					InputSchema map[string]any `json:"inputSchema"`
				} `json:"tools"`
			} `json:"result"`
		}
		if err := json.Unmarshal([]byte(line), &response); err == nil {
			for _, t := range response.Result.Tools {
				// Convert MCP inputSchema to our format
				schema := t.InputSchema
				if schema == nil {
					schema = map[string]any{
						"type":       "object",
						"properties": map[string]any{},
					}
				}
				mcpTools = append(mcpTools, plugin.ToolSpec{
					Name:        "mcp_" + t.Name,
					Description: t.Description,
					InputSchema: schema,
				})
			}
		}
	}

	// Start the cog plugin server, forwarding tool calls to the MCP server
	srv := &plugin.Server{
		Tools:    mcpTools,
		Commands: []plugin.CommandSpec{},
		Events:   []string{},
		ExecuteTool: func(id, name string, params map[string]any) (string, error) {
			// Strip "mcp_" prefix to get original MCP tool name
			mcpName := strings.TrimPrefix(name, "mcp_")

			reqID := 2
			callReq := map[string]any{
				"jsonrpc": "2.0",
				"id":      reqID,
				"method":  "tools/call",
				"params": map[string]any{
					"name":      mcpName,
					"arguments": params,
				},
			}
			reqData, _ := json.Marshal(callReq)
			stdin.Write(append(reqData, '\n'))

			if scanner.Scan() {
				return scanner.Text(), nil
			}
			return "", fmt.Errorf("no response from MCP server")
		},
	}

	if err := srv.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(1)
	}
}
