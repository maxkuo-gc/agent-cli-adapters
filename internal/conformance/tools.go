package conformance

import (
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// ToolCall is a tool call in a run's output.
type ToolCall struct {
	ID, Name string
	// Input is the joined input fragments.
	Input string
}

// ToolCalls returns the tool calls in the output, in order.
func (r Result) ToolCalls(t *testing.T) []ToolCall {
	t.Helper()
	var calls []ToolCall
	for _, e := range r.Events(t) {
		if raw, ok := e["contentBlockStart"]; ok {
			var start struct {
				Start struct {
					ToolUse struct{ ToolUseID, Name string }
				}
			}
			if err := json.Unmarshal(raw, &start); err != nil {
				t.Fatal(err)
			}
			calls = append(calls, ToolCall{ID: start.Start.ToolUse.ToolUseID, Name: start.Start.ToolUse.Name})
		}
		if raw, ok := e["contentBlockDelta"]; ok {
			var delta struct {
				Delta struct{ ToolUse *struct{ Input string } }
			}
			if err := json.Unmarshal(raw, &delta); err != nil {
				t.Fatal(err)
			}
			if delta.Delta.ToolUse != nil {
				calls[len(calls)-1].Input += delta.Delta.ToolUse.Input
			}
		}
	}
	return calls
}

// Text returns the joined text deltas of the output.
func (r Result) Text(t *testing.T) string {
	t.Helper()
	var text strings.Builder
	for _, e := range r.Events(t) {
		var delta struct{ Delta struct{ Text string } }
		if raw, ok := e["contentBlockDelta"]; ok && json.Unmarshal(raw, &delta) == nil {
			text.WriteString(delta.Delta.Text)
		}
	}
	return text.String()
}

// TextMessage is a Converse message with one text block.
func TextMessage(role, text string) map[string]any { return message(role, text) }

// ToolBody is a Converse body with one tool that reports the weather for a
// city. choice is the toolChoice: empty, "any", or a tool's name.
func ToolBody(toolName, choice string, messages ...map[string]any) map[string]any {
	config := map[string]any{"tools": []any{map[string]any{"toolSpec": map[string]any{
		"name": toolName, "description": "Get the current weather for one city.",
		"inputSchema": map[string]any{"json": map[string]any{
			"type": "object", "properties": map[string]any{"city": map[string]any{"type": "string"}}, "required": []any{"city"},
		}},
	}}}}
	switch choice {
	case "":
	case "any":
		config["toolChoice"] = map[string]any{"any": map[string]any{}}
	default:
		config["toolChoice"] = map[string]any{"tool": map[string]any{"name": choice}}
	}
	list := make([]any, len(messages))
	for i, m := range messages {
		list[i] = m
	}
	return map[string]any{"messages": list, "toolConfig": config}
}

// ToolRoundTrip runs a tool loop of two turns against a real CLI: the model
// calls the tool for three cities, gets a marker for each, and answers with
// them. It fails when the CLI can only report one call per turn, loses the
// history, or calls the tool again.
func ToolRoundTrip(t *testing.T, run func(body map[string]any) Result) {
	t.Helper()
	question := TextMessage("user", "Compare the weather in Taipei, Tokyo and Paris. Look up all three cities at once, then list every station code you get.")
	first := run(ToolBody("get_weather", "", question))
	calls := first.ToolCalls(t)
	if first.Code != 0 || len(calls) < 2 || !strings.Contains(first.Stdout, `{"messageStop":{"stopReason":"tool_use"}}`) {
		t.Fatalf("exit code %d, tool calls %+v, want at least two; stdout:\n%s\nstderr:\n%s", first.Code, calls, first.Stdout, first.Stderr)
	}
	if !strings.Contains(first.Stdout, `"metadata"`) {
		t.Errorf("no metadata event:\n%s", first.Stdout)
	}
	uses, results := []any{}, []any{}
	var markers []string
	for i, c := range calls {
		var input struct{ City string }
		if err := json.Unmarshal([]byte(c.Input), &input); err != nil || input.City == "" || c.Name != "get_weather" || c.ID == "" {
			t.Fatalf("tool call %+v: %v", c, err)
		}
		marker := []string{"QX-7316", "QX-9204", "QX-5581", "QX-4470"}[i%4]
		markers = append(markers, marker)
		uses = append(uses, map[string]any{"toolUse": map[string]any{"toolUseId": c.ID, "name": c.Name, "input": json.RawMessage(c.Input)}})
		results = append(results, map[string]any{"toolResult": map[string]any{"toolUseId": c.ID, "content": []any{
			map[string]any{"text": input.City + ": 25C and sunny"}, map[string]any{"json": map[string]any{"station": marker}},
		}}})
	}
	second := run(ToolBody("get_weather", "", question,
		map[string]any{"role": "assistant", "content": uses}, map[string]any{"role": "user", "content": results}))
	if calls := second.ToolCalls(t); second.Code != 0 || len(calls) != 0 || !strings.Contains(second.Stdout, `"stopReason":"end_turn"`) {
		t.Fatalf("second turn: exit code %d, tool calls %+v, want an answer; stdout:\n%s", second.Code, calls, second.Stdout)
	}
	for _, marker := range markers {
		if text := second.Text(t); !strings.Contains(text, marker) {
			t.Errorf("the answer lacks %s: %q", marker, text)
		}
	}
}

// RequiredTool checks that toolChoice makes a real CLI's model call the tool
// for a question that has nothing to do with it, and write nothing else.
func RequiredTool(t *testing.T, run func(body map[string]any) Result) {
	t.Helper()
	for _, choice := range []string{"any", "get_weather"} {
		r := run(ToolBody("get_weather", choice, TextMessage("user", "Tell me a joke about cats.")))
		if calls, text := r.ToolCalls(t), r.Text(t); r.Code != 0 || len(calls) == 0 || text != "" {
			t.Errorf("toolChoice %s: exit code %d, tool calls %+v, text %q; stdout:\n%s", choice, r.Code, calls, text, r.Stdout)
		}
	}
}

// AssertNothingLeft fails when a process that was given one of files in a run
// directory still runs 5 seconds later: the CLI, or the stub MCP server.
func AssertNothingLeft(t *testing.T, files ...string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, err := exec.Command("ps", "-axww", "-o", "command").Output()
		if err != nil {
			t.Fatal(err)
		}
		var left []string
		for _, line := range strings.Split(string(out), "\n") {
			for _, file := range files {
				if strings.Contains(line, "/agent-cli-adapters-") && strings.Contains(line, "/"+file) {
					left = append(left, line)
				}
			}
		}
		if len(left) == 0 {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("still running:\n%s", strings.Join(left, "\n"))
		}
		time.Sleep(200 * time.Millisecond)
	}
}
