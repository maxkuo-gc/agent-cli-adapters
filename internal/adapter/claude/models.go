package claude

import "strings"

// retiredModels and retiredFamilies name the Claude models Anthropic has
// retired, by the name CLIModel derives from their model ID. They need a
// --model-map rule, --default-model or --model. Passing them on is not safe:
// claude 2.1.337 rejects claude-sonnet-4-5, but answers claude-opus-4-1 with
// claude-opus-5-5 and reports no error.
//
// Any other name goes to Claude Code, so a model released after this version
// works, and a name Claude Code does not know fails there. Add a model here
// when Anthropic retires it:
// https://platform.claude.com/docs/en/about-claude/model-deprecations
var retiredModels = map[string]bool{
	"claude-sonnet-4-5":          true,
	"claude-sonnet-4-5-20250929": true,
	"claude-opus-4-1":            true,
	"claude-opus-4-1-20250805":   true,
	"claude-opus-4":              true,
	"claude-opus-4-0":            true,
	"claude-opus-4-20250514":     true,
	"claude-sonnet-4":            true,
	"claude-sonnet-4-0":          true,
	"claude-sonnet-4-20250514":   true,
}

// retiredFamilies are name prefixes of which every model is retired.
var retiredFamilies = []string{"claude-3-", "claude-2", "claude-instant"}

// RetiredModel reports whether Anthropic has retired the model name names.
func (a *Adapter) RetiredModel(name string) bool {
	if retiredModels[name] {
		return true
	}
	for _, family := range retiredFamilies {
		if strings.HasPrefix(name, family) {
			return true
		}
	}
	return false
}
