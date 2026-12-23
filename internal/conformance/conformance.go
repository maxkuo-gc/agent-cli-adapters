// Package conformance is the protocol test suite every adapter must pass. Each
// adapter's tests call Run with fake CLIs for every Scenario; the suite runs
// the whole command in-process and checks stdout, the exit code, and what
// the fake CLI received.
//
// A fake CLI is an executable that the adapter runs in place of the real one.
// Every fake must append its own PID to $HOME/pids, write its arguments one
// per line to $HOME/argv and the output of env to $HOME/env. The suite points
// HOME at a fresh temporary directory for each run.
package conformance

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/cli"
)

// Scenario is a behavior a fake CLI acts out.
type Scenario int

// Scenarios every adapter provides a fake for.
const (
	// Answer answers "Hello, world" in exactly two text pieces, "Hello, " and
	// "world", and reports token usage.
	Answer Scenario = iota
	// AnswerAfterSignal sends "Hello, ", waits until $HOME/continue exists,
	// then finishes like Answer.
	AnswerAfterSignal
	// SignedOut fails because the CLI is not signed in.
	SignedOut
	// UsageLimit fails because the usage limit is reached.
	UsageLimit
	// InputTooLong fails because the input does not fit the model.
	InputTooLong
	// UnknownModel fails because the model does not exist.
	UnknownModel
	// OtherError fails in a way that fits no other kind.
	OtherError
	// Hang starts a child process, appends its PID to $HOME/pids, creates
	// $HOME/started and runs until it is stopped.
	Hang
	// Pieces answers with the text pieces in $HOME/pieces, one per line, each
	// a piece of its own. Then it ends like Answer when $HOME/finish exists,
	// fails like OtherError when $HOME/fail exists, and otherwise runs until
	// it is stopped.
	Pieces
)

// Suite describes one adapter for the conformance tests.
type Suite struct {
	// Subcommand selects the adapter, such as "claude".
	Subcommand string
	// ModelID is a model ID the adapter maps without --model.
	ModelID string
	// Fakes maps every Scenario to the absolute path of its fake CLI.
	Fakes map[Scenario]string
	// Usage is the input and output token count the Answer fake reports,
	// after the adapter's own accounting.
	Usage [2]int
	// CutInputTokens is the input token count reported when the adapter cuts
	// the Pieces fake's answer at a stop sequence.
	CutInputTokens int
	// ExtraArgs are added to every run, such as a settings directory flag.
	ExtraArgs []string
	// Received returns the system prompt and the messages the fake CLI got, from
	// what it recorded in home. A message is "<role>: <text>".
	Received func(t *testing.T, home string) (system string, messages []string)
}

// Run runs the conformance tests for s.
func Run(t *testing.T, s Suite) {
	t.Helper()
	for scenario := Answer; scenario <= Pieces; scenario++ {
		if s.Fakes[scenario] == "" {
			t.Fatalf("Suite.Fakes has no fake for scenario %d", scenario)
		}
	}
	t.Run("answer", func(t *testing.T) { testAnswer(t, s) })
	t.Run("history arrives as messages", func(t *testing.T) { testMultiTurn(t, s) })
	t.Run("streams before the CLI finishes", func(t *testing.T) { testStreaming(t, s) })
	t.Run("failures map to error kinds", func(t *testing.T) { testFailures(t, s) })
	t.Run("missing CLI is unavailable", func(t *testing.T) { testUnavailable(t, s) })
	t.Run("rejected requests never start the CLI", func(t *testing.T) { testRejected(t, s) })
	t.Run("SIGTERM stops the CLI and its children", func(t *testing.T) { testSIGTERM(t, s) })
	t.Run("closed stdout stops the CLI", func(t *testing.T) { testClosedStdout(t, s) })
	t.Run("conversation text stays out of stderr", func(t *testing.T) { testNoContentInStderr(t, s) })
	t.Run("stop sequences cut the answer", func(t *testing.T) { testStopSequences(t, s) })
}

// Result is the outcome of one in-process run.
type Result struct {
	Code   int
	Stdout string
	Stderr string
	// Home is the HOME the fake CLI saw.
	Home string
	// TempDir is where the run directory was created.
	TempDir string
}

// Events decodes stdout into one map per line.
func (r Result) Events(t *testing.T) []map[string]json.RawMessage {
	t.Helper()
	var events []map[string]json.RawMessage
	for line := range strings.Lines(r.Stdout) {
		var e map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("stdout line %q is not JSON: %v", line, err)
		}
		events = append(events, e)
	}
	return events
}

