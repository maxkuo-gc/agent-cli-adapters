// Tests for the Claude Code adapter. The conformance suite covers the
// protocol through fake claude scripts in testdata; the tests here cover what
// is specific to Claude Code: model ID mapping and the built-in model table, flags, the failure text it
// matches, and how its stream-json lines are read. The fakes' output is
// written by hand in the shape Claude Code 2.1.x prints, not recorded.
package claude_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/claude"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/cli"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

const modelID = "us.anthropic.claude-sonnet-5-5"

func fake(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "fake-claude-"+name+".sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func received(t *testing.T, home string) (string, []string) {
	t.Helper()
	var messages []string
	stdin := readFile(t, filepath.Join(home, "stdin"))
	if _, err := os.Stat(filepath.Join(home, "history.jsonl")); err == nil {
		for _, l := range readHistory(t, home) {
			messages = append(messages, l.role+": "+texts(l.content))
		}
		var line struct{ Message struct{ Content []any } }
		if err := json.Unmarshal([]byte(stdin), &line); err != nil {
			t.Fatal(err)
		}
		stdin = texts(line.Message.Content)
	}
	return readFile(t, filepath.Join(home, "system-prompt")), append(messages, "user: "+stdin)
}

// historyRow is one line of the history file.
type historyRow struct {
	role    string
	virtual bool
	content []any
}

func texts(content []any) string {
	var out []string
	for _, block := range content {
		if text, ok := block.(map[string]any)["text"].(string); ok {
			out = append(out, text)
		}
	}
	return strings.Join(out, "|")
}

// readHistory reads the file the fake got with --resume and checks that every
// line follows the one before it.
func readHistory(t *testing.T, home string) []historyRow {
	t.Helper()
	var rows []historyRow
	parent := ""
	for line := range strings.Lines(readFile(t, filepath.Join(home, "history.jsonl"))) {
		var l struct {
			ParentUUID *string
			Type, UUID string
			IsVirtual  bool
			Message    struct {
				Role    string
				Content []any
			}
		}
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatal(err)
		}
		if (parent == "") != (l.ParentUUID == nil) || (l.ParentUUID != nil && *l.ParentUUID != parent) || len(l.UUID) != 36 || l.Type != l.Message.Role {
			t.Errorf("line does not follow %q: %s", parent, line)
		}
		parent = l.UUID
		rows = append(rows, historyRow{l.Message.Role, l.IsVirtual, l.Message.Content})
	}
	return rows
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
			conformance.Pieces:            fake(t, "pieces"),
		},
		CutInputTokens: 12,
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

func TestRetiredModel(t *testing.T) {
	for name, want := range map[string]bool{
		"claude-sonnet-4-5-20250929": true, "claude-sonnet-4-5": true, "claude-3-5-haiku-20241022": true,
		"claude-opus-4-1-20250805": true, "claude-3-haiku-20240307": true,
		"claude-opus-4-1": true, "claude-opus-4-0": true, "claude-sonnet-4-0": true, "claude-instant": true,
		"claude-opus-5-5": false, "claude-sonnet-5-5": false, "claude-haiku-4-5-20251001": false,
		"claude-opus-4-5-20251101": false, "claude-opus-9-9": false, "": false,
	} {
		if got := claude.New().RetiredModel(name); got != want {
			t.Errorf("RetiredModel(%q) = %v, want %v", name, got, want)
		}
	}
}

// modelRun runs the answer fake for modelID with extra flags and returns the
// --model argument the fake received, or "" when it was not started.
func modelRun(t *testing.T, modelID string, extra ...string) (string, conformance.Result) {
	t.Helper()
	return modelRunStdin(t, conformance.Call(modelID, conformance.UserText("", "Hi.")), extra...)
}

// modelRunStdin is modelRun for a whole adapter call.
func modelRunStdin(t *testing.T, stdin string, extra ...string) (string, conformance.Result) {
	t.Helper()
	r := conformance.Exec(t, conformance.Invocation{
		Args:  append([]string{"claude", "--claude-path", fake(t, "answer")}, extra...),
		Stdin: stdin,
	})
	data, err := os.ReadFile(filepath.Join(r.Home, "argv"))
	if err != nil {
		return "", r
	}
	for _, arg := range strings.Split(string(data), "\n") {
		if model, ok := strings.CutPrefix(arg, "--model="); ok {
			return model, r
		}
	}
	t.Fatalf("argv has no --model: %q", data)
	return "", r
}

