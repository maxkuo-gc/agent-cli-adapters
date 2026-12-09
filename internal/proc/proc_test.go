// Tests for proc: the environment allowlist, finding the executable, start
// errors, and keeping the end of stderr. Stopping process groups is covered
// by the conformance suite's SIGTERM and closed-stdout tests.
package proc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestFilterEnv(t *testing.T) {
	got := FilterEnv([]string{
		"PATH=/bin", "HOME=/h", "LC_ALL=C", "ANTHROPIC_API_KEY=x", "OPENAI_API_KEY=y",
		"CLAUDE_CONFIG_DIR=/c", "TZ=UTC", "broken",
	})
	want := []string{"PATH=/bin", "HOME=/h", "LC_ALL=C", "TZ=UTC"}
	if !slices.Equal(got, want) {
		t.Errorf("FilterEnv() = %q, want %q", got, want)
	}
}

func TestLookupTakesTheLastValue(t *testing.T) {
	if v, ok := Lookup([]string{"PATH=/a", "PATHX=/x", "PATH=/b"}, "PATH"); !ok || v != "/b" {
		t.Errorf("Lookup() = %q, %v", v, ok)
	}
	if _, ok := Lookup(nil, "PATH"); ok {
		t.Error("Lookup() found a missing variable")
	}
}

func TestStartErrors(t *testing.T) {
	dir := t.TempDir()
	notExecutable := filepath.Join(dir, "tool")
	if err := os.WriteFile(notExecutable, []byte("#!/bin/sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name     string
		spec     Spec
		notFound bool
	}{
		{"bare name not on PATH", Spec{Path: "tool", Env: []string{"PATH=" + dir}}, true},
		{"no PATH", Spec{Path: "tool"}, true},
		{"not executable", Spec{Path: notExecutable}, false},
		{"missing path", Spec{Path: filepath.Join(dir, "missing")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Start(context.Background(), tt.spec)
			var se *StartError
			if !errors.As(err, &se) || se.NotFound != tt.notFound || se.Error() == "" {
				t.Errorf("Start() error = %v, want a StartError with NotFound %v", err, tt.notFound)
			}
		})
	}
}

func TestStartFindsExecutableOnPath(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "tool")
	body := "#!/bin/sh\nread line\necho \"out:$line\"\necho err-line >&2\nexit 4\n"
	if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	var stderrCopy bytes.Buffer
	p, err := Start(context.Background(), Spec{
		Path:       "tool",
		Dir:        dir,
		Env:        []string{"PATH=" + dir + ":" + os.Getenv("PATH")},
		StderrCopy: &stderrCopy,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if _, err := io.WriteString(p.Stdin(), "hello\n"); err != nil {
		t.Fatal(err)
	}
	out, err := io.ReadAll(p.Stdout())
	if err != nil {
		t.Fatal(err)
	}
	<-p.Exited()
	if string(out) != "out:hello\n" || p.ExitCode() != 4 {
		t.Errorf("stdout %q, exit code %d", out, p.ExitCode())
	}
	if tail := p.StderrTail(); tail != "err-line\n" || stderrCopy.String() != "err-line\n" {
		t.Errorf("stderr tail %q, copy %q", tail, stderrCopy.String())
	}
}

func TestStderrTailKeepsTheEnd(t *testing.T) {
	tl := newTail(io.NopCloser(strings.NewReader(strings.Repeat("a", stderrTailBytes)+"END")), nil)
	got := tl.text(time.Second)
	if len(got) != stderrTailBytes || !strings.HasSuffix(got, "END") {
		t.Errorf("tail has %d bytes ending %q", len(got), got[len(got)-3:])
	}
}

func TestStopIsSafeFromManyGoroutines(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	p, err := Start(ctx, Spec{Path: "/bin/sh", Args: []string{"-c", "sleep 300 & wait"}, Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(p.Stop)
	}
	wg.Go(p.Close)
	wg.Go(cancel)
	wg.Wait()
	select {
	case <-p.Exited():
	default:
		t.Fatal("the CLI was not reaped by Stop")
	}
	if p.ExitCode() != -1 {
		t.Errorf("exit code = %d, want -1 for a CLI ended by a signal", p.ExitCode())
	}
	if _, err := p.Stdout().Read(make([]byte, 1)); err == nil {
		t.Error("stdout is still readable after Close")
	}
}
