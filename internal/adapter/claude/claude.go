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
	"strconv"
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

// thinkingAllowance is added to maxTokens in CLAUDE_CODE_MAX_OUTPUT_TOKENS:
// Claude Code thinks before answering and cannot be told not to, and the
// thinking counts against its limit. maxTokens counts only what the caller
// receives, as on Bedrock without thinking, and the adapter enforces it. The
// value is measured, not derived: docs/spec/protocol.md.
const thinkingAllowance = 32000

// outputLimitCap is the largest CLAUDE_CODE_MAX_OUTPUT_TOKENS passed: Bedrock's
// output limit for Claude Sonnet 5.5 and Haiku 5.5.
const outputLimitCap = 128000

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

// SupportsTools is true.
func (a *Adapter) SupportsTools() bool { return true }

// Run runs `claude -p` for one adapter call.
func (a *Adapter) Run(ctx context.Context, req adapter.Request, out *protocol.Writer) error {
	systemFile := filepath.Join(req.RunDir, systemPromptFile)
	// Written even when empty: without --system-prompt-file, claude uses its
	// own coding-agent system prompt.
	if err := os.WriteFile(systemFile, []byte(adapter.SystemPrompt(req.Prompt, cliToolName)), 0o600); err != nil {
		return out.Fail(adapter.Internal("write the system prompt file", err))
	}
	inv := invocation{model: req.CLIModel, systemFile: systemFile}
	stdin := req.Prompt.LastText()
	env := proc.FilterEnv(req.Environ)
	var err error
	if len(req.Prompt.Tools) > 0 {
		if inv.mcpConfig, err = writeToolFiles(req.RunDir, req.Prompt.Tools); err != nil {
			return out.Fail(adapter.Internal("write the tool files for Claude Code", err))
		}
	}
	if len(req.Prompt.Messages) > 1 {
		if inv.history, stdin, err = writeHistory(req); err != nil {
			return out.Fail(adapter.Internal("write the history file for Claude Code", err))
		}
		// Without this, Claude Code can replace a long history with a summary.
		env = append(env, "DISABLE_AUTO_COMPACT=1")
	}
	if a.configDir != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+a.configDir)
	}
	// Without it, Claude Code's own limit applies.
	env = append(env, "CLAUDE_CODE_MAX_OUTPUT_TOKENS="+strconv.Itoa(min(req.Prompt.MaxTokens+thinkingAllowance, outputLimitCap)))
	path := a.path
	if path == "" {
		path = info.Name
	}
	p, err := proc.Start(ctx, proc.Spec{
		Path:       path,
		Args:       inv.arguments(),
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
		_, _ = io.WriteString(p.Stdin(), stdin)
		_ = p.Stdin().Close()
	}()
	// maxTokens counts only what the caller receives; see thinkingAllowance.
	r := &reader{adapter: a, req: req, out: out, started: time.Now(), limits: adapter.NewLimits(req.Prompt.StopSequences, req.Prompt.MaxTokens)}
	return r.read(ctx, p)
}

// invocation is what differs between one claude command line and another.
type invocation struct {
	model, systemFile string
	// mcpConfig is the --mcp-config file; empty without the caller's tools.
	mcpConfig string
	// history is the --resume file; empty when the conversation has no history.
	history string
}

// arguments builds claude's argv. The conversation is never an argument: it
// goes on stdin or in a file, because arguments are visible in ps, have a
// length limit, and text starting with "-" would be read as a flag.
func (inv invocation) arguments() []string {
	// --safe-mode also turns off the server in --mcp-config.
	tools := []string{"--safe-mode"}
	if inv.mcpConfig != "" {
		tools = []string{"--mcp-config", inv.mcpConfig}
	}
	args := []string{
		"-p",
		"--model=" + inv.model,
		"--system-prompt-file", inv.systemFile,
		// With the user's own settings directory these are what keep their MCP
		// servers, plugins and CLAUDE.md out of the request.
		"--tools", "", "--setting-sources=", "--strict-mcp-config",
	}
	args = append(args, tools...)
	args = append(args,
		"--disable-slash-commands", "--no-chrome", "--permission-mode", "dontAsk",
		"--no-session-persistence",
		"--output-format", "stream-json", "--verbose", "--include-partial-messages",
		"--max-turns", "1",
	)
	if inv.history != "" {
		args = append(args, "--input-format", "stream-json", "--resume", inv.history)
	}
	return args
}

