// Package codex is the adapter for the Codex CLI: it starts one
// `codex app-server` per adapter call, runs one thread and one turn over
// JSON-RPC, and turns the notifications into events.
//
// Why app-server rather than `codex exec`: docs/adr/0001-drive-codex-through-app-server.md.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/modelid"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/proc"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

var info = adapter.Info{Name: "codex", DisplayName: "Codex CLI", Family: "Codex"}

// mcpServerName lists the names -c can address without quoting; how -c
// quotes other keys has not been verified.
var mcpServerName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// defaultInstructions replaces Codex's built-in system prompt when the
// Converse body has none.
const defaultInstructions = "You are a helpful assistant."

// baseArguments turn off everything that would make Codex act as a coding
// agent or wait for an answer nobody gives. Accepted by codex-cli 0.170.0.
// They do not remove every tool Codex offers the model; writeCatalog does.
var baseArguments = []string{
	"app-server",
	"-c", `model_reasoning_summary="none"`,
	"-c", `model_verbosity="medium"`,
	"-c", `web_search="disabled"`,
	"-c", "project_doc_max_bytes=0",
	"-c", "skills.include_instructions=false",
	"-c", "include_environment_context=false",
	"-c", "include_permissions_instructions=false",
	"-c", "include_apps_instructions=false",
	"-c", "include_collaboration_mode_instructions=false",
	"-c", `history.persistence="none"`,
	// Without this and --disable goals the model can call tools nobody
	// answers, and the turn hangs until Floci times out.
	"-c", "tools.experimental_request_user_input.enabled=false",
	"-c", "analytics.enabled=false",
	"--disable", "plugins", "--disable", "apps", "--disable", "image_generation",
	"--disable", "goals", "--disable", "hooks", "--disable", "shell_tool",
	"--disable", "view_image", "--disable", "multi_agent", "--disable", "skill_search",
	// unified_exec is a command tool separate from shell_tool and on by default.
	// codex-cli 0.170.0 offers it to no one once shell_tool is off, but nothing
	// guarantees that; with it, the model could read any file the read-only
	// sandbox allows.
	"--disable", "unified_exec",
}

// Adapter runs Codex. Create it with New.
type Adapter struct {
	path string
	home string
}

// New returns a Codex adapter with no flags set.
func New() *Adapter {
	return &Adapter{}
}

// Info names the adapter.
func (a *Adapter) Info() adapter.Info { return info }

// RegisterFlags adds --codex-path and --codex-home.
func (a *Adapter) RegisterFlags(fs *flag.FlagSet) {
	fs.StringVar(&a.path, "codex-path", "", "path to the codex executable (default: codex on PATH)")
	fs.StringVar(&a.home, "codex-home", "", "absolute path of the Codex settings directory, set as CODEX_HOME (default: $HOME/.codex)")
}

// CheckFlags rejects a relative --codex-home: the CLI runs in a temporary
// directory, where a relative path would point somewhere else.
func (a *Adapter) CheckFlags() error {
	if a.home != "" && !filepath.IsAbs(a.home) {
		return errors.New("--codex-home must be an absolute path")
	}
	return nil
}

// CLIModel maps openai.<name>, with or without a cross-region prefix, to
// <name>. The openai. prefix is this project's convention: Bedrock has no
// model IDs for Codex models.
func (a *Adapter) CLIModel(modelID string) (string, bool) {
	name, ok := modelid.TrimVendor(modelID, "openai.")
	return name, ok && modelid.Valid(name)
}

// RetiredModel retires no name: Codex models have no Bedrock model IDs to
// list, so the openai. convention is the whole built-in mapping.
func (a *Adapter) RetiredModel(string) bool { return false }

// SupportsTools is true.
func (a *Adapter) SupportsTools() bool { return true }

