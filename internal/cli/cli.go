// Package cli is the command line entry point: it parses arguments, reads the
// adapter call, runs the chosen adapter and maps the outcome to an exit code.
package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/claude"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/codex"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/mcptools"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/modelid"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/modelmap"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

// Exit codes.
const (
	exitOK    = 0
	exitError = 1
	exitUsage = 2
)

// adapters lists every adapter. Each call creates fresh instances, so flag
// values never outlive one run.
func adapters() []adapter.Adapter {
	return []adapter.Adapter{claude.New(), codex.New()}
}

// Env is what Run needs from the operating system. Tests pass their own.
type Env struct {
	Version string
	Args    []string
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	// Environ is this process's environment, as os.Environ returns it.
	Environ []string
	// TempDir is where the run directory is created.
	TempDir string
}

// Run runs the command with args (without the program name) and returns the
// exit code. SIGTERM and SIGINT stop the CLI and end the run with 143 or 130.
func Run(version string, args []string) int {
	if len(args) > 0 && args[0] == mcptools.Subcommand {
		return mcptools.Run(version, args[1:], os.Stdin, os.Stdout, os.Stderr)
	}
	// Without this, a write to stdout after Floci closed its end kills the
	// process with SIGPIPE before it can stop the CLI's process group. Ignored,
	// the write returns EPIPE and the run ends with exit code 1.
	signal.Ignore(syscall.SIGPIPE)
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	defer signal.Stop(signals)
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	go func() {
		select {
		case s := <-signals:
			// Only SIGTERM and SIGINT are registered, and both are syscall.Signal.
			if sig, ok := s.(syscall.Signal); ok {
				cancel(&SignalError{Signal: sig})
			}
		case <-ctx.Done():
		}
	}()
	return Main(ctx, Env{
		Version: version,
		Args:    args,
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
		Stderr:  os.Stderr,
		Environ: os.Environ(),
		TempDir: os.TempDir(),
	})
}

// SignalError is the cancel cause when a signal ends the run.
type SignalError struct{ Signal syscall.Signal }

func (e *SignalError) Error() string { return "received " + e.Signal.String() }

// Main runs the command in env. Canceling ctx with a *SignalError cause stops
// the CLI and returns 128 plus the signal number.
func Main(ctx context.Context, env Env) int {
	if len(env.Args) > 0 && (env.Args[0] == "--version" || env.Args[0] == "-version") {
		fmt.Fprintf(env.Stdout, "agent-cli-adapters %s\n", env.Version)
		return exitOK
	}
	out := protocol.NewWriter(env.Stdout)
	// Nothing reaches stdout once a signal has ended the run.
	defer context.AfterFunc(ctx, out.Stop)()
	inv, code, done := parse(env, out)
	if done {
		return code
	}
	logger := newLogger(env.Stderr, inv.debug)
	code = run(ctx, env, inv, out, logger)
	if s, ok := signalCause(ctx); ok {
		return 128 + int(s)
	}
	return code
}

// invocation is the parsed command line.
type invocation struct {
	adapter      adapter.Adapter
	model        string
	defaultModel string
	rules        modelmap.Rules
	debug        bool
}

