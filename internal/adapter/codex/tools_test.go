// Tests for the caller's tools with the Codex CLI: what thread/start and
// thread/inject_items carry, and the tool events its messages become.
package codex_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/codex"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

const question = `{"role":"user","content":[{"text":"Weather in Taipei?"}]}`

func toolBody(t *testing.T, choice string, messages ...string) map[string]any {
	t.Helper()
	if messages == nil {
		messages = []string{question}
	}
	body := `{"messages":[` + strings.Join(messages, ",") + `],"toolConfig":{"tools":[
		{"toolSpec":{"name":"get_weather","description":"Weather","inputSchema":{"json":{"type":"object"}}}},
		{"toolSpec":{"name":"now","inputSchema":{"json":{}}}}]` + choice + `}}`
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func runTools(t *testing.T, scenario string, body map[string]any) conformance.Result {
	t.Helper()
	home := t.TempDir()
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "scenario"), []byte(scenario), 0o600); err != nil {
		t.Fatal(err)
	}
	return conformance.Exec(t, conformance.Invocation{
		Args:  []string{"codex", "--codex-path", fake(t, "tool-call")},
		Stdin: conformance.Call(modelID, body),
		Home:  home,
	})
}

func TestToolCalls(t *testing.T) {
	defer codex.SetToolTurnWait(300 * time.Millisecond)()
	call := func(index, id, city string) string {
		return `{"contentBlockStart":{"contentBlockIndex":` + index + `,"start":{"toolUse":{"toolUseId":"` + id + `","name":"get_weather"}}}}
{"contentBlockDelta":{"contentBlockIndex":` + index + `,"delta":{"toolUse":{"input":"{\"city\":\"` + city + `\"}"}}}}
{"contentBlockStop":{"contentBlockIndex":` + index + `}}`
	}
	failed := func(message string) string {
		return `{"error":{"kind":"modelError","message":"Codex CLI failed: ` + message + `"}}`
	}
	const (
		stop    = `{"messageStop":{"stopReason":"tool_use"}}`
		usage   = `{"metadata":{"usage":{"inputTokens":111,"outputTokens":22,"totalTokens":133}}}`
		anyTool = `,"toolChoice":{"any":{}}`
	)
	tests := []struct {
		name, scenario, choice string
		code                   int
		want                   []string
	}{
		{"text first", "text-first", "", 0, []string{
			`{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Let me check."}}}`, `{"contentBlockStop":{"contentBlockIndex":0}}`,
			call("1", "c1", "Taipei"), stop, usage}},
		{"the last request comes after the end", "late-request", "", 0, []string{call("0", "c1", "Taipei"), call("1", "c2", "Tokyo"), stop, usage}},
		{"no raw events", "no-raw-events", "", 0, []string{call("0", "c1", "Taipei"), stop}},
		{"upstream disconnected after a call", "disconnected", "", 0, []string{call("0", "c1", "Taipei"), stop}},
		{"app-server exited after a call", "exits", "", 0, []string{call("0", "c1", "Taipei"), stop}},
		{"text only", "text-only", "", 0, []string{
			`{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"No tool needed."}}}`, `{"messageStop":{"stopReason":"end_turn"}}`,
			`{"metadata":{"usage":{"inputTokens":20,"outputTokens":4,"totalTokens":24}}}`}},

		{"any, text is dropped", "text-first", anyTool, 0, []string{call("0", "c1", "Taipei"), stop, usage}},
		{"any, but no call", "text-only", anyTool, 1, []string{failed("it did not call a tool, although toolChoice requires one.")}},
		{"another tool than required", "text-first", `,"toolChoice":{"tool":{"name":"now"}}`, 1, []string{failed("it called a tool other than the one toolChoice requires.")}},
		{"an undefined tool", "undefined", "", 1, []string{failed("it called a tool it was not given.")}},
		{"input not an object", "not-an-object", "", 1, []string{failed("it called a tool with input that is not a JSON object.")}},
		{"input not JSON", "not-json", "", 1, []string{failed("it called a tool with input that is not a JSON object.")}},
		{"no raw events, input not an object", "no-raw-events-bad-input", "", 1, []string{failed("it called a tool with input that is not a JSON object.")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := runTools(t, tt.scenario, toolBody(t, tt.choice))
			if want := strings.Join(tt.want, "\n") + "\n"; r.Code != tt.code || r.Stdout != want {
				t.Errorf("exit code %d, stdout =\n%s\nwant %d,\n%s\nstderr:\n%s", r.Code, r.Stdout, tt.code, want, r.Stderr)
			}
			if logged, want := strings.Contains(r.Stderr, "codex_raw_events_missing"), strings.HasPrefix(tt.scenario, "no-raw-events"); logged != want {
				t.Errorf("codex_raw_events_missing logged = %v, want %v", logged, want)
			}
			if in := readFile(t, filepath.Join(r.Home, "rpc-in.jsonl")); strings.Contains(in, "-32601") || strings.Contains(in, "turn/interrupt") {
				t.Errorf("item/tool/call was answered or the turn interrupted:\n%s", in)
			}
			conformance.AssertStopped(t, r.Home)
		})
	}
}

