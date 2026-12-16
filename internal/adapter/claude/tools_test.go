// Tests for the caller's tools with Claude Code: the files and arguments it
// gets, the history file, and the tool events its output becomes.
package claude_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

// toolBody is a Converse body with two tools. messages defaults to one question.
func toolBody(choice string, messages ...string) map[string]any {
	if messages == nil {
		messages = []string{`{"role":"user","content":[{"text":"Weather in Taipei?"}]}`}
	}
	body := `{"system":[{"text":"Be brief."}],"messages":[` + strings.Join(messages, ",") + `],"toolConfig":{"tools":[
		{"toolSpec":{"name":"get_weather","description":"Weather","inputSchema":{"json":{"type":"object","properties":{"city":{"type":"string"}}}}}},
		{"toolSpec":{"name":"now","inputSchema":{"json":{"type":"object"}}}}]` + choice + `}}`
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		panic(err)
	}
	return out
}

func runTools(t *testing.T, scenario string, body map[string]any) conformance.Result {
	t.Helper()
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "scenario"), []byte(scenario), 0o600); err != nil {
		t.Fatal(err)
	}
	return conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "tool-use")},
		Stdin: conformance.Call(modelID, body),
		Home:  home,
	})
}

const (
	anyTool     = `,"toolChoice":{"any":{}}`
	weatherOnly = `,"toolChoice":{"tool":{"name":"get_weather"}}`
	nowOnly     = `,"toolChoice":{"tool":{"name":"now"}}`

	toolStop  = `{"messageStop":{"stopReason":"tool_use"}}`
	toolUsage = `{"metadata":{"usage":{"inputTokens":12,"outputTokens":9,"totalTokens":21}}}`
)

func toolCall(index, id, name string, input ...string) string {
	lines := []string{`{"contentBlockStart":{"contentBlockIndex":` + index + `,"start":{"toolUse":{"toolUseId":"` + id + `","name":"` + name + `"}}}}`}
	for _, piece := range input {
		quoted, err := json.Marshal(piece)
		if err != nil {
			panic(err)
		}
		lines = append(lines, `{"contentBlockDelta":{"contentBlockIndex":`+index+`,"delta":{"toolUse":{"input":`+string(quoted)+`}}}}`)
	}
	return strings.Join(append(lines, `{"contentBlockStop":{"contentBlockIndex":`+index+`}}`), "\n")
}

func TestToolCalls(t *testing.T) {
	one := toolCall("0", "toolu_1", "get_weather", `{"city": "Taipei"}`)
	failed := func(kind, message string) string {
		return `{"error":{"kind":"` + kind + `","message":"` + message + `"}}`
	}
	noCall := failed("modelError", "Claude Code failed: it did not call a tool, although toolChoice requires one.")
	tests := []struct {
		name, scenario, choice string
		code                   int
		want                   []string
	}{
		{"one call", "one", "", 0, []string{one, toolStop, toolUsage}},
		{"text first", "text-first", "", 0, []string{
			`{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Let me check."}}}`, `{"contentBlockStop":{"contentBlockIndex":0}}`,
			toolCall("1", "toolu_1", "get_weather", `{"city":`, ` "Taipei"}`), toolStop, toolUsage}},
		{"two calls", "two", "", 0, []string{one, toolCall("1", "toolu_2", "get_weather", `{"city": "Tokyo"}`), toolStop, toolUsage}},
		{"no arguments", "no-arguments", "", 0, []string{toolCall("0", "toolu_1", "now", "{}"), toolStop, toolUsage}},
		{"stdout ends before the result line", "no-result", "", 0, []string{one, toolStop}},
		{"text only", "text-only", "", 0, []string{
			`{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"No tool needed."}}}`, `{"messageStop":{"stopReason":"end_turn"}}`,
			`{"metadata":{"usage":{"inputTokens":12,"outputTokens":3,"totalTokens":15}}}`}},

		{"any, text is dropped", "text-first", anyTool, 0, []string{toolCall("0", "toolu_1", "get_weather", `{"city":`, ` "Taipei"}`), toolStop, toolUsage}},
		{"the required tool", "one", weatherOnly, 0, []string{one, toolStop, toolUsage}},
		{"any, but no call", "text-only", anyTool, 1, []string{noCall}},
		{"a tool, but no call", "text-only", weatherOnly, 1, []string{noCall}},
		{"another tool than required", "one", nowOnly, 1, []string{failed("modelError", "Claude Code failed: it called a tool other than the one toolChoice requires.")}},
		{"a tool of Claude Code", "foreign", "", 1, []string{failed("modelError", "Claude Code failed: it called a tool it was not given.")}},
		{"an undefined tool", "undefined", "", 1, []string{failed("modelError", "Claude Code failed: it called a tool it was not given.")}},
		{"server not connected", "not-connected", "", 1, []string{failed("internal", "agent-cli-adapters could not start its tool server for Claude Code.")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runTools(t, tt.scenario, toolBody(tt.choice))
			if want := strings.Join(tt.want, "\n") + "\n"; r.Code != tt.code || r.Stdout != want {
				t.Errorf("exit code %d, stdout =\n%s\nwant %d,\n%s", r.Code, r.Stdout, tt.code, want)
			}
		})
	}
}