// Run runs one thread and one turn on a fresh `codex app-server`.
func (a *Adapter) Run(ctx context.Context, req adapter.Request, out *protocol.Writer) error {
	home := a.home
	if home == "" {
		userHome, ok := proc.Lookup(req.Environ, "HOME")
		if !ok || userHome == "" {
			return out.Fail(adapter.Internal("find the Codex settings directory", errors.New("HOME is not set; pass --codex-home")))
		}
		home = filepath.Join(userHome, ".codex")
	}
	// Codex exits at once when CODEX_HOME does not exist; it has never been
	// signed in to there (observed: codex-cli 0.170.0).
	if _, err := os.Stat(home); errors.Is(err, fs.ErrNotExist) {
		return out.Fail(adapter.SignedOut(info, "codex login", "CODEX_HOME", a.home))
	}
	servers, e := mcpServers(filepath.Join(home, "config.toml"))
	if e != nil {
		return out.Fail(e)
	}
	args := slices.Clone(baseArguments)
	for _, name := range servers {
		args = append(args, "-c", "mcp_servers."+name+".enabled=false")
	}
	path := a.path
	if path == "" {
		path = info.Name
	}
	spec := proc.Spec{
		Path:       path,
		Dir:        req.RunDir,
		Env:        append(proc.FilterEnv(req.Environ), "CODEX_HOME="+home),
		StderrCopy: req.CLIStderr,
	}
	catalog, err := writeCatalog(ctx, spec)
	if err != nil {
		var e *protocol.Error
		if errors.As(err, &e) {
			return out.Fail(e)
		}
		return err
	}
	catalogArg, err := catalogArgument(catalog)
	if err != nil {
		return out.Fail(adapter.Internal("name the Codex model list", err))
	}
	spec.Args = append(args, "-c", catalogArg)
	p, err := proc.Start(ctx, spec)
	if err != nil {
		return out.Fail(adapter.StartFailed(info, err))
	}
	defer p.Close()
	req.Logger.LogAttrs(ctx, slog.LevelDebug, "cli_started",
		slog.String("cli", info.Name), slog.String("cli_model", req.CLIModel),
		slog.String("operation", req.Call.Operation), slog.String("request_id", req.Call.RequestID))
	s := &session{adapter: a, req: req, out: out, p: p, started: time.Now(), pending: map[int64]string{}, tools: toolTurn{seen: map[string]bool{}},
		// Codex has no output limit to pass, so the budget is enforced here.
		limits: adapter.NewLimits(req.Prompt.StopSequences, req.Prompt.MaxTokens)}
	defer func() {
		if s.tools.deadline != nil {
			s.tools.deadline.Stop()
		}
	}()
	return s.run(ctx)
}

// mcpServers returns the MCP server names in config.toml, sorted. The file is
// only read, never written. A missing file means no servers; any other
// problem stops the run, because Codex would then start the user's servers
// and, with approvalPolicy never, let the model call their tools unasked.
func mcpServers(path string) ([]string, *protocol.Error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, protocol.Errorf(protocol.KindInternal, "Could not read %s. Fix the file or pass --codex-home.", path)
	}
	var config struct {
		MCPServers map[string]toml.Primitive `toml:"mcp_servers"`
	}
	md, err := toml.Decode(string(data), &config)
	// A non-table mcp_servers (mcp_servers = 1) decodes without an error and
	// an empty map, which would leave Codex to interpret it.
	if err != nil || (md.IsDefined("mcp_servers") && !isTable(md.Type("mcp_servers"))) {
		return nil, protocol.Errorf(protocol.KindInternal, "Could not parse %s. Fix the file or pass --codex-home.", path)
	}
	names := make([]string, 0, len(config.MCPServers))
	for name := range config.MCPServers {
		if !mcpServerName.MatchString(name) {
			return nil, protocol.Errorf(protocol.KindInternal,
				"MCP server name %q in %s cannot be turned off by agent-cli-adapters. Rename it or pass --codex-home.", name, path)
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names, nil
}

// outgoing is a JSON-RPC request, notification (no ID) or error response
// that the adapter sends.
type outgoing struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params any             `json:"params,omitempty"` // one of the *Params structs, or nil
	Error  *rpcErrorOut    `json:"error,omitempty"`
}

