//go:build acceptance

// Acceptance test for the conversation history with the real Codex CLI. It
// reads the request Codex sends: a model that gets fewer messages than the
// caller sent still answers.
package codex_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

func TestAcceptanceCodexSendsHistoryAsMessages(t *testing.T) {
	long := strings.Repeat("TURN long line of an old answer. ", 10_000)
	for _, tt := range []struct {
		name     string
		messages []string
	}{
		{"alternating", []string{"user: TURN q1", "assistant: TURN a1", "user: TURN q2", "assistant: TURN a2", "user: TURN q3"}},
		{"the same role twice", []string{"user: TURN q1", "assistant: TURN a1", "assistant: TURN a2", "user: TURN q2", "user: TURN q3"}},
		{"the assistant first", []string{"assistant: TURN a0", "user: TURN q1"}},
		{"long", []string{"user: TURN q1", "assistant: " + long, "user: TURN q2"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			codexHome, request := upstream(t)
			var messages []map[string]any
			for _, m := range tt.messages {
				role, text, _ := strings.Cut(m, ": ")
				messages = append(messages, conformance.TextMessage(role, text))
			}
			runRealCodex(t, codexHome, map[string]any{"messages": messages})
			var sent struct {
				Input []struct {
					Role    string
					Content []struct{ Text string }
				}
			}
			if err := json.Unmarshal([]byte(request()), &sent); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, item := range sent.Input {
				for _, part := range item.Content {
					// Codex adds user messages of its own, such as the environment.
					if strings.HasPrefix(part.Text, "TURN") || item.Role == "assistant" {
						got = append(got, item.Role+": "+part.Text)
					}
				}
			}
			if !slices.Equal(got, tt.messages) {
				t.Errorf("Codex sent %d of the caller's messages:\n%.2000q\nwant %d:\n%.2000q", len(got), got, len(tt.messages), tt.messages)
			}
		})
	}
}
