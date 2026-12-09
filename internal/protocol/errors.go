// Package protocol implements the adapter side of version 1 of Floci's cli
// backend protocol: reading the adapter call from stdin and writing
// ConverseStream events to stdout.
//
// The protocol is defined by Floci, in the "CLI Backend" section of
// https://github.com/floci-io/floci/blob/main/docs/services/bedrock-runtime.md
package protocol

import "fmt"

// Kind is an error kind. Floci maps each kind to a Bedrock error.
type Kind string

// The error kinds of protocol version 1.
const (
	KindValidation   Kind = "validation"
	KindAccessDenied Kind = "accessDenied"
	KindThrottling   Kind = "throttling"
	KindTimeout      Kind = "timeout"
	KindUnavailable  Kind = "unavailable"
	KindModelError   Kind = "modelError"
	KindInternal     Kind = "internal"
)

// Error is a failure reported to Floci as an error event. Message reaches the
// caller unchanged, so it must never carry CLI output or conversation text.
type Error struct {
	Kind    Kind
	Message string
}

// Errorf returns an Error of the given kind with a formatted message.
func Errorf(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

func (e *Error) Error() string {
	return string(e.Kind) + ": " + e.Message
}
