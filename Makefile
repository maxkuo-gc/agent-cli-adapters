# 開發與檢查的入口。需要：Go（版本見 go.mod）、git、bash、Node.js（rulesync-check 用 npx）、shellcheck。
# `make check` 與 CI 跑同一組檢查；Go 相關的檢查在還沒有任何 Go 套件時略過。
SHELL := bash
# pipefail：recipe 裡 `指令 | 過濾` 的結束碼要是前面那個指令的，不然失敗會被吞掉。
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

# rulesync 的版本要鎖住：不同版本產出的檔案不一樣，沒鎖時會在不同機器上互相改來改去。
# 要升版就改這裡，重跑 `make rulesync`，把產出一起 commit。
RULESYNC_VERSION := 16.21.0
# 整體覆蓋率門檻（百分比）。只能往上調；新增程式碼沒配測試時 CI 會在這裡擋下。
COVERAGE_MIN := 85
BINARY := bin/agent-cli-adapters
# 目前有哪些 Go 套件；空的代表還沒有程式碼。testdata/ 不算套件。
GO_PKGS := $(shell go list ./... 2>/dev/null)
# 覆蓋率不算 cmd/：main 只呼叫 internal/ 裡可以測試的 Run，那一行在測試裡跑不到。
COVER_PKGS := $(shell go list ./... 2>/dev/null | grep -v '/cmd/' | paste -sd, -)
# CI 傳 PR 的 base（例如 origin/dev），讓文件的檔名鎖比對整個 PR；本機留空。
DOCS_BASE ?=

.PHONY: help install format format-check vet lint mod-check test test-cov acceptance build hygiene-check \
	shellcheck rulesync rulesync-check docs docs-check check

help:
	@echo "設定"
	@echo "  make install         下載 Go 依賴，並啟用 .githooks/ 的 pre-commit"
	@echo ""
	@echo "日常"
	@echo "  make format          gofmt 排版"
	@echo "  make test            跑 go test（含 -race）"
	@echo "  make build           編出 $(BINARY)"
	@echo "  make acceptance      對真的 claude、codex 跑驗收測試（用掉訂閱額度，不在 make check 裡）"
	@echo "  make rulesync        從 .rulesync/ 重產 CLAUDE.md、.claude/、.cursor/"
	@echo "  make docs            重產 PRD、spec、ADR 三個看板（會拔掉已實作 PRD 的施工標籤）"
	@echo ""
	@echo "提交前（CI 跑同一組）"
	@echo "  make check           format-check vet lint mod-check test-cov hygiene-check shellcheck rulesync-check docs-check"
	@echo "  make format-check    gofmt 檢查，不改檔"
	@echo "  make vet             go vet"
	@echo "  make lint            staticcheck（版本鎖在 go.mod 的 tool）"
	@echo "  make mod-check       go.mod、go.sum 要跟 go mod tidy 的結果一致"
	@echo "  make test-cov        go test 加整體覆蓋率門檻（$(COVERAGE_MIN)%）"
	@echo "  make hygiene-check   掃 git 追蹤的檔案有沒有金鑰與憑證"
	@echo "  make shellcheck      檢查 scripts/ 與 .githooks/ 的 shell"
	@echo "  make rulesync-check  重產 AI 設定並確認跟暫存區一致"
	@echo "  make docs-check      PRD、spec、ADR 的格式與看板檢查"

install:
	go mod download
	git config core.hooksPath .githooks
	@echo "已啟用 .githooks/pre-commit（文件治理）。"

format:
	gofmt -w .

format-check:
	@files="$$(gofmt -l .)"; \
	if [ -n "$$files" ]; then \
		echo "format-check：以下檔案沒有照 gofmt 排版，跑 make format："; \
		echo "$$files"; \
		exit 1; \
	fi

# 連 acceptance 標籤的檔案一起檢查：make check 不跑驗收測試，不這樣做的話它們壞了也沒人發現。
vet:
	@if [ -z "$(GO_PKGS)" ]; then echo "vet：還沒有 Go 套件，略過。"; exit 0; fi; \
	go vet ./... && go vet -tags acceptance ./...