// streamLine holds the fields of a stream-json line the adapter reads.
type streamLine struct {
	Type    string `json:"type"`
	Subtype string `json:"subtype"`
	// MCPServers is set on the init line.
	MCPServers []struct {
		Name   string `json:"name"`
		Status string `json:"status"`
	} `json:"mcp_servers"`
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
		// PartialJSON is a piece of a tool call's input.
		PartialJSON string `json:"partial_json"`
		// StopReason is set on message_delta; null until the message ends.
		StopReason string `json:"stop_reason"`
	} `json:"delta"`
	// Usage is set on message_delta, Message.Usage on message_start.
	Usage   *resultUsage `json:"usage"`
	Message struct {
		Usage *resultUsage `json:"usage"`
	} `json:"message"`
	// ContentBlock is set on content_block_start.
	ContentBlock struct {
		Type string `json:"type"`
		ID   string `json:"id"`
		Name string `json:"name"`
	} `json:"content_block"`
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

	// toolCalls counts the tool calls written.
	toolCalls int
	// toolOpen is true between the start and the stop of a tool call, and
	// wroteInput once a piece of its input was written.
	toolOpen, wroteInput bool
	// toolTurnEnded is true once messageStop was written for tool_use. Only
	// the usage in the result line is still wanted.
	toolTurnEnded bool

	limits *adapter.Limits
	// lastUsage is the usage of the last message_start or message_delta, for
	// an answer the adapter cuts before Claude Code reports the total.
	lastUsage *resultUsage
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
	if r.toolTurnEnded {
		return nil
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
	case "system":
		if l.Subtype == "init" && len(r.req.Prompt.Tools) > 0 && !toolServerConnected(l) {
			return true, r.fail(ctx, p, serverNotConnected())
		}
	case "stream_event":
		if l.Event == nil || r.toolTurnEnded {
			return false, nil
		}
		return r.handleEvent(ctx, p, *l.Event)
	case "rate_limit_event":
		if l.RateLimitInfo != nil {
			r.rateLimit = *l.RateLimitInfo
		}
	case "result":
		if r.toolTurnEnded {
			// is_error is true here: --max-turns 1 ends the run after a tool call.
			return true, r.metadata(ctx, l.Usage)
		}
		if l.IsError {
			e := r.classify(l.Result)
			if e == nil {
				e = adapter.Reported(info, "")
			}
			return true, r.fail(ctx, p, e)
		}
		if r.req.Prompt.Choice.Required && r.toolCalls == 0 {
			return true, r.fail(ctx, p, adapter.NoToolCall(info))
		}
		// If the partial messages stopped arriving in a later version, the
		// answer would otherwise be silently empty.
		if !r.wroteText && l.Result != "" {
			if err := r.out.TextDelta(l.Result); err != nil {
				return true, err
			}
		}
		if done, err := r.flush(ctx); done || err != nil {
			return true, err
		}
		return true, r.finish(ctx, l.Usage)
	}
	return false, nil
}

