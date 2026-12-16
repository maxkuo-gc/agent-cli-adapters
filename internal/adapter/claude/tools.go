package claude

import (
	"encoding/json"
	"os"
	"path/filepath"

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
