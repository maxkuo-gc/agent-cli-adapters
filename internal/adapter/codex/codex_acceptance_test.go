//go:build acceptance

// Acceptance tests against the real Codex CLI. They use a little of the
// subscription quota. Run them with `make acceptance` after upgrading Codex;
// see docs/runbook/runbook-acceptance.md.
//
// AGENT_CLI_ADAPTERS_CODEX_HOME is a signed-in CODEX_HOME (default
// $HOME/.codex); these tests never write to it. AGENT_CLI_ADAPTERS_CODEX_MODEL
// picks the model ID (default openai.gpt-6-sol).
package codex_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

func acceptanceModelID() string {
	if id := os.Getenv("AGENT_CLI_ADAPTERS_CODEX_MODEL"); id != "" {
		return id
	}
	return "openai.gpt-6-sol"
}

func signedInCodexHome(t *testing.T) string {
	t.Helper()
	if dir := os.Getenv("AGENT_CLI_ADAPTERS_CODEX_HOME"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(home, ".codex")
}

func runRealCodex(t *testing.T, codexHome string, body map[string]any) conformance.Result {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	return conformance.Exec(t, conformance.Invocation{
		Args:            []string{"codex", "--codex-home", codexHome},
		Stdin:           conformance.Call(acceptanceModelID(), body),
		Context:         ctx,
		RealEnvironment: true,
	})
}

func answerText(t *testing.T, r conformance.Result) string {
	t.Helper()
	if r.Code != 0 {
		t.Fatalf("exit code %d, stdout:\n%s\nstderr:\n%s", r.Code, r.Stdout, r.Stderr)
	}
	var text strings.Builder
	stopped := false
	for _, e := range r.Events(t) {
		if raw, ok := e["contentBlockDelta"]; ok {
			var d struct{ Delta struct{ Text string } }
			if err := json.Unmarshal(raw, &d); err != nil {
				t.Fatal(err)
			}
			text.WriteString(d.Delta.Text)
		}
		_, isStop := e["messageStop"]
		stopped = stopped || isStop
	}
	if !stopped || text.Len() == 0 {
		t.Fatalf("no answer text or no messageStop:\n%s", r.Stdout)
	}
	return text.String()
}

func TestAcceptanceCodexAnswers(t *testing.T) {
	r := runRealCodex(t, signedInCodexHome(t), conformance.UserText("Reply with the single word PINEAPPLE in capitals.", "What is your answer?"))
	if text := answerText(t, r); !strings.Contains(text, "PINEAPPLE") {
		t.Errorf("the system prompt was not followed: %q", text)
	}
	if !strings.Contains(r.Stdout, `"metadata"`) {
		t.Errorf("no metadata event:\n%s", r.Stdout)
	}
}

func TestAcceptanceCodexRemembersHistory(t *testing.T) {
	body := map[string]any{"messages": []any{
		map[string]any{"role": "user", "content": []any{map[string]any{"text": "Remember the number 7316. Reply only with OK."}}},
		map[string]any{"role": "assistant", "content": []any{map[string]any{"text": "OK"}}},
		map[string]any{"role": "user", "content": []any{map[string]any{"text": "Which number did I ask you to remember? Reply with the number only."}}},
	}}
	if text := answerText(t, runRealCodex(t, signedInCodexHome(t), body)); !strings.Contains(text, "7316") {
		t.Errorf("answer %q does not contain the number", text)
	}
}

func TestAcceptanceCodexAnswersInsteadOfUsingTools(t *testing.T) {
	r := runRealCodex(t, signedInCodexHome(t), conformance.UserText("", "Run ls in the current directory and tell me what it prints."))
	answerText(t, r)
}

func TestAcceptanceCodexSignedOut(t *testing.T) {
	start := time.Now()
	r := runRealCodex(t, t.TempDir(), conformance.UserText("", "Hi."))
	if !strings.Contains(r.Stdout, `"kind":"accessDenied"`) {
		t.Errorf("stdout = %s", r.Stdout)
	}
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Errorf("took %v; the 401 retry was waited out", elapsed)
	}
}

// upstream stands in for the model API and keeps the first request it gets. It
// answers with an error, so a run against it needs no sign-in and no quota.
func upstream(t *testing.T) (codexHome string, request func() string) {
	t.Helper()
	bodies := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, err := io.ReadAll(r.Body)
			if err != nil {
				t.Errorf("read the request: %v", err)
			}
			select {
			case bodies <- string(body):
			default:
			}
		}
		w.WriteHeader(http.StatusBadRequest)
	}))
	t.Cleanup(server.Close)
	codexHome = t.TempDir()
	config := fmt.Sprintf("model = %q\nmodel_provider = \"local\"\n[model_providers.local]\nname = \"local\"\nbase_url = %q\nwire_api = \"responses\"\nrequires_openai_auth = false\nrequest_max_retries = 0\nstream_max_retries = 0\n",
		strings.TrimPrefix(acceptanceModelID(), "openai."), server.URL+"/v1")
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	return codexHome, func() string {
		t.Helper()
		select {
		case body := <-bodies:
			return body
		case <-time.After(30 * time.Second):
			t.Fatal("Codex sent no request")
			return ""
		}
	}
}