lint:
	@if [ -z "$(GO_PKGS)" ]; then echo "lint：還沒有 Go 套件，略過。"; exit 0; fi; \
	go tool staticcheck ./...

# 依賴有增減卻沒跑 go mod tidy 時失敗，避免 go.sum 少了項目在別台機器才發現。
mod-check:
	go mod tidy -diff

test:
	@if [ -z "$(GO_PKGS)" ]; then echo "test：還沒有 Go 套件，略過。"; exit 0; fi; \
	go test -race ./...

# -coverpkg 列出全部套件，沒有測試檔的套件也以 0% 計入，有程式碼卻沒有測試時整體覆蓋率會掉到門檻以下。
test-cov:
	@if [ -z "$(GO_PKGS)" ]; then echo "test-cov：還沒有程式碼，略過。"; exit 0; fi; \
	go test -race -coverpkg=$(or $(COVER_PKGS),./...) -coverprofile=coverage.out ./...; \
	total="$$(go tool cover -func=coverage.out | awk '/^total:/ { sub("%", "", $$NF); print $$NF }')"; \
	echo "test-cov：整體覆蓋率 $${total}%，門檻 $(COVERAGE_MIN)%。"; \
	if ! awk -v t="$$total" -v m="$(COVERAGE_MIN)" 'BEGIN { exit !(t + 0 >= m + 0) }'; then \
		echo "test-cov：覆蓋率低於門檻。新增的程式碼要配測試。"; \
		exit 1; \
	fi

# 對真的 claude、codex 跑：會用掉訂閱額度，要先登入。不在 make check 與 CI 裡。
acceptance:
	@if [ -z "$(GO_PKGS)" ]; then echo "acceptance：還沒有 Go 套件，略過。"; exit 0; fi; \
	go test -tags acceptance -count=1 -run Acceptance ./...

build:
	@if [ ! -d cmd/agent-cli-adapters ]; then echo "build：還沒有 cmd/agent-cli-adapters/，略過。"; exit 0; fi; \
	go build -o $(BINARY) ./cmd/agent-cli-adapters

hygiene-check:
	bash scripts/hygiene-check.sh

shellcheck:
	@command -v shellcheck >/dev/null || { echo "shellcheck：沒有安裝。macOS 用 brew install shellcheck。"; exit 1; }
	git ls-files -z 'scripts/*.sh' '.githooks/*' | xargs -0 shellcheck

rulesync:
	npx -y rulesync@$(RULESYNC_VERSION) generate

# 產出要跟 commit 的一致，而且不能有 .rulesync/ 沒有來源的檔案。
# 注意：rulesync 會刪掉 .claude/skills/ 裡沒有來源的 skill，個人 skill 請放 ~/.claude/skills/。
rulesync-check:
	npx -y rulesync@$(RULESYNC_VERSION) generate
	@if ! git diff --quiet -- CLAUDE.md .claude .cursor \
		|| [ -n "$$(git ls-files --others --exclude-standard -- CLAUDE.md .claude .cursor)" ]; then \
		git status --short -- CLAUDE.md .claude .cursor; \
		echo "rulesync-check：產出跟暫存區不一致。改 .rulesync/ 之後跑 make rulesync，把產出 git add 進來一起 commit；不要直接改 CLAUDE.md 或 .claude/ 底下的副本。"; \
		exit 1; \
	fi

# spec 腳本在拔掉已實作 PRD 的標籤時回 3（被改到的檔案要自己 git add），不算失敗，繼續重產 ADR 看板。
docs:
	bash scripts/docs-governance-prd.sh dashboard
	rc=0; bash scripts/docs-governance-spec.sh || rc=$$?; [ $$rc -eq 0 ] || [ $$rc -eq 3 ]
	bash scripts/docs-governance-adr.sh dashboard

docs-check:
	bash scripts/docs-governance-prd.sh check $(DOCS_BASE)
	bash scripts/docs-governance-spec.sh check
	bash scripts/docs-governance-adr.sh check $(DOCS_BASE)

check: format-check vet lint mod-check test-cov hygiene-check shellcheck rulesync-check docs-check
