// Tests for the Claude Code adapter. The conformance suite covers the
// protocol through fake claude scripts in testdata; the tests here cover what
// is specific to Claude Code: model ID mapping, flags, the failure text it
// matches, and how its stream-json lines are read. The fakes' output is
// written by hand in the shape Claude Code 2.1.x prints, not recorded.
package claude_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/claude"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

const modelID = "us.anthropic.claude-sonnet-4-5-20250929-v1:0"

func fake(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "fake-claude-"+name+".sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func received(t *testing.T, home string) (string, string) {
	t.Helper()
	system, err := os.ReadFile(filepath.Join(home, "system-prompt"))
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := os.ReadFile(filepath.Join(home, "stdin"))
	if err != nil {
		t.Fatal(err)
	}
	return string(system), string(stdin)
}

func TestConformance(t *testing.T) {
	conformance.Run(t, conformance.Suite{
		Subcommand: "claude",
		ModelID:    modelID,
		Fakes: map[conformance.Scenario]string{
			conformance.Answer:            fake(t, "answer"),
			conformance.AnswerAfterSignal: fake(t, "answer-after-signal"),
			conformance.SignedOut:         fake(t, "signed-out"),
			conformance.UsageLimit:        fake(t, "usage-limit"),
			conformance.InputTooLong:      fake(t, "input-too-long"),
			conformance.UnknownModel:      fake(t, "unknown-model"),
			conformance.OtherError:        fake(t, "other-error"),
			conformance.Hang:              fake(t, "hang"),
		},
		// 3 input + 4 cache creation + 5 cache read, and 3 output.
		Usage:    [2]int{12, 3},
		Received: received,
	})
}

func TestCLIModel(t *testing.T) {
	tests := []struct {
		modelID string
		want    string
		ok      bool
	}{
		{"us.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-4-5-20250929", true},
		{"anthropic.claude-3-5-haiku-20241022-v1:0", "claude-3-5-haiku-20241022", true},
		{"global.anthropic.claude-opus-4-1-20250805-v1", "claude-opus-4-1-20250805", true},
		{"claude-sonnet-5-5", "claude-sonnet-5-5", true},
		{"arn:aws:bedrock:us-east-1:123456789012:inference-profile/us.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-4-5-20250929", true},
		{"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc123", "", false},
		{"anthropic.titan-text-v1", "", false},
		{"openai.gpt-6-sol", "", false},
		{"anthropic.claude-x --dangerous", "", false},
		{"US.anthropic.claude-sonnet-5-5", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.modelID, func(t *testing.T) {
			got, ok := claude.New().CLIModel(tt.modelID)
			if ok != tt.ok || (ok && got != tt.want) {
				t.Errorf("CLIModel(%q) = %q, %v; want %q, %v", tt.modelID, got, ok, tt.want, tt.ok)
			}
		})
	}
}

func TestArgumentsAndFlags(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "answer"), "--model", "sonnet", "--claude-config-dir", "/settings/EXAMPLE"},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 0 {
		t.Fatalf("exit code = %d; stdout:\n%s", r.Code, r.Stdout)
	}
	argv := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "argv"))), "\n")
	for _, want := range []string{"-p", "--model=sonnet", "--safe-mode", "--strict-mcp-config", "--setting-sources=", "--no-session-persistence"} {
		if !slices.Contains(argv, want) {
			t.Errorf("argv %q lacks %q", argv, want)
		}
	}
	if env := readFile(t, filepath.Join(r.Home, "env")); !strings.Contains(env, "CLAUDE_CONFIG_DIR=/settings/EXAMPLE") {
		t.Errorf("env lacks CLAUDE_CONFIG_DIR:\n%s", env)
	}
}

func TestSignedOutNamesTheSettingsDirectory(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "signed-out"), "--claude-config-dir", "/settings/EXAMPLE"},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	want := `Run \"CLAUDE_CONFIG_DIR=/settings/EXAMPLE claude auth login\" and try again.`
	if !strings.Contains(r.Stdout, want) {
		t.Errorf("stdout = %s, want it to contain %s", r.Stdout, want)
	}
}

func TestRelativeConfigDirIsAUsageError(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-config-dir", "~/.claude"},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 2 || !strings.Contains(r.Stdout, "must be an absolute path") {
		t.Errorf("exit code = %d, stdout = %s", r.Code, r.Stdout)
	}
}

func TestFailureMessages(t *testing.T) {
	tests := []struct {
		fake, kind, message string
	}{
		{"usage-limit", "throttling", "The Claude Code usage limit is reached. It resets at 2026-01-01T00:00:00Z."},
		{"unknown-model", "validation", "Claude Code cannot use model claude-sonnet-4-5-20250929 (from model ID " + modelID + ")."},
		{"signed-out", "accessDenied", `Claude Code is not signed in on this machine. Run "claude auth login" and try again.`},
		{"other-error", "modelError", "Claude Code failed: it reported an error."},
		{"crash", "modelError", "Claude Code failed: it ended without a final result (exit code 3)."},
	}
	for _, tt := range tests {
		t.Run(tt.fake, func(t *testing.T) {
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"claude", "--claude-path", fake(t, tt.fake)},
				Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
			})
			var line struct {
				Error struct{ Kind, Message string }
			}
			if err := json.Unmarshal([]byte(r.Stdout), &line); err != nil {
				t.Fatalf("stdout %q: %v", r.Stdout, err)
			}
			if line.Error.Kind != tt.kind || line.Error.Message != tt.message {
				t.Errorf("error = %+v, want %s %q", line.Error, tt.kind, tt.message)
			}
			if !strings.Contains(r.Stderr, `"msg":"cli_failed"`) {
				t.Errorf("stderr has no cli_failed log:\n%s", r.Stderr)
			}
		})
	}
}

func TestUnparsableLineIsSkipped(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "unparsable")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 0 || !strings.Contains(r.Stdout, `"world"`) {
		t.Errorf("exit code = %d, stdout:\n%s", r.Code, r.Stdout)
	}
	if !strings.Contains(r.Stderr, `"msg":"cli_output_unparsable"`) || !strings.Contains(r.Stderr, `"line_number":1`) {
		t.Errorf("stderr lacks the unparsable-line warning:\n%s", r.Stderr)
	}
}

func TestChildLeftBehindIsStopped(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "leaves-child")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 0 {
		t.Fatalf("exit code = %d, stdout:\n%s", r.Code, r.Stdout)
	}
	conformance.AssertStopped(t, r.Home)
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