func parse(env Env, out *protocol.Writer) (invocation, int, bool) {
	all := adapters()
	if len(env.Args) == 0 || env.Args[0] == "-h" || env.Args[0] == "--help" || env.Args[0] == "-help" {
		printUsage(env.Stderr, all)
		if len(env.Args) == 0 {
			return invocation{}, usageError(out, "no subcommand"), true
		}
		return invocation{}, exitOK, true
	}
	var chosen adapter.Adapter
	for _, a := range all {
		if a.Info().Name == env.Args[0] {
			chosen = a
		}
	}
	if chosen == nil {
		printUsage(env.Stderr, all)
		return invocation{}, usageError(out, fmt.Sprintf("unknown subcommand %q", env.Args[0])), true
	}
	inv := invocation{adapter: chosen}
	fs := flag.NewFlagSet("agent-cli-adapters "+chosen.Info().Name, flag.ContinueOnError)
	fs.SetOutput(env.Stderr)
	var mapFile string
	fs.StringVar(&inv.model, "model", "", "CLI model to use for every request, instead of mapping the model ID")
	fs.StringVar(&mapFile, "model-map", "", "JSON file that maps model IDs, or model ID prefixes ending in *, to CLI models; its rules win over the built-in ones")
	fs.StringVar(&inv.defaultModel, "default-model", "", "CLI model for a model ID that no rule maps (default: reject the request)")
	fs.BoolVar(&inv.debug, "debug", false, "log at debug level and copy the CLI's stderr to stderr")
	chosen.RegisterFlags(fs)
	if err := fs.Parse(env.Args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return invocation{}, exitOK, true
		}
		return invocation{}, usageError(out, err.Error()), true
	}
	if fs.NArg() > 0 {
		fs.Usage()
		return invocation{}, usageError(out, fmt.Sprintf("unexpected argument %q", fs.Arg(0))), true
	}
	set := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { set[f.Name] = true })
	for _, f := range []struct{ name, value string }{{"model", inv.model}, {"default-model", inv.defaultModel}} {
		if set[f.name] && !modelid.ValidFlag(f.value) {
			fs.Usage()
			return invocation{}, usageError(out, "--"+f.name+" must not be empty, start with -, or contain spaces"), true
		}
	}
	if set["model-map"] {
		rules, err := modelmap.Load(mapFile)
		if err != nil {
			fs.Usage()
			return invocation{}, usageError(out, fmt.Sprintf("--model-map %s: %v", mapFile, err)), true
		}
		inv.rules = rules
	}
	if err := chosen.CheckFlags(); err != nil {
		fs.Usage()
		return invocation{}, usageError(out, err.Error()), true
	}
	return inv, exitOK, false
}

func usageError(out *protocol.Writer, problem string) int {
	// A write failure here changes nothing: the exit code already reports it.
	_ = out.Fail(protocol.Errorf(protocol.KindInternal,
		"Invalid arguments: %s. Run agent-cli-adapters --help for usage.", strings.TrimSuffix(problem, ".")))
	return exitUsage
}

func printUsage(w io.Writer, all []adapter.Adapter) {
	var names []string
	for _, a := range all {
		names = append(names, a.Info().Name)
	}
	fmt.Fprintf(w, `Usage:
  agent-cli-adapters <%s> [flags]   answer one adapter call from stdin
  agent-cli-adapters <subcommand> --help    list a subcommand's flags
  agent-cli-adapters --version

Floci's cli backend runs this command once per request: it writes the
adapter call to stdin and reads ConverseStream events from stdout.
`, strings.Join(names, "|"))
}

func newLogger(stderr io.Writer, debug bool) *slog.Logger {
	level := slog.LevelWarn
	if debug {
		level = slog.LevelDebug
	}
	return slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: level}))
}

// run reads and checks the adapter call, then runs the adapter.
func run(ctx context.Context, env Env, inv invocation, out *protocol.Writer, logger *slog.Logger) int {
	call, err := readCall(ctx, env.Stdin)
	if ctx.Err() != nil {
		return exitError
	}
	if err != nil {
		return fail(out, err)
	}
	prompt, err := conversation.Build(call.Request, inv.adapter.SupportsTools())
	if err != nil {
		return fail(out, err)
	}
	cliModel, fromFlag, err := chooseModel(ctx, inv, call, logger)
	if err != nil {
		return fail(out, err)
	}
	runDir, err := os.MkdirTemp(env.TempDir, "agent-cli-adapters-")
	if err != nil {
		return fail(out, adapter.Internal("create a run directory", err))
	}
	defer func() {
		if err := os.RemoveAll(runDir); err != nil {
			// ctx may be canceled by now; the log line is still wanted.
			logger.LogAttrs(context.WithoutCancel(ctx), slog.LevelWarn, "run_dir_remove_failed", slog.String("error", err.Error()))
		}
	}()
	req := adapter.Request{
		Call:          call,
		Prompt:        prompt,
		CLIModel:      cliModel,
		ModelFromFlag: fromFlag,
		RunDir:        runDir,
		Environ:       env.Environ,
		Logger:        logger,
		Version:       env.Version,
	}
	if inv.debug {
		req.CLIStderr = env.Stderr
	}
	err = inv.adapter.Run(ctx, req, out)
	switch {
	case ctx.Err() != nil:
		return exitError
	case out.Err() != nil:
		return exitError
	case err != nil:
		return fail(out, err)
	}
	return exitOK
}

