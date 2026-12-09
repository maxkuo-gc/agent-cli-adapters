// Package proc starts a CLI in its own process group with an allowlisted
// environment, and stops the whole group: SIGTERM first, SIGKILL after a
// grace period.
//
// Stopping only the CLI is not enough: a CLI may start helper processes
// (Node workers, MCP servers) that keep running, and keep spending quota,
// after the CLI itself exits.
package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
)

// GracePeriod is how long Stop waits after SIGTERM before it sends SIGKILL.
// Floci sends SIGKILL two seconds after its own SIGTERM, so this leaves margin.
const GracePeriod = 1500 * time.Millisecond

// stderrTailBytes is how much of the CLI's stderr is kept for classifying
// failures.
const stderrTailBytes = 64 * 1024

// StartError is returned by Start when the executable cannot be started.
type StartError struct {
	// Path is the executable as given, or as found on PATH.
	Path string
	// NotFound is true when a bare name was not found on PATH.
	NotFound bool
	Err      error
}

func (e *StartError) Error() string {
	if e.NotFound {
		return e.Path + ": not found on PATH"
	}
	return e.Path + ": " + e.Err.Error()
}

func (e *StartError) Unwrap() error { return e.Err }

// allowedEnv lists the variables a CLI inherits; Floci uses the same list.
// LC_* variables are allowed too.
var allowedEnv = map[string]bool{
	"PATH": true, "HOME": true, "USER": true, "LOGNAME": true,
	"LANG": true, "TMPDIR": true, "TZ": true,
}

// FilterEnv returns the entries of environ a CLI may inherit. Everything else,
// API keys in particular, is dropped: with ANTHROPIC_API_KEY or OPENAI_API_KEY
// set, the CLIs bill the API key instead of the signed-in subscription.
func FilterEnv(environ []string) []string {
	var out []string
	for _, kv := range environ {
		name, _, ok := strings.Cut(kv, "=")
		if ok && (allowedEnv[name] || strings.HasPrefix(name, "LC_")) {
			out = append(out, kv)
		}
	}
	return out
}

// Lookup returns the value of name in environ.
func Lookup(environ []string, name string) (string, bool) {
	for i := len(environ) - 1; i >= 0; i-- {
		if value, ok := strings.CutPrefix(environ[i], name+"="); ok {
			return value, true
		}
	}
	return "", false
}

// Spec describes how to start a CLI.
type Spec struct {
	// Path is the executable: a path containing "/", or a bare name looked up
	// in the PATH of Env.
	Path string
	Args []string
	Dir  string
	Env  []string
	// StderrCopy, when set, also receives everything the CLI writes to stderr.
	StderrCopy io.Writer
}

// Process is a running CLI.
type Process struct {
	cmd    *exec.Cmd
	pgid   int
	stdin  io.WriteCloser
	stdout *os.File
	stderr *tail

	exited   chan struct{}
	exitCode int

	stopOnce sync.Once
	stopped  chan struct{}

	closeStdoutOnce sync.Once
}

// Start starts the CLI in a new process group. When ctx is canceled the group
// is stopped and Stdout is closed, so readers return. When the CLI exits on its own,
// whatever is left of its group is stopped too. Call Close when done.
//
// Start returns a *StartError when the executable cannot be started.
func Start(ctx context.Context, spec Spec) (*Process, error) {
	path, err := resolve(spec.Path, spec.Env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(path, spec.Args...)
	cmd.Dir = spec.Dir
	cmd.Env = spec.Env
	if cmd.Env == nil {
		// A nil Env would make the child inherit this process's environment.
		cmd.Env = []string{}
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("create stdin pipe: %w", err)
	}
	// Own pipes rather than cmd.StdoutPipe: Wait closes those as soon as the
	// CLI exits, which would drop output still buffered in the pipe.
	stdoutR, stdoutW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("create stdout pipe: %w", err)
	}
	stderrR, stderrW, err := os.Pipe()
	if err != nil {
		_ = stdin.Close()
		closeAll(stdoutR, stdoutW)
		return nil, fmt.Errorf("create stderr pipe: %w", err)
	}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		closeAll(stdoutR, stdoutW, stderrR, stderrW)
		return nil, &StartError{Path: path, Err: err}
	}
	// The child has its own copies; closing ours lets readers see EOF.
	closeAll(stdoutW, stderrW)

	p := &Process{
		cmd:     cmd,
		pgid:    cmd.Process.Pid,
		stdin:   stdin,
		stdout:  stdoutR,
		stderr:  newTail(stderrR, spec.StderrCopy),
		exited:  make(chan struct{}),
		stopped: make(chan struct{}),
	}
	go p.wait()
	go func() {
		select {
		case <-ctx.Done():
			p.Stop()
			// Output is no longer wanted. Closing the read end also unblocks a
			// reader when a process that left the group still holds the pipe.
			p.closeStdout()
		case <-p.stopped:
		}
	}()
	return p, nil
}

