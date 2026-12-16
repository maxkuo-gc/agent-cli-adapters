// Package claude is the adapter for the Claude Code CLI: it runs `claude -p`
// once per adapter call and turns its stream-json output into events.
package claude

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/modelid"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/proc"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

var info = adapter.Info{Name: "claude", DisplayName: "Claude Code", Family: "Claude"}

// versionSuffix is the Bedrock version suffix of a Claude model ID, such as -v1:0.
var versionSuffix = regexp.MustCompile(`-v\d+(:\d+)*$`)

// status429 matches 429 as a number of its own, not inside a request ID.
var status429 = regexp.MustCompile(`(^|[^0-9])429([^0-9]|$)`)

// systemPromptFile is written in the run directory and passed with
// --system-prompt-file.
const systemPromptFile = "system.txt"

// Adapter runs Claude Code. Create it with New.
type Adapter struct {
	path      string
	configDir string
}

// New returns a Claude Code adapter with no flags set.
func New() *Adapter {
	return &Adapter{}
}

// Info names the adapter.
func (a *Adapter) Info() adapter.Info { return info }

// RegisterFlags adds --claude-path and --claude-config-dir.
func (a *Adapter) RegisterFlags(fs *flag.FlagSet) {
	fs.StringVar(&a.path, "claude-path", "", "path to the claude executable (default: claude on PATH)")
	fs.StringVar(&a.configDir, "claude-config-dir", "", "absolute path of a Claude Code settings directory, set as CLAUDE_CONFIG_DIR")
}

// CheckFlags rejects a relative --claude-config-dir: the CLI runs in a
// temporary directory, where a relative path would point somewhere else.
func (a *Adapter) CheckFlags() error {
	if a.configDir != "" && !filepath.IsAbs(a.configDir) {
		return errors.New("--claude-config-dir must be an absolute path")
	}
	return nil
}

// CLIModel maps anthropic.claude-* model IDs, with or without a cross-region
// prefix and a version suffix, and claude-* names as they are.
func (a *Adapter) CLIModel(modelID string) (string, bool) {
	var name string
	if rest, ok := modelid.TrimVendor(modelID, "anthropic."); ok {
		name = versionSuffix.ReplaceAllString(rest, "")
	} else {
		name = modelid.Base(modelID)
	}
	return name, strings.HasPrefix(name, "claude-") && modelid.Valid(name)
}

// SupportsTools is false: tool requests are rejected.
func (a *Adapter) SupportsTools() bool { return false }

// Run runs `claude -p` for one adapter call.
func (a *Adapter) Run(ctx context.Context, req adapter.Request, out *protocol.Writer) error {
	systemFile := filepath.Join(req.RunDir, systemPromptFile)
	// Written even when empty: without --system-prompt-file, claude uses its
	// own coding-agent system prompt.
	if err := os.WriteFile(systemFile, []byte(req.Prompt.System), 0o600); err != nil {
		return out.Fail(adapter.Internal("write the system prompt file", err))
	}
	env := proc.FilterEnv(req.Environ)
	if a.configDir != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+a.configDir)
	}
	path := a.path
	if path == "" {
		path = info.Name
	}
	p, err := proc.Start(ctx, proc.Spec{
		Path:       path,
		Args:       arguments(req.CLIModel, systemFile),
		Dir:        req.RunDir,
		Env:        env,
		StderrCopy: req.CLIStderr,
	})
	if err != nil {
		return out.Fail(adapter.StartFailed(info, err))
	}
	defer p.Close()
	req.Logger.LogAttrs(ctx, slog.LevelDebug, "cli_started",
		slog.String("cli", info.Name), slog.String("cli_model", req.CLIModel),
		slog.String("operation", req.Call.Operation), slog.String("request_id", req.Call.RequestID))

	go func() {
		// If claude exits before reading all of stdin, its own output says why.
		_, _ = io.WriteString(p.Stdin(), req.Prompt.Transcript)
		_ = p.Stdin().Close()
	}()
	r := &reader{adapter: a, req: req, out: out, started: time.Now()}
	return r.read(ctx, p)
}

