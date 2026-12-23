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

type toolUseStart struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
	Start             struct {
		ToolUse struct {
			ToolUseID string `json:"toolUseId"`
			Name      string `json:"name"`
		} `json:"toolUse"`
	} `json:"start"`
}

type toolUseDelta struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
	Delta             struct {
		ToolUse struct {
			Input string `json:"input"`
		} `json:"toolUse"`
	} `json:"delta"`
}

type blockStop struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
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
	// Fields is set only when a stop sequence ended the answer.
	Fields *stopFields `json:"additionalModelResponseFields,omitempty"`
}

type stopFields struct {
	StopSequence string `json:"stop_sequence"`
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

	// block is the index of the open content block, or of the next one.
	block int
	// textOpen is true after a text delta: Floci closes a text block by itself
	// at the end, but not before another block.
	textOpen bool
}

// NewWriter returns a Writer that writes events to w.
func NewWriter(w io.Writer) *Writer {
	return &Writer{w: w}
}

// TextDelta writes a contentBlockDelta event with one piece of answer text.
func (w *Writer) TextDelta(text string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	body := textDelta{ContentBlockIndex: w.block}
	body.Delta.Text = text
	w.textOpen = true
	return w.writeLocked("contentBlockDelta", body)
}

// ToolUseStart opens a content block for a call to one of the caller's tools,
// after closing an open text block. Write its input with ToolUseInput and end
// it with ToolUseStop.
func (w *Writer) ToolUseStart(id, name string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.textOpen {
		if err := w.closeBlockLocked(); err != nil {
			return err
		}
	}
	body := toolUseStart{ContentBlockIndex: w.block}
	body.Start.ToolUse.ToolUseID, body.Start.ToolUse.Name = id, name
	return w.writeLocked("contentBlockStart", body)
}

// ToolUseInput writes one piece of the open tool call's input. The pieces
// together are the text of a JSON object.
func (w *Writer) ToolUseInput(fragment string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	body := toolUseDelta{ContentBlockIndex: w.block}
	body.Delta.ToolUse.Input = fragment
	return w.writeLocked("contentBlockDelta", body)
}

// ToolUseStop ends the open tool call.
func (w *Writer) ToolUseStop() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeBlockLocked()
}

func (w *Writer) closeBlockLocked() error {
	err := w.writeLocked("contentBlockStop", blockStop{ContentBlockIndex: w.block})
	w.block++
	w.textOpen = false
	return err
}

// MessageStop writes the messageStop event that ends a successful answer. An
// empty reason is written as end_turn, for a CLI that reports none.
func (w *Writer) MessageStop(reason StopReason) error {
	if reason == "" {
		reason = StopEndTurn
	}
	return w.write("messageStop", messageStop{StopReason: reason})
}

// MessageStopSequence writes the messageStop event for an answer that ended at
// a stop sequence, naming the sequence. Floci fills InvokeModel's stop_sequence
// from it; nothing else could tell which of several sequences matched.
func (w *Writer) MessageStopSequence(sequence string) error {
	return w.write("messageStop", messageStop{StopReason: StopSequence, Fields: &stopFields{StopSequence: sequence}})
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
