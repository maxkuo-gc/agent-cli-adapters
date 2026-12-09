// Package conversation checks a Converse body for content this version does
// not support and turns it into a system prompt and a transcript for a CLI.
package conversation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

// Prompt is what a CLI receives for one adapter call.
type Prompt struct {
	// System is the system prompt; empty when the body has no system blocks.
	System string
	// Transcript is the conversation flattened into one text, never empty.
	Transcript string
}

// transcriptPreamble opens a transcript of more than one message.
const transcriptPreamble = "Continue this conversation. Reply as the assistant to the last user message only."

// ignoredFields are accepted but have no effect: no CLI has a place for them.
// Every other field except messages and system is rejected, including the
// ones this version does not support (toolConfig, outputConfig,
// guardrailConfig, promptVariables) and fields Bedrock may add later.
var ignoredFields = map[string]bool{
	"inferenceConfig":                   true,
	"requestMetadata":                   true,
	"performanceConfig":                 true,
	"serviceTier":                       true,
	"additionalModelResponseFieldPaths": true,
}

type message struct {
	role   string
	blocks []block
}

type block struct {
	text    string
	hasText bool
}

// Build runs checks 5 to 9 of the spec's request checks on body and returns
// the prompt. A failed check is returned as a *protocol.Error of
// protocol.KindValidation.
func Build(body json.RawMessage) (Prompt, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return Prompt{}, invalid("The request is missing modelId or request.")
	}
	if err := checkFields(fields); err != nil {
		return Prompt{}, err
	}
	system, err := parseSystem(fields["system"])
	if err != nil {
		return Prompt{}, err
	}
	rawMessages, err := splitMessages(fields["messages"])
	if err != nil {
		return Prompt{}, err
	}
	messages, err := parseMessages(rawMessages)
	if err != nil {
		return Prompt{}, err
	}
	last := messages[len(messages)-1]
	if last.role != "user" {
		return Prompt{}, invalid("The last message must come from the user.")
	}
	if strings.TrimSpace(last.text()) == "" {
		return Prompt{}, invalid("The last message has no text.")
	}
	return Prompt{System: system, Transcript: transcript(messages)}, nil
}

func checkFields(fields map[string]json.RawMessage) error {
	for _, name := range sortedKeys(fields) {
		switch {
		case name == "messages" || name == "system" || ignoredFields[name]:
		case name == "additionalModelRequestFields":
			if !isNullOrEmptyObject(fields[name]) {
				return unsupported(name)
			}
		default:
			return unsupported(name)
		}
	}
	return nil
}

func parseSystem(raw json.RawMessage) (string, error) {
	if isNull(raw) {
		return "", nil
	}
	var blocks []json.RawMessage
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return "", invalid("system is not a list of system blocks.")
	}
	var texts []string
	for i, b := range blocks {
		parsed, err := parseBlock(b, fmt.Sprintf("system[%d]", i))
		if err != nil {
			return "", err
		}
		if parsed.hasText {
			texts = append(texts, parsed.text)
		}
	}
	return strings.Join(texts, "\n\n"), nil
}

// splitMessages runs check 6: messages is a non-empty array.
func splitMessages(raw json.RawMessage) ([]json.RawMessage, error) {
	var items []json.RawMessage
	if isNull(raw) || json.Unmarshal(raw, &items) != nil || len(items) == 0 {
		// Unsupported content inside malformed messages cannot be found, so
		// check 5 has nothing more to report here.
		return nil, invalid("The request has no messages.")
	}
	return items, nil
}

type rawMessage struct {
	Role    json.RawMessage   `json:"role"`
	Content []json.RawMessage `json:"content"`
}

// parseMessages finishes check 5 for message content before it runs check 7,
// so an unsupported block is reported even when a role is also wrong.
func parseMessages(items []json.RawMessage) ([]message, error) {
	decoded := make([]*rawMessage, len(items))
	for i, item := range items {
		var m rawMessage
		// content must be present and an array; null decodes to a nil slice.
		if isObject(item) && json.Unmarshal(item, &m) == nil && m.Content != nil {
			decoded[i] = &m
		}
	}
	messages := make([]message, len(items))
	for i, m := range decoded {
		if m == nil {
			continue
		}
		for j, b := range m.Content {
			parsed, err := parseBlock(b, fmt.Sprintf("messages[%d].content[%d]", i, j))
			if err != nil {
				return nil, err
			}
			messages[i].blocks = append(messages[i].blocks, parsed)
		}
	}
	for i, m := range decoded {
		if m == nil {
			return nil, invalid(fmt.Sprintf("messages[%d] is not a valid message.", i))
		}
		var role string
		if json.Unmarshal(m.Role, &role) != nil || (role != "user" && role != "assistant") {
			return nil, invalid(fmt.Sprintf("messages[%d].role must be user or assistant.", i))
		}
		messages[i].role = role
	}
	return messages, nil
}

// parseBlock accepts text and cachePoint keys and rejects every other key.
func parseBlock(raw json.RawMessage, path string) (block, error) {
	var b map[string]json.RawMessage
	if !isObject(raw) || json.Unmarshal(raw, &b) != nil {
		return block{}, invalid(path + " is not a valid content block.")
	}
	var out block
	for _, key := range sortedKeys(b) {
		switch key {
		case "text":
			if json.Unmarshal(b[key], &out.text) != nil {
				return block{}, invalid(path + " is not a valid content block.")
			}
			out.hasText = true
		case "cachePoint":
		default:
			return block{}, unsupported(path + "." + key)
		}
	}
	return out, nil
}

func (m message) text() string {
	var texts []string
	for _, b := range m.blocks {
		if b.hasText {
			texts = append(texts, b.text)
		}
	}
	return strings.Join(texts, "\n")
}

func transcript(messages []message) string {
	if len(messages) == 1 {
		return messages[0].text()
	}
	var b strings.Builder
	b.WriteString(transcriptPreamble)
	for _, m := range messages {
		b.WriteString("\n\n")
		if m.role == "user" {
			b.WriteString("User: ")
		} else {
			b.WriteString("Assistant: ")
		}
		b.WriteString(m.text())
	}
	return b.String()
}

func invalid(message string) error {
	return protocol.Errorf(protocol.KindValidation, "%s", message)
}

func unsupported(path string) error {
	return protocol.Errorf(protocol.KindValidation, "%s is not supported by agent-cli-adapters yet.", path)
}

func isNull(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null"))
}

func isObject(raw json.RawMessage) bool {
	trimmed := bytes.TrimSpace(raw)
	return len(trimmed) > 0 && trimmed[0] == '{'
}

func isNullOrEmptyObject(raw json.RawMessage) bool {
	if isNull(raw) {
		return true
	}
	var m map[string]json.RawMessage
	return json.Unmarshal(raw, &m) == nil && len(m) == 0
}

// sortedKeys makes error messages deterministic when several keys are wrong.
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}