func TestModelChoice(t *testing.T) {
	mapFile := filepath.Join(t.TempDir(), "map.json")
	rules := `{"anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5", "anthropic.claude-3*": "haiku"}`
	if err := os.WriteFile(mapFile, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	retired := "us.anthropic.claude-sonnet-4-5-20250929-v1:0"
	tests := []struct {
		name, modelID string
		args          []string
		want          string
		substituted   bool
	}{
		{"built-in", "global.anthropic.claude-opus-5-5", nil, "claude-opus-5-5", false},
		{"built-in with a version suffix", "us.anthropic.claude-sonnet-5-5-v1:0", nil, "claude-sonnet-5-5", false},
		{"a model newer than the adapter goes through", "us.anthropic.claude-opus-9-9-v1:0", nil, "claude-opus-9-9", false},
		{"a newer model is not replaced by the default", "anthropic.claude-opus-9-9", []string{"--default-model", "sonnet"}, "claude-opus-9-9", false},
		{"map rule", retired, []string{"--model-map", mapFile}, "claude-sonnet-5-5", true},
		{"map prefix rule", "anthropic.claude-3-5-haiku-20241022-v1:0", []string{"--model-map", mapFile}, "haiku", true},
		{"default model", retired, []string{"--default-model", "sonnet"}, "sonnet", true},
		{"default model not used for a built-in ID", "us.anthropic.claude-opus-5-5", []string{"--default-model", "sonnet"}, "claude-opus-5-5", false},
		{"--model over the map, not logged", retired, []string{"--model-map", mapFile, "--model", "opus"}, "opus", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, r := modelRun(t, tt.modelID, tt.args...)
			if r.Code != 0 || got != tt.want {
				t.Fatalf("exit code %d, --model=%q; want 0, %q; stdout:\n%s", r.Code, got, tt.want, r.Stdout)
			}
			logged := strings.Contains(r.Stderr, `"msg":"model_substituted"`)
			if logged != tt.substituted {
				t.Errorf("model_substituted logged = %v, want %v; stderr:\n%s", logged, tt.substituted, r.Stderr)
			}
			if tt.substituted && !strings.Contains(r.Stderr, `"model_id":"`+tt.modelID+`","cli_model":"`+tt.want+`"`) {
				t.Errorf("stderr lacks model_id and cli_model:\n%s", r.Stderr)
			}
		})
	}
}

func TestRetiredModelIDFails(t *testing.T) {
	modelID := "us.anthropic.claude-sonnet-4-5-20250929-v1:0"
	got, r := modelRun(t, modelID)
	want := `{"error":{"kind":"validation","message":"Model ID ` + modelID + ` does not name a current Claude model. Map it with --model-map, or start the adapter with --default-model or --model."}}`
	if r.Code != 1 || strings.TrimSpace(r.Stdout) != want {
		t.Errorf("exit code %d, stdout %s; want 1, %s", r.Code, r.Stdout, want)
	}
	if got != "" {
		t.Errorf("claude was started with --model=%s", got)
	}
}

const profileARN = "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE"

func TestModelChoiceForProfile(t *testing.T) {
	mapFile := filepath.Join(t.TempDir(), "map.json")
	rules := `{"anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5"}`
	if err := os.WriteFile(mapFile, []byte(rules), 0o600); err != nil {
		t.Fatal(err)
	}
	arnMapFile := filepath.Join(t.TempDir(), "arn-map.json")
	arnRules := `{"` + profileARN + `": "opus", "anthropic.claude-haiku-5-5": "sonnet"}`
	if err := os.WriteFile(arnMapFile, []byte(arnRules), 0o600); err != nil {
		t.Fatal(err)
	}
	retired := "anthropic.claude-sonnet-4-5-20250929-v1:0"
	tests := []struct {
		name         string
		profileIDs   []string
		args         []string
		want         string
		substituted  bool
		profileModel string
	}{
		{"built-in for the first entry", []string{"us.anthropic.claude-opus-5-5", "eu.anthropic.claude-haiku-5-5"}, nil, "claude-opus-5-5", false, ""},
		{"map rule for the first entry", []string{retired}, []string{"--model-map", mapFile}, "claude-sonnet-5-5", true, retired},
		{"rule on the profile ARN wins", []string{"anthropic.claude-haiku-5-5"}, []string{"--model-map", arnMapFile}, "opus", true, "anthropic.claude-haiku-5-5"},
		{"default model for the first entry", []string{retired}, []string{"--default-model", "sonnet"}, "sonnet", true, retired},
		{"--model over the profile, not logged", []string{"anthropic.claude-haiku-5-5"}, []string{"--model-map", arnMapFile, "--model", "haiku"}, "haiku", false, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, r := modelRunStdin(t, conformance.ProfileCall(profileARN, tt.profileIDs, conformance.UserText("", "Hi.")), tt.args...)
			if r.Code != 0 || got != tt.want {
				t.Fatalf("exit code %d, --model=%q; want 0, %q; stdout:\n%s", r.Code, got, tt.want, r.Stdout)
			}
			logged := strings.Contains(r.Stderr, `"msg":"model_substituted"`)
			if logged != tt.substituted {
				t.Errorf("model_substituted logged = %v, want %v; stderr:\n%s", logged, tt.substituted, r.Stderr)
			}
			wantAttrs := `"model_id":"` + profileARN + `","profile_model_id":"` + tt.profileModel + `","cli_model":"` + tt.want + `"`
			if tt.substituted && !strings.Contains(r.Stderr, wantAttrs) {
				t.Errorf("stderr lacks %s:\n%s", wantAttrs, r.Stderr)
			}
		})
	}
}

