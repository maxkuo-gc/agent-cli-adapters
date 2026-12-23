package codex

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

// toolTurnWait is how long to wait for rawResponse/completed after the last
// tool call. It only runs out when the upstream connection breaks after a call:
// codex-cli 0.170.0 to 0.178.0 then send nothing and wait for the tool's result.
var toolTurnWait = 10 * time.Second

// dynamicTool is one of the caller's tools in thread/start.
type dynamicTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"inputSchema"`
}

type injectItemsParams struct {
	ThreadID string         `json:"threadId"`
	Items    []responseItem `json:"items"`
}

// responseItem is a message, function_call or function_call_output item of the
// Responses API.
type responseItem struct {
	Type      string        `json:"type"`
	Role      string        `json:"role,omitempty"`
	Content   []contentPart `json:"content,omitempty"`
	Name      string        `json:"name,omitempty"`
	Arguments string        `json:"arguments,omitempty"`
	CallID    string        `json:"call_id,omitempty"`
	Output    *string       `json:"output,omitempty"`
}

type contentPart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

func dynamicTools(tools []conversation.Tool) []dynamicTool {
	out := make([]dynamicTool, len(tools))
	for i, t := range tools {
		out[i] = dynamicTool{Type: "function", Name: t.Name, Description: t.Description, InputSchema: t.InputSchema}
	}
	return out
}

// replay returns the items for thread/inject_items: everything but the text of
// the last message, which starts the turn.
func replay(messages []conversation.Message) []responseItem {
	var items []responseItem
	for i, m := range messages {
		for _, b := range m.Blocks {
			switch {
			case b.ToolUse != nil:
				items = append(items, responseItem{Type: "function_call", Name: b.ToolUse.Name, Arguments: string(b.ToolUse.Input), CallID: b.ToolUse.ID})
			case b.ToolResult != nil:
				output := b.ToolResult.Text
				if b.ToolResult.IsError {
					// The item has no field that marks an error.
					output = "Error: " + output
				}
				items = append(items, responseItem{Type: "function_call_output", CallID: b.ToolResult.ID, Output: &output})
			case i == len(messages)-1 || strings.TrimSpace(b.Text) == "":
			case m.Role == "assistant":
				items = append(items, responseItem{Type: "message", Role: m.Role, Content: []contentPart{{Type: "output_text", Text: b.Text}}})
			default:
				items = append(items, responseItem{Type: "message", Role: m.Role, Content: []contentPart{{Type: "input_text", Text: b.Text}}})
			}
		}
	}
	return items
}

// toolTurn follows the tool calls of one turn.
type toolTurn struct {
	// seen has the IDs of replayed calls, which come back as new raw items, and
	// of the calls already written.
	seen  map[string]bool
	calls int
	// deadline ends the run toolTurnWait after the last call.
	deadline *time.Timer
}

// rawItem handles rawResponseItem/completed: a function_call the model made.
//
// The calls are read here and not from item/tool/call, because that request can
// arrive after rawResponse/completed, and Codex does not send it for a call it
// rejects itself.
func (s *session) rawItem(ctx context.Context, params json.RawMessage) (bool, error) {
	var p struct {
		Item struct {
			Type      string `json:"type"`
			Name      string `json:"name"`
			Arguments string `json:"arguments"`
			CallID    string `json:"call_id"`
		} `json:"item"`
	}
	if json.Unmarshal(params, &p) != nil || p.Item.Type != "function_call" || s.tools.seen[p.Item.CallID] {
		return false, nil
	}
	return s.toolCall(ctx, p.Item.CallID, p.Item.Name, p.Item.Arguments)
}

// rawResponseCompleted ends the turn once the model has made tool calls. Codex
// waits for their results now and will not send turn/completed.
func (s *session) rawResponseCompleted(ctx context.Context, params json.RawMessage) (bool, error) {
	if s.tools.calls == 0 {
		return false, nil
	}
	var p struct {
		Usage *tokenUsage `json:"usage"`
	}
	if json.Unmarshal(params, &p) == nil {
		s.usage = p.Usage
	}
	return true, s.end(ctx, protocol.StopToolUse)
}

// toolCallRequest handles item/tool/call. It is never answered: the caller runs
// its tools. A call without a raw item means this Codex no longer sends them,
// and then there is no telling whether more calls follow.
func (s *session) toolCallRequest(ctx context.Context, params json.RawMessage) (bool, error) {
	var p struct {
		CallID    string          `json:"callId"`
		Tool      string          `json:"tool"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if json.Unmarshal(params, &p) != nil || s.tools.seen[p.CallID] {
		return false, nil
	}
	s.req.Logger.LogAttrs(ctx, slog.LevelWarn, "codex_raw_events_missing", slog.String("cli", info.Name))
	if done, err := s.toolCall(ctx, p.CallID, p.Tool, string(p.Arguments)); done || err != nil {
		return true, err
	}
	s.usage = nil
	return true, s.end(ctx, protocol.StopToolUse)
}

// toolCall writes one tool call.
func (s *session) toolCall(ctx context.Context, id, name, arguments string) (bool, error) {
	if problem := adapter.CheckToolCall(info, s.req.Prompt, name); problem != nil {
		return true, s.fail(ctx, problem)
	}
	var object map[string]json.RawMessage
	if json.Unmarshal([]byte(arguments), &object) != nil || object == nil {
		return true, s.fail(ctx, protocol.Errorf(protocol.KindModelError,
			"%s failed: it called a tool with input that is not a JSON object.", info.DisplayName))
	}
	if done, err := s.flush(ctx); done || err != nil {
		return true, err
	}
	if !s.limits.Spend(arguments) {
		return true, s.fail(ctx, adapter.MaxTokensInToolCall(info))
	}
	s.tools.seen[id] = true
	s.tools.calls++
	if s.tools.deadline == nil {
		// Stopping app-server ends the read loop.
		s.tools.deadline = time.AfterFunc(toolTurnWait, s.p.Stop)
	} else {
		s.tools.deadline.Reset(toolTurnWait)
	}
	if err := s.out.ToolUseStart(id, name); err != nil {
		return true, err
	}
	if err := s.out.ToolUseInput(arguments); err != nil {
		return true, err
	}
	if err := s.out.ToolUseStop(); err != nil {
		return true, err
	}
	return false, nil
}
