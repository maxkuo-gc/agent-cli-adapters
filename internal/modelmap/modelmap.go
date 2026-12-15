// Package modelmap chooses the CLI model for a model ID: --model, then the
// --model-map rules, then the adapter's built-in table, then --default-model.
// For an application inference profile, a rule that matches the profile ARN
// comes before the rules for the profile's first model.
// A model ID that none of them maps is rejected rather than answered by some
// other model.
package modelmap

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/modelid"
)

// crossRegionPrefixes are the geographies of Bedrock's cross-region inference
// profiles, such as us.anthropic.claude-opus-5-5. A rule written for the bare
// ID also matches these. The list is closed so that a vendor segment such as
// "openai." is never taken for one.
var crossRegionPrefixes = []string{"us.", "us-gov.", "eu.", "apac.", "jp.", "au.", "ca.", "global."}

// Rules is a parsed --model-map file. The zero value has no rules.
type Rules struct {
	exact map[string]string
	// prefixes is sorted longest first, so the first match is the longest.
	prefixes []prefixRule
}

type prefixRule struct {
	prefix, model string
}

// Load reads and parses a --model-map file.
func Load(path string) (Rules, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Rules{}, err
	}
	return Parse(data)
}

// Parse parses a JSON object that maps a model ID, or a model ID prefix
// ending in *, to a CLI model.
func Parse(data []byte) (Rules, error) {
	var raw map[string]string
	if err := json.Unmarshal(data, &raw); err != nil || raw == nil {
		return Rules{}, fmt.Errorf("the file is not a JSON object of strings")
	}
	rules := Rules{exact: map[string]string{}}
	for key, model := range raw {
		if err := check(key, model); err != nil {
			return Rules{}, err
		}
		if prefix, ok := strings.CutSuffix(key, "*"); ok {
			rules.prefixes = append(rules.prefixes, prefixRule{prefix, model})
		} else {
			rules.exact[key] = model
		}
	}
	sort.Slice(rules.prefixes, func(i, j int) bool {
		return len(rules.prefixes[i].prefix) > len(rules.prefixes[j].prefix)
	})
	return rules, nil
}

func check(key, model string) error {
	switch {
	case key == "":
		return fmt.Errorf("key %q is empty", key)
	case key == "*":
		return fmt.Errorf("key %q matches every model ID; use --default-model or --model", key)
	case strings.Contains(strings.TrimSuffix(key, "*"), "*"):
		return fmt.Errorf("key %q has * before its end", key)
	case !modelid.ValidFlag(model):
		return fmt.Errorf("value for %q must not be empty, start with -, or contain spaces", key)
	}
	return nil
}

// Lookup returns the CLI model of the rule that matches modelID. A rule
// matches the model ID as received, or with its ARN prefix and cross-region
// prefix removed. An exact rule beats any prefix rule; among prefix rules the
// longest wins.
func (r Rules) Lookup(modelID string) (string, bool) {
	forms := forms(modelID)
	for _, id := range forms {
		if model, ok := r.exact[id]; ok {
			return model, true
		}
	}
	for _, p := range r.prefixes {
		for _, id := range forms {
			if strings.HasPrefix(id, p.prefix) {
				return p.model, true
			}
		}
	}
	return "", false
}

func forms(modelID string) []string {
	base := modelid.Base(modelID)
	for _, region := range crossRegionPrefixes {
		if rest, ok := strings.CutPrefix(base, region); ok {
			base = rest
			break
		}
	}
	if base == modelID {
		return []string{modelID}
	}
	return []string{modelID, base}
}

// Source says which step chose the CLI model.
type Source int

// The steps, in the order Choose tries them.
const (
	SourceNone Source = iota
	SourceFlag
	SourceRule
	SourceBuiltin
	SourceDefault
)

// Chooser holds the settings Choose uses.
type Chooser struct {
	// Force is --model: the CLI model for every request.
	Force string
	// Rules are the --model-map rules.
	Rules Rules
	// Builtin is the adapter's built-in mapping.
	Builtin func(modelID string) (string, bool)
	// Default is --default-model: the CLI model when nothing else matches.
	Default string
	// Profile is the application inference profile ARN when the model ID
	// passed to Choose is the profile's first model, else empty.
	Profile string
}

// Choose returns the CLI model for modelID and the step that chose it, or
// false when no step maps it. With Profile set, a rule that matches Profile
// wins over the rules for modelID.
func (c Chooser) Choose(modelID string) (string, Source, bool) {
	if c.Force != "" {
		return c.Force, SourceFlag, true
	}
	if c.Profile != "" {
		if model, ok := c.Rules.Lookup(c.Profile); ok {
			return model, SourceRule, true
		}
	}
	if model, ok := c.Rules.Lookup(modelID); ok {
		return model, SourceRule, true
	}
	if c.Builtin != nil {
		if model, ok := c.Builtin(modelID); ok {
			return model, SourceBuiltin, true
		}
	}
	if c.Default != "" {
		return c.Default, SourceDefault, true
	}
	return "", SourceNone, false
}
