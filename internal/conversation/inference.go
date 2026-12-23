package conversation

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// DefaultMaxTokens is the output limit when the body sets no maxTokens: Bedrock
// stops Claude Sonnet 5.5 and Haiku 5.5 there too (measured 2026-12-23).
const DefaultMaxTokens = 4096

// parseInferenceConfig reads maxTokens and stopSequences. temperature, topP and
// any other key are accepted and ignored: no CLI has a place for them.
func parseInferenceConfig(raw json.RawMessage) (maxTokens int, stops []string, err error) {
	maxTokens = DefaultMaxTokens
	if isNull(raw) {
		return maxTokens, nil, nil
	}
	notValid := invalid("inferenceConfig is not a valid inference configuration.")
	var config struct {
		MaxTokens     json.RawMessage `json:"maxTokens"`
		StopSequences json.RawMessage `json:"stopSequences"`
	}
	if !isObject(raw) || json.Unmarshal(raw, &config) != nil {
		return 0, nil, notValid
	}
	if !isNull(config.MaxTokens) {
		var n float64
		if json.Unmarshal(config.MaxTokens, &n) != nil || n != math.Trunc(n) || math.Abs(n) > math.MaxInt32 {
			return 0, nil, notValid
		}
		if n < 1 {
			return 0, nil, invalid(fmt.Sprintf("1 validation error detected: Value '%s' at 'inferenceConfig.maxTokens' "+
				"failed to satisfy constraint: Member must have value greater than or equal to 1", bytes.TrimSpace(config.MaxTokens)))
		}
		maxTokens = int(n)
	}
	if !isNull(config.StopSequences) {
		if json.Unmarshal(config.StopSequences, &stops) != nil {
			return 0, nil, notValid
		}
		for i, s := range stops {
			switch {
			case s == "":
				return 0, nil, invalid("1 validation error detected: Value '[]' at 'inferenceConfig.stopSequences' failed to satisfy " +
					"constraint: Member must satisfy constraint: [Member must have length greater than or equal to 1]")
			case strings.TrimSpace(s) == "":
				return 0, nil, invalid(fmt.Sprintf("The stop sequence value at inferenceConfig.stopSequences.%d is blank. "+
					"Try again with a non blank stop sequence.", i))
			}
		}
		if len(stops) == 0 {
			stops = nil
		}
	}
	return maxTokens, stops, nil
}