type rpcErrorOut struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type initializeParams struct {
	ClientInfo struct {
		Name    string  `json:"name"`
		Title   *string `json:"title"`
		Version string  `json:"version"`
	} `json:"clientInfo"`
	Capabilities struct {
		ExperimentalAPI bool `json:"experimentalApi"`
	} `json:"capabilities"`
}

type threadStartParams struct {
	Model            string `json:"model"`
	Cwd              string `json:"cwd"`
	Ephemeral        bool   `json:"ephemeral"`
	Sandbox          string `json:"sandbox"`
	ApprovalPolicy   string `json:"approvalPolicy"`
	BaseInstructions string `json:"baseInstructions"`
	// The two fields below are set only for a request with the caller's tools.
	// ExperimentalRawEvents is for internal use, says Codex, and not in its
	// JSON schema.
	DynamicTools          []dynamicTool `json:"dynamicTools,omitempty"`
	ExperimentalRawEvents bool          `json:"experimentalRawEvents,omitempty"`
}

type turnStartParams struct {
	ThreadID string      `json:"threadId"`
	Summary  string      `json:"summary"`
	Input    []textInput `json:"input"`
}

type textInput struct {
	Type         string   `json:"type"`
	Text         string   `json:"text"`
	TextElements []string `json:"text_elements"`
}

// isTable reports whether a TOML type name from toml.MetaData.Type is a
// table. BurntSushi/toml v1.5.0 reports "" for tables made by [headers] or
// dotted keys and "Hash" for inline tables.
func isTable(typeName string) bool {
	return typeName == "" || typeName == "Hash"
}

// rpcMessage is one JSON-RPC line from app-server. ID stays raw: JSON-RPC
// allows string IDs, and a request from app-server must be answered with its
// ID exactly as sent.
type rpcMessage struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  json.RawMessage `json:"error,omitempty"`
}

type codexError struct {
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo"`
}

// session drives one app-server through the handshake and one turn.
type session struct {
	adapter *Adapter
	req     adapter.Request
	out     *protocol.Writer
	p       *proc.Process
	started time.Time
	nextID  int64
	// pending maps request IDs to their method, for error messages.
	pending map[int64]string

	lastItem     string
	wroteText    bool
	usage        *tokenUsage
	rateLimitsAt int64

	threadID string
	tools    toolTurn
	limits   *adapter.Limits
}

type rateLimitWindow struct {
	UsedPercent float64 `json:"usedPercent"`
	ResetsAt    int64   `json:"resetsAt"`
}

type tokenUsage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
}