func TestProfileWithoutModelIDs(t *testing.T) {
	got, r := modelRunStdin(t, conformance.ProfileCall(profileARN, nil, conformance.UserText("", "Hi.")), "--default-model", "sonnet")
	if r.Code != 0 || got != "sonnet" {
		t.Fatalf("exit code %d, --model=%q; want 0, sonnet; stdout:\n%s", r.Code, got, r.Stdout)
	}
	if !strings.Contains(r.Stderr, `"model_id":"`+profileARN+`","cli_model":"sonnet"`) || strings.Contains(r.Stderr, "profile_model_id") {
		t.Errorf("stderr:\n%s", r.Stderr)
	}
	_, r = modelRun(t, profileARN)
	want := "Model ID " + profileARN + " is not a Claude model."
	if r.Code != 1 || !strings.Contains(r.Stdout, want) {
		t.Errorf("exit code %d, stdout %s; want 1 and %q", r.Code, r.Stdout, want)
	}
}

func TestRetiredFirstProfileModelFails(t *testing.T) {
	retired := "us.anthropic.claude-sonnet-4-5-20250929-v1:0"
	got, r := modelRunStdin(t, conformance.ProfileCall(profileARN, []string{retired, "anthropic.claude-opus-5-5"}, conformance.UserText("", "Hi.")))
	want := `{"error":{"kind":"validation","message":"Model ID ` + retired + `, the first model of application inference profile ` + profileARN +
		`, does not name a current Claude model. Map it with --model-map, or start the adapter with --default-model or --model."}}`
	if r.Code != 1 || strings.TrimSpace(r.Stdout) != want {
		t.Errorf("exit code %d, stdout %s; want 1, %s", r.Code, r.Stdout, want)
	}
	if got != "" {
		t.Errorf("claude was started with --model=%s", got)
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
		{"unknown-model", "validation", "Claude Code cannot use model claude-sonnet-5-5 (from model ID " + modelID + ")."},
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

func TestFailureTextClassification(t *testing.T) {
	tests := []struct {
		text, kind string
	}{
		{"Not logged in · Please run /login", "accessDenied"},
		{"Failed to authenticate. API Error: 401", "accessDenied"},
		{"API Error: 401 OAuth token has expired", "accessDenied"},
		{"There's an issue with the selected model (claude-x).", "validation"},
		{"Prompt is too long", "validation"},
		{"Input exceeds the context window; rate limit applies", "validation"},
		{"Claude AI usage limit reached", "throttling"},
		{"API Error: 429 Too Many Requests", "throttling"},
		{"API Error: 500 request req_4290abc failed", "modelError"},
		{"API Error: 401 Unauthorized", "modelError"},
	}
	for _, tt := range tests {
		t.Run(tt.text, func(t *testing.T) {
			home := t.TempDir()
			if err := os.WriteFile(filepath.Join(home, "failure-text"), []byte(tt.text), 0o600); err != nil {
				t.Fatal(err)
			}
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"claude", "--claude-path", fake(t, "failure-text")},
				Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
				Home:  home,
			})
			if !strings.Contains(r.Stdout, `"kind":"`+tt.kind+`"`) {
				t.Errorf("stdout = %s, want kind %s", r.Stdout, tt.kind)
			}
		})
	}
}

