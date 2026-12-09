// Tests that run the built binary rather than Main, for what only a real
// process shows: signal handling in Run and SIGPIPE when Floci stops reading.
package cli

import (
	"bufio"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// buildBinary builds the command once per test binary run.
func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "agent-cli-adapters")
	build := exec.Command("go", "build", "-o", bin, "../../cmd/agent-cli-adapters")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func fakeClaude(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("..", "adapter", "claude", "testdata", "fake-claude-"+name+".sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// startBinary runs the binary with a fresh HOME and TMPDIR.
func startBinary(t *testing.T, bin, fake string) (*exec.Cmd, io.ReadCloser, string, string) {
	t.Helper()
	home, tmp := t.TempDir(), t.TempDir()
	cmd := exec.Command(bin, "claude", "--claude-path", fake)
	cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + home, "TMPDIR=" + tmp}
	cmd.Stdin = strings.NewReader(`{"protocolVersion":1,"operation":"ConverseStream","modelId":"claude-sonnet-5-5","request":{"messages":[{"role":"user","content":[{"text":"hi"}]}]}}`)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// A test that failed early leaves the binary waiting; SIGTERM makes it
		// stop its CLI too. Errors mean it has already exited.
		if cmd.ProcessState == nil {
			_ = cmd.Process.Signal(syscall.SIGTERM)
			_ = cmd.Wait()
		}
	})
	return cmd, stdout, home, tmp
}

func assertCleanedUp(t *testing.T, home, tmp string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(home, "pids"))
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(2 * time.Second)
	for field := range strings.FieldsSeq(string(data)) {
		pid, _ := strconv.Atoi(field)
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				t.Errorf("process %d is still running", pid)
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	if entries, _ := os.ReadDir(tmp); len(entries) != 0 {
		t.Errorf("run directory left behind: %v", entries)
	}
}

func TestBinary(t *testing.T) {
	bin := buildBinary(t)

	t.Run("SIGTERM exits 143 and stops the CLI", func(t *testing.T) {
		cmd, _, home, tmp := startBinary(t, bin, fakeClaude(t, "hang"))
		for {
			if _, err := os.Stat(filepath.Join(home, "started")); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
			t.Fatal(err)
		}
		// Wait reports the exit code; a non-zero exit is the expected outcome.
		_ = cmd.Wait()
		if code := cmd.ProcessState.ExitCode(); code != 143 {
			t.Errorf("exit code = %d, want 143", code)
		}
		assertCleanedUp(t, home, tmp)
	})

	t.Run("closed stdout exits 1 and stops the CLI", func(t *testing.T) {
		cmd, stdout, home, tmp := startBinary(t, bin, fakeClaude(t, "answer-after-signal"))
		if _, err := bufio.NewReader(stdout).ReadString('\n'); err != nil {
			t.Fatal(err)
		}
		// Close the read end, as Floci does when the caller goes away, then
		// let the fake write more.
		if err := stdout.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(home, "continue"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		if code := cmd.ProcessState.ExitCode(); code != 1 {
			t.Errorf("exit code = %d, want 1 (141 means SIGPIPE killed it)", code)
		}
		assertCleanedUp(t, home, tmp)
	})
}
