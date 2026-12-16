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
	// Transcript is the conversation flattened into one text. It has no tool
	// calls or results, so it is not enough when HasToolHistory is true.
	Transcript string
	// Messages is the conversation as the caller sent it, without cachePoint
	// blocks. The last message is the user's.
	Messages []Message
	// Tools are the caller's tools; nil when the body has no toolConfig.
	Tools []Tool
	// Choice is the caller's toolChoice.
	Choice Choice
}

// Message is one message of the conversation.
type Message struct {
	// Role is "user" or "assistant".
	Role   string
	Blocks []Block
}

// Block is one content block: a tool call, a tool result, or else text.
type Block struct {
	Text       string
	ToolUse    *ToolUse
	ToolResult *ToolResult
}

// HasToolHistory reports whether the conversation has tool calls or results.
func (p Prompt) HasToolHistory() bool {
	for _, m := range p.Messages {
		if len(m.toolUseIDs())+len(m.toolResultIDs()) > 0 {
			return true
		}
	}
	return false
}

// transcriptPreamble opens a transcript of more than one message.
const transcriptPreamble = "Continue this conversation. Reply as the assistant to the last user message only."

// ignoredFields are accepted but have no effect: no CLI has a place for them.
// Every other field except messages, system and toolConfig is rejected,
// including the ones this version does not support (outputConfig,
// guardrailConfig, promptVariables) and fields Bedrock may add later.
var ignoredFields = map[string]bool{
	"inferenceConfig":                   true,
	"requestMetadata":                   true,
	"performanceConfig":                 true,
	"serviceTier":                       true,
	"additionalModelResponseFieldPaths": true,
}

// Build runs checks 5 to 9a of the spec's request checks on body and returns
// the prompt. With allowTools false, toolConfig and tool history are rejected
// as not supported. A failed check is returned as a *protocol.Error of
// protocol.KindValidation.
func Build(body json.RawMessage, allowTools bool) (Prompt, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(body, &fields); err != nil {
		return Prompt{}, invalid("The request is missing modelId or request.")
	}
	if err := checkFields(fields, allowTools); err != nil {
		return Prompt{}, err
	}
	system, err := parseSystem(fields["system"])
	if err != nil {
		return Prompt{}, err
	}
	tools, choice, err := parseToolConfig(fields["toolConfig"])
	if err != nil {
		return Prompt{}, err
	}
	rawMessages, err := splitMessages(fields["messages"])
	if err != nil {
		return Prompt{}, err
	}
	messages, err := parseMessages(rawMessages, allowTools)
	if err != nil {
		return Prompt{}, err
	}
	last := messages[len(messages)-1]
	if last.Role != "user" {
		return Prompt{}, invalid("The last message must come from the user.")
	}
	if strings.TrimSpace(last.Text()) == "" && len(last.toolResultIDs()) == 0 {
		return Prompt{}, invalid("The last message has no text.")
	}
	if err := checkToolHistory(messages, len(tools) > 0); err != nil {
		return Prompt{}, err
	}
	return Prompt{System: system, Transcript: transcript(messages), Messages: messages, Tools: tools, Choice: choice}, nil
}

func checkFields(fields map[string]json.RawMessage, allowTools bool) error {
	for _, name := range sortedKeys(fields) {
		switch {
		case name == "messages" || name == "system" || ignoredFields[name]:
		case name == "toolConfig" && allowTools:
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
		parsed, ok, err := parseBlock(b, fmt.Sprintf("system[%d]", i), false)
		if err != nil {
			return "", err
		}
		if ok {
			texts = append(texts, parsed.Text)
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
func parseMessages(items []json.RawMessage, allowTools bool) ([]Message, error) {
	decoded := make([]*rawMessage, len(items))
	for i, item := range items {
		var m rawMessage
		// content must be present and an array; null decodes to a nil slice.
		if isObject(item) && json.Unmarshal(item, &m) == nil && m.Content != nil {
			decoded[i] = &m
		}
	}
	messages := make([]Message, len(items))
	// paths[i][k] is the index in content of messages[i].Blocks[k].
	paths := make([][]int, len(items))
	for i, m := range decoded {
		if m == nil {
			continue
		}
		for j, b := range m.Content {
			parsed, ok, err := parseBlock(b, fmt.Sprintf("messages[%d].content[%d]", i, j), allowTools)
			if err != nil {
				return nil, err
			}
			if ok {
				messages[i].Blocks = append(messages[i].Blocks, parsed)
				paths[i] = append(paths[i], j)
			}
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
		messages[i].Role = role
		for k, b := range messages[i].Blocks {
			if (b.ToolUse != nil && role != "assistant") || (b.ToolResult != nil && role != "user") {
				return nil, invalidBlock(fmt.Sprintf("messages[%d].content[%d]", i, paths[i][k]))
			}
		}
	}
	return messages, nil
}

// parseBlock accepts text and cachePoint keys, with allowTools also toolUse and
// toolResult, and rejects every other key. It returns false for a block that
// only has a cachePoint.
func parseBlock(raw json.RawMessage, path string, allowTools bool) (Block, bool, error) {
	var b map[string]json.RawMessage
	if !isObject(raw) || json.Unmarshal(raw, &b) != nil {
		return Block{}, false, invalidBlock(path)
	}
	var out Block
	var err error
	kinds := 0
	for _, key := range sortedKeys(b) {
		switch {
		case key == "text":
			if json.Unmarshal(b[key], &out.Text) != nil {
				return Block{}, false, invalidBlock(path)
			}
			kinds++
		case key == "cachePoint":
		case key == "toolUse" && allowTools:
			if out.ToolUse, err = parseToolUse(b[key], path); err != nil {
				return Block{}, false, err
			}
			kinds++
		case key == "toolResult" && allowTools:
			if out.ToolResult, err = parseToolResult(b[key], path); err != nil {
				return Block{}, false, err
			}
			kinds++
		default:
			return Block{}, false, unsupported(path + "." + key)
		}
	}
	if kinds > 1 {
		return Block{}, false, invalidBlock(path)
	}
	return out, kinds == 1, nil
}

// Text returns the message's text blocks, joined with newlines.
func (m Message) Text() string {
	var texts []string
	for _, b := range m.Blocks {
		if b.ToolUse == nil && b.ToolResult == nil {
			texts = append(texts, b.Text)
		}
	}
	return strings.Join(texts, "\n")
}

func transcript(messages []Message) string {
	if len(messages) == 1 {
		return messages[0].Text()
	}
	var b strings.Builder
	b.WriteString(transcriptPreamble)
	for _, m := range messages {
		b.WriteString("\n\n")
		if m.Role == "user" {
			b.WriteString("User: ")
		} else {
			b.WriteString("Assistant: ")
		}
		b.WriteString(m.Text())
	}
	return b.String()
}

func invalid(message string) error {
	return protocol.Errorf(protocol.KindValidation, "%s", message)
}

func invalidBlock(path string) error {
	return invalid(path + " is not a valid content block.")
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
