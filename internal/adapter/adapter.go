// Package adapter defines what every adapter implements and the error
// messages adapters share, so each CLI reports failures in the same words.
package adapter

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/proc"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

// Info names an adapter.
type Info struct {
	// Name is the subcommand and the CLI's command name, such as "claude".
	Name string
	// DisplayName is how error messages refer to the CLI, such as "Claude Code".
	DisplayName string
	// Family is the model family in "is not a Claude model", such as "Claude".
	Family string
}

// Adapter runs one CLI for one adapter call.
type Adapter interface {
	Info() Info
	// RegisterFlags adds the adapter's own flags to fs.
	RegisterFlags(fs *flag.FlagSet)
	// CheckFlags validates the adapter's flags after parsing and describes
	// the first problem it finds.
	CheckFlags() error
	// CLIModel returns the CLI model name a model ID names, or false when it
	// names no model of the CLI's family.
	CLIModel(modelID string) (string, bool)
	// RetiredModel reports whether a name CLIModel returned is a model the
	// vendor has retired. Its model ID needs a --model-map rule,
	// --default-model or --model; any other name is passed to the CLI.
	RetiredModel(name string) bool
	// Run runs the CLI and writes the answer to out. A failure the CLI
	// reports is written with out.Fail and returned. When ctx is canceled,
	// Run stops the CLI and returns without writing anything more.
	Run(ctx context.Context, req Request, out *protocol.Writer) error
}

// Request is everything an adapter needs for one adapter call.
type Request struct {
	Call   protocol.Call
	Prompt conversation.Prompt
	// CLIModel is the model passed to the CLI.
	CLIModel string
	// ModelFromFlag is true when CLIModel came from --model.
	ModelFromFlag bool
	// RunDir is the adapter's private temporary directory for this run.
	RunDir string
	// Environ is the adapter's own environment; filter it with proc.FilterEnv.
	Environ []string
	Logger  *slog.Logger
	// CLIStderr receives a copy of the CLI's stderr with --debug, else nil.
	CLIStderr io.Writer
	// Version is the adapter's version, for clients that report one.
	Version string
}

// StartFailed describes a CLI that could not be started.
func StartFailed(info Info, err error) *protocol.Error {
	var se *proc.StartError
	switch {
	case errors.As(err, &se) && se.NotFound:
		return protocol.Errorf(protocol.KindUnavailable,
			"%s was not found on PATH. Install %s or pass --%s-path.", info.Name, info.DisplayName, info.Name)
	case errors.As(err, &se):
		return protocol.Errorf(protocol.KindUnavailable, "%s cannot be run. Check --%s-path.", se.Path, info.Name)
	default:
		return Internal("start "+info.Name, err)
	}
}

// Internal describes a failure of the adapter itself, such as a run directory
// it could not create.
func Internal(doing string, err error) *protocol.Error {
	return protocol.Errorf(protocol.KindInternal, "agent-cli-adapters could not %s: %v.", doing, err)
}

// SignedOut describes a CLI that is not signed in. envName and dir name the
// settings directory when one was given with a flag.
func SignedOut(info Info, login, envName, dir string) *protocol.Error {
	if dir != "" {
		login = envName + "=" + dir + " " + login
	}
	return protocol.Errorf(protocol.KindAccessDenied,
		"%s is not signed in on this machine. Run %q and try again.", info.DisplayName, login)
}

// Throttled describes a usage limit. A zero resetsAt leaves the time out.
func Throttled(info Info, resetsAt time.Time) *protocol.Error {
	msg := fmt.Sprintf("The %s usage limit is reached.", info.DisplayName)
	if !resetsAt.IsZero() {
		msg += " It resets at " + resetsAt.UTC().Format(time.RFC3339) + "."
	}
	return &protocol.Error{Kind: protocol.KindThrottling, Message: msg}
}

// ModelUnavailable describes a model the CLI says does not exist or cannot be used.
func ModelUnavailable(info Info, req Request) *protocol.Error {
	from := "from model ID " + req.Call.ModelID
	if req.ModelFromFlag {
		from = "set with --model"
	}
	return protocol.Errorf(protocol.KindValidation, "%s cannot use model %s (%s).", info.DisplayName, req.CLIModel, from)
}

// InputTooLong is the message SDKs such as Strands look for before they
// shorten the history.
func InputTooLong() *protocol.Error {
	return protocol.Errorf(protocol.KindValidation, "Input is too long for requested model.")
}

// Reported describes a CLI error that fits no other kind. code is the CLI's
// own error code, or empty.
func Reported(info Info, code string) *protocol.Error {
	if code == "" {
		code = "an error"
	}
	return protocol.Errorf(protocol.KindModelError, "%s failed: it reported %s.", info.DisplayName, code)
}

// NoResult describes a CLI that ended without a final result.
func NoResult(info Info, exitCode int) *protocol.Error {
	return protocol.Errorf(protocol.KindModelError,
		"%s failed: it ended without a final result (exit code %d).", info.DisplayName, exitCode)
}

// Rejected describes a JSON-RPC request the CLI answered with an error.
func Rejected(info Info, method string) *protocol.Error {
	return protocol.Errorf(protocol.KindModelError, "%s failed: it rejected the %s request.", info.DisplayName, method)
}

// LogFailed records a failure after the CLI started. exitCode is only logged
// when the CLI has already exited.
func LogFailed(ctx context.Context, logger *slog.Logger, info Info, e *protocol.Error, exitCode int, exited bool) {
	attrs := []slog.Attr{slog.String("cli", info.Name), slog.String("error_kind", string(e.Kind))}
	if exited {
		attrs = append(attrs, slog.Int("exit_code", exitCode))
	}
	logger.LogAttrs(ctx, slog.LevelWarn, "cli_failed", attrs...)
}
