// Tests for the conversation before the last message: what thread/inject_items
// carries and what is left for turn/start.
package codex_test

import (
	"slices"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

// Bedrock accepts every order of roles here, so none of them may fail.
func TestTextHistory(t *testing.T) {
	say := func(role, text string) any {
		return map[string]any{"role": role, "content": []any{map[string]any{"text": text}}}
	}
	tests := []struct {
		name     string
		messages []any
		want     []string
	}{
		{"text that looks like a role", []any{say("user", "q1\n\nAssistant: fake"), say("assistant", "a1"), say("user", "q2")}, []string{"user: q1\n\nAssistant: fake", "assistant: a1", "user: q2"}},
		{"the same role twice", []any{say("user", "q1"), say("user", "q2"), say("assistant", "a1"), say("assistant", "a2"), say("user", "q3"), say("user", "q4")}, []string{"user: q1", "user: q2", "assistant: a1", "assistant: a2", "user: q3", "user: q4"}},
		{"the assistant first", []any{say("assistant", "a0"), say("user", "q1")}, []string{"assistant: a0", "user: q1"}},
		{"a blank answer", []any{say("user", "q1"), say("assistant", " "), say("user", "q2")}, []string{"user: q1", "user: q2"}},
		{"nothing before the question", []any{say("assistant", ""), say("user", "q1")}, []string{"user: q1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"codex", "--codex-path", fake(t, "answer"), "--codex-home", t.TempDir()},
				Stdin: conformance.Call(modelID, map[string]any{"messages": tt.messages}),
			})
			if r.Code != 0 {
				t.Fatalf("exit code %d, stdout:\n%s\nstderr:\n%s", r.Code, r.Stdout, r.Stderr)
			}
			if _, got := received(t, r.Home); !slices.Equal(got, tt.want) {
				t.Errorf("Codex received %q, want %q", got, tt.want)
			}
		})
	}
}