// chooseModel picks the CLI model for the call's model ID and logs
// model_substituted when a map rule or --default-model chose a model other
// than the one the ID names. --model is the operator's explicit choice for
// every request, so it is not logged. It returns true when --model chose the
// model. For an application inference profile, the model ID mapped is the
// profile's first model, after the rules for the profile ARN itself.
func chooseModel(ctx context.Context, inv invocation, call protocol.Call, logger *slog.Logger) (string, bool, error) {
	a := inv.adapter
	modelID, profile, subject := call.ModelID, "", call.ModelID
	if len(call.ProfileModelIDs) > 0 {
		modelID, profile = call.ProfileModelIDs[0], call.ModelID
		subject = modelID + ", the first model of application inference profile " + profile + ","
	}
	named, isFamily := a.CLIModel(modelID)
	chooser := modelmap.Chooser{
		Force: inv.model,
		Rules: inv.rules,
		Builtin: func(string) (string, bool) {
			return named, isFamily && !a.RetiredModel(named)
		},
		Default: inv.defaultModel,
		Profile: profile,
	}
	cliModel, source, ok := chooser.Choose(modelID)
	if !ok {
		family := a.Info().Family
		if isFamily {
			return "", false, protocol.Errorf(protocol.KindValidation,
				"Model ID %s does not name a current %s model. Map it with --model-map, or start the adapter with --default-model or --model.",
				subject, family)
		}
		return "", false, protocol.Errorf(protocol.KindValidation,
			"Model ID %s is not a %s model. Use a %s model ID, map it with --model-map, or start the adapter with --default-model or --model.",
			subject, family, family)
	}
	if source != modelmap.SourceFlag && (!isFamily || cliModel != named) {
		attrs := []slog.Attr{slog.String("cli", a.Info().Name), slog.String("model_id", call.ModelID)}
		if profile != "" {
			attrs = append(attrs, slog.String("profile_model_id", modelID))
		}
		attrs = append(attrs, slog.String("cli_model", cliModel))
		logger.LogAttrs(ctx, slog.LevelWarn, "model_substituted", attrs...)
	}
	return cliModel, source == modelmap.SourceFlag, nil
}

// readCall reads the adapter call, giving up when ctx is canceled so Ctrl-C
// works while stdin is still open.
func readCall(ctx context.Context, stdin io.Reader) (protocol.Call, error) {
	type result struct {
		call protocol.Call
		err  error
	}
	done := make(chan result, 1)
	go func() {
		call, err := protocol.ReadCall(stdin)
		done <- result{call, err}
	}()
	select {
	case r := <-done:
		return r.call, r.err
	case <-ctx.Done():
		return protocol.Call{}, ctx.Err()
	}
}

// fail writes err as an error event if no error event was written yet.
func fail(out *protocol.Writer, err error) int {
	var pe *protocol.Error
	if !errors.As(err, &pe) {
		pe = protocol.Errorf(protocol.KindInternal, "agent-cli-adapters failed: %v.", err)
	}
	// The exit code reports the failure even if stdout is gone.
	_ = out.Fail(pe)
	return exitError
}

func signalCause(ctx context.Context) (syscall.Signal, bool) {
	var se *SignalError
	if errors.As(context.Cause(ctx), &se) {
		return se.Signal, true
	}
	return 0, false
}
