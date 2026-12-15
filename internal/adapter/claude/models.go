package claude

// knownModels are the CLI model names a Claude model ID maps to without a
// --model-map rule: the models Claude Code serves, by the name CLIModel
// derives from their Bedrock model ID. A retired or unknown model is left out
// on purpose, so its requests fail instead of being answered by another model
// without the caller knowing. Update this list when Anthropic releases or
// retires a model: https://platform.claude.com/docs/en/about-claude/models/overview
var knownModels = map[string]bool{
	"claude-fable-5-2":          true,
	"claude-fable-5-1":          true,
	"claude-fable-5":            true,
	"claude-mythos-5-2":         true,
	"claude-mythos-5-1":         true,
	"claude-mythos-5":           true,
	"claude-opus-5-5":           true,
	"claude-opus-5":             true,
	"claude-opus-4-8":           true,
	"claude-opus-4-7":           true,
	"claude-opus-4-6":           true,
	"claude-opus-4-5":           true,
	"claude-opus-4-5-20251101":  true,
	"claude-sonnet-5-5":         true,
	"claude-sonnet-5":           true,
	"claude-sonnet-4-6":         true,
	"claude-haiku-5-5":          true,
	"claude-haiku-4-5":          true,
	"claude-haiku-4-5-20251001": true,
}

// KnownModel reports whether name is a model Claude Code serves.
func (a *Adapter) KnownModel(name string) bool {
	return knownModels[name]
}
