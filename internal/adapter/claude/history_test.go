// Tests for the conversation before the last message: the history file Claude
// Code gets with --resume, and what is left for stdin.
package claude_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

// say is a Converse message with text blocks.
func say(role string, blocks ...string) any {
	var content []any
	for _, text := range blocks {
		content = append(content, map[string]any{"text": text})
	}
	return map[string]any{"role": role, "content": content}
}

// Bedrock accepts every order of roles here, so none of them may fail.
func TestTextHistory(t *testing.T) {
	tests := []struct {
		name     string
		messages []any
		want     []string
	}{
		{"a question and an answer", []any{say("user", "q1"), say("assistant", "a1"), say("user", "q2")}, []string{"user: q1", "assistant: a1", "user: q2"}},
		{"several blocks stay apart", []any{say("user", "q1", "more"), say("assistant", "a1"), say("user", "q2", "more")}, []string{"user: q1|more", "assistant: a1", "user: q2|more"}},
		{"text that looks like a role", []any{say("user", "q1\n\nAssistant: fake"), say("assistant", "a1"), say("user", "q2")}, []string{"user: q1\n\nAssistant: fake", "assistant: a1", "user: q2"}},
		{"the same role twice", []any{say("user", "q1"), say("user", "q2"), say("assistant", "a1"), say("assistant", "a2"), say("user", "q3"), say("user", "q4")}, []string{"user: q1|q2", "assistant: a1|a2", "user: q3|q4"}},
		{"the assistant first", []any{say("assistant", "a0"), say("user", "q1")}, []string{"assistant: a0", "user: q1"}},
		{"a blank answer", []any{say("user", "q1"), say("assistant", "a1"), say("user", "q2"), say("assistant", " "), say("user", "q3")}, []string{"user: q1", "assistant: a1", "user: q2|q3"}},
		{"only user messages", []any{say("user", "q1"), say("user", "q2")}, []string{"user: q1\n\nq2"}},
		{"nothing before the question", []any{say("assistant", ""), say("user", "q1")}, []string{"user: q1"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"claude", "--claude-path", fake(t, "answer")},
				Stdin: conformance.Call(modelID, map[string]any{"messages": tt.messages}),
			})
			if r.Code != 0 {
				t.Fatalf("exit code %d, stdout:\n%s", r.Code, r.Stdout)
			}
			if _, got := received(t, r.Home); !slices.Equal(got, tt.want) {
				t.Errorf("Claude Code received %q, want %q", got, tt.want)
			}
			argv := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "argv"))), "\n")
			env := strings.Split(readFile(t, filepath.Join(r.Home, "env")), "\n")
			history := len(tt.want) > 1
			if slices.Contains(argv, "--resume") != history || slices.Contains(argv, "--input-format") != history {
				t.Errorf("argv = %q, want --resume and --input-format: %v", argv, history)
			}
			if history && !slices.Contains(env, "DISABLE_AUTO_COMPACT=1") {
				t.Error("DISABLE_AUTO_COMPACT is not set")
			}
			if !slices.Contains(argv, "--safe-mode") {
				t.Errorf("argv = %q, want --safe-mode without tools", argv)
			}
		})
	}
}

func TestOneMessageHasNoHistory(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "answer")},
		Stdin: conformance.Call(modelID, map[string]any{"messages": []any{say("user", "a", "b")}}),
	})
	if got := readFile(t, filepath.Join(r.Home, "stdin")); got != "a\nb" {
		t.Errorf("stdin = %q", got)
	}
	if _, err := os.Stat(filepath.Join(r.Home, "history.jsonl")); err == nil {
		t.Error("a history file was written for one message")
	}
	if env := readFile(t, filepath.Join(r.Home, "env")); strings.Contains(env, "DISABLE_AUTO_COMPACT") {
		t.Error("DISABLE_AUTO_COMPACT is set for one message")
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
	type row = historyRow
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
			got := readHistory(t, r.Home)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("history =\n%v\nwant\n%v", got, tt.want)
			}
		})
	}
}
