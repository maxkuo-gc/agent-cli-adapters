# Entry point for development and checks. Needs Go (version in go.mod), git, bash, Node.js (npx, for rulesync-check) and shellcheck.
# `make check` runs the same checks as CI; the Go checks are skipped while there are no Go packages.
SHELL := bash
# pipefail: `command | filter` in a recipe must take the command's exit code, or its failure is swallowed.
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

# Pin rulesync: different versions generate different files, and unpinned machines keep rewriting each other's output.
# To upgrade, change it here, rerun `make rulesync` and commit the output with it.
RULESYNC_VERSION := 16.21.0
# Minimum total coverage, in percent. Only raise it; CI stops here when new code comes without tests.
COVERAGE_MIN := 85
BINARY := bin/agent-cli-adapters
# The Go packages that exist; empty means there is no code yet. testdata/ is not a package.
GO_PKGS := $(shell go list ./... 2>/dev/null)
# Coverage leaves out cmd/: main only calls Run in internal/, which is tested, and that one line never runs in a test.
COVER_PKGS := $(shell go list ./... 2>/dev/null | grep -v '/cmd/' | paste -sd, -)
# CI passes the PR's base (for example origin/dev) so the docs filename lock covers the whole PR; empty locally.
DOCS_BASE ?=

.PHONY: help install format format-check vet lint mod-check test test-cov acceptance build hygiene-check \
	shellcheck rulesync rulesync-check docs docs-check check

help:
	@echo "Setup"
	@echo "  make install         download the Go dependencies and enable the pre-commit hook in .githooks/"
	@echo ""
	@echo "Everyday"
	@echo "  make format          format the code with gofmt"
	@echo "  make test            run go test with -race"
	@echo "  make build           build $(BINARY)"
	@echo "  make acceptance      run the acceptance tests against the real claude and codex (uses subscription quota; not in make check)"
	@echo "  make rulesync        regenerate CLAUDE.md, .claude/ and .cursor/ from .rulesync/"
	@echo "  make docs            regenerate the PRD, spec and ADR dashboards (removes the tags of implemented PRDs)"
	@echo ""
	@echo "Before committing (CI runs the same set)"
	@echo "  make check           format-check vet lint mod-check test-cov hygiene-check shellcheck rulesync-check docs-check"
	@echo "  make format-check    check gofmt formatting without changing files"
	@echo "  make vet             go vet"
	@echo "  make lint            staticcheck (pinned by the tool directive in go.mod)"
	@echo "  make mod-check       go.mod and go.sum must match what go mod tidy produces"
	@echo "  make test-cov        go test plus the total coverage minimum ($(COVERAGE_MIN)%)"
	@echo "  make hygiene-check   scan the files git tracks for keys, credentials, local paths and email addresses"
	@echo "  make shellcheck      check the shell scripts in scripts/ and .githooks/"
	@echo "  make rulesync-check  regenerate the AI configuration and check that it matches the index"
	@echo "  make docs-check      check the format and dashboards of the PRDs, specs and ADRs"

install:
	go mod download
	git config core.hooksPath .githooks
	@echo "Enabled .githooks/pre-commit (docs governance)."

format:
	gofmt -w .

format-check:
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "format-check: these files are not formatted with gofmt; run make format:"; \
		echo "$$files"; \
		exit 1; \
	fi

# Also vet the files behind the acceptance build tag: make check does not run the acceptance tests, so nothing else would notice them break.
vet:
	@if [ -z "$(GO_PKGS)" ]; then echo "vet: no Go packages yet, skipped."; exit 0; fi; \
	go vet ./... && go vet -tags acceptance ./...

lint:
	@if [ -z "$(GO_PKGS)" ]; then echo "lint: no Go packages yet, skipped."; exit 0; fi; \
	go tool staticcheck ./...

# Fails when dependencies changed without go mod tidy, so a missing go.sum entry is not first found on another machine.
mod-check:
	go mod tidy -diff

test:
	@if [ -z "$(GO_PKGS)" ]; then echo "test: no Go packages yet, skipped."; exit 0; fi; \
	go test -race ./...

# -coverpkg lists every package, so a package without test files counts as 0% and untested code pulls the total below the minimum.
test-cov:
	@if [ -z "$(GO_PKGS)" ]; then echo "test-cov: no code yet, skipped."; exit 0; fi; \
	go test -race -coverpkg=$(or $(COVER_PKGS),./...) -coverprofile=coverage.out ./...; \
	total="$$(go tool cover -func=coverage.out | awk '/^total:/ { sub("%", "", $$NF); print $$NF }')"; \
	echo "test-cov: total coverage $${total}%, minimum $(COVERAGE_MIN)%."; \
	if ! awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit !(t + 0 >= m + 0) }'; then \
		echo "test-cov: coverage is below the minimum. Add tests for the new code."; \
		exit 1; \
	fi

# Runs against the real claude and codex: uses subscription quota and needs both signed in. Not in make check or CI.
acceptance:
	@if [ -z "$(GO_PKGS)" ]; then echo "acceptance: no Go packages yet, skipped."; exit 0; fi; \
	go test -tags acceptance -count=1 -run Acceptance ./...

build:
	@if [ ! -d cmd/agent-cli-adapters ]; then echo "build: no cmd/agent-cli-adapters/ yet, skipped."; exit 0; fi; \
	go build -o $(BINARY) ./cmd/agent-cli-adapters

hygiene-check:
	bash scripts/hygiene-check.sh

shellcheck:
	@command -v shellcheck >/dev/null || { echo "shellcheck: not installed. On macOS, run brew install shellcheck."; exit 1; }
	git ls-files -z 'scripts/*.sh' '.githooks/*' | xargs -0 shellcheck

rulesync:
	npx -y rulesync@$(RULESYNC_VERSION) generate

# The generated files must match what is committed, and none may lack a source in .rulesync/.
# Note: rulesync deletes skills in .claude/skills/ that have no source; keep personal skills in ~/.claude/skills/.
rulesync-check:
	npx -y rulesync@$(RULESYNC_VERSION) generate
	@if ! git diff --quiet -- CLAUDE.md .claude .cursor \
		|| [ -n "$$(git ls-files --others --exclude-standard -- CLAUDE.md .claude .cursor)" ]; then \
		git status --short -- CLAUDE.md .claude .cursor; \
		echo "rulesync-check: the generated files differ from the index. After changing .rulesync/, run make rulesync and git add the output in the same commit; do not edit CLAUDE.md or the copies under .claude/ directly."; \
		exit 1; \
	fi

# The spec script exits 3 after removing the tags of implemented PRDs (stage those files yourself). That is not a failure, so go on to the ADR dashboard.
docs:
	bash scripts/docs-governance-prd.sh dashboard
	rc=0; bash scripts/docs-governance-spec.sh || rc=$$?; [ $$rc -eq 0 ] || [ $$rc -eq 3 ]
	bash scripts/docs-governance-adr.sh dashboard

docs-check:
	bash scripts/docs-governance-prd.sh check $(DOCS_BASE)
	bash scripts/docs-governance-spec.sh check
	bash scripts/docs-governance-adr.sh check $(DOCS_BASE)

check: format-check vet lint mod-check test-cov hygiene-check shellcheck rulesync-check docs-check