// arguments builds claude's argv. The transcript is never an argument: it goes
// on stdin, because arguments are visible in ps, have a length limit, and text
// starting with "-" would be read as a flag.
func arguments(model, systemFile string) []string {
	return []string{
		"-p",
		"--model=" + model,
		"--system-prompt-file", systemFile,
		// With the user's own settings directory these three are what keep
		// their MCP servers and plugins out of the request.
		"--tools", "", "--setting-sources=", "--strict-mcp-config", "--safe-mode",
		"--disable-slash-commands", "--no-chrome", "--permission-mode", "dontAsk",
		"--no-session-persistence",
		"--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--max-turns", "1",
	}
}

// streamLine holds the fields of a stream-json line the adapter reads.
type streamLine struct {
	Type          string         `json:"type"`
	Event         *streamEvent   `json:"event,omitempty"`
	IsError       bool           `json:"is_error"`
	Result        string         `json:"result"`
	Usage         *resultUsage   `json:"usage,omitempty"`
	RateLimitInfo *rateLimitInfo `json:"rate_limit_info,omitempty"`
}

type streamEvent struct {
	Type  string `json:"type"`
	Delta struct {
		Type string `json:"type"`
		Text string `json:"text"`
		// StopReason is set on message_delta; null until the message ends.
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
}

// stopReasons maps the Anthropic Messages stop_reason that Claude Code passes
// through in message_delta to a Converse stopReason. A value not listed here,
// such as pause_turn (server tools, which the adapter turns off), is reported
// as end_turn and logged.
var stopReasons = map[string]protocol.StopReason{
	"end_turn":      protocol.StopEndTurn,
	"max_tokens":    protocol.StopMaxTokens,
	"stop_sequence": protocol.StopSequence,
	"tool_use":      protocol.StopToolUse,
	// Bedrock reports a Claude refusal as content_filtered; Floci maps it
	// back to refusal for the Anthropic Messages API.
	"refusal":                       protocol.StopContentFiltered,
	"model_context_window_exceeded": protocol.StopContextWindowExceeded,
}

type resultUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

type rateLimitInfo struct {
	Status   string `json:"status"`
	ResetsAt int64  `json:"resetsAt"`
}

type reader struct {
	adapter   *Adapter
	req       adapter.Request
	out       *protocol.Writer
	started   time.Time
	rateLimit rateLimitInfo
	wroteText bool
	// stopReason is the last non-null message_delta stop_reason, as Claude Code printed it.
	stopReason string
}

func (r *reader) read(ctx context.Context, p *proc.Process) error {
	lines := bufio.NewReader(p.Stdout())
	for lineNumber := 1; ; lineNumber++ {
		line, readErr := lines.ReadBytes('\n')
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(strings.TrimSpace(string(line))) > 0 {
			done, err := r.handle(ctx, p, line, lineNumber)
			if done || err != nil {
				return err
			}
		}
		if readErr != nil {
			break
		}
	}
	// stdout closed without a result line.
	select {
	case <-p.Exited():
	case <-time.After(proc.GracePeriod):
		p.Stop()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	e := r.classify(p.StderrTail())
	if e == nil {
		e = adapter.NoResult(info, p.ExitCode())
	}
	adapter.LogFailed(ctx, r.req.Logger, info, e, p.ExitCode(), true)
	return r.out.Fail(e)
}

// handle processes one stdout line and reports whether the answer is complete.
func (r *reader) handle(ctx context.Context, p *proc.Process, line []byte, lineNumber int) (bool, error) {
	var l streamLine
	// A field of an unexpected type leaves the others decoded; only a line
	// that is not JSON at all is skipped.
	var typeErr *json.UnmarshalTypeError
	if err := json.Unmarshal(line, &l); err != nil && !errors.As(err, &typeErr) {
		r.req.Logger.LogAttrs(ctx, slog.LevelWarn, "cli_output_unparsable",
			slog.String("cli", info.Name), slog.Int("line_number", lineNumber))
		return false, nil
	}
	switch l.Type {
	case "stream_event":
		if l.Event == nil {
			return false, nil
		}
		if l.Event.Type == "message_delta" && l.Event.Delta.StopReason != "" {
			r.stopReason = l.Event.Delta.StopReason
		}
		if l.Event.Type == "content_block_delta" &&
			l.Event.Delta.Type == "text_delta" && l.Event.Delta.Text != "" {
			r.wroteText = true
			return false, r.out.TextDelta(l.Event.Delta.Text)
		}
	case "rate_limit_event":
		if l.RateLimitInfo != nil {
			r.rateLimit = *l.RateLimitInfo
		}
	case "result":
		if l.IsError {
			e := r.classify(l.Result)
			if e == nil {
				e = adapter.Reported(info, "")
			}
			exitCode, exited := exitCodeIfExited(p)
			adapter.LogFailed(ctx, r.req.Logger, info, e, exitCode, exited)
			return true, r.out.Fail(e)
		}
		// If the partial messages stopped arriving in a later version, the
		// answer would otherwise be silently empty.
		if !r.wroteText && l.Result != "" {
			if err := r.out.TextDelta(l.Result); err != nil {
				return true, err
			}
		}
		return true, r.finish(ctx, l.Usage)
	}
	return false, nil
}

func (r *reader) finish(ctx context.Context, usage *resultUsage) error {
	if err := r.out.MessageStop(r.converseStopReason(ctx)); err != nil {
		return err
	}
	if usage == nil {
		return nil
	}
	input := usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens
	r.req.Logger.LogAttrs(ctx, slog.LevelDebug, "cli_finished",
		slog.String("cli", info.Name), slog.Int64("duration_ms", time.Since(r.started).Milliseconds()),
		slog.Int("input_tokens", input), slog.Int("output_tokens", usage.OutputTokens))
	return r.out.Metadata(input, usage.OutputTokens)
}

// converseStopReason maps the stop_reason Claude Code reported. A stream
// without one, or with only null, is reported as end_turn.
func (r *reader) converseStopReason(ctx context.Context) protocol.StopReason {
	if r.stopReason == "" {
		return protocol.StopEndTurn
	}
	if reason, ok := stopReasons[r.stopReason]; ok {
		return reason
	}
	r.req.Logger.LogAttrs(ctx, slog.LevelWarn, "cli_stop_reason_unmapped",
		slog.String("cli", info.Name), slog.String("stop_reason", r.stopReason))
	return protocol.StopEndTurn
}

// classify maps the text of a failure to an error kind, or nil when nothing
// matches. Order matters: input-too-long is checked before the usage limit,
// so a caller is not told to wait for a reset that will not help.
func (r *reader) classify(text string) *protocol.Error {
	lower := strings.ToLower(text)
	switch {
	case containsAny(lower, "not logged in", "failed to authenticate", "invalid api key") ||
		(strings.Contains(lower, "401") && strings.Contains(lower, "oauth")):
		return adapter.SignedOut(info, "claude auth login", "CLAUDE_CONFIG_DIR", r.adapter.configDir)
	case strings.Contains(lower, "issue with the selected model"):
		return adapter.ModelUnavailable(info, r.req)
	case containsAny(lower, "prompt is too long", "context window", "context length", "too many tokens"):
		return adapter.InputTooLong()
	case containsAny(lower, "usage limit", "rate limit", "rate_limit"), status429.MatchString(lower), r.rateLimit.Status == "rejected":
		return adapter.Throttled(info, r.resetsAt())
	}
	return nil
}

func (r *reader) resetsAt() time.Time {
	if r.rateLimit.ResetsAt <= 0 {
		return time.Time{}
	}
	return time.Unix(r.rateLimit.ResetsAt, 0)
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func exitCodeIfExited(p *proc.Process) (int, bool) {
	select {
	case <-p.Exited():
		return p.ExitCode(), true
	default:
		return 0, false
	}
}
