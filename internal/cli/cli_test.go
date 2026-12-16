// Tests for argument parsing and the steps Main owns: --version, --help,
// usage errors, the model flags, the model ID check, the run directory, and Ctrl-C while
// stdin is still open. Running adapters is covered by each adapter's
// conformance tests.
package cli

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

const call = `{"protocolVersion":1,"operation":"Converse","modelId":"anthropic.claude-sonnet-5-5","request":{"messages":[{"role":"user","content":[{"text":"hi"}]}]}}`

func runMain(t *testing.T, ctx context.Context, stdin io.Reader, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := Main(ctx, Env{
		Version: "1.2.3",
		Args:    args,
		Stdin:   stdin,
		Stdout:  &stdout,
		Stderr:  &stderr,
		Environ: []string{"PATH=" + t.TempDir()},
		TempDir: t.TempDir(),
	})
	return code, stdout.String(), stderr.String()
}

func TestArguments(t *testing.T) {
	tests := []struct {
		name   string
		args   []string
		code   int
		stdout string
		stderr string
	}{
		{"version", []string{"--version"}, 0, "agent-cli-adapters 1.2.3\n", ""},
		{"help", []string{"--help"}, 0, "", "Usage:"},
		{"subcommand help", []string{"claude", "-h"}, 0, "", "-claude-path"},
		{"no subcommand", nil, 2, "Invalid arguments: no subcommand. Run agent-cli-adapters --help for usage.", "Usage:"},
		{"unknown subcommand", []string{"gemini"}, 2, `Invalid arguments: unknown subcommand \"gemini\".`, "Usage:"},
		{"unknown flag", []string{"claude", "--bogus"}, 2, "Invalid arguments: flag provided but not defined: -bogus.", ""},
		{"extra argument", []string{"claude", "extra"}, 2, `Invalid arguments: unexpected argument \"extra\".`, ""},
		{"empty model", []string{"claude", "--model", ""}, 2, "Invalid arguments: --model must not be empty", ""},
		{"model looks like a flag", []string{"claude", "--model=--x"}, 2, "Invalid arguments: --model must not be empty, start with -", ""},
		{"help lists the model map", []string{"codex", "-h"}, 0, "", "-model-map"},
		{"empty default model", []string{"claude", "--default-model", ""}, 2, "Invalid arguments: --default-model must not be empty, start with -, or contain spaces.", ""},
		{"default model with a space", []string{"codex", "--default-model=a b"}, 2, "Invalid arguments: --default-model must not be empty", ""},
		{"missing model map", []string{"claude", "--model-map", "/nonexistent/EXAMPLE.json"}, 2, "Invalid arguments: --model-map /nonexistent/EXAMPLE.json: open /nonexistent/EXAMPLE.json: no such file or directory.", ""},
		{"model map not JSON", []string{"claude", "--model-map", writeTemp(t, "{")}, 2, ": the file is not a JSON object of strings.", ""},
		{"model map value like a flag", []string{"claude", "--model-map", writeTemp(t, `{"anthropic.claude-x": "--help"}`)}, 2, `value for \"anthropic.claude-x\" must not be empty, start with -, or contain spaces.`, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			code, stdout, stderr := runMain(t, context.Background(), strings.NewReader(call), tt.args...)
			if code != tt.code || !strings.Contains(stdout, tt.stdout) || !strings.Contains(stderr, tt.stderr) {
				t.Errorf("code %d, stdout %q, stderr %q; want %d, %q, %q", code, stdout, stderr, tt.code, tt.stdout, tt.stderr)
			}
			if tt.code == 2 && !strings.HasPrefix(stdout, `{"error":{"kind":"internal"`) {
				t.Errorf("usage error stdout = %q, want an internal error event", stdout)
			}
		})
	}
}

func TestModelIDOutsideTheFamily(t *testing.T) {
	stdin := strings.Replace(call, "anthropic.claude-sonnet-5-5", "openai.gpt-6-sol", 1)
	code, stdout, _ := runMain(t, context.Background(), strings.NewReader(stdin), "claude")
	want := "Model ID openai.gpt-6-sol is not a Claude model. Use a Claude model ID, map it with --model-map, or start the adapter with --default-model or --model."
	if code != 1 || !strings.Contains(stdout, want) {
		t.Errorf("code %d, stdout %q", code, stdout)
	}
}

func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "map.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRunDirectoryCannotBeCreated(t *testing.T) {
	var stdout bytes.Buffer
	code := Main(context.Background(), Env{
		Args:    []string{"claude"},
		Stdin:   strings.NewReader(call),
		Stdout:  &stdout,
		Stderr:  io.Discard,
		TempDir: filepath.Join(t.TempDir(), "missing"),
	})
	if code != 1 || !strings.Contains(stdout.String(), "agent-cli-adapters could not create a run directory") {
		t.Errorf("code %d, stdout %q", code, stdout.String())
	}
}

func TestSignalWhileReadingStdin(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	stdin, _ := io.Pipe()
	cancel(&SignalError{Signal: syscall.SIGINT})
	code, stdout, _ := runMain(t, ctx, stdin, "claude")
	if code != 130 || stdout != "" {
		t.Errorf("code %d, stdout %q; want 130 and no output", code, stdout)
	}
}

func TestNonProtocolErrorBecomesInternal(t *testing.T) {
	var stdout bytes.Buffer
	out := protocolWriter(&stdout)
	if code := fail(out, io.ErrUnexpectedEOF); code != 1 || !strings.Contains(stdout.String(), `"kind":"internal"`) {
		t.Errorf("code %d, stdout %q", code, stdout.String())
	}
}

func protocolWriter(w io.Writer) *protocol.Writer { return protocol.NewWriter(w) }
