// Package mcptools is the stub MCP server that shows the caller's tools to
// Claude Code, which takes tools only from MCP servers. It lists the tools and
// never runs one: docs/adr/0002-claude-code-tools-through-stub-mcp-server.md.
package mcptools

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
)

// Subcommand starts the server: agent-cli-adapters mcp-tools <file>. It is not
// in --help, because only Claude Code runs it.
const Subcommand = "mcp-tools"

// tool is a tool as MCP lists it.
type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type request struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params struct {
		ProtocolVersion string `json:"protocolVersion"`
	} `json:"params"`
}

type response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"` // one of the structs in answer
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type initializeResult struct {
	ProtocolVersion string `json:"protocolVersion"`
	Capabilities    struct {
		Tools struct{} `json:"tools"`
	} `json:"capabilities"`
	ServerInfo struct {
		Name    string `json:"name"`
		Version string `json:"version"`
	} `json:"serverInfo"`
}

type toolsResult struct {
	Tools []tool `json:"tools"`
}

// WriteFile writes the file the server reads the tools from.
func WriteFile(path string, tools []conversation.Tool) error {
	list := make([]tool, len(tools))
	for i, t := range tools {
		list[i] = tool{Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o600)
}

// Run is the subcommand: it serves the tools in the file args names until
// stdin is closed, and returns the exit code.
func Run(version string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := serve(version, args, stdin, stdout); err != nil {
		// Claude Code shows this only with --debug; the adapter reports that
		// the server is not connected.
		fmt.Fprintf(stderr, "agent-cli-adapters %s: %v\n", Subcommand, err)
		return 1
	}
	return 0
}

func serve(version string, args []string, stdin io.Reader, stdout io.Writer) error {
	if len(args) != 1 {
		return errors.New("expected one file")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	var tools []tool
	if err := json.Unmarshal(data, &tools); err != nil {
		return err
	}
	lines := bufio.NewReader(stdin)
	enc := json.NewEncoder(stdout)
	enc.SetEscapeHTML(false)
	for {
		line, readErr := lines.ReadBytes('\n')
		var req request
		// A line that is not a request has no ID to answer.
		if json.Unmarshal(line, &req) == nil && len(req.ID) > 0 {
			if resp, ok := answer(version, tools, req); ok {
				if err := enc.Encode(resp); err != nil {
					return err
				}
			}
		}
		if errors.Is(readErr, io.EOF) {
			return nil
		}
		if readErr != nil {
			return readErr
		}
	}
}

// answer returns the response to req, or false when it gets none.
func answer(version string, tools []tool, req request) (response, bool) {
	resp := response{JSONRPC: "2.0", ID: req.ID}
	switch req.Method {
	case "initialize":
		var result initializeResult
		result.ProtocolVersion = req.Params.ProtocolVersion
		result.ServerInfo.Name, result.ServerInfo.Version = "agent-cli-adapters", version
		resp.Result = result
	case "tools/list":
		resp.Result = toolsResult{Tools: tools}
	case "ping":
		resp.Result = struct{}{}
	case "tools/call":
		// Only the caller runs its tools. Claude Code refuses the call before
		// it gets here (--permission-mode dontAsk), and the adapter ends the
		// turn, so nobody waits for this answer.
		return response{}, false
	default:
		resp.Error = &rpcError{Code: -32601, Message: "method not found"}
	}
	return resp, true
}