func (s *session) run(ctx context.Context) error {
	var hello initializeParams
	hello.ClientInfo.Name = "agent-cli-adapters"
	hello.ClientInfo.Version = s.req.Version
	hello.Capabilities.ExperimentalAPI = true
	s.send("initialize", hello)
	lines := bufio.NewReader(s.p.Stdout())
	for lineNumber := 1; ; lineNumber++ {
		line, readErr := lines.ReadBytes('\n')
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if len(line) > 0 {
			done, err := s.handle(ctx, line, lineNumber)
			if done || err != nil {
				return err
			}
		}
		if readErr != nil {
			break
		}
	}
	// stdout closed before the turn completed: app-server exited.
	select {
	case <-s.p.Exited():
	case <-time.After(proc.GracePeriod):
		s.p.Stop()
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if s.tools.calls > 0 {
		// The calls are complete; only the end of the response never came.
		s.usage = nil
		return s.end(ctx, protocol.StopToolUse)
	}
	return s.fail(ctx, adapter.NoResult(info, s.p.ExitCode()))
}

// send writes one JSON-RPC request or notification. A write error means
// app-server has exited; the read loop then reaches EOF and reports it.
// params is one of the *Params structs, or nil for a notification without params.
func (s *session) send(method string, params any) {
	msg := outgoing{Method: method, Params: params}
	if method != "initialized" {
		s.nextID++
		msg.ID = json.RawMessage(strconv.FormatInt(s.nextID, 10))
		s.pending[s.nextID] = method
	}
	s.write(msg)
}

// write sends one JSON-RPC line.
func (s *session) write(msg outgoing) {
	data, err := json.Marshal(msg)
	if err != nil {
		panic(fmt.Sprintf("marshal JSON-RPC message: %v", err))
	}
	// See send: a failed write shows up as EOF on stdout.
	_, _ = s.p.Stdin().Write(append(data, '\n'))
}

// handle processes one line from app-server and reports whether the run is over.
func (s *session) handle(ctx context.Context, line []byte, lineNumber int) (bool, error) {
	if len(bytes.TrimSpace(line)) == 0 {
		return false, nil
	}
	var msg rpcMessage
	if err := json.Unmarshal(line, &msg); err != nil {
		s.req.Logger.LogAttrs(ctx, slog.LevelWarn, "cli_output_unparsable",
			slog.String("cli", info.Name), slog.Int("line_number", lineNumber))
		return false, nil
	}
	hasID := len(msg.ID) > 0 && string(msg.ID) != "null"
	switch {
	case hasID && msg.Method == "item/tool/call" && len(s.req.Prompt.Tools) > 0:
		return s.toolCallRequest(ctx, msg.Params)
	case hasID && msg.Method != "":
		// A request from app-server, such as an approval. Nothing is ever approved.
		s.write(outgoing{ID: msg.ID, Error: &rpcErrorOut{Code: -32601, Message: "not supported"}})
		return false, nil
	case hasID:
		id, err := strconv.ParseInt(string(msg.ID), 10, 64)
		if err != nil {
			// Not an ID this adapter sent.
			return false, nil
		}
		return s.response(ctx, id, msg)
	default:
		return s.notification(ctx, msg)
	}
}

func (s *session) response(ctx context.Context, id int64, msg rpcMessage) (bool, error) {
	method, ok := s.pending[id]
	if !ok {
		return false, nil
	}
	delete(s.pending, id)
	if len(msg.Error) > 0 && string(msg.Error) != "null" {
		return true, s.fail(ctx, adapter.Rejected(info, method))
	}
	switch method {
	case "initialize":
		s.send("initialized", nil)
		prompt := s.req.Prompt
		if prompt.System == "" {
			prompt.System = defaultInstructions
		}
		s.send("thread/start", threadStartParams{
			Model:                 s.req.CLIModel,
			Cwd:                   s.req.RunDir,
			Ephemeral:             true,
			Sandbox:               "read-only",
			ApprovalPolicy:        "never",
			BaseInstructions:      adapter.SystemPrompt(prompt, func(name string) string { return name }),
			DynamicTools:          dynamicTools(prompt.Tools),
			ExperimentalRawEvents: len(prompt.Tools) > 0,
		})
	case "thread/start":
		var result struct {
			Thread struct {
				ID string `json:"id"`
			} `json:"thread"`
		}
		if json.Unmarshal(msg.Result, &result) != nil || result.Thread.ID == "" {
			return true, s.fail(ctx, adapter.Rejected(info, method))
		}
		s.threadID = result.Thread.ID
		items := replay(s.req.Prompt.Messages)
		if len(items) == 0 {
			// Codex rejects an empty list.
			s.startTurn(s.req.Prompt.LastText())
			break
		}
		for _, item := range items {
			if item.Type == "function_call" {
				s.tools.seen[item.CallID] = true
			}
		}
		s.send("thread/inject_items", injectItemsParams{ThreadID: s.threadID, Items: items})
	case "thread/inject_items":
		s.startTurn(s.req.Prompt.LastText())
	}
	return false, nil
}

// startTurn sends turn/start. The text goes in a JSON-RPC parameter, never in
// an argument. Blank text starts the turn with no input: the model then answers
// the replayed tool results.
func (s *session) startTurn(text string) {
	input := []textInput{}
	if strings.TrimSpace(text) != "" {
		input = append(input, textInput{Type: "text", Text: text, TextElements: []string{}})
	}
	s.send("turn/start", turnStartParams{ThreadID: s.threadID, Summary: "none", Input: input})
}

func (s *session) notification(ctx context.Context, msg rpcMessage) (bool, error) {
	switch msg.Method {
	case "item/agentMessage/delta":
		var p struct {
			ItemID string `json:"itemId"`
			Delta  string `json:"delta"`
		}
		if json.Unmarshal(msg.Params, &p) != nil || p.Delta == "" {
			return false, nil
		}
		if s.req.Prompt.Choice.Required {
			// Bedrock returns only the tool call when one is required.
			return false, nil
		}
		// A second agent message in the same turn must not run into the first.
		if p.ItemID != s.lastItem && s.wroteText {
			if done, err := s.text(ctx, "\n\n"); done || err != nil {
				return true, err
			}
		}
		s.lastItem, s.wroteText = p.ItemID, true
		return s.text(ctx, p.Delta)
	case "rawResponseItem/completed":
		return s.rawItem(ctx, msg.Params)
	case "rawResponse/completed":
		return s.rawResponseCompleted(ctx, msg.Params)
	case "thread/tokenUsage/updated":
		var p struct {
			TokenUsage struct {
				Last *tokenUsage `json:"last"`
			} `json:"tokenUsage"`
		}
		if json.Unmarshal(msg.Params, &p) == nil && p.TokenUsage.Last != nil {
			s.usage = p.TokenUsage.Last
		}
	case "account/rateLimits/updated":
		var p struct {
			RateLimits struct {
				Primary   *rateLimitWindow `json:"primary"`
				Secondary *rateLimitWindow `json:"secondary"`
			} `json:"rateLimits"`
		}
		if json.Unmarshal(msg.Params, &p) == nil {
			// The reset time that matters is the latest among the windows
			// that are used up; a plan has a short and a weekly window.
			s.rateLimitsAt = 0
			for _, w := range []*rateLimitWindow{p.RateLimits.Primary, p.RateLimits.Secondary} {
				if w != nil && w.UsedPercent >= 100 && w.ResetsAt > s.rateLimitsAt {
					s.rateLimitsAt = w.ResetsAt
				}
			}
		}
	case "error":
		var p struct {
			WillRetry bool       `json:"willRetry"`
			Error     codexError `json:"error"`
		}
		if json.Unmarshal(msg.Params, &p) != nil {
			return true, s.fail(ctx, adapter.Reported(info, ""))
		}
		e, name := s.classify(p.Error.CodexErrorInfo)
		if p.WillRetry && (e == nil || e.Kind != protocol.KindAccessDenied) {
			// app-server retries on its own. A 401 is the exception: signed
			// out, it retries for about 16 seconds before giving up.
			return false, nil
		}
		if e == nil {
			e = adapter.Reported(info, name)
		}
		return true, s.fail(ctx, e)
	case "turn/completed":
		var p struct {
			Turn struct {
				Status string      `json:"status"`
				Error  *codexError `json:"error"`
			} `json:"turn"`
		}
		// A turn that ended in a shape this adapter cannot read still ended.
		if json.Unmarshal(msg.Params, &p) != nil {
			return true, s.fail(ctx, adapter.Reported(info, ""))
		}
		switch p.Turn.Status {
		case "completed":
			if s.req.Prompt.Choice.Required {
				return true, s.fail(ctx, adapter.NoToolCall(info))
			}
			if done, err := s.flush(ctx); done || err != nil {
				return true, err
			}
			// turn/completed carries a status but no stop reason (app-server
			// schema of codex-cli 0.174.0), so it is always end_turn.
			return true, s.end(ctx, protocol.StopEndTurn)
		case "failed":
			var raw json.RawMessage
			if p.Turn.Error != nil {
				raw = p.Turn.Error.CodexErrorInfo
			}
			e, name := s.classify(raw)
			if e == nil {
				e = adapter.Reported(info, name)
			}
			return true, s.fail(ctx, e)
		default:
			return true, s.fail(ctx, adapter.Reported(info, p.Turn.Status))
		}
	}
	return false, nil
}

// text writes a piece of answer text through the limits, and reports whether
// a stop sequence or the budget ended the answer.
func (s *session) text(ctx context.Context, piece string) (bool, error) {
	text, end := s.limits.Text(piece)
	return s.written(ctx, text, end)
}

// flush writes the text held back for the stop sequences, where the answer
// text ends, and reports whether a stop sequence waiting in it ended the answer.
func (s *session) flush(ctx context.Context) (bool, error) {
	text, end := s.limits.Flush()
	return s.written(ctx, text, end)
}

// written writes text and, when end says the adapter cut the answer, its
// messageStop and metadata. Codex has not reported this turn's usage yet: the
// input tokens are those of an earlier report, or 0, and the output tokens
// the adapter's estimate.
func (s *session) written(ctx context.Context, text string, end adapter.End) (bool, error) {
	if text != "" {
		if err := s.out.TextDelta(text); err != nil {
			return true, err
		}
	}
	var err error
	switch end {
	case adapter.EndStopSequence:
		err = s.out.MessageStopSequence(s.limits.Matched())
	case adapter.EndMaxTokens:
		err = s.out.MessageStop(protocol.StopMaxTokens)
	default:
		return false, nil
	}
	if err != nil {
		return true, err
	}
	input := 0
	if s.usage != nil {
		input = s.usage.InputTokens
	}
	s.usage = &tokenUsage{InputTokens: input, OutputTokens: s.limits.PrintedTokens()}
	return true, s.metadata(ctx)
}

// end writes messageStop, and metadata when the usage is known.
func (s *session) end(ctx context.Context, reason protocol.StopReason) error {
	if err := s.out.MessageStop(reason); err != nil {
		return err
	}
	return s.metadata(ctx)
}

// metadata writes the usage, when it is known.
func (s *session) metadata(ctx context.Context) error {
	if s.usage == nil {
		return nil
	}
	s.req.Logger.LogAttrs(ctx, slog.LevelDebug, "cli_finished",
		slog.String("cli", info.Name), slog.Int64("duration_ms", time.Since(s.started).Milliseconds()),
		slog.Int("input_tokens", s.usage.InputTokens), slog.Int("output_tokens", s.usage.OutputTokens))
	return s.out.Metadata(s.usage.InputTokens, s.usage.OutputTokens)
}

func (s *session) fail(ctx context.Context, e *protocol.Error) error {
	exitCode, exited := 0, false
	select {
	case <-s.p.Exited():
		exitCode, exited = s.p.ExitCode(), true
	default:
	}
	adapter.LogFailed(ctx, s.req.Logger, info, e, exitCode, exited)
	return s.out.Fail(e)
}

// classify maps codexErrorInfo to an error kind by its name and HTTP status,
// never by message text. It returns nil and the name when nothing matches.
func (s *session) classify(raw json.RawMessage) (*protocol.Error, string) {
	name, status := parseErrorInfo(raw)
	switch {
	case status == 401 || name == "unauthorized":
		return adapter.SignedOut(info, "codex login", "CODEX_HOME", s.adapter.home), name
	case name == "modelNotFound":
		return adapter.ModelUnavailable(info, s.req), name
	case name == "contextWindowExceeded":
		return adapter.InputTooLong(), name
	case status == 429 || name == "usageLimitExceeded" || name == "rateLimitExceeded":
		var resetsAt time.Time
		if s.rateLimitsAt > 0 {
			resetsAt = time.Unix(s.rateLimitsAt, 0)
		}
		return adapter.Throttled(info, resetsAt), name
	}
	return nil, name
}

// parseErrorInfo reads codexErrorInfo, which is either a name such as
// "modelNotFound" or an object such as {"responseStreamDisconnected": {"httpStatusCode": 401}}.
func parseErrorInfo(raw json.RawMessage) (string, int) {
	var name string
	if json.Unmarshal(raw, &name) == nil {
		return name, 0
	}
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || len(object) != 1 {
		return "", 0
	}
	for key, value := range object {
		name = key
		var detail struct {
			HTTPStatusCode int `json:"httpStatusCode"`
		}
		if json.Unmarshal(value, &detail) == nil {
			return name, detail.HTTPStatusCode
		}
	}
	return name, 0
}
