// Tests for Build: every rejection in the order the spec lists them, and how
// system prompts and transcripts are joined. Not tested: JSON decoding
// details that encoding/json owns.
package conversation

import (
	"errors"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

func TestBuildRejects(t *testing.T) {
	const user = `{"role":"user","content":[{"text":"hi"}]}`
	tests := []struct {
		name, body, message string
	}{
		{"toolConfig", `{"messages":[` + user + `],"toolConfig":{}}`, "toolConfig is not supported by agent-cli-adapters yet."},
		{"unknown field", `{"messages":[` + user + `],"fooConfig":1}`, "fooConfig is not supported by agent-cli-adapters yet."},
		{"thinking", `{"messages":[` + user + `],"additionalModelRequestFields":{"thinking":{}}}`, "additionalModelRequestFields is not supported by agent-cli-adapters yet."},
		{"image block", `{"messages":[{"role":"user","content":[{"text":"a"},{"image":{}}]}]}`, "messages[0].content[1].image is not supported by agent-cli-adapters yet."},
		{"image before bad role", `{"messages":[{"role":"system","content":[]},{"role":"user","content":[{"image":{}}]}]}`, "messages[1].content[0].image is not supported by agent-cli-adapters yet."},
		{"system guard", `{"system":[{"guardContent":{}}],"messages":[` + user + `]}`, "system[0].guardContent is not supported by agent-cli-adapters yet."},
		{"system not list", `{"system":"be nice","messages":[` + user + `]}`, "system is not a list of system blocks."},
		{"text not string", `{"messages":[{"role":"user","content":[{"text":1}]}]}`, "messages[0].content[0] is not a valid content block."},
		{"null block", `{"messages":[{"role":"user","content":[null]}]}`, "messages[0].content[0] is not a valid content block."},
		{"string block", `{"messages":[{"role":"user","content":["hi"]}]}`, "messages[0].content[0] is not a valid content block."},
		{"string system block", `{"system":["be nice"],"messages":[` + user + `]}`, "system[0] is not a valid content block."},
		{"no content", `{"messages":[{"role":"user"}]}`, "messages[0] is not a valid message."},
		{"null content", `{"messages":[{"role":"user","content":null}]}`, "messages[0] is not a valid message."},
		{"no messages", `{}`, "The request has no messages."},
		{"empty messages", `{"messages":[]}`, "The request has no messages."},
		{"message not object", `{"messages":["hi"]}`, "messages[0] is not a valid message."},
		{"bad role", `{"messages":[{"role":"system","content":[]},` + user + `]}`, "messages[0].role must be user or assistant."},
		{"last from assistant", `{"messages":[` + user + `,{"role":"assistant","content":[{"text":"ok"}]}]}`, "The last message must come from the user."},
		{"last without text", `{"messages":[{"role":"user","content":[{"cachePoint":{}}]}]}`, "The last message has no text."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Build([]byte(tt.body), false)
			var e *protocol.Error
			if !errors.As(err, &e) || e.Kind != protocol.KindValidation || e.Message != tt.message {
				t.Errorf("Build() error = %v, want validation: %s", err, tt.message)
			}
		})
	}
}

func TestBuild(t *testing.T) {
	tests := []struct {
		name, body, system, transcript string
	}{
		{
			"one message, two blocks, ignored fields",
			`{"messages":[{"role":"user","content":[{"text":"a"},{"cachePoint":{}},{"text":"b"}]}],"inferenceConfig":{"maxTokens":5},"additionalModelRequestFields":{}}`,
			"", "a\nb",
		},
		{
			"system blocks",
			`{"system":[{"text":"one"},{"cachePoint":{}},{"text":"two"}],"messages":[{"role":"user","content":[{"text":"hi"}]}]}`,
			"one\n\ntwo", "hi",
		},
		{
			"history",
			`{"messages":[{"role":"user","content":[{"text":"q1"}]},{"role":"assistant","content":[{"text":"a1"}]},{"role":"user","content":[{"text":"q2"}]}]}`,
			"", "Continue this conversation. Reply as the assistant to the last user message only.\n\nUser: q1\n\nAssistant: a1\n\nUser: q2",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Build([]byte(tt.body), false)
			if err != nil {
				t.Fatal(err)
			}
			if got.System != tt.system || got.Transcript != tt.transcript {
				t.Errorf("Build() = %+v, want system %q transcript %q", got, tt.system, tt.transcript)
			}
		})
	}
}
