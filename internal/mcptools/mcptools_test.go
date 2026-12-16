// Tests for the stub MCP server over its real interface: lines in, lines out.
package mcptools

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
)

func TestServe(t *testing.T) {
	file := filepath.Join(t.TempDir(), "tools.json")
	tools := []conversation.Tool{
		{Name: "get_weather", Description: "Weather <now>", InputSchema: []byte(`{"type":"object","properties":{"city":{"type":"string"}}}`)},
		{Name: "noop", InputSchema: []byte(`{}`)},
	}
	if err := WriteFile(file, tools); err != nil {
		t.Fatal(err)
	}
	stdin := strings.Join([]string{
		`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{}}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`not json`,
		`{"jsonrpc":"2.0","id":"a","method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"noop","arguments":{}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"server/discover"}`,
		`{"jsonrpc":"2.0","id":4,"method":"ping"}`, // no newline after the last line
	}, "\n")
	var stdout, stderr bytes.Buffer
	if code := Run("1.2.3", []string{file}, strings.NewReader(stdin), &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit code %d, stderr %s", code, stderr.String())
	}
	want := `{"jsonrpc":"2.0","id":0,"result":{"protocolVersion":"2025-11-25","capabilities":{"tools":{}},"serverInfo":{"name":"agent-cli-adapters","version":"1.2.3"}}}
{"jsonrpc":"2.0","id":"a","result":{"tools":[{"name":"get_weather","description":"Weather <now>","inputSchema":{"type":"object","properties":{"city":{"type":"string"}}}},{"name":"noop","description":"","inputSchema":{}}]}}
{"jsonrpc":"2.0","id":3,"error":{"code":-32601,"message":"method not found"}}
{"jsonrpc":"2.0","id":4,"result":{}}
`
	if stdout.String() != want {
		t.Errorf("stdout =\n%s\nwant\n%s", stdout.String(), want)
	}
}

func TestBadFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {bad}, {bad, bad}, {filepath.Join(t.TempDir(), "missing.json")}} {
		var stdout, stderr bytes.Buffer
		if code := Run("1.2.3", args, strings.NewReader(""), &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("Run(%q): exit code %d, stdout %s, stderr %s", args, code, stdout.String(), stderr.String())
		}
	}
}