func TestStopsACLIThatIgnoresSIGTERM(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	home := t.TempDir()
	done := make(chan conformance.Result, 1)
	go func() {
		done <- conformance.Exec(t, conformance.Invocation{
			Args:    []string{"claude", "--claude-path", fake(t, "ignores-term")},
			Stdin:   conformance.Call(modelID, conformance.UserText("", "Hi.")),
			Context: ctx,
			Home:    home,
		})
	}()
	for {
		if _, err := os.Stat(filepath.Join(home, "started")); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	start := time.Now()
	cancel(&cli.SignalError{Signal: syscall.SIGTERM})
	r := <-done
	if elapsed := time.Since(start); elapsed > 2*time.Second || elapsed < time.Second {
		t.Errorf("stopping took %v, want SIGKILL after the 1.5s grace period and under 2s", elapsed)
	}
	if r.Code != 143 {
		t.Errorf("exit code = %d, want 143", r.Code)
	}
	conformance.AssertStopped(t, home)
}

func TestCrashWithChildHoldingStdout(t *testing.T) {
	start := time.Now()
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "crash-leaves-child")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if !strings.Contains(r.Stdout, "it ended without a final result (exit code 3)") {
		t.Errorf("stdout = %s", r.Stdout)
	}
	if elapsed := time.Since(start); elapsed > 3*time.Second {
		t.Errorf("took %v: the child holding stdout was not stopped promptly", elapsed)
	}
	conformance.AssertStopped(t, r.Home)
}

func TestOutputWrittenBeforeExitIsKept(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "many-deltas")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if got := strings.Count(r.Stdout, `{"text":"x"}`); r.Code != 0 || got != 2000 {
		t.Errorf("exit code %d, %d deltas, want 0 and 2000", r.Code, got)
	}
}

func TestRelativeClaudePath(t *testing.T) {
	t.Chdir("testdata")
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", "./fake-claude-answer.sh"},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 0 {
		t.Errorf("exit code %d, stdout %s", r.Code, r.Stdout)
	}
}

func TestStopReasons(t *testing.T) {
	tests := []struct {
		name, cliValue, want string
		unmapped             bool
	}{
		{"end turn", `"end_turn"`, "end_turn", false},
		{"max tokens", `"max_tokens"`, "max_tokens", false},
		{"stop sequence", `"stop_sequence"`, "stop_sequence", false},
		{"tool use", `"tool_use"`, "tool_use", false},
		{"refusal", `"refusal"`, "content_filtered", false},
		{"context window", `"model_context_window_exceeded"`, "model_context_window_exceeded", false},
		{"null", `null`, "end_turn", false},
		{"unmapped", `"pause_turn"`, "end_turn", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.WriteFile(filepath.Join(home, "stop-reason"), []byte(tt.cliValue), 0o600); err != nil {
				t.Fatal(err)
			}
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"claude", "--claude-path", fake(t, "stop-reason")},
				Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
				Home:  home,
			})
			want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Hello, "}}}
{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"world"}}}
{"messageStop":{"stopReason":"` + tt.want + `"}}
{"metadata":{"usage":{"inputTokens":12,"outputTokens":3,"totalTokens":15}}}
`
			if r.Code != 0 || r.Stdout != want {
				t.Errorf("exit code = %d, stdout =\n%s\nwant\n%s", r.Code, r.Stdout, want)
			}
			logged := strings.Contains(r.Stderr, `"msg":"cli_stop_reason_unmapped"`)
			if logged != tt.unmapped {
				t.Errorf("cli_stop_reason_unmapped logged = %v, want %v; stderr:\n%s", logged, tt.unmapped, r.Stderr)
			}
			if tt.unmapped && !strings.Contains(r.Stderr, `"stop_reason":"pause_turn"`) {
				t.Errorf("the warning does not name the stop reason; stderr:\n%s", r.Stderr)
			}
		})
	}
}

func TestNoStopReasonMeansEndTurn(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "many-deltas")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	if r.Code != 0 || !strings.Contains(r.Stdout, "\n"+`{"messageStop":{"stopReason":"end_turn"}}`+"\n") {
		t.Errorf("exit code = %d, stdout tail:\n%s", r.Code, r.Stdout[max(0, len(r.Stdout)-300):])
	}
	if strings.Contains(r.Stderr, "cli_stop_reason_unmapped") {
		t.Errorf("a missing stop reason was logged as unmapped:\n%s", r.Stderr)
	}
}

func TestOutputLimitIsPassedToClaudeCode(t *testing.T) {
	tests := []struct {
		name            string
		inferenceConfig map[string]any
		want            string
	}{
		// maxTokens plus room for thinking, which the adapter does not count.
		{"default", nil, "CLAUDE_CODE_MAX_OUTPUT_TOKENS=36096"},
		{"maxTokens", map[string]any{"maxTokens": 20}, "CLAUDE_CODE_MAX_OUTPUT_TOKENS=32020"},
		{"capped", map[string]any{"maxTokens": 120000}, "CLAUDE_CODE_MAX_OUTPUT_TOKENS=128000"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := conformance.UserText("", "Hi.")
			if tt.inferenceConfig != nil {
				body["inferenceConfig"] = tt.inferenceConfig
			}
			r := conformance.Exec(t, conformance.Invocation{
				Args:  []string{"claude", "--claude-path", fake(t, "answer")},
				Stdin: conformance.Call(modelID, body),
			})
			if r.Code != 0 || !slices.Contains(strings.Split(readFile(t, filepath.Join(r.Home, "env")), "\n"), tt.want) {
				t.Errorf("exit code %d; the fake's environment does not have %s", r.Code, tt.want)
			}
		})
	}
}

func TestMaxTokensEndsTheAnswer(t *testing.T) {
	home := t.TempDir()
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "max-tokens")},
		Stdin: conformance.Call(modelID, map[string]any{"messages": conformance.UserText("", "Hi.")["messages"], "inferenceConfig": map[string]any{"maxTokens": 20}}),
		Home:  home,
	})
	// Claude Code's own retry after the limit (" again") is not printed.
	want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Hello"}}}
{"messageStop":{"stopReason":"max_tokens"}}
{"metadata":{"usage":{"inputTokens":583,"outputTokens":20,"totalTokens":603}}}
`
	if r.Code != 0 || r.Stdout != want {
		t.Errorf("exit code = %d, stdout =\n%s\nwant\n%s", r.Code, r.Stdout, want)
	}
	conformance.AssertStopped(t, home)
}

