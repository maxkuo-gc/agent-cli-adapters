package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

type messageStop struct {
	StopReason string `json:"stopReason"`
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
// After an error event, or after a write fails, nothing more is written.
type Writer struct {
	w      io.Writer
	err    error
	failed bool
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

// MessageStop writes the messageStop event that ends a successful answer.
func (w *Writer) MessageStop() error {
	return w.write("messageStop", messageStop{StopReason: "end_turn"})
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
	if w.failed {
		return e
	}
	// A failed write is kept in w.err; the error event is the result either way.
	_ = w.write("error", errorBody{Kind: e.Kind, Message: e.Message})
	w.failed = true
	return e
}

// Failed reports whether an error event was written.
func (w *Writer) Failed() bool {
	return w.failed
}

// Err returns the first write error, wrapped around ErrOutputClosed.
func (w *Writer) Err() error {
	return w.err
}

func (w *Writer) write(name string, body any) error {
	if w.err != nil {
		return w.err
	}
	if w.failed {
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
