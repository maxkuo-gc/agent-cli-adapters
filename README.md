# agent-cli-adapters

[![Release](https://img.shields.io/github/v/release/maxkuo-gc/agent-cli-adapters)](https://github.com/maxkuo-gc/agent-cli-adapters/releases/latest)
[![License](https://img.shields.io/github/license/maxkuo-gc/agent-cli-adapters)](./LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/maxkuo-gc/agent-cli-adapters)](./go.mod)

English | [繁體中文](./README.zh-TW.md)

Adapters that let coding-agent CLIs answer Amazon Bedrock Converse requests. One Go binary, one subcommand per CLI:

```text
agent-cli-adapters claude   # Claude Code CLI
agent-cli-adapters codex    # Codex CLI
```

The Bedrock Runtime `cli` backend of [Floci](https://github.com/floci-io/floci), a local AWS emulator, runs this binary once per request: it writes the request to standard input and reads ConverseStream events from standard output. Point a program that calls Bedrock through an SDK such as boto3 at Floci, and it is answered with the Claude or ChatGPT plan you are already signed in to. The protocol is defined by Floci in the [CLI Backend](https://github.com/floci-io/floci/blob/main/docs/services/bedrock-runtime.md#cli-backend) section of its Bedrock Runtime documentation. Floci also translates InvokeModel and InvokeModelWithResponseStream bodies into Converse calls, so those work too: Anthropic Claude Messages bodies with `claude`, and OpenAI Chat Completions bodies on an `openai.*` model ID with `codex`.

**Status:** released, latest version on the [releases](https://github.com/maxkuo-gc/agent-cli-adapters/releases) page. Floci's `cli` backend is in Floci 2.7.0 and later; 2.6.0 and earlier do not have it. The adapters answer text conversations (system prompt, history, streaming) and support [tools](#tools), so agents built with Strands or LangChain work. Images, documents, `outputConfig` and extended thinking are rejected with a `ValidationException`.

## Install

macOS and Linux, amd64 and arm64. Download the archive for your platform from the [releases](https://github.com/maxkuo-gc/agent-cli-adapters/releases) with `curl` or `gh release download`, and put the binary on your `PATH`:

```bash
tar -xzf agent-cli-adapters_<version>_darwin_arm64.tar.gz agent-cli-adapters
install -m 0755 agent-cli-adapters /usr/local/bin/
agent-cli-adapters --version
```

macOS blocks a binary downloaded with a browser the first time it runs. Download it with `curl` instead, or run `xattr -d com.apple.quarantine agent-cli-adapters`.

Checked against Claude Code 2.1.337 and codex-cli 0.170.0 ([acceptance steps](./docs/runbook/runbook-acceptance.md)).

You also need the CLI itself, installed and signed in on the same machine: [Claude Code](https://docs.anthropic.com/en/docs/claude-code) (`claude auth login`) or the [Codex CLI](https://github.com/openai/codex) (`codex login`).

## Use with Floci

Run Floci on your machine (native binary, JAR or dev mode; the command runs where Floci runs; for a container, see [Run in a container](#run-in-a-container)) with:

```bash
export FLOCI_SERVICES_BEDROCK_RUNTIME_BACKEND=cli
export FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_COMMAND=/usr/local/bin/agent-cli-adapters
export FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS=claude        # or: codex
```

Floci splits `CLI_ARGS` on commas, for example `codex,--codex-home,/path/to/codex-home`. Raise your SDK's read timeout above Floci's request timeout (300 seconds by default); boto3 gives up after 60 seconds and retries, which starts the CLI again. For example:

```python
import boto3
from botocore.config import Config

client = boto3.client(
    "bedrock-runtime",
    endpoint_url="http://localhost:4566",
    region_name="us-east-1",
    aws_access_key_id="test",  # EXAMPLE: Floci does not check credentials
    aws_secret_access_key="test",  # EXAMPLE
    # Above Floci's request timeout, and no retry that would start the CLI again.
    config=Config(read_timeout=330, retries={"total_max_attempts": 1}),
)
response = client.converse(
    modelId="us.anthropic.claude-sonnet-5-5-v1:0",  # with codex: openai.gpt-6-sol
    messages=[{"role": "user", "content": [{"text": "Say hi in one word."}]}],
)
print(response["output"]["message"]["content"][0]["text"])
```

Each request's model ID is mapped to a CLI model. The adapter tries these in order and uses the first that matches:

1. `--model <name>`: one CLI model for every request, whatever the ID. It also accepts aliases such as `sonnet`.
2. A rule in the `--model-map <file>` file.
3. The built-in mapping:

   | Subcommand | Model ID | CLI model |
   |---|---|---|
   | `claude` | `us.anthropic.claude-sonnet-5-5-v1:0` (Bedrock form, any cross-region prefix or ARN) | `claude-sonnet-5-5` |
   | `claude` | `claude-opus-5-5` | `claude-opus-5-5` |
   | `codex` | `openai.gpt-6-sol` (this project's convention; Bedrock has no Codex model IDs) | `gpt-6-sol` |

   For `claude` this covers every Claude model ID except retired models, such as Sonnet 4.5, Opus 4.1 and the Claude 3 family. A model newer than the adapter goes to Claude Code as it is. The retired list is in [`docs/spec/protocol.md`](./docs/spec/protocol.md).
4. `--default-model <name>`.

A model ID none of these maps is rejected with `ValidationException`, before the CLI starts. That includes the ID of a retired Claude model, such as `us.anthropic.claude-sonnet-4-5-20250929-v1:0`: the adapter never answers it with another model on its own. To have it answered anyway, map it in `--model-map` or set `--default-model`. When a map rule or `--default-model` picks a CLI model other than the one the ID names, the adapter logs a `model_substituted` warning with `model_id` and `cli_model` on stderr. `--model` is an explicit choice for every request and is not logged.

The `--model-map` file is a JSON object from a model ID to a CLI model. A key ending in `*` is a prefix. Keys are compared with the model ID as received, with its ARN prefix removed, and with its ARN prefix and cross-region prefix (`us.`, `us-gov.`, `eu.`, `apac.`, `jp.`, `au.`, `ca.`, `global.`) removed. An exact key beats any prefix, and the longest prefix wins; between two prefixes of the same length, the one that sorts first alphabetically wins:

```json
{
  "anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5",
  "anthropic.claude-3*": "haiku",
  "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE": "opus"
}
```

An application inference profile ARN names no model, so Floci also sends `profileModelIds`, the model ID of each model the profile stores, in order. The adapter then maps the first of them, after one extra step: a rule whose key matches the profile ARN (the whole ARN, the ID after its last `/`, or a prefix of either) comes right after `--model` and wins over everything else. Without such a rule, the first model ID goes through the map rules, the built-in mapping and `--default-model` as above. `model_substituted` then also carries `profile_model_id`, and `model_id` stays the profile ARN. A first model ID none of these maps is rejected with a message naming that ID and the profile. A call without `profileModelIds` is mapped from its model ID as before.

Note: before this mapping, the `claude` subcommand passed any `anthropic.claude-*` ID through to Claude Code. A retired model's ID now fails until you add a rule or `--default-model`; other IDs and `--model` work as before.

| Flag | Subcommand | Meaning |
|---|---|---|
| `--model` | both | CLI model for every request |
| `--model-map` | both | JSON file of model ID rules; they win over the built-in mapping |
| `--default-model` | both | CLI model for a model ID that nothing else maps; default: reject the request |
| `--claude-path`, `--codex-path` | one each | the CLI's executable; default: found on `PATH` |
| `--claude-config-dir` | `claude` | absolute path, set as `CLAUDE_CONFIG_DIR` |
| `--codex-home` | `codex` | absolute path, set as `CODEX_HOME`; default `$HOME/.codex` |
| `--debug` | both | log at debug level and copy the CLI's stderr to stderr |

### Tools

Define tools in `toolConfig` as for Bedrock. The model decides which to call, the adapter returns the calls with `stopReason: tool_use`, and your program runs them and sends the results back. The adapter and the CLI never run a tool.

- Both CLIs can return several calls in one response. The model decides; it may also split them over two turns.
- `toolChoice` `any` and `tool` are requested through the system prompt, because neither CLI can force a call. If the model does not comply, the request fails with `ModelErrorException`.
- Not supported: `systemTool`, `strict: true`, and images or documents in a `toolResult`.
- Tool loops checked with Strands and LangChain (`with_structured_output`) through Floci 2.7.0.

What the adapters turn off:

- Claude Code runs with none of its own tools, no settings files, none of your MCP servers or plugins, and no saved session. With tools in the request, the adapter starts a small MCP server of its own that only lists them.
- Codex runs with a read-only sandbox, none of its own tools, and an ephemeral thread. The adapter reads your `config.toml`, never writes it, and turns off every MCP server in it. If it cannot read or parse the file it refuses to run.
- Two things cannot be turned off, so the model can see them and repeat them in an answer. Claude Code adds your account's email address and basic system information to every request. Codex adds your global `AGENTS.md`; to leave it out, pass `--codex-home` with another signed-in directory that has none.
- Neither CLI receives `ANTHROPIC_API_KEY`, `OPENAI_API_KEY` or any variable outside `PATH`, `HOME`, `USER`, `LOGNAME`, `LANG`, `LC_*`, `TMPDIR` and `TZ`, so they use your subscription sign-in.

Errors come back as Bedrock errors: not signed in is `AccessDeniedException`, a reached usage limit is `ThrottlingException`, an unknown model or an input that is too long is `ValidationException`, and a CLI that is not installed is `ServiceUnavailableException`.

## Run in a container

`docker/Dockerfile` builds one image with Floci, the adapter, Claude Code and the Codex CLI, for Docker or Podman on your own machine. It starts from Floci's published image. You sign in to each CLI once inside the container, and the sign-in stays in a named volume:

```bash
docker build -f docker/Dockerfile --build-arg FLOCI_IMAGE=docker.io/floci/floci:2.7.0 -t floci-cli .
docker volume create floci-cli-logins
docker run -d --name floci -p 127.0.0.1:4566:4566 -v floci-cli-logins:/app/cli-logins floci-cli
docker exec -it -u 1001 floci claude auth login
```

Codex, Podman, building Floci's JVM image from source instead, and troubleshooting: [`docs/guide/guide-container.md`](./docs/guide/guide-container.md) (in Chinese).

## Scope

- For one person developing on their own machine, with Floci running as a native binary, in dev mode, or in a container built from this repository's `docker/Dockerfile`.
- It uses the CLI's own subscription sign-in. For CI, shared runners, or several people sharing one plan, use Floci's `proxy` backend with an API key instead; sharing one subscription among several people breaks Anthropic's and OpenAI's terms.
- This project is not affiliated with Anthropic, OpenAI or Amazon Web Services, and is not an official project of theirs. Claude Code, Codex and Amazon Bedrock are trademarks of their owners and are named here only to describe compatibility.

## Development

Requirements: Go (version in `go.mod`), `make`, `git`, `shellcheck`, Node.js (`make rulesync-check` uses `npx`).

```bash
make install   # download dependencies, enable .githooks/
make help      # every command
make check     # run before committing; CI runs the same set
```

`make check` covers gofmt, `go vet`, staticcheck (pinned through the `tool` directive in `go.mod`), `go mod tidy` consistency, `go test -race` with a total coverage threshold, and checks for secrets, shell scripts, AI configuration and document format.

## Layout

```text
.
├── CLAUDE.md                 # generated from .rulesync/rules/overview.md; do not edit
├── CONTEXT.md                # domain glossary
├── LICENSE                   # MIT
├── Makefile                  # entry point for every command; make help lists them
├── go.mod                    # Go version, dependencies and tools (staticcheck)
├── .rulesync/                # the single source of AI rules and skills
├── .githooks/pre-commit      # document governance (enabled by make install)
├── .github/workflows/        # ci.yml: checks on PRs and after merge; release.yml: manual release with binaries
├── .goreleaser.yaml          # release archives for macOS and Linux
├── docker/Dockerfile         # Floci with the adapter and both CLIs
├── docs/
│   ├── PRD/                  # requirements: what a change does and when it is done
│   ├── spec/                 # how the system works now
│   ├── adr/                  # why a decision was made
│   ├── runbook/              # step-by-step procedures
│   ├── guide/                # guides for a role
│   └── reports/              # results of an investigation or measurement
└── scripts/                  # document governance and secret scanning
```

Code lives in `cmd/agent-cli-adapters/` (a one-line `main`) and `internal/`. Tests sit next to the code they test, and fake CLIs live in `testdata/`.

## Workflow

New features go through PRD → spec → implementation → alignment, one skill per step:

```text
idea -[create-prd]-> PRD -[prd-to-spec]-> spec with work-in-progress tags -> implementation -[align-spec]-> tags removed, PRD archived
```

Branches have two levels: feature branches are squash-merged into `dev`, `dev` is merged into `main` with a merge commit, and releases are tagged by hand. See `CLAUDE.md` and [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md).

Text inside code (comments, error messages, logs) is in English. The README comes in English and Chinese; PRDs, specs and ADRs are written in Chinese. The rules are in `.rulesync/rules/open-source.md`.

## License

MIT. See [`LICENSE`](./LICENSE).
