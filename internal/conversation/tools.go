package conversation

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Tool is a tool the caller defines in toolConfig. The caller runs it; the
// adapter and the CLI never do.
type Tool struct {
	Name        string
	Description string
	// InputSchema is the JSON object in inputSchema.json, unchanged.
	InputSchema json.RawMessage
}

// Choice is the caller's toolChoice.
type Choice struct {
	// Required is true for any and tool: the model has to call a tool.
	Required bool
	// Name is the tool that has to be called, for tool only.
	Name string
}

// ToolUse is a tool call from an earlier turn.
type ToolUse struct {
	ID, Name string
	// Input is a JSON object, unchanged.
	Input json.RawMessage
}

// ToolResult is the caller's result for a ToolUse.
type ToolResult struct {
	ID string
	// Text is the content blocks joined with newlines: text as it is, json as
	// its JSON text.
	Text    string
	IsError bool
}

// The messages in this file without "is not supported" or "is not a valid" are
// Bedrock's own, as measured on AWS (floci-io/floci#11251).
const (
	noToolConfig   = "The toolConfig field must be defined when using toolUse and toolResult content blocks."
	badToolConfig  = "toolConfig is not a valid tool configuration."
	maxToolNameLen = 64
)

var toolName = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// parseToolConfig returns the caller's tools and choice. A null or missing
// toolConfig has no tools.
func parseToolConfig(raw json.RawMessage) ([]Tool, Choice, error) {
	if isNull(raw) {
		return nil, Choice{}, nil
	}
	fields, err := toolObject(raw, "toolConfig", "tools", "toolChoice")
	if err != nil {
		return nil, Choice{}, err
	}
	var items []json.RawMessage
	if isNull(fields["tools"]) || json.Unmarshal(fields["tools"], &items) != nil {
		return nil, Choice{}, invalid(badToolConfig)
	}
	var tools []Tool
	for i, item := range items {
		path := fmt.Sprintf("toolConfig.tools[%d]", i)
		entry, err := toolObject(item, path, "toolSpec", "cachePoint")
		if err != nil {
			return nil, Choice{}, err
		}
		if len(entry) != 1 {
			return nil, Choice{}, invalid(badToolConfig)
		}
		spec, ok := entry["toolSpec"]
		if !ok {
			continue
		}
		tool, err := parseToolSpec(spec, path+".toolSpec", i)
		if err != nil {
			return nil, Choice{}, err
		}
		if slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == tool.Name }) {
			return nil, Choice{}, invalid(fmt.Sprintf("The tool %s is already defined at toolConfig.tools.%d.", tool.Name, i))
		}
		tools = append(tools, tool)
	}
	if len(tools) == 0 {
		// Empty, or nothing but cachePoint.
		return nil, Choice{}, invalid("The provided request is not valid")
	}
	choice, err := parseToolChoice(fields["toolChoice"], tools)
	return tools, choice, err
}

func parseToolSpec(raw json.RawMessage, path string, index int) (Tool, error) {
	fields, err := toolObject(raw, path, "name", "description", "inputSchema", "strict")
	if err != nil {
		return Tool{}, err
	}
	var tool Tool
	if !isString(fields["name"], &tool.Name) {
		return Tool{}, invalid(badToolConfig)
	}
	if raw, ok := fields["description"]; ok && !isNull(raw) && !isString(raw, &tool.Description) {
		return Tool{}, invalid(badToolConfig)
	}
	schema, err := toolObject(fields["inputSchema"], path+".inputSchema", "json")
	if err != nil {
		return Tool{}, err
	}
	if !isObject(schema["json"]) {
		return Tool{}, invalid(badToolConfig)
	}
	tool.InputSchema = schema["json"]
	// Neither CLI can promise that the input follows the schema, so strict is
	// refused rather than ignored.
	var strict bool
	if raw, ok := fields["strict"]; ok && !isNull(raw) && json.Unmarshal(raw, &strict) != nil {
		return Tool{}, invalid(badToolConfig)
	}
	if strict {
		return Tool{}, unsupported(path + ".strict")
	}
	constraint := ""
	switch {
	case !toolName.MatchString(tool.Name):
		constraint = "Member must satisfy regular expression pattern: [a-zA-Z0-9_-]+"
	case len(tool.Name) > maxToolNameLen:
		constraint = fmt.Sprintf("Member must have length less than or equal to %d", maxToolNameLen)
	}
	if constraint != "" {
		return Tool{}, invalid(fmt.Sprintf(
			"1 validation error detected: Value '%s' at 'toolConfig.tools.%d.member.toolSpec.name' failed to satisfy constraint: %s",
			tool.Name, index+1, constraint))
	}
	return tool, nil
}

func parseToolChoice(raw json.RawMessage, tools []Tool) (Choice, error) {
	if isNull(raw) {
		return Choice{}, nil
	}
	fields, err := toolObject(raw, "toolConfig.toolChoice", "auto", "any", "tool")
	if err != nil {
		return Choice{}, err
	}
	if len(fields) != 1 {
		return Choice{}, invalid(badToolConfig)
	}
	if _, ok := fields["auto"]; ok {
		return Choice{}, nil
	}
	if _, ok := fields["any"]; ok {
		return Choice{Required: true}, nil
	}
	named, err := toolObject(fields["tool"], "toolConfig.toolChoice.tool", "name")
	if err != nil {
		return Choice{}, err
	}
	choice := Choice{Required: true}
	if !isString(named["name"], &choice.Name) {
		return Choice{}, invalid(badToolConfig)
	}
	if !slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == choice.Name }) {
		return Choice{}, invalid(fmt.Sprintf("The tool %s at toolConfig.toolChoice.name is not defined in tools.", choice.Name))
	}
	return choice, nil
}

