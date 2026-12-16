package claude

// retiredModels are the CLI model names of Claude models Anthropic has
// retired, by the name CLIModel derives from their Bedrock model ID. A model ID
// that names one fails instead of reaching Claude Code, so it is never answered
// by another model without the caller knowing. Any other Claude name goes to
// Claude Code as it is, so a new model works before this list changes. Add a
// model here once it is retired, not when its retirement is announced, with
// its undated name too: claude 2.1.337 answers claude-opus-4-1 and
// claude-opus-4-0 with claude-opus-5-5 and reports no error.
// https://platform.claude.com/docs/en/about-claude/model-deprecations
var retiredModels = map[string]bool{
	"claude-sonnet-4-5-20250929": true,
	"claude-sonnet-4-5":          true,
	"claude-opus-4-1-20250805":   true,
	"claude-opus-4-1":            true,
	"claude-opus-4-20250514":     true,
	"claude-opus-4-0":            true,
	"claude-sonnet-4-20250514":   true,
	"claude-sonnet-4-0":          true,
	"claude-3-7-sonnet-20250219": true,
	"claude-3-5-haiku-20241022":  true,
	"claude-3-haiku-20240307":    true,
	"claude-3-opus-20240229":     true,
	"claude-3-5-sonnet-20241022": true,
	"claude-3-5-sonnet-20240620": true,
	"claude-3-sonnet-20240229":   true,
	"claude-2.1":                 true,
	"claude-2.0":                 true,
	"claude-1.3":                 true,
	"claude-1.2":                 true,
	"claude-1.1":                 true,
	"claude-1.0":                 true,
	"claude-instant-1.2":         true,
	"claude-instant-1.1":         true,
	"claude-instant-1.0":         true,
	"claude-instant":             true, // anthropic.claude-instant-v1
}

// RetiredModel reports whether name is a Claude model Anthropic has retired.
func (a *Adapter) RetiredModel(name string) bool {
	return retiredModels[name]
}
