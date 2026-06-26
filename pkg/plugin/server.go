package plugin

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os"
)

// Server is a helper for writing plugin servers.
// It handles stdin/stdout framing and message dispatch.
type Server struct {
	Tools    []ToolSpec
	Commands []CommandSpec
	Events   []string
	// ExecuteTool is called when cog requests a tool execution.
	// Return the result or an error.
	ExecuteTool func(id string, name string, params map[string]any) (string, error)
}

// Run starts the plugin server, reading from stdin and writing to stdout.
func (s *Server) Run() error {
	// Send registration message
	reg := RegisterMessage{
		Tools:    s.Tools,
		Commands: s.Commands,
		Events:   s.Events,
	}

	regData, _ := json.Marshal(reg)
	regMsg := PluginMessage{
		Type: MsgTypeRegister,
		Data: regData,
	}
	regOut, _ := json.Marshal(regMsg)
	fmt.Println(string(regOut))

	// Read commands from stdin
	scanner := bufio.NewScanner(os.Stdin)
	for scanner.Scan() {
		var msg PluginMessage
		if err := json.Unmarshal(scanner.Bytes(), &msg); err != nil {
			continue
		}

		switch msg.Type {
		case MsgTypeExecuteTool:
			var execMsg ToolExecuteMessage
			if err := json.Unmarshal(msg.Data, &execMsg); err != nil {
				sendError(msg.ID, "invalid execute message")
				continue
			}

			if s.ExecuteTool == nil {
				sendError(msg.ID, "no execute handler")
				continue
			}

			var params map[string]any
			json.Unmarshal(execMsg.Params, &params)

			result, err := s.ExecuteTool(msg.ID, execMsg.Name, params)
			if err != nil {
				sendError(msg.ID, err.Error())
				continue
			}

			resp := ToolResultMessage{
				ID:      msg.ID,
				Content: []ContentBlock{{Type: "text", Text: result}},
			}
			respData, _ := json.Marshal(resp)
			outMsg := PluginMessage{Type: MsgTypeToolResult, Data: respData}
			outData, _ := json.Marshal(outMsg)
			fmt.Println(string(outData))
		}
	}

	if err := scanner.Err(); err != nil && err != io.EOF {
		return err
	}
	return nil
}

func sendError(id, msg string) {
	resp := ToolResultMessage{ID: id, Error: msg}
	data, _ := json.Marshal(resp)
	out := PluginMessage{Type: MsgTypeToolResult, Data: data}
	outData, _ := json.Marshal(out)
	fmt.Println(string(outData))
}

// WriteMessage writes a JSON-LD message to stdout.
func WriteMessage(w io.Writer, msg any) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(data))
	return err
}

// ReadMessage reads a single JSON-LD message from a reader.
func ReadMessage(r *bufio.Scanner) (PluginMessage, error) {
	if !r.Scan() {
		if r.Err() != nil {
			return PluginMessage{}, r.Err()
		}
		return PluginMessage{}, io.EOF
	}
	var msg PluginMessage
	if err := json.Unmarshal(r.Bytes(), &msg); err != nil {
		return PluginMessage{}, err
	}
	return msg, nil
}

// ToolResultText is a convenience for creating text tool results.
func ToolResultText(text string) ToolResultMessage {
	return ToolResultMessage{
		Content: []ContentBlock{{
			Type: "text",
			Text: text,
		}},
	}
}

// ToolResultError creates an error tool result.
func ToolResultError(err string) ToolResultMessage {
	return ToolResultMessage{
		Error: err,
	}
}
