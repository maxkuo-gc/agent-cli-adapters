// Tests for the caller's tools in a Converse body: toolConfig, toolUse and
// toolResult blocks, and the checks on them. Messages are compared whole, since
// Floci returns them to the caller as they are.
package conversation

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

const (
	weather  = `{"toolSpec":{"name":"get_weather","description":"Weather","inputSchema":{"json":{"type":"object"}}}}`
	timeTool = `{"toolSpec":{"name":"get-time","inputSchema":{"json":{}}}}`
	ask      = `{"role":"user","content":[{"text":"Weather?"}]}`
	call     = `{"role":"assistant","content":[{"text":"Let me check."},{"toolUse":{"toolUseId":"a1","name":"get_weather","input":{"city":"Taipei"}}}]}`
	answer   = `{"role":"user","content":[{"toolResult":{"toolUseId":"a1","content":[{"text":"25C"}]}}]}`
)

func withTools(tools, rest string) string {
	return `{"messages":[` + ask + `],"toolConfig":{"tools":[` + tools + `]` + rest + `}}`
}

func withMessages(messages ...string) string {
	return `{"messages":[` + strings.Join(messages, ",") + `],"toolConfig":{"tools":[` + weather + `]}}`
}

func spec(fields string) string { return `{"toolSpec":{` + fields + `}}` }

const schema = `"inputSchema":{"json":{}}`