func (p *Process) wait() {
	// Wait only reaps the CLI here: stdout and stderr are our own pipes.
	// A non-zero exit is reported through ExitCode, not as an error here.
	_ = p.cmd.Wait()
	// ExitCode is -1 for a nil ProcessState and for a CLI ended by a signal.
	p.exitCode = p.cmd.ProcessState.ExitCode()
	close(p.exited)
	// Helpers the CLI left behind are stopped in the background, so a reader
	// waiting for EOF on stdout is not blocked by one holding the pipe open.
	go p.Stop()
}

// Stdin is the CLI's standard input.
func (p *Process) Stdin() io.WriteCloser { return p.stdin }

// Stdout is the CLI's standard output. It reaches EOF once the CLI and every
// process that inherited it have exited.
func (p *Process) Stdout() io.Reader { return p.stdout }

// Exited is closed once the CLI itself has exited.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// ExitCode is the CLI's exit code, or -1 when it was ended by a signal. It is
// valid once Exited is closed.
func (p *Process) ExitCode() int { return p.exitCode }

// StderrTail returns the end of what the CLI wrote to stderr. Call it after
// the CLI has exited; it waits briefly for the rest of the pipe to be read.
func (p *Process) StderrTail() string { return p.stderr.text(200 * time.Millisecond) }

// Stop ends the CLI's process group: SIGTERM, then SIGKILL to whatever is left
// after GracePeriod. It returns once the CLI has been reaped. It is safe to
// call more than once and from several goroutines.
func (p *Process) Stop() {
	p.stopOnce.Do(func() {
		defer close(p.stopped)
		// ESRCH means the group is already gone; nothing else can fail for our own child.
		_ = syscall.Kill(-p.pgid, syscall.SIGTERM)
		deadline := time.Now().Add(GracePeriod)
		for !p.groupGone() && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if !p.groupGone() {
			_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
		}
		<-p.exited
	})
	<-p.stopped
}

// Close stops the process group and releases the read end of stdout. Call it
// once nothing more will be read; Stop alone leaves stdout readable, so output
// the CLI wrote before it exited is not lost.
func (p *Process) Close() {
	p.Stop()
	p.closeStdout()
}

func (p *Process) closeStdout() {
	p.closeStdoutOnce.Do(func() {
		// The group is gone, so nothing can be blocked writing to this pipe.
		_ = p.stdout.Close()
	})
}

// groupGone reports whether the CLI has been reaped and no process is left in
// its group. Until the CLI is reaped its zombie still counts as a member.
func (p *Process) groupGone() bool {
	select {
	case <-p.exited:
	default:
		return false
	}
	return errors.Is(syscall.Kill(-p.pgid, 0), syscall.ESRCH)
}

// resolve finds path in the PATH of env when it is a bare name, and makes a
// relative path absolute against this process's working directory: the CLI
// runs in another directory, where exec would resolve it differently.
func resolve(path string, env []string) (string, error) {
	if strings.Contains(path, "/") {
		abs, err := filepath.Abs(path)
		if err != nil {
			return "", &StartError{Path: path, Err: err}
		}
		return abs, nil
	}
	dirs, _ := Lookup(env, "PATH")
	for _, dir := range filepath.SplitList(dirs) {
		if dir == "" {
			continue
		}
		candidate := filepath.Join(dir, path)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return candidate, nil
		}
	}
	return "", &StartError{Path: path, NotFound: true, Err: os.ErrNotExist}
}

func closeAll(files ...*os.File) {
	for _, f := range files {
		// Closing a pipe end we no longer need cannot fail in a way we could handle.
		_ = f.Close()
	}
}

// tail keeps the last stderrTailBytes of a stream, optionally copying all of
// it to another writer.
type tail struct {
	mu   sync.Mutex
	buf  []byte
	done chan struct{}
}

func newTail(r io.ReadCloser, copyTo io.Writer) *tail {
	t := &tail{done: make(chan struct{})}
	go func() {
		defer close(t.done)
		defer r.Close()
		chunk := make([]byte, 4096)
		for {
			n, err := r.Read(chunk)
			if n > 0 {
				t.append(chunk[:n])
				if copyTo != nil {
					// A failing debug copy must not stop the CLI's stderr from draining.
					_, _ = copyTo.Write(chunk[:n])
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return t
}

func (t *tail) append(b []byte) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, b...)
	if extra := len(t.buf) - stderrTailBytes; extra > 0 {
		t.buf = append(t.buf[:0], t.buf[extra:]...)
	}
}

func (t *tail) text(wait time.Duration) string {
	select {
	case <-t.done:
	case <-time.After(wait):
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	return string(t.buf)
}
