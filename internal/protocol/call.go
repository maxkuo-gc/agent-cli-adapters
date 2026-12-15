package protocol

import (
	"bytes"
	"encoding/json"
	"io"
)

// Operation names in the adapter call.
const (
	OperationConverse       = "Converse"
	OperationConverseStream = "ConverseStream"
)

// Call is the adapter call Floci writes to stdin.
type Call struct {
	Operation string
	RequestID string
	ModelID   string
	// ProfileModelIDs is the model ID of each model of the application
	// inference profile that ModelID names, in the profile's order. It is nil
	// when the call carries none.
	ProfileModelIDs []string
	// Request is the caller's Converse body, unchanged.
	Request json.RawMessage
}

// rawCall keeps protocolVersion and operation as raw JSON so error messages
// can quote exactly what was received.
type rawCall struct {
	ProtocolVersion json.RawMessage `json:"protocolVersion"`
	Operation       json.RawMessage `json:"operation"`
	RequestID       json.RawMessage `json:"requestId"`
	ModelID         json.RawMessage `json:"modelId"`
	ProfileModelIDs json.RawMessage `json:"profileModelIds"`
	Request         json.RawMessage `json:"request"`
}

// ReadCall reads stdin to the end and runs checks 1 to 4 of the spec's
// request checks. A failed check is returned as an *Error of KindValidation.
func ReadCall(r io.Reader) (Call, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return Call{}, Errorf(KindInternal, "agent-cli-adapters could not read standard input: %v.", err)
	}
	if !isObject(data) {
		return Call{}, Errorf(KindValidation, "The request on standard input is not a JSON object.")
	}
	var raw rawCall
	if err := json.Unmarshal(data, &raw); err != nil {
		return Call{}, Errorf(KindValidation, "The request on standard input is not a JSON object.")
	}
	if !bytes.Equal(raw.ProtocolVersion, []byte("1")) {
		return Call{}, Errorf(KindValidation, "Unsupported protocolVersion %s; this adapter supports 1.", quote(raw.ProtocolVersion))
	}
	var operation string
	if json.Unmarshal(raw.Operation, &operation) != nil ||
		(operation != OperationConverse && operation != OperationConverseStream) {
		return Call{}, Errorf(KindValidation, "Unsupported operation %s; expected Converse or ConverseStream.", quote(raw.Operation))
	}
	var modelID string
	if json.Unmarshal(raw.ModelID, &modelID) != nil || modelID == "" || !isObject(raw.Request) {
		return Call{}, Errorf(KindValidation, "The request is missing modelId or request.")
	}
	var requestID string
	// requestId is informational; a missing or non-string value leaves it empty.
	_ = json.Unmarshal(raw.RequestID, &requestID)
	var profileModelIDs []string
	// Floci sends profileModelIds only for an application inference profile.
	// A value that is not an array of strings is treated as missing.
	if json.Unmarshal(raw.ProfileModelIDs, &profileModelIDs) != nil || len(profileModelIDs) == 0 {
		profileModelIDs = nil
	}
	return Call{Operation: operation, RequestID: requestID, ModelID: modelID, ProfileModelIDs: profileModelIDs, Request: raw.Request}, nil
}

// isObject reports whether data is a single JSON object.
func isObject(data []byte) bool {
	trimmed := bytes.TrimSpace(data)
	return len(trimmed) > 0 && trimmed[0] == '{' && json.Valid(trimmed)
}

// quote renders a raw JSON value for an error message, or "missing".
func quote(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "missing"
	}
	var compact bytes.Buffer
	if json.Compact(&compact, raw) != nil {
		return "missing"
	}
	const limit = 40
	if compact.Len() > limit {
		return compact.String()[:limit] + "..."
	}
	return compact.String()
}