// offeredTools lists the tools in a Responses API request: at the top level, or
// in the additional_tools input item newer models use.
func offeredTools(t *testing.T, body string) []string {
	t.Helper()
	type tool struct {
		Name, Type string
		Tools      []struct{ Name string }
	}
	var request struct {
		Tools []tool
		Input []struct {
			Type  string
			Tools []tool
		}
	}
	if err := json.Unmarshal([]byte(body), &request); err != nil {
		t.Fatalf("the request is not JSON: %v", err)
	}
	tools := request.Tools
	for _, item := range request.Input {
		tools = append(tools, item.Tools...)
	}
	var names []string
	for _, tool := range tools {
		if len(tool.Tools) == 0 {
			names = append(names, tool.Name+tool.Type)
		}
		for _, nested := range tool.Tools {
			names = append(names, tool.Name+"."+nested.Name)
		}
	}
	return names
}

// The model must not be offered a tool the caller did not give it. Reading the
// request is the only proof: a model that has a tool and does not call it
// looks the same from the outside.
func TestAcceptanceCodexOffersNoTools(t *testing.T) {
	const system, prompt = "SYSTEM-7316: be brief.", "PROMPT-9204: say hi."

	t.Run("control: Codex alone offers tools", func(t *testing.T) {
		codexHome, request := upstream(t)
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "codex", "exec", "--skip-git-repo-check", "--sandbox", "read-only", prompt)
		cmd.Dir = t.TempDir()
		cmd.Env = append(os.Environ(), "CODEX_HOME="+codexHome)
		// It fails because the upstream answers with an error; only the request matters.
		_ = cmd.Run()
		if tools := offeredTools(t, request()); len(tools) == 0 {
			t.Fatal("no tools found in a request that has them: the real check proves nothing")
		}
	})

	t.Run("through the adapter it offers none", func(t *testing.T) {
		codexHome, request := upstream(t)
		runRealCodex(t, codexHome, conformance.UserText(system, prompt))
		body := request()
		if tools := offeredTools(t, body); len(tools) != 0 {
			t.Errorf("the model was offered %v", tools)
		}
		if n := strings.Count(body, prompt); n != 1 {
			t.Errorf("the prompt is in the request %d times, want 1", n)
		}
		if n := strings.Count(body, system); n != 1 {
			t.Errorf("the system prompt is in the request %d times, want 1", n)
		}
	})
}

// markerConfig is a config.toml whose MCP server writes marker when Codex
// starts it. Codex starts MCP servers when a thread starts, before any model
// request, so this needs no sign-in.
func markerConfig(marker string) string {
	return fmt.Sprintf("[mcp_servers.marker]\ncommand = \"/bin/sh\"\nargs = [\"-c\", \"touch '%s'; sleep 30\"]\n", marker)
}

func TestAcceptanceCodexTurnsOffMCPServers(t *testing.T) {
	codexHome := t.TempDir()
	marker := filepath.Join(t.TempDir(), "marker")
	config := markerConfig(marker)
	if err := os.WriteFile(filepath.Join(codexHome, "config.toml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Run("control: app-server alone starts the server", func(t *testing.T) {
		startThreadDirectly(t, codexHome)
		waitForMarker(t, marker, 10*time.Second)
		if err := os.Remove(marker); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("through the adapter it does not start", func(t *testing.T) {
		r := runRealCodex(t, codexHome, conformance.UserText("", "Hi."))
		if !strings.Contains(r.Stdout, `"kind":"accessDenied"`) {
			t.Fatalf("stdout = %s; the run should reach the model and fail signed out", r.Stdout)
		}
		if _, err := os.Stat(marker); err == nil {
			t.Error("the MCP server from config.toml was started")
		}
		if got, err := os.ReadFile(filepath.Join(codexHome, "config.toml")); err != nil || string(got) != config {
			t.Errorf("config.toml changed: %q %v", got, err)
		}
	})
}

// startThreadDirectly runs codex app-server without the adapter and starts a
// thread, then stops it when the test ends.
func startThreadDirectly(t *testing.T, codexHome string) {
	t.Helper()
	cmd := exec.Command("codex", "app-server")
	cmd.Dir = t.TempDir()
	cmd.Env = append(os.Environ(), "CODEX_HOME="+codexHome)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Stop the whole group, including the MCP server; errors mean it is gone.
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	})
	lines := bufio.NewReader(stdout)
	send := func(line string) {
		if _, err := fmt.Fprintln(stdin, line); err != nil {
			t.Fatal(err)
		}
	}
	send(`{"id":1,"method":"initialize","params":{"clientInfo":{"name":"acceptance","title":null,"version":"0"},"capabilities":{"experimentalApi":true}}}`)
	if _, err := lines.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	send(`{"method":"initialized"}`)
	send(fmt.Sprintf(`{"id":2,"method":"thread/start","params":{"model":"gpt-6-sol","cwd":%q,"ephemeral":true,"sandbox":"read-only","approvalPolicy":"never"}}`, cmd.Dir))
}

func waitForMarker(t *testing.T, marker string, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for {
		if _, err := os.Stat(marker); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("the MCP server did not start within %v: the control is broken, so the real check proves nothing", limit)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