func TestToolRequestErrors(t *testing.T) {
	const bad = "toolConfig is not a valid tool configuration."
	long := strings.Repeat("x", 65)
	notYet := func(path string) string { return path + " is not supported by agent-cli-adapters yet." }
	block := func(path string) string { return path + " is not a valid content block." }
	result := func(fields string) string {
		return `{"role":"user","content":[{"toolResult":{` + fields + `}}]}`
	}
	tests := []struct{ name, body, message string }{
		{"toolConfig not an object", `{"messages":[` + ask + `],"toolConfig":[]}`, bad},
		{"no tools", `{"messages":[` + ask + `],"toolConfig":{}}`, bad},
		{"tools not an array", `{"messages":[` + ask + `],"toolConfig":{"tools":{}}}`, bad},
		{"empty tools", withTools("", ""), "The provided request is not valid"},
		{"only a cachePoint", withTools(`{"cachePoint":{"type":"default"}}`, `,"toolChoice":{"any":{}}`), "The provided request is not valid"},
		{"unknown toolConfig key", withTools(weather, `,"future":1`), notYet("toolConfig.future")},
		{"tool not an object", withTools(`"x"`, ""), bad},
		{"empty tool", withTools(`{}`, ""), bad},
		{"two kinds of tool", withTools(`{"cachePoint":{"type":"default"},"toolSpec":{"name":"a",`+schema+`}}`, ""), bad},
		{"systemTool", withTools(weather+`,{"systemTool":{"name":"x"}}`, ""), notYet("toolConfig.tools[1].systemTool")},
		{"no name", withTools(spec(schema), ""), bad},
		{"name not a string", withTools(spec(`"name":1,`+schema), ""), bad},
		{"description not a string", withTools(spec(`"name":"a","description":1,`+schema), ""), bad},
		{"no schema", withTools(spec(`"name":"a"`), ""), bad},
		{"schema not an object", withTools(spec(`"name":"a","inputSchema":{"json":"x"}`), ""), bad},
		{"unknown schema kind", withTools(spec(`"name":"a","inputSchema":{"yaml":"x"}`), ""), notYet("toolConfig.tools[0].toolSpec.inputSchema.yaml")},
		{"unknown toolSpec key", withTools(spec(`"name":"a","future":1,`+schema), ""), notYet("toolConfig.tools[0].toolSpec.future")},
		{"strict", withTools(spec(`"name":"a","strict":true,`+schema), ""), notYet("toolConfig.tools[0].toolSpec.strict")},
		{"strict not a boolean", withTools(spec(`"name":"a","strict":"yes",`+schema), ""), bad},
		{"bad name", withTools(weather+","+spec(`"name":"bad name!",`+schema), ""),
			"1 validation error detected: Value 'bad name!' at 'toolConfig.tools.2.member.toolSpec.name' failed to satisfy constraint: Member must satisfy regular expression pattern: [a-zA-Z0-9_-]+"},
		{"long name", withTools(spec(`"name":"`+long+`",`+schema), ""),
			"1 validation error detected: Value '" + long + "' at 'toolConfig.tools.1.member.toolSpec.name' failed to satisfy constraint: Member must have length less than or equal to 64"},
		{"duplicate name", withTools(weather+","+timeTool+","+weather, ""), "The tool get_weather is already defined at toolConfig.tools.2."},
		{"toolChoice not an object", withTools(weather, `,"toolChoice":"any"`), bad},
		{"empty toolChoice", withTools(weather, `,"toolChoice":{}`), bad},
		{"two toolChoices", withTools(weather, `,"toolChoice":{"any":{},"auto":{}}`), bad},
		{"unknown toolChoice next to a known one", withTools(weather, `,"toolChoice":{"any":{},"none":{}}`), notYet("toolConfig.toolChoice.none")},
		{"unknown toolChoice", withTools(weather, `,"toolChoice":{"none":{}}`), notYet("toolConfig.toolChoice.none")},
		{"toolChoice without a name", withTools(weather, `,"toolChoice":{"tool":{}}`), bad},
		{"toolChoice of an undefined tool", withTools(weather, `,"toolChoice":{"tool":{"name":"missing"}}`), "The tool missing at toolConfig.toolChoice.name is not defined in tools."},

		{"toolUse from the user", withMessages(`{"role":"user","content":[{"text":"x"},{"cachePoint":{}},{"toolUse":{"toolUseId":"a1","name":"x","input":{}}}]}`), block("messages[0].content[2]")},
		{"toolResult from the assistant", withMessages(ask, `{"role":"assistant","content":[{"toolResult":{"toolUseId":"a1","content":[]}}]}`, ask), block("messages[1].content[0]")},
		{"toolUse without input", withMessages(ask, `{"role":"assistant","content":[{"toolUse":{"toolUseId":"a1","name":"x"}}]}`, answer), block("messages[1].content[0]")},
		{"toolUse input not an object", withMessages(ask, `{"role":"assistant","content":[{"toolUse":{"toolUseId":"a1","name":"x","input":[1]}}]}`, answer), block("messages[1].content[0]")},
		{"unknown toolUse key", withMessages(ask, `{"role":"assistant","content":[{"toolUse":{"toolUseId":"a1","name":"x","input":{},"type":"server_tool_use"}}]}`, answer), notYet("messages[1].content[0].toolUse.type")},
		{"text and toolUse in one block", withMessages(ask, `{"role":"assistant","content":[{"text":"x","toolUse":{"toolUseId":"a1","name":"x","input":{}}}]}`, answer), block("messages[1].content[0]")},
		{"toolResult without content", withMessages(ask, call, result(`"toolUseId":"a1"`)), block("messages[2].content[0]")},
		{"toolResult status", withMessages(ask, call, result(`"toolUseId":"a1","content":[],"status":"ok"`)), block("messages[2].content[0]")},
		{"toolResult image", withMessages(ask, call, result(`"toolUseId":"a1","content":[{"text":"x"},{"image":{}}]`)), notYet("messages[2].content[0].toolResult.content[1].image")},
		{"toolResult content with two kinds", withMessages(ask, call, result(`"toolUseId":"a1","content":[{"text":"x","json":{}}]`)), block("messages[2].content[0]")},

		{"history without toolConfig", `{"messages":[` + ask + `,` + call + `,` + answer + `]}`, "The toolConfig field must be defined when using toolUse and toolResult content blocks."},
		{"missing result", withMessages(ask, call, ask), "Expected toolResult blocks at messages.2.content for the following Ids: a1"},
		{"result with another id", withMessages(ask, call, result(`"toolUseId":"zz","content":[]`)), "Expected toolResult blocks at messages.2.content for the following Ids: a1, but found: zz"},
		{"result without a call", withMessages(answer), "The number of toolResult blocks at messages.0.content exceeds the number of toolUse blocks of previous turn."},
		{"one result too many", withMessages(ask, call, `{"role":"user","content":[{"toolResult":{"toolUseId":"a1","content":[]}},{"toolResult":{"toolUseId":"a1","content":[]}}]}`),
			"The number of toolResult blocks at messages.2.content exceeds the number of toolUse blocks of previous turn."},
		{"result one message late", withMessages(ask, call, ask, answer), "Expected toolResult blocks at messages.2.content for the following Ids: a1"},
		{"blank text and no result", withMessages(`{"role":"user","content":[{"text":" "}]}`), "The last message has no text."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Build([]byte(tt.body), true)
			var e *protocol.Error
			if !errors.As(err, &e) || e.Kind != protocol.KindValidation || e.Message != tt.message {
				t.Errorf("Build() error =\n%v\nwant validation:\n%s", err, tt.message)
			}
		})
	}
}