// handleEvent processes one Anthropic Messages stream event.
func (r *reader) handleEvent(ctx context.Context, p *proc.Process, e streamEvent) (bool, error) {
	switch {
	case e.Type == "message_start":
		if e.Message.Usage != nil {
			r.lastUsage = e.Message.Usage
		}
	case e.Type == "content_block_start" && e.ContentBlock.Type == "tool_use":
		if done, err := r.flush(ctx); done || err != nil {
			return true, err
		}
		name, ok := strings.CutPrefix(e.ContentBlock.Name, toolPrefix)
		if !ok {
			return true, r.fail(ctx, p, adapter.UnknownTool(info))
		}
		if problem := adapter.CheckToolCall(info, r.req.Prompt, name); problem != nil {
			return true, r.fail(ctx, p, problem)
		}
		r.toolCalls++
		r.toolOpen, r.wroteInput = true, false
		return false, r.out.ToolUseStart(e.ContentBlock.ID, name)
	case e.Type == "content_block_delta" && e.Delta.Type == "input_json_delta" && r.toolOpen && e.Delta.PartialJSON != "":
		if !r.limits.Spend(e.Delta.PartialJSON) {
			return true, r.fail(ctx, p, adapter.MaxTokensInToolCall(info))
		}
		r.wroteInput = true
		return false, r.out.ToolUseInput(e.Delta.PartialJSON)
	case e.Type == "content_block_stop" && r.toolOpen:
		r.toolOpen = false
		if !r.wroteInput {
			// Claude Code prints no input for a call without arguments.
			if err := r.out.ToolUseInput("{}"); err != nil {
				return true, err
			}
		}
		return false, r.out.ToolUseStop()
	case e.Type == "content_block_delta" && e.Delta.Type == "text_delta" && e.Delta.Text != "":
		if r.req.Prompt.Choice.Required {
			// Bedrock returns only the tool call when one is required.
			return false, nil
		}
		r.wroteText = true
		text, end := r.limits.Text(e.Delta.Text)
		if err := r.text(text); err != nil || end == adapter.EndNone {
			return false, err
		}
		return true, r.cut(ctx, end)
	case e.Type == "message_delta" && e.Delta.StopReason == "max_tokens":
		// Claude Code reached its own, looser limit, usually by thinking. It
		// would now ask again on its own, print more text past the limit and
		// finally report a failure, so the answer ends here.
		if r.toolOpen {
			return true, r.fail(ctx, p, adapter.MaxTokensInToolCall(info))
		}
		if done, err := r.flush(ctx); done || err != nil {
			return true, err
		}
		if err := r.out.MessageStop(protocol.StopMaxTokens); err != nil {
			return true, err
		}
		return true, r.metadata(ctx, e.Usage)
	case e.Type == "message_delta" && e.Delta.StopReason != "":
		if e.Usage != nil {
			r.lastUsage = e.Usage
		}
		r.stopReason = e.Delta.StopReason
		if r.stopReason == "tool_use" && r.toolCalls > 0 {
			r.toolTurnEnded = true
			return false, r.out.MessageStop(protocol.StopToolUse)
		}
	}
	return false, nil
}

// text writes a piece of answer text; an empty piece is not written.
func (r *reader) text(text string) error {
	if text == "" {
		return nil
	}
	return r.out.TextDelta(text)
}

// flush writes the text held back for the stop sequences, where the answer
// text ends, and reports whether a stop sequence waiting in it ended the answer.
func (r *reader) flush(ctx context.Context) (bool, error) {
	text, end := r.limits.Flush()
	if err := r.text(text); err != nil {
		return true, err
	}
	if end == adapter.EndNone {
		return false, nil
	}
	return true, r.cut(ctx, end)
}

// cut ends an answer the adapter cut at a stop sequence or at maxTokens.
// Claude Code has not reported the answer's usage yet, so the output tokens
// are the adapter's estimate.
func (r *reader) cut(ctx context.Context, end adapter.End) error {
	var err error
	if end == adapter.EndStopSequence {
		err = r.out.MessageStopSequence(r.limits.Matched())
	} else {
		err = r.out.MessageStop(protocol.StopMaxTokens)
	}
	if err != nil {
		return err
	}
	return r.metadataWith(ctx, r.lastUsage, r.limits.PrintedTokens())
}

func toolServerConnected(l streamLine) bool {
	for _, s := range l.MCPServers {
		if s.Name == mcpServer {
			return s.Status == "connected"
		}
	}
	return false
}

// fail logs e and writes it as the error event.
func (r *reader) fail(ctx context.Context, p *proc.Process, e *protocol.Error) error {
	exitCode, exited := exitCodeIfExited(p)
	adapter.LogFailed(ctx, r.req.Logger, info, e, exitCode, exited)
	return r.out.Fail(e)
}

func (r *reader) finish(ctx context.Context, usage *resultUsage) error {
	if err := r.out.MessageStop(r.converseStopReason(ctx)); err != nil {
		return err
	}
	return r.metadata(ctx, usage)
}

// metadata writes the usage Claude Code reported, if it reported any.
func (r *reader) metadata(ctx context.Context, usage *resultUsage) error {
	if usage == nil {
		return nil
	}
	return r.metadataWith(ctx, usage, usage.OutputTokens)
}

// metadataWith writes the input tokens of usage, 0 without one, and
// outputTokens.
func (r *reader) metadataWith(ctx context.Context, usage *resultUsage, outputTokens int) error {
	input := 0
	if usage != nil {
		input = usage.InputTokens + usage.CacheReadInputTokens + usage.CacheCreationInputTokens
	}
	r.req.Logger.LogAttrs(ctx, slog.LevelDebug, "cli_finished",
		slog.String("cli", info.Name), slog.Int64("duration_ms", time.Since(r.started).Milliseconds()),
		slog.Int("input_tokens", input), slog.Int("output_tokens", outputTokens))
	return r.out.Metadata(input, outputTokens)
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
