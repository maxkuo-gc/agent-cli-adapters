// Tests for ReadCall: each of the request checks it owns, in order, and the
// way it quotes what it received. Valid calls are covered end to end by the
// conformance suite.
package protocol

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func TestReadCall(t *testing.T) {
	const body = `"modelId":"m","request":{"messages":[]}`
	tests := []struct {
		name    string
		input   string
		kind    Kind
		message string
	}{
		{"not JSON", `hello`, KindValidation, "The request on standard input is not a JSON object."},
		{"array", `[1]`, KindValidation, "The request on standard input is not a JSON object."},
		{"empty", ``, KindValidation, "The request on standard input is not a JSON object."},
		{"version missing", `{"operation":"Converse",` + body + `}`, KindValidation, "Unsupported protocolVersion missing; this adapter supports 1."},
		{"version 2", `{"protocolVersion":2,"operation":"Converse",` + body + `}`, KindValidation, "Unsupported protocolVersion 2; this adapter supports 1."},
		{"version string", `{"protocolVersion":"1","operation":"Converse",` + body + `}`, KindValidation, `Unsupported protocolVersion "1"; this adapter supports 1.`},
		{"version float", `{"protocolVersion":1.0,"operation":"Converse",` + body + `}`, KindValidation, "Unsupported protocolVersion 1.0; this adapter supports 1."},
		{"unknown operation", `{"protocolVersion":1,"operation":"InvokeModel",` + body + `}`, KindValidation, `Unsupported operation "InvokeModel"; expected Converse or ConverseStream.`},
		{"long operation is cut", `{"protocolVersion":1,"operation":"` + strings.Repeat("x", 60) + `",` + body + `}`, KindValidation, `Unsupported operation "` + strings.Repeat("x", 39) + `...; expected Converse or ConverseStream.`},
		{"no model", `{"protocolVersion":1,"operation":"Converse","request":{}}`, KindValidation, "The request is missing modelId or request."},
		{"request not object", `{"protocolVersion":1,"operation":"Converse","modelId":"m","request":[]}`, KindValidation, "The request is missing modelId or request."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ReadCall(strings.NewReader(tt.input))
			var e *Error
			if !errors.As(err, &e) || e.Kind != tt.kind || e.Message != tt.message {
				t.Errorf("ReadCall() error = %v, want %s: %s", err, tt.kind, tt.message)
			}
		})
	}
}

func TestReadCallValid(t *testing.T) {
	call, err := ReadCall(strings.NewReader(`{"protocolVersion":1,"operation":"ConverseStream","requestId":"r-1","modelId":"m","request":{"messages":[]}}`))
	if err != nil {
		t.Fatal(err)
	}
	if call.Operation != OperationConverseStream || call.RequestID != "r-1" || call.ModelID != "m" || string(call.Request) != `{"messages":[]}` {
		t.Errorf("ReadCall() = %+v", call)
	}
}

func TestReadCallReadError(t *testing.T) {
	_, err := ReadCall(iotest.ErrReader(errors.New("boom")))
	var e *Error
	if !errors.As(err, &e) || e.Kind != KindInternal {
		t.Errorf("ReadCall() error = %v, want an internal error", err)
	}
}

func TestReadCallProfileModelIDs(t *testing.T) {
	const head = `{"protocolVersion":1,"operation":"Converse","modelId":"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE","request":{"messages":[]}`
	tests := []struct {
		name  string
		input string
		want  []string
	}{
		{"one model", head + `,"profileModelIds":["anthropic.claude-sonnet-5-5"]}`, []string{"anthropic.claude-sonnet-5-5"}},
		{"in order, repeats kept", head + `,"profileModelIds":["anthropic.claude-opus-5-5","anthropic.claude-haiku-5-5","anthropic.claude-opus-5-5"]}`,
			[]string{"anthropic.claude-opus-5-5", "anthropic.claude-haiku-5-5", "anthropic.claude-opus-5-5"}},
		{"absent", head + `}`, nil},
		{"null", head + `,"profileModelIds":null}`, nil},
		{"empty", head + `,"profileModelIds":[]}`, nil},
		{"not an array", head + `,"profileModelIds":"anthropic.claude-sonnet-5-5"}`, nil},
		{"not strings", head + `,"profileModelIds":[1]}`, nil},
		{"unknown fields tolerated", head + `,"profileModelIds":["anthropic.claude-sonnet-5-5"],"futureField":{"x":1}}`, []string{"anthropic.claude-sonnet-5-5"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			call, err := ReadCall(strings.NewReader(tt.input))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(call.ProfileModelIDs, tt.want) || (tt.want == nil && call.ProfileModelIDs != nil) {
				t.Errorf("ProfileModelIDs = %#v, want %#v", call.ProfileModelIDs, tt.want)
			}
		})
	}
}
