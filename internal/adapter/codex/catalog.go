package codex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"

	"github.com/maxkuo-gc/agent-cli-adapters/internal/adapter"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/proc"
	"github.com/maxkuo-gc/agent-cli-adapters/internal/protocol"
)

// catalogFile is the model catalog's name in the run directory.
const catalogFile = "models.json"

// catalogOverrides are the model catalog fields that decide which of its own
// tools Codex offers the model. The --disable flags do not reach them: with
// only the flags, codex-cli 0.170.0, 0.174.0 and 0.178.0 still offer exec (code
// mode), sleep and spawn_agent. With these values the model is offered nothing.
var catalogOverrides = map[string]json.RawMessage{
	"tool_mode":                    json.RawMessage(`null`),
	"multi_agent_version":          json.RawMessage(`"disabled"`),
	"shell_type":                   json.RawMessage(`"disabled"`),
	"apply_patch_tool_type":        json.RawMessage(`null`),
	"experimental_supported_tools": json.RawMessage(`[]`),
	"supports_search_tool":         json.RawMessage(`false`),
	// In this request format Codex sends the base instructions twice when
	// there is no tool to list, which doubles the cost of the system prompt.
	"use_responses_lite": json.RawMessage(`false`),
}

// writeCatalog asks Codex for its model catalog, takes Codex's own tools out
// of every model and writes the result to the run directory. It returns the
// file's path. The catalog is built for each call, so it always matches the
// installed Codex. spec is how app-server will be started, without Args.
//
// A catalog that cannot be built stops the run: without it, the model could
// call tools the caller never gave it.
func writeCatalog(ctx context.Context, spec proc.Spec) (string, error) {
	spec.Args = []string{"debug", "models"}
	p, err := proc.Start(ctx, spec)
	if err != nil {
		return "", adapter.StartFailed(info, err)
	}
	defer p.Close()
	// Codex reads nothing here; a close error would not change what it prints.
	_ = p.Stdin().Close()
	data, readErr := io.ReadAll(p.Stdout())
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	<-p.Exited()
	if readErr != nil || p.ExitCode() != 0 {
		return "", noCatalog()
	}
	data, err = withoutTools(data)
	if err != nil {
		return "", noCatalog()
	}
	path := filepath.Join(spec.Dir, catalogFile)
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return "", adapter.Internal("write the Codex model list", err)
	}
	return path, nil
}

func noCatalog() *protocol.Error {
	return protocol.Errorf(protocol.KindModelError,
		"%s failed: agent-cli-adapters could not read its model list, which it needs to turn off Codex's own tools.", info.DisplayName)
}

// withoutTools applies catalogOverrides to every model of a catalog and leaves
// everything else in it as it is.
func withoutTools(data []byte) ([]byte, error) {
	var catalog map[string]json.RawMessage
	if err := json.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	var models []map[string]json.RawMessage
	if err := json.Unmarshal(catalog["models"], &models); err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("the catalog lists no models")
	}
	for i, model := range models {
		if model == nil {
			return nil, errors.New("the catalog has a null model")
		}
		maps.Copy(models[i], catalogOverrides)
	}
	changed, err := json.Marshal(models)
	if err != nil {
		return nil, err
	}
	catalog["models"] = changed
	return json.Marshal(catalog)
}

// catalogArgument is the -c value that makes Codex use the catalog at path.
func catalogArgument(path string) (string, error) {
	// A JSON string is also a valid TOML basic string, which is how -c reads it.
	quoted, err := json.Marshal(path)
	if err != nil {
		return "", err
	}
	return "model_catalog_json=" + string(quoted), nil
}
