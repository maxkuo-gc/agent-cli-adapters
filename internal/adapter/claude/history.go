package claude

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
)

// historyFile is written in the run directory and passed with --resume.
const historyFile = "history.jsonl"

// historyLine is one message of the file for --resume, in the format of Claude
// Code's own session files. The format is not documented. claude 2.1.337 needs
// only parentUuid, type, uuid and the role and content of message.
type historyLine struct {
	ParentUUID  *string        `json:"parentUuid"`
	IsSidechain bool           `json:"isSidechain"`
	Type        string         `json:"type"`
	UUID        string         `json:"uuid"`
	Timestamp   string         `json:"timestamp"`
	SessionID   string         `json:"sessionId"`
	Cwd         string         `json:"cwd"`
	Message     historyMessage `json:"message"`
	// IsVirtual marks a message Claude Code does not send to the model.
	IsVirtual bool `json:"isVirtual,omitempty"`
}

type historyMessage struct {
	Type    string         `json:"type,omitempty"`
	Role    string         `json:"role"`
	Model   string         `json:"model,omitempty"`
	Content []contentBlock `json:"content"`
	Usage   *historyUsage  `json:"usage,omitempty"`
}

type historyUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// smallUsage goes into every assistant message. Claude Code decides from it, and
// not from the text, whether the conversation is so long that it has to
// summarize it first.
var smallUsage = historyUsage{InputTokens: 5, OutputTokens: 3}

// contentBlock is a text, tool_use or tool_result block of the Anthropic
// Messages API.
type contentBlock struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	Content   *string         `json:"content,omitempty"`
	IsError   bool            `json:"is_error,omitempty"`
}

// stdinLine is the line --input-format stream-json reads.
type stdinLine struct {
	Type    string         `json:"type"`
	Message historyMessage `json:"message"`
}

// turn is one message as Claude Code gets it. The API wants tool results before
// the rest.
type turn struct {
	role          string
	results, rest []contentBlock
}

// turns joins consecutive messages of the same role and leaves out messages
// without content. Every user message after the last answer then goes on stdin:
// one left at the end of the file would look to Claude Code like a question
// without an answer. The last turn is the user's, because Build checked that the
// last message has content.
func turns(messages []conversation.Message) []turn {
	var out []turn
	for _, m := range messages {
		results, rest := contentBlocks(m.Blocks)
		if len(results)+len(rest) == 0 {
			continue
		}
		if len(out) == 0 || out[len(out)-1].role != m.Role {
			out = append(out, turn{role: m.Role})
		}
		last := &out[len(out)-1]
		last.results = append(last.results, results...)
		last.rest = append(last.rest, rest...)
	}
	return out
}

// writeHistory writes the conversation to the run directory for --resume and
// returns the file's path and what to send on stdin: the last turn's text. The
// path is empty, and stdin plain text, when nothing comes before the last turn.
//
// The last turn's tool results have to be in the file. Claude Code takes a call
// without a result in it as interrupted, drops a result that comes on stdin,
// and the model calls the tool again (claude 2.1.329).
func writeHistory(req adapter.Request) (path, stdin string, err error) {
	now := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	session := newUUID()
	var lines []historyLine
	add := func(role string, content []contentBlock, virtual bool) {
		message := historyMessage{Role: role, Content: content}
		if role == "assistant" {
			message.Type, message.Model, message.Usage = "message", req.CLIModel, &smallUsage
		}
		line := historyLine{Type: role, UUID: newUUID(), Timestamp: now, SessionID: session, Cwd: req.RunDir, Message: message, IsVirtual: virtual}
		if len(lines) > 0 {
			line.ParentUUID = &lines[len(lines)-1].UUID
		}
		lines = append(lines, line)
	}
	all := turns(req.Prompt.Messages)
	last := all[len(all)-1]
	for _, t := range all[:len(all)-1] {
		add(t.role, append(t.results, t.rest...), false)
	}
	if len(last.results) > 0 {
		add(last.role, last.results, false)
		// A history that ends with a tool result makes Claude Code add an
		// assistant message the model sees ("No response requested.").
		add("assistant", []contentBlock{{Type: "text", Text: "."}}, true)
	}
	if len(lines) == 0 {
		var texts []string
		for _, b := range last.rest {
			texts = append(texts, b.Text)
		}
		return "", strings.Join(texts, "\n\n"), nil
	}
	var file strings.Builder
	for _, line := range lines {
		data, err := json.Marshal(line)
		if err != nil {
			return "", "", err
		}
		file.Write(data)
		file.WriteByte('\n')
	}
	path = filepath.Join(req.RunDir, historyFile)
	if err := os.WriteFile(path, []byte(file.String()), 0o600); err != nil {
		return "", "", err
	}
	if last.rest == nil {
		last.rest = []contentBlock{}
	}
	data, err := json.Marshal(stdinLine{Type: "user", Message: historyMessage{Role: last.role, Content: last.rest}})
	return path, string(data) + "\n", err
}

// contentBlocks converts blocks to the Messages API, tool results apart from
// text and tool calls. Blank text is left out: the API refuses it.
func contentBlocks(blocks []conversation.Block) (results, rest []contentBlock) {
	for _, b := range blocks {
		switch {
		case b.ToolUse != nil:
			rest = append(rest, contentBlock{Type: "tool_use", ID: b.ToolUse.ID, Name: cliToolName(b.ToolUse.Name), Input: b.ToolUse.Input})
		case b.ToolResult != nil:
			results = append(results, contentBlock{Type: "tool_result", ToolUseID: b.ToolResult.ID, Content: &b.ToolResult.Text, IsError: b.ToolResult.IsError})
		case strings.TrimSpace(b.Text) != "":
			rest = append(rest, contentBlock{Type: "text", Text: b.Text})
		}
	}
	return results, rest
}

// newUUID returns a random (version 4) UUID.
func newUUID() string {
	var b [16]byte
	// crypto/rand.Read never returns an error since Go 1.24.
	_, _ = rand.Read(b[:])
	b[6], b[8] = b[6]&0x0f|0x40, b[8]&0x3f|0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}
