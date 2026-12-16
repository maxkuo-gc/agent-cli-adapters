// Tests for what the adapters share about the caller's tools.
package adapter

import (
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
)

func TestSystemPrompt(t *testing.T) {
	prefixed := func(name string) string { return "p_" + name }
	const anyTool = "You must respond with a call to one of the provided tools in this turn, and with nothing else."
	tests := []struct {
		name   string
		prompt conversation.Prompt
		want   string
	}{
		{"no choice", conversation.Prompt{System: "Be brief."}, "Be brief."},
		{"any", conversation.Prompt{System: "Be brief.", Choice: conversation.Choice{Required: true}}, "Be brief.\n\n" + anyTool},
		{"any without a system prompt", conversation.Prompt{Choice: conversation.Choice{Required: true}}, anyTool},
		{"one tool", conversation.Prompt{Choice: conversation.Choice{Required: true, Name: "x"}},
			"You must respond with a call to the tool `p_x` in this turn, and with nothing else."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SystemPrompt(tt.prompt, prefixed); got != tt.want {
				t.Errorf("SystemPrompt() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestCheckToolCall(t *testing.T) {
	info := Info{DisplayName: "Example CLI"}
	prompt := conversation.Prompt{Tools: []conversation.Tool{{Name: "a"}, {Name: "b"}}}
	if e := CheckToolCall(info, prompt, "a"); e != nil {
		t.Errorf("a defined tool: %v", e)
	}
	if e := CheckToolCall(info, prompt, "c"); e == nil || e.Message != "Example CLI failed: it called a tool it was not given." {
		t.Errorf("an undefined tool: %v", e)
	}
	prompt.Choice = conversation.Choice{Required: true, Name: "b"}
	if e := CheckToolCall(info, prompt, "a"); e == nil || e.Message != "Example CLI failed: it called a tool other than the one toolChoice requires." {
		t.Errorf("another tool than required: %v", e)
	}
	if e := CheckToolCall(info, prompt, "b"); e != nil {
		t.Errorf("the required tool: %v", e)
	}
}
