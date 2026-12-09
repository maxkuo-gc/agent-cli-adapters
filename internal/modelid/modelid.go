// Package modelid holds the model ID rules every adapter shares: removing an
// ARN and a cross-region prefix, and checking a CLI model name. Each adapter
// maps the rest itself.
package modelid

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	regionPrefix = regexp.MustCompile(`^[a-z0-9-]+$`)
	cliModel     = regexp.MustCompile(`^[a-z0-9][a-z0-9.-]*$`)
)

// TrimVendor returns what follows vendor (such as "anthropic.") in modelID,
// after dropping an ARN prefix and a cross-region prefix such as "us." or
// "global.". It returns false when modelID does not name a model of vendor.
func TrimVendor(modelID, vendor string) (string, bool) {
	id := Base(modelID)
	if rest, ok := strings.CutPrefix(id, vendor); ok {
		return rest, true
	}
	region, rest, ok := strings.Cut(id, ".")
	if !ok || !regionPrefix.MatchString(region) {
		return "", false
	}
	return strings.CutPrefix(rest, vendor)
}

// Base drops an ARN prefix: for an ARN it returns the part after the last "/",
// and any other model ID unchanged.
func Base(modelID string) string {
	if !strings.HasPrefix(modelID, "arn:") {
		return modelID
	}
	return modelID[strings.LastIndex(modelID, "/")+1:]
}

// Valid reports whether name is safe to pass to a CLI as a model name. The
// name ends up in an argument or a JSON-RPC parameter, so spaces, newlines
// and a leading "-" are never allowed.
func Valid(name string) bool {
	return cliModel.MatchString(name)
}

// ValidFlag reports whether a --model value is acceptable. It is set by
// whoever runs the adapter, so CLI aliases such as "sonnet" are allowed, but
// it still ends up in an argument.
func ValidFlag(value string) bool {
	if value == "" || strings.HasPrefix(value, "-") {
		return false
	}
	for _, r := range value {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return false
		}
	}
	return true
}
