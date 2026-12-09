//go:build acceptance

// Acceptance tests against the real, signed-in Claude Code. They use a little
// of the subscription quota. Run them with `make acceptance` after upgrading
// Claude Code; see docs/runbook/runbook-acceptance.md.
//
// AGENT_CLI_ADAPTERS_CLAUDE_MODEL picks the model ID (default
// anthropic.claude-sonnet-5-5).
package claude_test

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

func acceptanceModelID() string {
	if id := os.Getenv("AGENT_CLI_ADAPTERS_CLAUDE_MODEL"); id != "" {
		return id
	}
	return "anthropic.claude-sonnet-5-5"
}

func runRealClaude(t *testing.T, body map[string]any, extra ...string) conformance.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return conformance.Exec(t, conformance.Invocation{
		Args:            append([]string{"claude"}, extra...),
		Stdin:           conformance.Call(acceptanceModelID(), body),
		Context:         ctx,
		RealEnvironment: true,
	})
}

// answerText joins the text deltas and checks the run ended with messageStop.
func answerText(t *testing.T, r conformance.Result) string {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("exit code %d, stdout:\n%s\nstderr:\n%s", r.Code, r.Stdout, r.Stderr)
	}
	var text strings.Builder
	stopped := false
	for _, e := range r.Events(t) {
		if raw, ok := e["contentBlockDelta"]; ok {
			var d struct{ Delta struct{ Text string } }
			if err := json.Unmarshal(raw, &d); err != nil {
				t.Fatal(err)
			}
			text.WriteString(d.Delta.Text)
		}
		_, isStop := e["messageStop"]
		stopped = stopped || isStop
	}
	if !stopped || text.Len() == 0 {
		t.Fatalf("no answer text or no messageStop:\n%s", r.Stdout)
	}
	return text.String()
}

func TestAcceptanceClaudeAnswers(t *testing.T) {
	r := runRealClaude(t, conformance.UserText("Reply with the single word PINEAPPLE in capitals.", "What is your answer?"))
	if text := answerText(t, r); !strings.Contains(text, "PINEAPPLE") {
		t.Errorf("the system prompt was not followed: %q", text)
	}
	if !strings.Contains(r.Stdout, `"metadata"`) {
		t.Errorf("no metadata event:\n%s", r.Stdout)
	}
}

func TestAcceptanceClaudeRemembersHistory(t *testing.T) {
	body := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": []any{map[string]any{"text": "Remember the number 7316. Reply only with OK."}}},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"text": "OK"}}},
		map[string]any{"role": "user", "content": []any{map[string]any{"text": "Which number did I ask you to remember? Reply with the number only."}}},
	}}
	if text := answerText(t, runRealClaude(t, body)); !strings.Contains(text, "7316") {
		t.Errorf("answer %q does not contain the number", text)
	}
}

func TestAcceptanceClaudeUnknownModel(t *testing.T) {
	r := runRealClaude(t, conformance.UserText("", "Hi."), "--model", "claude-nonexistent-9")
	if !strings.Contains(r.Stdout, `"kind":"validation"`) || !strings.Contains(r.Stdout, "cannot use model claude-nonexistent-9") {
		t.Errorf("stdout = %s", r.Stdout)
	}
}

func TestAcceptanceClaudeSignedOut(t *testing.T) {
	r := runRealClaude(t, conformance.UserText("", "Hi."), "--claude-config-dir", t.TempDir())
	if !strings.Contains(r.Stdout, `"kind":"accessDenied"`) || !strings.Contains(r.Stdout, "claude auth login") {
		t.Errorf("stdout = %s", r.Stdout)
	}
}
