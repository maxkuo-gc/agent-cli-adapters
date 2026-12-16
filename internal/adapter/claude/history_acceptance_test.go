//go:build acceptance

// Acceptance tests for the conversation history with the real Claude Code. Its
// history file has no documented format, and a file it cannot use does not fail:
// the model just gets fewer messages.
package claude_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

// upstream stands in for the model API. It returns an executable that runs the
// real claude against it, with a settings directory that has the given files,
// and a function that returns the first request since it was last called. Every
// request fails, so this uses no sign-in and no quota.
func upstream(t *testing.T, settingsFiles map[string]string) (claude string, request func() string) {
	t.Helper()
	bodies := make(chan string, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err == nil && strings.Contains(string(body), `"messages"`) {
			select {
			case bodies <- string(body):
			default:
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)

	dir := t.TempDir()
	settings := filepath.Join(dir, "settings")
	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	claude = filepath.Join(dir, "claude")
	// The adapter passes on no API settings, so this stands between it and
	// Claude Code.
	files := map[string]string{claude: fmt.Sprintf("#!/bin/sh\nexport ANTHROPIC_BASE_URL=%s ANTHROPIC_API_KEY=EXAMPLE CLAUDE_CONFIG_DIR=%s\nexec claude \"$@\"\n", server.URL, settings)}
	for name, content := range settingsFiles {
		files[filepath.Join(settings, name)] = content
	}
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return claude, func() string {
		t.Helper()
		select {
		case body := <-bodies:
			// A failed request can be sent again; the next caller wants its own.
			for len(bodies) > 0 {
				<-bodies
			}
			return body
		case <-time.After(30 * time.Second):
			t.Fatal("Claude Code sent no request")
			return ""
		}
	}
}

func TestAcceptanceClaudeSendsHistoryAsMessages(t *testing.T) {
	claude, request := upstream(t, map[string]string{".claude.json": `{"hasCompletedOnboarding":true}`})
	long := strings.Repeat("TURN long line of an old answer. ", 40_000)
	for _, tt := range []struct {
		name           string
		messages, want []string
	}{
		{"alternating", []string{"user: TURN q1", "assistant: TURN a1", "user: TURN q2", "assistant: TURN a2", "user: TURN q3"},
			[]string{"user: TURN q1", "assistant: TURN a1", "user: TURN q2", "assistant: TURN a2", "user: TURN q3"}},
		{"the same role twice", []string{"user: TURN q1", "assistant: TURN a1", "assistant: TURN a2", "user: TURN q2", "user: TURN q3"},
			[]string{"user: TURN q1", "assistant: TURN a1", "assistant: TURN a2", "user: TURN q2", "user: TURN q3"}},
		{"the assistant first", []string{"assistant: TURN a0", "user: TURN q1"}, []string{"assistant: TURN a0", "user: TURN q1"}},
		// About 1.3 MB. Claude Code must not replace it with a summary.
		{"long", []string{"user: TURN q1", "assistant: " + long, "user: TURN q2"}, []string{"user: TURN q1", "assistant: " + long, "user: TURN q2"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var messages []map[string]any
			for _, m := range tt.messages {
				role, text, _ := strings.Cut(m, ": ")
				messages = append(messages, conformance.TextMessage(role, text))
			}
			runRealClaude(t, map[string]any{"messages": messages}, "--claude-path", claude)
			var sent struct {
				Messages []struct {
					Role    string
					Content json.RawMessage
				}
			}
			if err := json.Unmarshal([]byte(request()), &sent); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, m := range sent.Messages {
				var text string
				var blocks []struct{ Text string }
				if json.Unmarshal(m.Content, &text) == nil {
					blocks = append(blocks, struct{ Text string }{text})
				} else if err := json.Unmarshal(m.Content, &blocks); err != nil {
					t.Fatal(err)
				}
				for _, b := range blocks {
					// Claude Code adds user blocks of its own, such as the date. An
					// assistant block that is not the caller's is always wrong.
					if strings.HasPrefix(b.Text, "TURN") || m.Role == "assistant" {
						got = append(got, m.Role+": "+b.Text)
					}
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("Claude Code sent %d of the caller's messages:\n%.2000q\nwant %d:\n%.2000q", len(got), got, len(tt.want), tt.want)
			}
		})
	}
}
