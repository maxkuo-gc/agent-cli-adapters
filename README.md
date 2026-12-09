# agent-cli-adapters

English | [繁體中文](./README.zh-TW.md)

Adapters that let coding-agent CLIs answer Amazon Bedrock Converse requests. One Go binary, one subcommand per CLI:

```text
agent-cli-adapters claude   # Claude Code CLI
agent-cli-adapters codex    # Codex CLI
```

The Bedrock Runtime `cli` backend of [Floci](https://github.com/floci-io/floci), a local AWS emulator, runs this binary once per request: it writes the request to standard input and reads ConverseStream events from standard output. Point a program that calls Bedrock through an SDK such as boto3 at Floci, and it is answered with the Claude or ChatGPT plan you are already signed in to. The protocol is defined by Floci in `docs/services/bedrock-runtime.md` (CLI Backend).

**Status: in design, nothing usable yet.** The requirements for the first version are in [`docs/PRD/`](./docs/PRD/).

## Scope

- For one person developing on their own machine, with Floci running as a native binary or in dev mode.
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
├── Makefile                  # entry point for every command; make help lists them
├── go.mod                    # Go version, dependencies and tools (staticcheck)
├── .rulesync/                # the single source of AI rules and skills
├── .githooks/pre-commit      # document governance (enabled by make install)
├── .github/workflows/        # ci.yml: checks on PRs and after merge; release.yml: manual tag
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
