// Tests for Writer: one line per event, nothing after an error event, and
// nothing after a failed write. The JSON shape of each event is checked by
// the conformance suite.
package protocol

import (
	"bytes"
	"errors"
	"testing"
)

func TestWriterStopsAfterError(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	if err := w.TextDelta("a <b> & c"); err != nil {
		t.Fatal(err)
	}
	e := Errorf(KindThrottling, "limit %d", 1)
	if got := w.Fail(e); got != e {
		t.Errorf("Fail() = %v, want the same error", got)
	}
	_ = w.Fail(Errorf(KindInternal, "second"))
	if err := w.MessageStop(StopEndTurn); err != nil {
		t.Errorf("MessageStop() after Fail = %v, want nil", err)
	}
	want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"a <b> & c"}}}
{"error":{"kind":"throttling","message":"limit 1"}}
`
	if buf.String() != want {
		t.Errorf("output =\n%s\nwant\n%s", buf.String(), want)
	}
	if !w.Failed() || e.Error() != "throttling: limit 1" {
		t.Errorf("Failed() = %v, Error() = %q", w.Failed(), e.Error())
	}
}

type brokenWriter struct{ writes int }

func (b *brokenWriter) Write(p []byte) (int, error) {
	b.writes++
	return 0, errors.New("broken pipe")
}

func TestWriterRemembersWriteFailure(t *testing.T) {
	b := &brokenWriter{}
	w := NewWriter(b)
	if err := w.Metadata(1, 2); !errors.Is(err, ErrOutputClosed) {
		t.Fatalf("Metadata() error = %v, want ErrOutputClosed", err)
	}
	if err := w.TextDelta("x"); !errors.Is(err, ErrOutputClosed) || b.writes != 1 {
		t.Errorf("second write: error %v after %d writes, want ErrOutputClosed after 1", err, b.writes)
	}
	if !errors.Is(w.Err(), ErrOutputClosed) {
		t.Errorf("Err() = %v", w.Err())
	}
}

func TestWriterMessageStopReason(t *testing.T) {
	tests := []struct {
		reason StopReason
		want   string
	}{
		{StopEndTurn, "end_turn"},
		{StopToolUse, "tool_use"},
		{StopMaxTokens, "max_tokens"},
		{StopSequence, "stop_sequence"},
		{StopGuardrailIntervened, "guardrail_intervened"},
		{StopContentFiltered, "content_filtered"},
		{StopContextWindowExceeded, "model_context_window_exceeded"},
		// An adapter that has no stop reason to report gets the default.
		{"", "end_turn"},
	}
	for _, tt := range tests {
		t.Run(tt.want+"/"+string(tt.reason), func(t *testing.T) {
			var buf bytes.Buffer
			if err := NewWriter(&buf).MessageStop(tt.reason); err != nil {
				t.Fatal(err)
			}
			want := `{"messageStop":{"stopReason":"` + tt.want + `"}}` + "\n"
			if buf.String() != want {
				t.Errorf("output = %q, want %q", buf.String(), want)
			}
		})
	}
}

func TestWriterToolUse(t *testing.T) {
	var buf bytes.Buffer
	w := NewWriter(&buf)
	for _, err := range []error{
		w.TextDelta("Let me "), w.TextDelta("check."),
		w.ToolUseStart("a1", "get_weather"), w.ToolUseInput(`{"city":`), w.ToolUseInput(`"Taipei"}`), w.ToolUseStop(),
		w.ToolUseStart("a2", "get_time"), w.ToolUseInput("{}"), w.ToolUseStop(),
		w.TextDelta("after"), w.MessageStop(StopToolUse),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Let me "}}}
{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"check."}}}
{"contentBlockStop":{"contentBlockIndex":0}}
{"contentBlockStart":{"contentBlockIndex":1,"start":{"toolUse":{"toolUseId":"a1","name":"get_weather"}}}}
{"contentBlockDelta":{"contentBlockIndex":1,"delta":{"toolUse":{"input":"{\"city\":"}}}}
{"contentBlockDelta":{"contentBlockIndex":1,"delta":{"toolUse":{"input":"\"Taipei\"}"}}}}
{"contentBlockStop":{"contentBlockIndex":1}}
{"contentBlockStart":{"contentBlockIndex":2,"start":{"toolUse":{"toolUseId":"a2","name":"get_time"}}}}
{"contentBlockDelta":{"contentBlockIndex":2,"delta":{"toolUse":{"input":"{}"}}}}
{"contentBlockStop":{"contentBlockIndex":2}}
{"contentBlockDelta":{"contentBlockIndex":3,"delta":{"text":"after"}}}
{"messageStop":{"stopReason":"tool_use"}}
`
	if buf.String() != want {
		t.Errorf("output =\n%s\nwant\n%s", buf.String(), want)
	}
}

// A tool call that comes first takes index 0 and closes nothing before it.
func TestWriterToolUseFirst(t *testing.T) {
	var buf bytes.Buffer
	if err := NewWriter(&buf).ToolUseStart("a1", "x"); err != nil {
		t.Fatal(err)
	}
	want := `{"contentBlockStart":{"contentBlockIndex":0,"start":{"toolUse":{"toolUseId":"a1","name":"x"}}}}` + "\n"
	if buf.String() != want {
		t.Errorf("output = %s, want %s", buf.String(), want)
	}
}