// Invocation describes one in-process run.
type Invocation struct {
	Args  []string
	Stdin string
	// Stdout defaults to a buffer captured in Result.Stdout.
	Stdout io.Writer
	// Context defaults to one that is canceled after 10 seconds.
	Context context.Context
	// Environ entries are added to PATH, HOME and TMPDIR.
	Environ []string
	// Home is the HOME the CLI sees; a fresh directory when empty.
	Home string
	// RealEnvironment passes this process's own environment, for acceptance
	// tests against real, signed-in CLIs. Home and Environ are then ignored.
	RealEnvironment bool
}

// Exec runs the command in-process with HOME and the temporary directory
// pointed at fresh directories.
func Exec(t *testing.T, inv Invocation) Result {
	t.Helper()
	home, tmp := inv.Home, t.TempDir()
	if home == "" {
		home = t.TempDir()
	}
	var stdout, stderr bytes.Buffer
	out := inv.Stdout
	if out == nil {
		out = &stdout
	}
	ctx := inv.Context
	if ctx == nil {
		// A run that hangs fails the test with wrong output instead of
		// blocking the whole test binary.
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
	}
	env := append([]string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + tmp}, inv.Environ...)
	if inv.RealEnvironment {
		env = os.Environ()
	}
	code := cli.Main(ctx, cli.Env{
		Version: "test",
		Args:    inv.Args,
		Stdin:   strings.NewReader(inv.Stdin),
		Stdout:  out,
		Stderr:  &stderr,
		Environ: env,
		TempDir: tmp,
	})
	return Result{Code: code, Stdout: stdout.String(), Stderr: stderr.String(), Home: home, TempDir: tmp}
}

// Call builds an adapter call for modelID with the given Converse body. The
// body is arbitrary JSON, so it is built from maps of any.
func Call(modelID string, body map[string]any) string {
	return marshalCall(map[string]any{
		"protocolVersion": 1,
		"operation":       "ConverseStream",
		"requestId":       "test-request",
		"modelId":         modelID,
		"request":         body,
	})
}

// ProfileCall builds an adapter call for an application inference profile:
// modelId is profileARN and profileModelIds lists modelIDs. A nil modelIDs
// leaves profileModelIds out.
func ProfileCall(profileARN string, modelIDs []string, body map[string]any) string {
	call := map[string]any{
		"protocolVersion": 1,
		"operation":       "ConverseStream",
		"requestId":       "test-request",
		"modelId":         profileARN,
		"request":         body,
	}
	if modelIDs != nil {
		call["profileModelIds"] = modelIDs
	}
	return marshalCall(call)
}

func marshalCall(call map[string]any) string {
	data, err := json.Marshal(call)
	if err != nil {
		panic(err)
	}
	return string(data)
}

// UserText is a Converse body with an optional system prompt and one user message.
func UserText(system, text string) map[string]any {
	body := map[string]any{"messages": []any{message("user", text)}}
	if system != "" {
		body["system"] = []any{map[string]any{"text": system}}
	}
	return body
}

func message(role, text string) map[string]any {
	return map[string]any{"role": role, "content": []any{map[string]any{"text": text}}}
}

func (s Suite) args(scenario Scenario, extra ...string) []string {
	args := append([]string{s.Subcommand, "--" + s.Subcommand + "-path", s.Fakes[scenario]}, s.ExtraArgs...)
	return append(args, extra...)
}

func testAnswer(t *testing.T, s Suite) {
	r := Exec(t, Invocation{
		Args:    s.args(Answer),
		Stdin:   Call(s.ModelID, UserText("Be brief.", "Say hello.")),
		Environ: []string{"ANTHROPIC_API_KEY=sk-EXAMPLE", "OPENAI_API_KEY=sk-EXAMPLE"},
	})
	if r.Code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout:\n%s", r.Code, r.Stdout)
	}
	want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Hello, "}}}
{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"world"}}}
{"messageStop":{"stopReason":"end_turn"}}
{"metadata":{"usage":{"inputTokens":` + strconv.Itoa(s.Usage[0]) + `,"outputTokens":` + strconv.Itoa(s.Usage[1]) +
		`,"totalTokens":` + strconv.Itoa(s.Usage[0]+s.Usage[1]) + `}}}
