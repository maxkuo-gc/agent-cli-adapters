//go:build acceptance

// Acceptance tests for the caller's tools with the real Codex CLI. They cover
// what the fakes cannot: that Codex gives the tools to the model directly,
// reports several calls, and answers from replayed results.
package codex_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/conformance"
)

func TestAcceptanceCodexToolRoundTrip(t *testing.T) {
	conformance.ToolRoundTrip(t, func(body map[string]any) conformance.Result {
		r := runRealCodex(t, signedInCodexHome(t), body)
		if strings.Contains(r.Stderr, "codex_raw_events_missing") {
			t.Error("Codex sent no raw response items, so a turn is limited to one tool call")
		}
		return r
	})
	conformance.AssertNothingLeft(t, "models.json")
}

func TestAcceptanceCodexRequiredTool(t *testing.T) {
	conformance.RequiredTool(t, func(body map[string]any) conformance.Result {
		return runRealCodex(t, signedInCodexHome(t), body)
	})
}

// The model must see the caller's tools as they are, and none of Codex's.
func TestAcceptanceCodexOffersOnlyCallerTools(t *testing.T) {
	name := "get-weather_" + strings.Repeat("x", 52)
	codexHome, request := upstream(t)
	runRealCodex(t, codexHome, conformance.ToolBody(name, "", conformance.TextMessage("user", "Hi.")))
	if tools := offeredTools(t, request()); !slices.Equal(tools, []string{name + "function"}) {
		t.Errorf("the model was offered %v, want only %s", tools, name)
	}
}