func TestToolRequestParams(t *testing.T) {
	r := runTools(t, "text-first", toolBody(t, `,"toolChoice":{"tool":{"name":"get_weather"}}`))
	var thread struct {
		BaseInstructions string
		DynamicTools     []map[string]any
	}
	rpc := rpcRequests(t, r.Home)
	if err := json.Unmarshal(rpc["thread/start params"], &thread); err != nil {
		t.Fatal(err)
	}
	want := []map[string]any{
		{"type": "function", "name": "get_weather", "description": "Weather", "inputSchema": map[string]any{"type": "object"}},
		{"type": "function", "name": "now", "description": "", "inputSchema": map[string]any{}},
	}
	if !reflect.DeepEqual(thread.DynamicTools, want) {
		t.Errorf("dynamicTools = %v, want %v", thread.DynamicTools, want)
	}
	if want := "You are a helpful assistant.\n\nYou must respond with a call to the tool `get_weather` in this turn, and with nothing else."; thread.BaseInstructions != want {
		t.Errorf("baseInstructions = %q, want %q", thread.BaseInstructions, want)
	}
	if _, ok := rpc["thread/inject_items"]; ok {
		t.Error("thread/inject_items was sent without history")
	}
}

func TestToolHistory(t *testing.T) {
	history := []string{question,
		`{"role":"assistant","content":[{"text":"Let me check."},{"toolUse":{"toolUseId":"a1","name":"get_weather","input":{"city":"Taipei"}}},{"toolUse":{"toolUseId":"a2","name":"now","input":{}}}]}`}
	results := `{"toolResult":{"toolUseId":"a1","content":[{"text":"25C"}]}},{"toolResult":{"toolUseId":"a2","status":"error","content":[{"text":"down"}]}}`
	items := `[{"type":"message","role":"user","content":[{"type":"input_text","text":"Weather in Taipei?"}]},
		{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Let me check."}]},
		{"type":"function_call","name":"get_weather","arguments":"{\"city\":\"Taipei\"}","call_id":"a1"},
		{"type":"function_call","name":"now","arguments":"{}","call_id":"a2"},
		{"type":"function_call_output","call_id":"a1","output":"25C"},
		{"type":"function_call_output","call_id":"a2","output":"Error: down"}`
	tests := []struct {
		name, last, items, input string
	}{
		{"results only", `{"role":"user","content":[` + results + `]}`, items + `]`, `[]`},
		{"results and text", `{"role":"user","content":[` + results + `,{"text":"Which?"}]}`, items + `]`, `[{"type":"text","text":"Which?","text_elements":[]}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// The fake repeats the replayed call a1 as a raw item, as Codex does.
			r := runTools(t, "late-request", toolBody(t, "", append(history[:2:2], tt.last)...))
			if calls := r.ToolCalls(t); r.Code != 0 || len(calls) != 2 || calls[0].ID != "c1" || calls[1].ID != "c2" {
				t.Errorf("exit code %d, tool calls %+v, want only the new ones, c1 and c2; stderr:\n%s", r.Code, calls, r.Stderr)
			}
			rpc := rpcRequests(t, r.Home)
			for method, want := range map[string]string{"thread/inject_items": tt.items, "turn/start": tt.input} {
				var params struct{ Items, Input any }
				if err := json.Unmarshal(rpc[method+" params"], &params); err != nil {
					t.Fatal(err)
				}
				got := params.Items
				if method == "turn/start" {
					got = params.Input
				}
				var wanted any
				if err := json.Unmarshal([]byte(want), &wanted); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(got, wanted) {
					t.Errorf("%s =\n%v\nwant\n%v", method, got, wanted)
				}
			}
		})
	}
}
