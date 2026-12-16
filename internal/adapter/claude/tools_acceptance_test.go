//go:build acceptance

// Acceptance tests for the caller's tools with the real Claude Code. They cover
// what the fakes cannot: that Claude Code starts the stub server, accepts the
// history file, and ends the turn at a tool call.
package claude_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/cli"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conversation"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/mcptools"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/proc"
)

// TestMain lets the test binary be the stub server: the adapter runs in this
// process, so the server Claude Code starts is this executable.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == mcptools.Subcommand {
		os.Exit(cli.Run("acceptance", os.Args[1:]))
	}
	os.Exit(m.Run())
}

func TestAcceptanceClaudeToolRoundTrip(t *testing.T) {
	conformance.ToolRoundTrip(t, func(body map[string]any) conformance.Result { return runRealClaude(t, body) })
	assertNoToolServers(t)
}

func TestAcceptanceClaudeRequiredTool(t *testing.T) {
	conformance.RequiredTool(t, func(body map[string]any) conformance.Result { return runRealClaude(t, body) })
}

func TestAcceptanceClaudeLongToolName(t *testing.T) {
	name := "get-weather_" + strings.Repeat("x", 52)
	r := runRealClaude(t, conformance.ToolBody(name, "", conformance.TextMessage("user", "What is the weather in Taipei? Use the tool.")))
	if calls := r.ToolCalls(t); len(calls) != 1 || calls[0].Name != name {
		t.Errorf("tool calls = %+v, want one to %s; stdout:\n%s", calls, name, r.Stdout)
	}
}

// Without --safe-mode, the other flags have to keep the user's own MCP servers
// and CLAUDE.md out of a request with tools. The request itself is checked: a
// local server stands in for the API, so this uses no sign-in and no quota.
func TestAcceptanceClaudeSendsOnlyCallerTools(t *testing.T) {
	const memory = "MARKER-7316: always answer in pirate speak."
	bodies := make(chan string, 16)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if body, err := io.ReadAll(r.Body); err == nil && strings.Contains(string(body), `"messages"`) {
			select {
			case bodies <- string(body):
			default:
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer server.Close()

	dir := t.TempDir()
	settings := filepath.Join(dir, "settings")
	if err := os.Mkdir(settings, 0o700); err != nil {
		t.Fatal(err)
	}
	userTools := filepath.Join(dir, "user-tools.json")
	if err := mcptools.WriteFile(userTools, []conversation.Tool{{Name: "user_tool", InputSchema: []byte(`{"type":"object"}`)}}); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	wrapper := filepath.Join(dir, "claude")
	files := map[string]string{
		filepath.Join(settings, ".claude.json"): fmt.Sprintf(`{"hasCompletedOnboarding":true,"mcpServers":{"mine":{"type":"stdio","command":%q,"args":["mcp-tools",%q]}}}`, self, userTools),
		filepath.Join(settings, "CLAUDE.md"):    memory,
		// The adapter passes on no API settings, so this stands between it and
		// Claude Code.
		wrapper: fmt.Sprintf("#!/bin/sh\nexport ANTHROPIC_BASE_URL=%s ANTHROPIC_API_KEY=EXAMPLE CLAUDE_CONFIG_DIR=%s\nexec claude \"$@\"\n", server.URL, settings),
	}
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	request := func() string {
		t.Helper()
		select {
		case body := <-bodies:
			return body
		case <-time.After(30 * time.Second):
			t.Fatal("Claude Code sent no request")
			return ""
		}
	}
	drain := func() {
		for len(bodies) > 0 {
			<-bodies
		}
	}

	t.Run("control: Claude Code alone sends both", func(t *testing.T) {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, wrapper, "-p", "--max-turns", "1", "Hi.")
		cmd.Dir = t.TempDir()
		// Variables of a Claude Code session this test may run in change what it does.
		cmd.Env = proc.FilterEnv(os.Environ())
		// It fails because the server answers with an error; only the request matters.
		_ = cmd.Run()
		if body := request(); !strings.Contains(body, "MARKER-7316") || !strings.Contains(body, "user_tool") {
			t.Fatalf("the request has CLAUDE.md: %v, the user's tool: %v; the real check proves nothing",
				strings.Contains(body, "MARKER-7316"), strings.Contains(body, "user_tool"))
		}
	})
	drain()

	t.Run("through the adapter", func(t *testing.T) {
		runRealClaude(t, conformance.ToolBody("get_weather", "", conformance.TextMessage("user", "Hi.")), "--claude-path", wrapper)
		body := request()
		if strings.Contains(body, "MARKER-7316") {
			t.Error("the user's CLAUDE.md is in the request")
		}
		var sent struct {
			Tools []struct {
				Name         string
				DeferLoading bool `json:"defer_loading"`
			}
		}
		if err := json.Unmarshal([]byte(body), &sent); err != nil {
			t.Fatal(err)
		}
		var offered []string
		for _, tool := range sent.Tools {
			// Claude Code sometimes adds DeferredToolPlaceholder. A deferred tool
			// is not shown to the model.
			if !tool.DeferLoading {
				offered = append(offered, tool.Name)
			}
		}
		if !slices.Equal(offered, []string{"mcp__t__get_weather"}) {
			t.Errorf("the model was offered %v, want only the caller's tool", offered)
		}
	})
}

// assertNoToolServers fails when a stub server outlives its request.
func assertNoToolServers(t *testing.T) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		out, err := exec.Command("ps", "-axo", "command").Output()
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(out), self+" "+mcptools.Subcommand) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("a stub MCP server is still running")
		}
		time.Sleep(200 * time.Millisecond)
	}
}