`
	if r.Stdout != want {
		t.Errorf("stdout =\n%s\nwant\n%s", r.Stdout, want)
	}
	if system, messages := s.Received(t, r.Home); system != "Be brief." || !slices.Equal(messages, []string{"user: Say hello."}) {
		t.Errorf("CLI received system %q and messages %q, want %q and one message, %q", system, messages, "Be brief.", "Say hello.")
	}
	argv := readFile(t, filepath.Join(r.Home, "argv"))
	if strings.Contains(argv, "Say hello") || strings.Contains(argv, "Be brief") {
		t.Errorf("CLI arguments contain conversation text:\n%s", argv)
	}
	env := readFile(t, filepath.Join(r.Home, "env"))
	if strings.Contains(env, "ANTHROPIC_API_KEY") || strings.Contains(env, "OPENAI_API_KEY") {
		t.Errorf("CLI environment contains an API key variable:\n%s", env)
	}
	if !strings.Contains(env, "HOME="+r.Home) {
		t.Errorf("CLI environment lacks HOME:\n%s", env)
	}
	if entries, err := os.ReadDir(r.TempDir); err != nil || len(entries) != 0 {
		t.Errorf("run directory left behind in %s: %v %v", r.TempDir, entries, err)
	}
	AssertStopped(t, r.Home)
}

func testMultiTurn(t *testing.T, s Suite) {
	body := map[string]any{"messages": []any{
		message("user", "Remember 42."),
		message("assistant", "Remembered."),
		message("user", "What number?"),
	}}
	r := Exec(t, Invocation{Args: s.args(Answer), Stdin: Call(s.ModelID, body)})
	if r.Code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout:\n%s", r.Code, r.Stdout)
	}
	system, messages := s.Received(t, r.Home)
	if want := []string{"user: Remember 42.", "assistant: Remembered.", "user: What number?"}; !slices.Equal(messages, want) {
		t.Errorf("CLI received messages %q, want %q", messages, want)
	}
	if system != "" && system != "You are a helpful assistant." {
		t.Errorf("system prompt without a system block = %q", system)
	}
}

func testStreaming(t *testing.T, s Suite) {
	pr, pw := io.Pipe()
	done := make(chan Result, 1)
	home := t.TempDir()
	go func() {
		r := Exec(t, Invocation{
			Args:   s.args(AnswerAfterSignal),
			Stdin:  Call(s.ModelID, UserText("", "Say hello.")),
			Stdout: pw,
			Home:   home,
		})
		// Closing the write end of an io.Pipe never fails.
		_ = pw.Close()
		done <- r
	}()
	lines := bufio.NewReader(pr)
	firstLine := make(chan string, 1)
	go func() {
		// An error leaves the line empty, which fails the check below.
		line, _ := lines.ReadString('\n')
		firstLine <- line
	}()
	var first string
	select {
	case first = <-firstLine:
	case <-time.After(5 * time.Second):
		t.Fatal("no event within 5s while the fake CLI was still running: output is buffered")
	}
	if !strings.Contains(first, `"Hello, "`) {
		t.Fatalf("first event = %s, want the first text piece", first)
	}
	select {
	case <-done:
		t.Fatal("the run finished before the fake CLI was allowed to")
	default:
	}
	if err := os.WriteFile(filepath.Join(home, "continue"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rest, err := io.ReadAll(lines)
	if err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.Code != 0 || !strings.Contains(string(rest), "messageStop") {
		t.Errorf("exit code = %d, rest of stdout:\n%s", r.Code, rest)
	}
}

func testFailures(t *testing.T, s Suite) {
	tests := []struct {
		scenario Scenario
		kind     string
		message  string
	}{
		{SignedOut, "accessDenied", "is not signed in"},
		{UsageLimit, "throttling", "usage limit is reached"},
		{InputTooLong, "validation", "Input is too long for requested model."},
		{UnknownModel, "validation", "cannot use model"},
		{OtherError, "modelError", "failed: it reported"},
	}
	for _, tt := range tests {
		t.Run(tt.kind+" "+tt.message, func(t *testing.T) {
			r := Exec(t, Invocation{Args: s.args(tt.scenario), Stdin: Call(s.ModelID, UserText("", "Say hello."))})
			assertSingleError(t, r, tt.kind, tt.message)
			AssertStopped(t, r.Home)
		})
	}
}

func testUnavailable(t *testing.T, s Suite) {
	t.Run("explicit path", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing-cli")
		r := Exec(t, Invocation{
			Args:  append([]string{s.Subcommand, "--" + s.Subcommand + "-path", missing}, s.ExtraArgs...),
			Stdin: Call(s.ModelID, UserText("", "Say hello.")),
		})
		assertSingleError(t, r, "unavailable", "cannot be run")
	})
	t.Run("not on PATH", func(t *testing.T) {
		r := Exec(t, Invocation{
			Args:    append([]string{s.Subcommand}, s.ExtraArgs...),
			Stdin:   Call(s.ModelID, UserText("", "Say hello.")),
			Environ: []string{"PATH=" + t.TempDir()},
		})
		assertSingleError(t, r, "unavailable", "was not found on PATH")
	})
}

func testRejected(t *testing.T, s Suite) {
	output := UserText("", "Say hello.")
	output["outputConfig"] = map[string]any{}
	version2 := strings.Replace(Call(s.ModelID, UserText("", "Say hello.")), `"protocolVersion":1`, `"protocolVersion":2`, 1)
	tests := []struct {
		name, stdin, message string
	}{
		{"outputConfig", Call(s.ModelID, output), "outputConfig is not supported"},
		{"protocolVersion 2", version2, "protocolVersion"},
		{"foreign model ID", Call("amazon.nova-pro-v1:0", UserText("", "Say hello.")), "is not a"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := Exec(t, Invocation{Args: s.args(Answer), Stdin: tt.stdin})
			assertSingleError(t, r, "validation", tt.message)
			if _, err := os.Stat(filepath.Join(r.Home, "argv")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the fake CLI was started")
			}
		})
	}
}

func testSIGTERM(t *testing.T, s Suite) {
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	home := t.TempDir()
	done := make(chan Result, 1)
	go func() {
		done <- Exec(t, Invocation{
			Args:    s.args(Hang),
			Stdin:   Call(s.ModelID, UserText("", "Say hello.")),
			Context: ctx,
			Home:    home,
		})
	}()
	waitFor(t, filepath.Join(home, "started"))
	start := time.Now()
	cancel(&cli.SignalError{Signal: syscall.SIGTERM})
	r := <-done
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("stopping took %v, want under 2s", elapsed)
	}
	if r.Code != 143 {
		t.Errorf("exit code = %d, want 143", r.Code)
	}
	if r.Stdout != "" {
		t.Errorf("stdout after SIGTERM = %q, want nothing", r.Stdout)
	}
	AssertStopped(t, home)
}

func testClosedStdout(t *testing.T, s Suite) {
	r := Exec(t, Invocation{
		Args:   s.args(AnswerAfterSignal),
		Stdin:  Call(s.ModelID, UserText("", "Say hello.")),
		Stdout: failingWriter{},
	})
	if r.Code != 1 {
		t.Errorf("exit code = %d, want 1", r.Code)
	}
	AssertStopped(t, r.Home)
}

func testNoContentInStderr(t *testing.T, s Suite) {
	const canary = "CANARY-5f0d9e"
	for _, debug := range []bool{false, true} {
		args := s.args(Answer)
		if debug {
			args = append(args, "--debug")
		}
		r := Exec(t, Invocation{Args: args, Stdin: Call(s.ModelID, UserText("System "+canary, "User "+canary))})
		if r.Code != 0 {
			t.Fatalf("exit code = %d; stdout:\n%s", r.Code, r.Stdout)
		}
		if strings.Contains(r.Stderr, canary) {
			t.Errorf("stderr with --debug=%v contains conversation text:\n%s", debug, r.Stderr)
		}
		if debug && !strings.Contains(r.Stderr, `"msg":"cli_started"`) {
			t.Errorf("stderr with --debug has no cli_started log:\n%s", r.Stderr)
		}
	}
}

// assertSingleError checks that stdout is exactly one error event.
func assertSingleError(t *testing.T, r Result, kind, message string) {
	t.Helper()
	if r.Code != 1 {
		t.Errorf("exit code = %d, want 1", r.Code)
	}
	events := r.Events(t)
	if len(events) != 1 || events[0]["error"] == nil {
		t.Fatalf("stdout = %q, want one error event", r.Stdout)
	}
	var e struct{ Kind, Message string }
	if err := json.Unmarshal(events[0]["error"], &e); err != nil {
		t.Fatal(err)
	}
	if e.Kind != kind || !strings.Contains(e.Message, message) {
		t.Errorf("error = %+v, want kind %s with %q", e, kind, message)
	}
}

// AssertStopped waits up to two seconds for every PID in home/pids to exit.
func AssertStopped(t *testing.T, home string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "pids"))
	if err != nil {
		return
	}
	deadline := time.Now().Add(2 * time.Second)
	for field := range strings.FieldsSeq(string(data)) {
		pid, err := strconv.Atoi(field)
		if err != nil {
			t.Fatalf("bad PID %q", field)
		}
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				t.Errorf("process %d is still running", pid)
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func waitFor(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s did not appear", path)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("reader went away") }