func TestMaxTokensInsideAToolCallFails(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "scenario"), []byte("tool"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "max-tokens")},
		Stdin: conformance.Call(modelID, conformance.ToolBody("get_weather", "", conformance.TextMessage("user", "Weather in Taipei?"))),
		Home:  home,
	})
	events := r.Events(t)
	want := `{"error":{"kind":"modelError","message":"Claude Code failed: it reached maxTokens in the middle of a tool call."}}`
	if r.Code != 1 || len(events) == 0 || r.Tail(1) != want+"\n" {
		t.Errorf("exit code = %d, stdout =\n%s", r.Code, r.Stdout)
	}
	conformance.AssertStopped(t, home)
}

func TestHeldTextComesBeforeAToolCall(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "scenario"), []byte("text-first"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := conformance.ToolBody("get_weather", "", conformance.TextMessage("user", "Weather in Taipei?"))
	body["inferenceConfig"] = map[string]any{"stopSequences": []any{"zzz!"}}
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "tool-use")},
		Stdin: conformance.Call(modelID, body),
		Home:  home,
	})
	if r.Code != 0 || !strings.HasPrefix(r.Stdout, `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Let me che"}}}
{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"ck."}}}
{"contentBlockStop":{"contentBlockIndex":0}}
{"contentBlockStart":`) {
		t.Errorf("exit code = %d, stdout =\n%s", r.Code, r.Stdout)
	}
}

func TestToolInputCountsAgainstMaxTokens(t *testing.T) {
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, "scenario"), []byte("text-first"), 0o600); err != nil {
		t.Fatal(err)
	}
	body := conformance.ToolBody("get_weather", "", conformance.TextMessage("user", "Weather in Taipei?"))
	// 20 characters: the 13 of text fit, the input after them does not.
	body["inferenceConfig"] = map[string]any{"maxTokens": 5}
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"claude", "--claude-path", fake(t, "tool-use")},
		Stdin: conformance.Call(modelID, body),
		Home:  home,
	})
	want := `{"error":{"kind":"modelError","message":"Claude Code failed: it reached maxTokens in the middle of a tool call."}}` + "\n"
	if r.Code != 1 || !strings.HasPrefix(r.Stdout, `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Let me check."}}}`) || r.Tail(1) != want {
		t.Errorf("exit code = %d, stdout =\n%s", r.Code, r.Stdout)
	}
	conformance.AssertStopped(t, home)
}
