// Tests for the inferenceConfig checks of Build: the three shape checks with
// Bedrock's messages, the malformed shapes, and the defaults. Not tested:
// temperature and topP, which are accepted and ignored.
package conversation

import (
	"errors"
	"slices"
	"testing"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

func bodyWith(inferenceConfig string) string {
	return `{"messages":[{"role":"user","content":[{"text":"hi"}]}],"inferenceConfig":` + inferenceConfig + `}`
}

func TestBuildRejectsInferenceConfig(t *testing.T) {
	const shape = "inferenceConfig is not a valid inference configuration."
	tests := []struct {
		name, inferenceConfig, message string
	}{
		{"not an object", `[]`, shape},
		{"maxTokens a string", `{"maxTokens":"20"}`, shape},
		{"maxTokens a fraction", `{"maxTokens":2.5}`, shape},
		{"stopSequences not a list", `{"stopSequences":"STOP"}`, shape},
		{"stopSequences with a number", `{"stopSequences":["a",1]}`, shape},
		{"maxTokens zero", `{"maxTokens":0}`,
			"1 validation error detected: Value '0' at 'inferenceConfig.maxTokens' failed to satisfy constraint: Member must have value greater than or equal to 1"},
		{"maxTokens negative", `{"maxTokens":-3}`,
			"1 validation error detected: Value '-3' at 'inferenceConfig.maxTokens' failed to satisfy constraint: Member must have value greater than or equal to 1"},
		{"empty stop sequence", `{"stopSequences":[""]}`,
			"1 validation error detected: Value '[]' at 'inferenceConfig.stopSequences' failed to satisfy constraint: Member must satisfy constraint: [Member must have length greater than or equal to 1]"},
		{"blank stop sequence", `{"stopSequences":["ok"," \t"]}`,
			"The stop sequence value at inferenceConfig.stopSequences.1 is blank. Try again with a non blank stop sequence."},
		{"blank before empty", `{"stopSequences":[" ",""]}`,
			"The stop sequence value at inferenceConfig.stopSequences.0 is blank. Try again with a non blank stop sequence."},
		{"maxTokens before stopSequences", `{"maxTokens":0,"stopSequences":[""]}`,
			"1 validation error detected: Value '0' at 'inferenceConfig.maxTokens' failed to satisfy constraint: Member must have value greater than or equal to 1"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Build([]byte(bodyWith(tt.inferenceConfig)), false)
			var e *protocol.Error
			if !errors.As(err, &e) || e.Kind != protocol.KindValidation || e.Message != tt.message {
				t.Errorf("Build() error = %v, want validation: %s", err, tt.message)
			}
		})
	}
}

func TestBuildReadsInferenceConfig(t *testing.T) {
	tests := []struct {
		name, inferenceConfig string
		maxTokens             int
		stops                 []string
	}{
		{"absent", ``, DefaultMaxTokens, nil},
		{"null", `null`, DefaultMaxTokens, nil},
		{"null fields", `{"maxTokens":null,"stopSequences":null}`, DefaultMaxTokens, nil},
		{"sampling only", `{"temperature":0.2,"topP":0.9}`, DefaultMaxTokens, nil},
		{"both", `{"maxTokens":20,"stopSequences":["STOP","###"]}`, 20, []string{"STOP", "###"}},
		{"empty list", `{"stopSequences":[]}`, DefaultMaxTokens, nil},
		{"integer written as 20.0", `{"maxTokens":20.0}`, 20, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := `{"messages":[{"role":"user","content":[{"text":"hi"}]}]}`
			if tt.inferenceConfig != "" {
				body = bodyWith(tt.inferenceConfig)
			}
			got, err := Build([]byte(body), false)
			if err != nil {
				t.Fatal(err)
			}
			if got.MaxTokens != tt.maxTokens || !slices.Equal(got.StopSequences, tt.stops) {
				t.Errorf("Build() = maxTokens %d, stopSequences %q; want %d, %q", got.MaxTokens, got.StopSequences, tt.maxTokens, tt.stops)
			}
		})
	}
}