func TestToolsNotAllowed(t *testing.T) {
	for body, path := range map[string]string{
		withTools(weather, ""): "toolConfig",
		`{"messages":[` + ask + `,` + call + `,` + answer + `]}`: "messages[1].content[1].toolUse",
		`{"messages":[` + answer + `]}`:                          "messages[0].content[0].toolResult",
	} {
		want := path + " is not supported by agent-cli-adapters yet."
		if _, err := Build([]byte(body), false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Build(%s) error = %v, want %s", body, err, want)
		}
	}
}

func TestBuildWithTools(t *testing.T) {
	got, err := Build([]byte(`{
		"system":[{"text":"Be brief."}],
		"messages":[`+ask+`,`+call+`,{"role":"user","content":[
			{"toolResult":{"toolUseId":"a1","status":"error","content":[{"text":"down"},{"json":{"code": 7}}]}},
			{"cachePoint":{"type":"default"}},
			{"text":"Try again."}]}],
		"toolConfig":{"tools":[`+weather+`,{"cachePoint":{"type":"default"}},`+spec(`"name":"`+strings.Repeat("y", 64)+`","strict":false,"description":null,`+schema)+`],
			"toolChoice":{"tool":{"name":"get_weather"}}}}`), true)
	if err != nil {
		t.Fatal(err)
	}
	want := Prompt{
		System:     "Be brief.",
		Transcript: got.Transcript, // not used with tool history
		Messages: []Message{
			{Role: "user", Blocks: []Block{{Text: "Weather?"}}},
			{Role: "assistant", Blocks: []Block{{Text: "Let me check."}, {ToolUse: &ToolUse{ID: "a1", Name: "get_weather", Input: []byte(`{"city":"Taipei"}`)}}}},
			{Role: "user", Blocks: []Block{{ToolResult: &ToolResult{ID: "a1", Text: "down\n{\"code\": 7}", IsError: true}}, {Text: "Try again."}}},
		},
		Tools: []Tool{
			{Name: "get_weather", Description: "Weather", InputSchema: []byte(`{"type":"object"}`)},
			{Name: strings.Repeat("y", 64), InputSchema: []byte(`{}`)},
		},
		Choice: Choice{Required: true, Name: "get_weather"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Build() =\n%+v\nwant\n%+v", got, want)
	}
	if !got.HasToolHistory() {
		t.Error("HasToolHistory() = false")
	}
}

func TestToolChoice(t *testing.T) {
	for rest, want := range map[string]Choice{
		"":                          {},
		`,"toolChoice":null`:        {},
		`,"toolChoice":{"auto":{}}`: {},
		`,"toolChoice":{"any":{}}`:  {Required: true},
		`,"toolChoice":{"tool":{"name":"get-time"}}`: {Required: true, Name: "get-time"},
	} {
		got, err := Build([]byte(withTools(weather+","+timeTool, rest)), true)
		if err != nil || got.Choice != want || got.HasToolHistory() {
			t.Errorf("toolConfig %s: choice %+v, tool history %v, error %v; want %+v", rest, got.Choice, got.HasToolHistory(), err, want)
		}
	}
	if got, err := Build([]byte(`{"messages":[`+ask+`],"toolConfig":null}`), true); err != nil || got.Tools != nil {
		t.Errorf("null toolConfig: tools %v, error %v", got.Tools, err)
	}
}
