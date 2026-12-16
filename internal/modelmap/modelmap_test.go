// Tests for the --model-map rules and the order in which a CLI model is
// chosen. Each adapter's built-in mapping is tested in its own package.
package modelmap

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mustParse(t *testing.T, data string) Rules {
	t.Helper()
	r, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("Parse(%s): %v", data, err)
	}
	return r
}

func TestLookup(t *testing.T) {
	rules := mustParse(t, `{
		"anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5",
		"anthropic.claude-3*": "haiku",
		"anthropic.claude-3-7*": "sonnet",
		"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc123": "opus",
		"def456": "claude-opus-5-5",
		"openai.gpt-6*": "gpt-6-sol"
	}`)
	tests := []struct {
		modelID string
		want    string
		ok      bool
	}{
		{"anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-5-5", true},
		{"us.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-5-5", true},
		{"global.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-5-5", true},
		{"arn:aws:bedrock:us-east-1:123456789012:inference-profile/eu.anthropic.claude-sonnet-4-5-20250929-v1:0", "claude-sonnet-5-5", true},
		{"apac.anthropic.claude-3-5-haiku-20241022-v1:0", "haiku", true},
		// The longest prefix wins.
		{"us-gov.anthropic.claude-3-7-sonnet-20250219-v1:0", "sonnet", true},
		{"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc123", "opus", true},
		{"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/def456", "claude-opus-5-5", true},
		{"openai.gpt-6-sol", "gpt-6-sol", true},
		// An exact key is not a prefix.
		{"anthropic.claude-sonnet-4-5-20250929-v1:0-extra", "", false},
		// Only the cross-region prefixes AWS uses are removed.
		{"xx.anthropic.claude-sonnet-4-5-20250929-v1:0", "", false},
		{"anthropic.claude-opus-5-5", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.modelID, func(t *testing.T) {
			got, ok := rules.Lookup(tt.modelID)
			if ok != tt.ok || got != tt.want {
				t.Errorf("Lookup(%q) = %q, %v; want %q, %v", tt.modelID, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// A rule may be written for the regional ID: it also matches that ID's
// inference profile ARN, but not the same model in another region.
func TestLookupRegionalKey(t *testing.T) {
	rules := mustParse(t, `{"us.anthropic.claude-sonnet-4-5-20250929-v1:0": "sonnet", "eu.anthropic.claude-3*": "haiku"}`)
	const arn = "arn:aws:bedrock:us-east-1:123456789012:inference-profile/"
	tests := []struct {
		modelID string
		want    string
		ok      bool
	}{
		{"us.anthropic.claude-sonnet-4-5-20250929-v1:0", "sonnet", true},
		{arn + "us.anthropic.claude-sonnet-4-5-20250929-v1:0", "sonnet", true},
		{arn + "eu.anthropic.claude-3-5-haiku-20241022-v1:0", "haiku", true},
		{arn + "eu.anthropic.claude-sonnet-4-5-20250929-v1:0", "", false},
		{"anthropic.claude-sonnet-4-5-20250929-v1:0", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.modelID, func(t *testing.T) {
			if got, ok := rules.Lookup(tt.modelID); ok != tt.ok || got != tt.want {
				t.Errorf("Lookup(%q) = %q, %v; want %q, %v", tt.modelID, got, ok, tt.want, tt.ok)
			}
		})
	}
}

// Two prefixes of one length can match different forms of the same ID. The
// one that matches the ID as received wins, on every run.
func TestEqualLengthPrefixes(t *testing.T) {
	const asReceived, stripped = "us.anthropic.claude-", "anthropic.claude-3-h"
	if len(asReceived) != len(stripped) {
		t.Fatalf("the prefixes have lengths %d and %d", len(asReceived), len(stripped))
	}
	for range 100 { // map order differs between runs of Parse
		rules := mustParse(t, `{"`+asReceived+`*": "sonnet", "`+stripped+`*": "haiku"}`)
		if got, _ := rules.Lookup("us.anthropic.claude-3-haiku-20240307-v1:0"); got != "sonnet" {
			t.Fatalf("Lookup = %q, want sonnet", got)
		}
	}
}

func TestExactBeatsPrefix(t *testing.T) {
	rules := mustParse(t, `{"anthropic.claude-opus-5*": "opus", "anthropic.claude-opus-5-5-long-name*": "x", "anthropic.claude-opus-5-5": "claude-opus-5-5"}`)
	if got, _ := rules.Lookup("us.anthropic.claude-opus-5-5"); got != "claude-opus-5-5" {
		t.Errorf("Lookup = %q, want the exact rule", got)
	}
}

func TestParseRejects(t *testing.T) {
	tests := []struct{ name, data, want string }{
		{"not JSON", `{`, "is not a JSON object"},
		{"array", `[]`, "is not a JSON object"},
		{"null", `null`, "is not a JSON object"},
		{"number value", `{"anthropic.claude-x": 1}`, "is not a JSON object"},
		{"empty key", `{"": "sonnet"}`, `key "" is empty`},
		{"star only", `{"*": "sonnet"}`, `key "*" matches every model ID`},
		{"star inside", `{"anthropic.*-v1": "sonnet"}`, `key "anthropic.*-v1" has * before its end`},
		{"empty value", `{"anthropic.claude-x": ""}`, `value for "anthropic.claude-x" must not be empty`},
		{"value like a flag", `{"anthropic.claude-x": "--help"}`, `value for "anthropic.claude-x" must not be empty, start with -`},
		{"value with a space", `{"anthropic.claude-x": "a b"}`, "or contain spaces"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse([]byte(tt.data))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Parse(%s) error = %v, want it to contain %q", tt.data, err, tt.want)
			}
		})
	}
}

func TestLoad(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "map.json")
	if err := os.WriteFile(path, []byte(`{"anthropic.claude-x": "sonnet"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rules, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := rules.Lookup("anthropic.claude-x"); !ok || got != "sonnet" {
		t.Errorf("Lookup = %q, %v", got, ok)
	}
	if _, err := Load(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("Load of a missing file succeeded")
	}
}

// builtin stands in for an adapter's built-in mapping.
func builtin(modelID string) (string, bool) {
	if modelID == "us.anthropic.claude-opus-5-5" || modelID == "anthropic.claude-haiku-5-5" {
		return strings.TrimPrefix(strings.TrimPrefix(modelID, "us."), "anthropic."), true
	}
	return "", false
}

func TestChoose(t *testing.T) {
	rules := mustParse(t, `{"anthropic.claude-haiku-5-5": "claude-sonnet-5-5", "anthropic.claude-3*": "sonnet"}`)
	tests := []struct {
		name    string
		chooser Chooser
		modelID string
		want    string
		source  Source
		ok      bool
	}{
		{"built-in", Chooser{Builtin: builtin}, "us.anthropic.claude-opus-5-5", "claude-opus-5-5", SourceBuiltin, true},
		{"user rule over built-in", Chooser{Rules: rules, Builtin: builtin}, "anthropic.claude-haiku-5-5", "claude-sonnet-5-5", SourceRule, true},
		{"prefix rule", Chooser{Rules: rules, Builtin: builtin}, "anthropic.claude-3-5-haiku-20241022-v1:0", "sonnet", SourceRule, true},
		{"built-in before default", Chooser{Builtin: builtin, Default: "sonnet"}, "us.anthropic.claude-opus-5-5", "claude-opus-5-5", SourceBuiltin, true},
		{"default when nothing matches", Chooser{Rules: rules, Builtin: builtin, Default: "sonnet"}, "anthropic.claude-sonnet-4-5-20250929-v1:0", "sonnet", SourceDefault, true},
		{"--model over everything", Chooser{Force: "opus", Rules: rules, Builtin: builtin, Default: "sonnet"}, "anthropic.claude-haiku-5-5", "opus", SourceFlag, true},
		{"--model for an unknown ID", Chooser{Force: "opus", Builtin: builtin}, "amazon.nova-pro-v1:0", "opus", SourceFlag, true},
		{"unknown fails", Chooser{Rules: rules, Builtin: builtin}, "anthropic.claude-sonnet-4-5-20250929-v1:0", "", SourceNone, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, source, ok := tt.chooser.Choose(tt.modelID)
			if got != tt.want || source != tt.source || ok != tt.ok {
				t.Errorf("Choose(%q) = %q, %v, %v; want %q, %v, %v", tt.modelID, got, source, ok, tt.want, tt.source, tt.ok)
			}
		})
	}
}

func TestChooseForProfile(t *testing.T) {
	const profile = "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE"
	byARN := mustParse(t, `{"`+profile+`": "opus", "anthropic.claude-haiku-5-5": "claude-sonnet-5-5"}`)
	byShortID := mustParse(t, `{"EXAMPLE": "opus"}`)
	byARNPrefix := mustParse(t, `{"arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/*": "opus"}`)
	byModel := mustParse(t, `{"anthropic.claude-haiku-5-5": "claude-sonnet-5-5"}`)
	tests := []struct {
		name    string
		chooser Chooser
		modelID string
		want    string
		source  Source
		ok      bool
	}{
		{"rule on the profile ARN wins", Chooser{Rules: byARN, Builtin: builtin, Profile: profile}, "anthropic.claude-haiku-5-5", "opus", SourceRule, true},
		{"rule on the profile's short id wins", Chooser{Rules: byShortID, Builtin: builtin, Profile: profile}, "anthropic.claude-haiku-5-5", "opus", SourceRule, true},
		{"prefix rule on the profile ARN wins", Chooser{Rules: byARNPrefix, Builtin: builtin, Profile: profile}, "anthropic.claude-haiku-5-5", "opus", SourceRule, true},
		{"rule on the first model", Chooser{Rules: byModel, Builtin: builtin, Profile: profile}, "anthropic.claude-haiku-5-5", "claude-sonnet-5-5", SourceRule, true},
		{"built-in for the first model", Chooser{Rules: byShortID, Builtin: builtin}, "anthropic.claude-haiku-5-5", "claude-haiku-5-5", SourceBuiltin, true},
		{"built-in when no rule matches the profile", Chooser{Builtin: builtin, Profile: profile}, "us.anthropic.claude-opus-5-5", "claude-opus-5-5", SourceBuiltin, true},
		{"--model over the profile rule", Chooser{Force: "haiku", Rules: byARN, Builtin: builtin, Profile: profile}, "anthropic.claude-haiku-5-5", "haiku", SourceFlag, true},
		{"default for an unknown first model", Chooser{Builtin: builtin, Default: "sonnet", Profile: profile}, "anthropic.claude-sonnet-4-5-20250929-v1:0", "sonnet", SourceDefault, true},
		{"unknown first model fails", Chooser{Builtin: builtin, Profile: profile}, "anthropic.claude-sonnet-4-5-20250929-v1:0", "", SourceNone, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, source, ok := tt.chooser.Choose(tt.modelID)
			if got != tt.want || source != tt.source || ok != tt.ok {
				t.Errorf("Choose(%q) = %q, %v, %v; want %q, %v, %v", tt.modelID, got, source, ok, tt.want, tt.source, tt.ok)
			}
		})
	}
}