// toolObject decodes an object inside toolConfig and rejects keys other than
// known. An unknown key is reported before anything missing: it may be a newer
// way to say the same thing.
func toolObject(raw json.RawMessage, path string, known ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if !isObject(raw) || json.Unmarshal(raw, &fields) != nil {
		return nil, invalid(badToolConfig)
	}
	for _, key := range sortedKeys(fields) {
		if !slices.Contains(known, key) {
			return nil, unsupported(path + "." + key)
		}
	}
	return fields, nil
}

// parseToolUse parses a toolUse value. path is the path of its content block.
func parseToolUse(raw json.RawMessage, path string) (*ToolUse, error) {
	fields, err := blockObject(raw, path, "toolUse", "toolUseId", "name", "input")
	if err != nil {
		return nil, err
	}
	var use ToolUse
	if !isString(fields["toolUseId"], &use.ID) || !isString(fields["name"], &use.Name) || !isObject(fields["input"]) {
		return nil, invalidBlock(path)
	}
	use.Input = fields["input"]
	return &use, nil
}

// parseToolResult parses a toolResult value. path is the path of its content block.
func parseToolResult(raw json.RawMessage, path string) (*ToolResult, error) {
	fields, err := blockObject(raw, path, "toolResult", "toolUseId", "content", "status")
	if err != nil {
		return nil, err
	}
	var result ToolResult
	var content []json.RawMessage
	if !isString(fields["toolUseId"], &result.ID) || isNull(fields["content"]) || json.Unmarshal(fields["content"], &content) != nil {
		return nil, invalidBlock(path)
	}
	var texts []string
	for i, item := range content {
		part, err := blockObject(item, path, fmt.Sprintf("toolResult.content[%d]", i), "text", "json")
		if err != nil {
			return nil, err
		}
		if len(part) != 1 {
			return nil, invalidBlock(path)
		}
		text := string(part["json"])
		if raw, ok := part["text"]; ok && !isString(raw, &text) {
			return nil, invalidBlock(path)
		}
		texts = append(texts, text)
	}
	result.Text = strings.Join(texts, "\n")
	if raw, ok := fields["status"]; ok && !isNull(raw) {
		var status string
		if !isString(raw, &status) || (status != "success" && status != "error") {
			return nil, invalidBlock(path)
		}
		result.IsError = status == "error"
	}
	return &result, nil
}

// blockObject decodes an object inside the content block at path and rejects
// keys other than known.
func blockObject(raw json.RawMessage, path, name string, known ...string) (map[string]json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if !isObject(raw) || json.Unmarshal(raw, &fields) != nil {
		return nil, invalidBlock(path)
	}
	for _, key := range sortedKeys(fields) {
		if !slices.Contains(known, key) {
			return nil, unsupported(path + "." + name + "." + key)
		}
	}
	return fields, nil
}

// checkToolHistory runs check 9a: every toolUse is answered in the next
// message. Neither CLI reports a call without its result; the model then
// repeats the call or says it was aborted.
func checkToolHistory(messages []Message, hasTools bool) error {
	for _, m := range messages {
		if len(m.toolUseIDs())+len(m.toolResultIDs()) > 0 && !hasTools {
			return invalid(noToolConfig)
		}
	}
	var asked []string
	for i, m := range messages {
		answered := m.toolResultIDs()
		if len(answered) > len(asked) {
			return invalid(fmt.Sprintf("The number of toolResult blocks at messages.%d.content exceeds the number of toolUse blocks of previous turn.", i))
		}
		if missing := without(asked, answered); len(missing) > 0 {
			text := fmt.Sprintf("Expected toolResult blocks at messages.%d.content for the following Ids: %s", i, strings.Join(missing, ", "))
			if unknown := without(answered, asked); len(unknown) > 0 {
				text += ", but found: " + strings.Join(unknown, ", ")
			}
			return invalid(text)
		}
		asked = m.toolUseIDs()
	}
	return nil
}

func (m Message) toolUseIDs() []string {
	var ids []string
	for _, b := range m.Blocks {
		if b.ToolUse != nil {
			ids = append(ids, b.ToolUse.ID)
		}
	}
	return ids
}

func (m Message) toolResultIDs() []string {
	var ids []string
	for _, b := range m.Blocks {
		if b.ToolResult != nil {
			ids = append(ids, b.ToolResult.ID)
		}
	}
	return ids
}

// without returns the values of a that are not in b, in order.
func without(a, b []string) []string {
	var out []string
	for _, v := range a {
		if !slices.Contains(b, v) {
			out = append(out, v)
		}
	}
	return out
}

// isString reports whether raw is a JSON string, and stores it in out.
func isString(raw json.RawMessage, out *string) bool {
	return !isNull(raw) && json.Unmarshal(raw, out) == nil
}
