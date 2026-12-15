// Tests for the Codex adapter. The conformance suite covers the protocol
// through fake app-server scripts in testdata; the tests here cover what is
// specific to Codex: model ID mapping, turning off MCP servers from
// config.toml, the JSON-RPC exchange, retries, and stopping at the first 401.
// The fakes' output is written by hand in the shape codex-cli 0.170.0 sends.
package codex_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter/codex"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

const modelID = "openai.gpt-6-sol"

func fake(t *testing.T, name string) string {
	t.Helper()
	path, err := filepath.Abs(filepath.Join("testdata", "fake-codex-"+name+".sh"))
	if err != nil {
		t.Fatal(err)
	}
	return path
}

// rpcRequests returns the JSON-RPC lines the fake received, by method.
func rpcRequests(t *testing.T, home string) map[string]json.RawMessage {
	t.Helper()
	f, err := os.Open(filepath.Join(home, "rpc-in.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	byMethod := map[string]json.RawMessage{}
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		var msg struct {
			Method string          `json:"method"`
			ID     json.RawMessage `json:"id"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.Unmarshal(lines.Bytes(), &msg); err != nil {
			t.Fatalf("fake received a line that is not JSON: %q", lines.Text())
		}
		key := msg.Method
		if key == "" {
			key = "response"
		}
		byMethod[key] = append(json.RawMessage(nil), lines.Bytes()...)
		if msg.Method != "" {
			byMethod[key+" params"] = msg.Params
		}
	}
	return byMethod
}

func received(t *testing.T, home string) (string, string) {
	t.Helper()
	rpc := rpcRequests(t, home)
	var thread struct {
		BaseInstructions string `json:"baseInstructions"`
	}
	var turn struct {
		Input []struct{ Text string } `json:"input"`
	}
	if json.Unmarshal(rpc["thread/start params"], &thread) != nil || json.Unmarshal(rpc["turn/start params"], &turn) != nil || len(turn.Input) != 1 {
		t.Fatalf("fake received %v", rpc)
	}
	return thread.BaseInstructions, turn.Input[0].Text
}

func TestConformance(t *testing.T) {
	conformance.Run(t, conformance.Suite{
		Subcommand: "codex",
		ModelID:    modelID,
		Fakes: map[conformance.Scenario]string{
			conformance.Answer:            fake(t, "answer"),
			conformance.AnswerAfterSignal: fake(t, "answer-after-signal"),
			conformance.SignedOut:         fake(t, "signed-out"),
			conformance.UsageLimit:        fake(t, "usage-limit"),
			conformance.InputTooLong:      fake(t, "input-too-long"),
			conformance.UnknownModel:      fake(t, "unknown-model"),
			conformance.OtherError:        fake(t, "other-error"),
			conformance.Hang:              fake(t, "hang"),
		},
		Usage:     [2]int{20, 4},
		ExtraArgs: []string{"--codex-home", t.TempDir()},
		Received:  received,
	})
}

func TestCLIModel(t *testing.T) {
	tests := []struct {
		modelID, want string
		ok            bool
	}{
		{"openai.gpt-6-sol", "gpt-6-sol", true},
		{"us.openai.gpt-6-sol", "gpt-6-sol", true},
		{"openai.gpt-oss-120b-1:0", "", false},
		{"gpt-6-sol", "", false},
		{"anthropic.claude-sonnet-5-5", "", false},
	}
	for _, tt := range tests {
		got, ok := codex.New().CLIModel(tt.modelID)
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("CLIModel(%q) = %q, %v; want %q, %v", tt.modelID, got, ok, tt.want, tt.ok)
		}
	}
}

func TestModelChoice(t *testing.T) {
	mapFile := filepath.Join(t.TempDir(), "map.json")
	if err := os.WriteFile(mapFile, []byte(`{"anthropic.claude-opus-5-5": "gpt-6-sol"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, modelID string
		args          []string
		want          string
		substituted   bool
	}{
		{"built-in", "us.openai.gpt-6-sol", nil, "gpt-6-sol", false},
		{"map rule for a Claude ID", "us.anthropic.claude-opus-5-5", []string{"--model-map", mapFile}, "gpt-6-sol", true},
		{"default model", "anthropic.claude-haiku-5-5", []string{"--default-model", "gpt-6-luna"}, "gpt-6-luna", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			r := conformance.Exec(t, conformance.Invocation{
				Args:  append([]string{"codex", "--codex-path", fake(t, "answer")}, tt.args...),
				Stdin: conformance.Call(tt.modelID, conformance.UserText("", "Hi.")),
				Home:  home,
			})
			if r.Code != 0 {
				t.Fatalf("exit code %d; stdout:\n%s", r.Code, r.Stdout)
			}
			var thread struct{ Model string }
			if err := json.Unmarshal(rpcRequests(t, r.Home)["thread/start params"], &thread); err != nil || thread.Model != tt.want {
				t.Errorf("thread/start model = %q (%v), want %q", thread.Model, err, tt.want)
			}
			if logged := strings.Contains(r.Stderr, `"msg":"model_substituted"`); logged != tt.substituted {
				t.Errorf("model_substituted logged = %v, want %v; stderr:\n%s", logged, tt.substituted, r.Stderr)
			}
		})
	}
}

func TestModelChoiceForProfile(t *testing.T) {
	const profileARN = "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE"
	mapFile := filepath.Join(t.TempDir(), "map.json")
	if err := os.WriteFile(mapFile, []byte(`{"anthropic.claude-opus-5-5": "gpt-6-sol", "EXAMPLE": "gpt-6-luna"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	otherMap := filepath.Join(t.TempDir(), "other.json")
	if err := os.WriteFile(otherMap, []byte(`{"anthropic.claude-opus-5-5": "gpt-6-sol"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name       string
		profileIDs []string
		args       []string
		want       string
	}{
		{"built-in for the first entry", []string{"us.openai.gpt-6-sol"}, nil, "gpt-6-sol"},
		{"map rule for the first entry", []string{"us.anthropic.claude-opus-5-5", "openai.gpt-6-luna"}, []string{"--model-map", otherMap}, "gpt-6-sol"},
		{"rule on the profile id wins", []string{"anthropic.claude-opus-5-5"}, []string{"--model-map", mapFile}, "gpt-6-luna"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			r := conformance.Exec(t, conformance.Invocation{
				Args:  append([]string{"codex", "--codex-path", fake(t, "answer")}, tt.args...),
				Stdin: conformance.ProfileCall(profileARN, tt.profileIDs, conformance.UserText("", "Hi.")),
				Home:  home,
			})
			if r.Code != 0 {
				t.Fatalf("exit code %d; stdout:\n%s", r.Code, r.Stdout)
			}
			var thread struct{ Model string }
			if err := json.Unmarshal(rpcRequests(t, r.Home)["thread/start params"], &thread); err != nil || thread.Model != tt.want {
				t.Errorf("thread/start model = %q (%v), want %q", thread.Model, err, tt.want)
			}
		})
	}
}

// run runs a fake with HOME set to home, or to a fresh directory with an
// empty .codex in it.
func run(t *testing.T, fakeName string, home string, extra ...string) conformance.Result {
	t.Helper()
	if home == "" {
		home = t.TempDir()
		if err := os.Mkdir(filepath.Join(home, ".codex"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return conformance.Exec(t, conformance.Invocation{
		Args:  append([]string{"codex", "--codex-path", fake(t, fakeName)}, extra...),
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
		Home:  home,
	})
}

func writeConfig(t *testing.T, home, content string) {
	t.Helper()
	dir := filepath.Join(home, ".codex")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestMCPServersAreTurnedOff(t *testing.T) {
	home := t.TempDir()
	config := `model = "gpt-6-sol"
mcp_servers.inline = { command = "inline-server" }

[mcp_servers.docs]
command = "docs-server"

[mcp_servers.my-tool_2]
command = "tool"
`
	writeConfig(t, home, config)
	r := run(t, "answer", home)
	if r.Code != 0 {
		t.Fatalf("exit code = %d; stdout:\n%s", r.Code, r.Stdout)
	}
	argv := strings.Split(strings.TrimSpace(readFile(t, filepath.Join(r.Home, "argv"))), "\n")
	for _, name := range []string{"docs", "inline", "my-tool_2"} {
		if !slices.Contains(argv, "mcp_servers."+name+".enabled=false") {
			t.Errorf("argv lacks the flag for %s: %q", name, argv)
		}
	}
	if got := readFile(t, filepath.Join(home, ".codex", "config.toml")); got != config {
		t.Errorf("config.toml changed:\n%s", got)
	}
	if env := readFile(t, filepath.Join(r.Home, "env")); !strings.Contains(env, "CODEX_HOME="+filepath.Join(home, ".codex")) {
		t.Errorf("env lacks the default CODEX_HOME:\n%s", env)
	}
}

func TestConfigProblemsStopTheRun(t *testing.T) {
	tests := []struct {
		name, config, message string
	}{
		{"not TOML", "mcp_servers = [", "Could not parse"},
		{"mcp_servers not a table", "mcp_servers = 1", "Could not parse"},
		{"mcp_servers an array of tables", "[[mcp_servers]]\ncommand = \"x\"", "Could not parse"},
		{"name -c cannot address", "[mcp_servers.\"a.b\"]\ncommand = \"x\"", `MCP server name \"a.b\"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			home := t.TempDir()
			writeConfig(t, home, tt.config)
			r := run(t, "answer", home)
			if r.Code != 1 || !strings.Contains(r.Stdout, `"kind":"internal"`) || !strings.Contains(r.Stdout, tt.message) {
				t.Errorf("exit code %d, stdout %s", r.Code, r.Stdout)
			}
			if _, err := os.Stat(filepath.Join(r.Home, "argv")); err == nil {
				t.Error("the fake CLI was started")
			}
		})
	}
	t.Run("unreadable", func(t *testing.T) {
		home := t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".codex", "config.toml"), 0o700); err != nil {
			t.Fatal(err)
		}
		r := run(t, "answer", home)
		if r.Code != 1 || !strings.Contains(r.Stdout, "Could not read") {
			t.Errorf("exit code %d, stdout %s", r.Code, r.Stdout)
		}
	})
}

func TestCodexHomeFlag(t *testing.T) {
	codexHome := t.TempDir()
	r := run(t, "signed-out", "", "--codex-home", codexHome)
	want := `Run \"CODEX_HOME=` + codexHome + ` codex login\" and try again.`
	if !strings.Contains(r.Stdout, want) {
		t.Errorf("stdout = %s, want it to contain %s", r.Stdout, want)
	}
	if env := readFile(t, filepath.Join(r.Home, "env")); !strings.Contains(env, "CODEX_HOME="+codexHome) {
		t.Errorf("env lacks CODEX_HOME:\n%s", env)
	}
	if r := run(t, "answer", "", "--codex-home", "relative/dir"); r.Code != 2 {
		t.Errorf("relative --codex-home: exit code %d, want 2", r.Code)
	}
}

func TestMissingCodexHomeIsSignedOut(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"codex", "--codex-path", fake(t, "answer")},
		Stdin: conformance.Call(modelID, conformance.UserText("", "Hi.")),
	})
	want := `{"error":{"kind":"accessDenied","message":"Codex CLI is not signed in on this machine. Run \"codex login\" and try again."}}`
	if strings.TrimSpace(r.Stdout) != want {
		t.Errorf("stdout = %s, want %s", r.Stdout, want)
	}
	if _, err := os.Stat(filepath.Join(r.Home, "argv")); err == nil {
		t.Error("the fake CLI was started")
	}
}

func TestSignedOutStopsAtTheFirst401(t *testing.T) {
	start := time.Now()
	r := run(t, "signed-out", "")
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("took %v, want under 1s", elapsed)
	}
	if !strings.Contains(r.Stdout, `"kind":"accessDenied"`) {
		t.Errorf("stdout = %s", r.Stdout)
	}
	conformance.AssertStopped(t, r.Home)
}

func TestJSONRPCExchange(t *testing.T) {
	r := conformance.Exec(t, conformance.Invocation{
		Args:  []string{"codex", "--codex-path", fake(t, "answer"), "--codex-home", t.TempDir()},
		Stdin: conformance.Call(modelID, conformance.UserText("Be brief.", "Hi.")),
	})
	if r.Code != 0 {
		t.Fatalf("exit code = %d; stdout:\n%s", r.Code, r.Stdout)
	}
	rpc := rpcRequests(t, r.Home)
	var initialize struct {
		ClientInfo struct {
			Name    string  `json:"name"`
			Title   *string `json:"title"`
			Version string  `json:"version"`
		} `json:"clientInfo"`
	}
	if err := json.Unmarshal(rpc["initialize params"], &initialize); err != nil ||
		initialize.ClientInfo.Name != "agent-cli-adapters" || initialize.ClientInfo.Version != "test" {
		t.Errorf("initialize params = %s", rpc["initialize params"])
	}
	if _, ok := rpc["initialized"]; !ok {
		t.Error("no initialized notification")
	}
	var thread map[string]json.RawMessage
	if err := json.Unmarshal(rpc["thread/start params"], &thread); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]string{
		"model": `"gpt-6-sol"`, "ephemeral": "true", "sandbox": `"read-only"`, "approvalPolicy": `"never"`, "baseInstructions": `"Be brief."`,
	} {
		if string(thread[key]) != want {
			t.Errorf("thread/start %s = %s, want %s", key, thread[key], want)
		}
	}
	var cwd string
	if json.Unmarshal(thread["cwd"], &cwd) != nil || !filepath.IsAbs(cwd) || !strings.HasPrefix(filepath.Base(cwd), "agent-cli-adapters-") {
		t.Errorf("thread/start cwd = %s, want the run directory", thread["cwd"])
	}
}

func TestTurnBehaviors(t *testing.T) {
	tests := []struct {
		fake, stdout string
		code         int
	}{
		{"two-messages", `"Hello."}}}` + "\n" + `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"\n\n"}}}` + "\n" + `{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"World."}}}`, 0},
		{"retry-then-answer", `{"messageStop":{"stopReason":"end_turn"}}`, 0},
		{"approval-request", `{"messageStop":{"stopReason":"end_turn"}}`, 0},
		{"rejects-thread", `"Codex CLI failed: it rejected the thread/start request."`, 1},
		{"crash", `"Codex CLI failed: it ended without a final result (exit code 3)."`, 1},
		{"other-error", `"Codex CLI failed: it reported responseTooManyFailedAttempts."`, 1},
		{"unknown-model", `"Codex CLI cannot use model gpt-6-sol (from model ID openai.gpt-6-sol)."`, 1},
		{"usage-limit", `"The Codex CLI usage limit is reached. It resets at 2026-01-01T00:00:00Z."`, 1},
		{"turn-failed-429", `"The Codex CLI usage limit is reached."`, 1},
		{"interrupted", `"Codex CLI failed: it reported interrupted."`, 1},
		{"text-then-failure", `"Hel"}}}` + "\n" + `{"error":{"kind":"throttling"`, 1},
		{"string-id-request", `{"messageStop":{"stopReason":"end_turn"}}`, 0},
		{"unknown-response", `{"messageStop":{"stopReason":"end_turn"}}`, 0},
		{"unauthorized", `"kind":"accessDenied"`, 1},
	}
	for _, tt := range tests {
		t.Run(tt.fake, func(t *testing.T) {
			r := run(t, tt.fake, "")
			if r.Code != tt.code || !strings.Contains(r.Stdout, tt.stdout) {
				t.Errorf("exit code %d, stdout:\n%s\nwant %d and %s", r.Code, r.Stdout, tt.code, tt.stdout)
			}
			conformance.AssertStopped(t, r.Home)
		})
	}
}

func TestToolsAndWaitingFeaturesAreTurnedOff(t *testing.T) {
	r := run(t, "answer", "")
	argv := readFile(t, filepath.Join(r.Home, "argv"))
	// Without these the model can call tools nobody answers and the turn hangs.
	for _, want := range []string{
		"--disable\ngoals\n", "--disable\nshell_tool\n", "--disable\nmulti_agent\n", "--disable\nunified_exec\n",
		"tools.experimental_request_user_input.enabled=false\n", `web_search="disabled"` + "\n",
		"project_doc_max_bytes=0\n", `history.persistence="none"` + "\n",
	} {
		if !strings.Contains(argv, want) {
			t.Errorf("argv lacks %q:\n%s", want, argv)
		}
	}
}

func TestStringIDRequestIsAnsweredWithTheSameID(t *testing.T) {
	r := run(t, "string-id-request", "")
	if got := string(rpcRequests(t, r.Home)["response"]); got != `{"id":"req-1","error":{"code":-32601,"message":"not supported"}}` {
		t.Errorf("response = %s", got)
	}
}

func TestApprovalIsRefused(t *testing.T) {
	r := run(t, "approval-request", "")
	rpc := rpcRequests(t, r.Home)
	if got := string(rpc["response"]); got != `{"id":100,"error":{"code":-32601,"message":"not supported"}}` {
		t.Errorf("response to the approval request = %s", got)
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