func TestToolArgumentsAndFiles(t *testing.T) {
	r := runTools(t, "one", toolBody(weatherOnly))
	argv := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "argv"))), "\n")
	for _, want := range []string{"--mcp-config", "--strict-mcp-config", "--setting-sources=", "--tools", "--permission-mode", "dontAsk"} {
		if !slices.Contains(argv, want) {
			t.Errorf("argv %q lacks %q", argv, want)
		}
	}
	for _, unwanted := range []string{"--safe-mode", "--resume", "--input-format"} {
		if slices.Contains(argv, unwanted) {
			t.Errorf("argv %q has %q", argv, unwanted)
		}
	}
	if got := readFile(t, filepath.Join(r.Home, "stdin")); got != "Weather in Taipei?" {
		t.Errorf("stdin = %q", got)
	}
	want := "Be brief.\n\nYou must respond with a call to the tool `mcp__t__get_weather` in this turn, and with nothing else."
	if got := readFile(t, filepath.Join(r.Home, "system-prompt")); got != want {
		t.Errorf("system prompt = %q, want %q", got, want)
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var mcp struct {
		MCPServers map[string]struct {
			Command string
			Args    []string
		}
	}
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(r.Home, "mcp.json"))), &mcp); err != nil {
		t.Fatal(err)
	}
	server := mcp.MCPServers["t"]
	if len(mcp.MCPServers) != 1 || server.Command != self || len(server.Args) != 2 || server.Args[0] != "mcp-tools" || filepath.Base(server.Args[1]) != "tools.json" {
		t.Errorf("mcp.json servers = %+v", mcp.MCPServers)
	}
	wantTools := `[{"name":"get_weather","description":"Weather","inputSchema":{"properties":{"city":{"type":"string"}},"type":"object"}},{"name":"now","description":"","inputSchema":{"type":"object"}}]`
	if got := readFile(t, filepath.Join(r.Home, "tools.json")); got != wantTools {
		t.Errorf("tools.json = %s, want %s", got, wantTools)
	}
}

func TestToolHistory(t *testing.T) {
	history := []string{
		`{"role":"user","content":[{"text":"Weather in Taipei and Tokyo?"}]}`,
		`{"role":"assistant","content":[{"text":" "},{"toolUse":{"toolUseId":"a1","name":"get_weather","input":{"city":"Taipei"}}},{"toolUse":{"toolUseId":"a2","name":"get_weather","input":{"city":"Tokyo"}}}]}`,
	}
	results := `{"toolResult":{"toolUseId":"a1","content":[{"text":"25C"},{"json":{"humidity":60}}]}},{"toolResult":{"toolUseId":"a2","status":"error","content":[]}}`
	text := func(s string) any { return map[string]any{"type": "text", "text": s} }
	use := func(id, city string) any {
		return map[string]any{"type": "tool_use", "id": id, "name": "mcp__t__get_weather", "input": map[string]any{"city": city}}
	}
	type row struct {
		role    string
		virtual bool
		content []any
	}
	start := []row{{"user", false, []any{text("Weather in Taipei and Tokyo?")}}, {"assistant", false, []any{use("a1", "Taipei"), use("a2", "Tokyo")}}}
	answered := row{"user", false, []any{
		map[string]any{"type": "tool_result", "tool_use_id": "a1", "content": "25C\n{\"humidity\":60}"},
		map[string]any{"type": "tool_result", "tool_use_id": "a2", "content": "", "is_error": true},
	}}
	virtual := row{"assistant", true, []any{text(".")}}
	tests := []struct {
		name, stdin string
		messages    []string
		want        []row
	}{
		{"results only", `{"type":"user","message":{"role":"user","content":[]}}`,
			append(slices.Clone(history), `{"role":"user","content":[`+results+`]}`),
			append(slices.Clone(start), answered, virtual)},
		{"results and text", `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"Which is warmer?"}]}}`,
			append(slices.Clone(history), `{"role":"user","content":[`+results+`,{"text":"Which is warmer?"}]}`),
			append(slices.Clone(start), answered, virtual)},
		{"a later question", `{"type":"user","message":{"role":"user","content":[{"type":"text","text":"Thanks. And Paris?"}]}}`,
			append(slices.Clone(history), `{"role":"user","content":[{"text":"Here you go."},`+results+`]}`, `{"role":"assistant","content":[{"text":"Taipei."}]}`, `{"role":"user","content":[{"text":"Thanks. And Paris?"}]}`),
			append(slices.Clone(start), row{"user", false, append(slices.Clone(answered.content), text("Here you go."))}, row{"assistant", false, []any{text("Taipei.")}})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runTools(t, "one", toolBody("", tt.messages...))
			if r.Code != 0 {
				t.Fatalf("exit code %d, stdout:\n%s", r.Code, r.Stdout)
			}
			if got := readFile(t, filepath.Join(r.Home, "stdin")); got != tt.stdin+"\n" {
				t.Errorf("stdin = %s, want %s", got, tt.stdin)
			}
			argv := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "argv"))), "\n")
			i := slices.Index(argv, "--resume")
			if i < 0 || !filepath.IsAbs(argv[i+1]) || !slices.Contains(argv, "--input-format") {
				t.Errorf("argv = %q, want --input-format and --resume with an absolute path", argv)
			}
			var got []row
			parent := ""
			for _, line := range strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "history.jsonl"))), "\n") {
				var l struct {
					ParentUUID *string
					Type, UUID string
					IsVirtual  bool
					Message    struct {
						Role    string
						Content []any
					}
				}
				if err := json.Unmarshal([]byte(line), &l); err != nil {
					t.Fatal(err)
				}
				if (parent == "") != (l.ParentUUID == nil) || (l.ParentUUID != nil && *l.ParentUUID != parent) || len(l.UUID) != 36 || l.Type != l.Message.Role {
					t.Errorf("line does not follow %q: %s", parent, line)
				}
				parent = l.UUID
				got = append(got, row{l.Message.Role, l.IsVirtual, l.Message.Content})
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("history =\n%v\nwant\n%v", got, tt.want)
			}
		})
	}
}
