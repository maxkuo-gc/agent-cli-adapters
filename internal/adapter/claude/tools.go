package claude

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/mcptools"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

const (
	// mcpServer is the name of the stub MCP server. Claude Code puts it into
	// every tool name, so it is short.
	mcpServer  = "t"
	toolPrefix = "mcp__" + mcpServer + "__"

	mcpConfigFile = "mcp.json"
	toolsFile     = "tools.json"
	historyFile   = "history.jsonl"
)

func cliToolName(name string) string { return toolPrefix + name }

type mcpConfig struct {
	MCPServers map[string]mcpServerConfig `json:"mcpServers"`
}

type mcpServerConfig struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// writeToolFiles writes the files that give Claude Code the caller's tools and
// returns the path for --mcp-config.
func writeToolFiles(runDir string, tools []conversation.Tool) (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	toolsPath := filepath.Join(runDir, toolsFile)
	if err := mcptools.WriteFile(toolsPath, tools); err != nil {
		return "", err
	}
	data, err := json.Marshal(mcpConfig{MCPServers: map[string]mcpServerConfig{
		mcpServer: {Command: self, Args: []string{mcptools.Subcommand, toolsPath}},
	}})
	if err != nil {
		return "", err
	}
	path := filepath.Join(runDir, mcpConfigFile)
	return path, os.WriteFile(path, data, 0o600)
}

// serverNotConnected describes a Claude Code that could not start the stub
// server. It would answer as if the caller had given it no tools.
func serverNotConnected() *protocol.Error {
	return protocol.Errorf(protocol.KindInternal, "agent-cli-adapters could not start its tool server for Claude Code.")
}

// historyLine is one message of the file for --resume, in the format of Claude
// Code's own session files. The format is not documented. claude 2.1.337 needs
// only parentUuid, type, uuid and the role and content of message.
type historyLine struct {
	ParentUUID  *string        `json:"parentUuid"`
	IsSidechain bool           `json:"isSidechain"`
	Type        string         `json:"type"`
	UUID        string         `json:"uuid"`
	Timestamp   string         `json:"timestamp"`
	SessionID   string         `json:"sessionId"`
	Cwd         string         `json:"cwd"`
	Message     historyMessage `json:"message"`
	// IsVirtual marks a message Claude Code does not send to the model.
	IsVirtual bool `json:"isVirtual,omitempty"`
}

type historyMessage struct {
	Type    string         `json:"type,omitempty"`
	Role    string         `json:"role"`
	Model   string         `json:"model,omitempty"`
	Content []contentBlock `json:"content"`
	Usage   *historyUsage  `json:"usage,omitempty"`
}

// historyUsage is written as zeros: Claude Code decides from it whether to
// compact the conversation.
type historyUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// contentBlock is a text, tool_use or tool_result block of the Anthropic
// Messages API.
type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   *string         `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// stdinLine is the line --input-format stream-json reads.
type stdinLine struct {
	Type    string         `json:"type"`
	Message historyMessage `json:"message"`
}

// writeHistory writes the conversation to the run directory for --resume and
// returns the file's path and what to send on stdin: the last message's text.
//
// The last message's tool results have to be in the file. Claude Code takes a
// call without a result in it as interrupted, drops a result that comes on
// stdin, and the model calls the tool again (claude 2.1.329).
func writeHistory(req adapter.Request) (string, string, error) {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	session := newUUID()
	var lines []historyLine
	add := func(message historyMessage, virtual bool) {
		line := historyLine{Type: message.Role, UUID: newUUID(), Timestamp: now, SessionID: session, Cwd: req.RunDir, Message: message, IsVirtual: virtual}
		if len(lines) > 0 {
			line.ParentUUID = &lines[len(lines)-1].UUID
		}
		lines = append(lines, line)
	}
	assistant := func(content []contentBlock) historyMessage {
		return historyMessage{Type: "message", Role: "assistant", Model: req.CLIModel, Content: content, Usage: &historyUsage{}}
	}
	messages := req.Prompt.Messages
	for _, m := range messages[:len(messages)-1] {
		results, rest := contentBlocks(m.Blocks)
		// The API wants tool results before text.
		content := append(results, rest...)
		switch {
		case len(content) == 0:
		case m.Role == "assistant":
			add(assistant(content), false)
		default:
			add(historyMessage{Role: m.Role, Content: content}, false)
		}
	}
	results, text := contentBlocks(messages[len(messages)-1].Blocks)
	if len(results) > 0 {
		add(historyMessage{Role: "user", Content: results}, false)
		// A history that ends with a tool result makes Claude Code add an
		// assistant message the model sees ("No response requested.").
		add(assistant([]contentBlock{{Type: "text", Text: "."}}), true)
	}
	var file strings.Builder
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			return "", "", err
		}
		file.Write(data)
		file.WriteByte('\n')
	}
	path := filepath.Join(req.RunDir, historyFile)
	if err := os.WriteFile(path, []byte(file.String()), 0o600); err != nil {
		return "", "", err
	}
	if text == nil {
		text = []contentBlock{}
	}
	stdin, err := json.Marshal(stdinLine{Type: "user", Message: historyMessage{Role: "user", Content: text}})
	return path, string(stdin) + "\n", err
}

// contentBlocks converts blocks to the Messages API, tool results apart from
// text and tool calls. Blank text is left out: the API refuses it.
func contentBlocks(blocks []conversation.Block) (results, rest []contentBlock) {
	for _, b := range blocks {
		switch {
		case b.ToolUse != nil:
			rest = append(rest, contentBlock{Type: "tool_use", ID: b.ToolUse.ID, Name: cliToolName(b.ToolUse.Name), Input: b.ToolUse.Input})
		case b.ToolResult != nil:
			results = append(results, contentBlock{Type: "tool_result", ToolUseID: b.ToolResult.ID, Content: &b.ToolResult.Text, IsError: b.ToolResult.IsError})
		case strings.TrimSpace(b.Text) != "":
			rest = append(rest, contentBlock{Type: "text", Text: b.Text})
		}
	}
	return results, rest
}

// newUUID returns a random (version 4) UUID.
func newUUID() string {
	var b [16]byte
	// crypto/rand.Read never returns an error since Go 1.24.
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
