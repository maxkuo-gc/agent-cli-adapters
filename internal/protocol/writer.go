package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// ErrOutputClosed is returned once a write to stdout has failed, which means
// Floci has stopped reading.
var ErrOutputClosed = errors.New("standard output is closed")

// Usage is the token usage reported in a metadata event.
type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
	TotalTokens  int `json:"totalTokens"`
}

type textDelta struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
	Delta             struct {
		Text string `json:"text"`
	} `json:"delta"`
}

// StopReason is the stopReason of a messageStop event: why the model stopped.
// The values are Bedrock's Converse stop reasons
// (https://docs.aws.amazon.com/bedrock/latest/APIReference/API_runtime_ConverseOutput.html);
// Floci rejects any other value.
type StopReason string

// The stop reasons an adapter can report.
const (
	StopEndTurn               StopReason = "end_turn"
	StopToolUse               StopReason = "tool_use"
	StopMaxTokens             StopReason = "max_tokens"
	StopSequence              StopReason = "stop_sequence"
	StopGuardrailIntervened   StopReason = "guardrail_intervened"
	StopContentFiltered       StopReason = "content_filtered"
	StopContextWindowExceeded StopReason = "model_context_window_exceeded"
)

type messageStop struct {
	StopReason StopReason `json:"stopReason"`
}

type metadata struct {
	Usage Usage `json:"usage"`
}

type errorBody struct {
	Kind    Kind   `json:"kind"`
	Message string `json:"message"`
}

// Writer writes events as JSON Lines. Each event is one Write call on the
// underlying writer, which must not buffer: os.Stdout does not, so a
// ConverseStream caller sees every delta as soon as it is written.
//
// After an error event, a failed write, or Stop, nothing more is written.
// Writer is safe for concurrent use: Stop may be called from a signal handler
// while an adapter writes, and each line is either written whole or not at all.
type Writer struct {
	mu      sync.Mutex
	w       io.Writer
	err     error
	failed  bool
	stopped bool
}

// NewWriter returns a Writer that writes events to w.
func NewWriter(w io.Writer) *Writer {
	return &Writer{w: w}
}

// TextDelta writes a contentBlockDelta event with one piece of answer text.
func (w *Writer) TextDelta(text string) error {
	var body textDelta
	body.Delta.Text = text
	return w.write("contentBlockDelta", body)
}

// MessageStop writes the messageStop event that ends a successful answer. An
// empty reason is written as end_turn, for a CLI that reports none.
func (w *Writer) MessageStop(reason StopReason) error {
	if reason == "" {
		reason = StopEndTurn
	}
	return w.write("messageStop", messageStop{StopReason: reason})
}

// Metadata writes a metadata event. TotalTokens is computed from the other two.
func (w *Writer) Metadata(inputTokens, outputTokens int) error {
	return w.write("metadata", metadata{Usage: Usage{
		InputTokens:  inputTokens,
		OutputTokens: outputTokens,
		TotalTokens:  inputTokens + outputTokens,
	}})
}

// Fail writes e as an error event unless an error event was already written,
// and returns e so a caller can end with `return out.Fail(e)`.
func (w *Writer) Fail(e *Error) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed {
		return e
	}
	// A failed write is kept in w.err; the error event is the result either way.
	_ = w.writeLocked("error", errorBody{Kind: e.Kind, Message: e.Message})
	w.failed = true
	return e
}

// Stop drops every later event. After SIGTERM the protocol allows no more output.
func (w *Writer) Stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stopped = true
}

// Failed reports whether an error event was written.
func (w *Writer) Failed() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed
}

// Err returns the first write error, wrapped around ErrOutputClosed.
func (w *Writer) Err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.err
}

func (w *Writer) write(name string, body any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.writeLocked(name, body)
}

func (w *Writer) writeLocked(name string, body any) error {
	if w.err != nil {
		return w.err
	}
	if w.failed || w.stopped {
		return nil
	}
	var line bytes.Buffer
	enc := json.NewEncoder(&line)
	// Keep <, > and & readable; Floci parses either form.
	enc.SetEscapeHTML(false)
	// body is one of this file's event structs; a map cannot hold them without any.
	if err := enc.Encode(map[string]any{name: body}); err != nil {
		return fmt.Errorf("encode %s event: %w", name, err)
	}
	if _, err := w.w.Write(line.Bytes()); err != nil {
		w.err = fmt.Errorf("%w: %w", ErrOutputClosed, err)
		return w.err
	}
	return nil
}
