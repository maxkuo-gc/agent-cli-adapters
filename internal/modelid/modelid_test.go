// Tests for the shared model ID rules. Each adapter's own mapping is tested
// in its package.
package modelid

import "testing"

func TestTrimVendor(t *testing.T) {
	tests := []struct {
		id, want string
		ok       bool
	}{
		{"openai.gpt-6-sol", "gpt-6-sol", true},
		{"us.openai.gpt-6-sol", "gpt-6-sol", true},
		{"arn:aws:bedrock:us-east-1:123456789012:inference-profile/global.openai.gpt-6-sol", "gpt-6-sol", true},
		{"gpt-6-sol", "", false},
		{"us.anthropic.claude-x", "", false},
		{"US.openai.gpt-6-sol", "", false},
	}
	for _, tt := range tests {
		got, ok := TrimVendor(tt.id, "openai.")
		if ok != tt.ok || (ok && got != tt.want) {
			t.Errorf("TrimVendor(%q) = %q, %v; want %q, %v", tt.id, got, ok, tt.want, tt.ok)
		}
	}
}

func TestValid(t *testing.T) {
	for name, want := range map[string]bool{
		"gpt-6-sol": true, "claude-sonnet-4.5": true, "": false, "-x": false,
		"a b": false, "a\nb": false, "gpt-oss-120b-1:0": false, "Claude": false,
	} {
		if Valid(name) != want {
			t.Errorf("Valid(%q) = %v, want %v", name, !want, want)
		}
	}
}

func TestValidFlag(t *testing.T) {
	for value, want := range map[string]bool{
		"sonnet": true, "opus[1m]": true, "claude-sonnet-5-5": true,
		"": false, "--help": false, "a b": false, "a\tb": false, "a b": false,
	} {
		if ValidFlag(value) != want {
			t.Errorf("ValidFlag(%q) = %v, want %v", value, !want, want)
		}
	}
}
