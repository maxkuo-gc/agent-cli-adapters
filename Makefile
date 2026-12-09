# 開發與檢查的入口。需要：uv、git、bash、Node.js（rulesync-check 用 npx）、shellcheck。
# `make check` 與 CI 跑同一組檢查；Python 相關的檢查在 src/、tests/ 還不存在時略過。
SHELL := bash
# pipefail：recipe 裡 `指令 | 過濾` 的結束碼要是前面那個指令的，不然失敗會被吞掉。
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := help

# rulesync 的版本要鎖住：不同版本產出的檔案不一樣，沒鎖時會在不同機器上互相改來改去。
# 要升版就改這裡，重跑 `make rulesync`，把產出一起 commit。
RULESYNC_VERSION := 16.21.0
PY_SRC := src
PY_TESTS := tests
# CI 傳 PR 的 base（例如 origin/dev），讓文件的檔名鎖比對整個 PR；本機留空。
DOCS_BASE ?=

.PHONY: help install format format-check type-check test test-cov hygiene-check shellcheck \
	rulesync rulesync-check docs docs-check check

help:
	@echo "設定"
	@echo "  make install         安裝依賴（uv sync），並啟用 .githooks/ 的 pre-commit"
	@echo ""
	@echo "日常"
	@echo "  make format          ruff 自動修正與排版"
	@echo "  make test            跑 pytest"
	@echo "  make rulesync        從 .rulesync/ 重產 CLAUDE.md、.claude/、.cursor/"
	@echo "  make docs            重產 PRD、spec、ADR 三個看板（會拔掉已實作 PRD 的施工標籤）"
	@echo ""
	@echo "提交前（CI 跑同一組）"
	@echo "  make check           format-check type-check test-cov hygiene-check shellcheck rulesync-check docs-check"
	@echo "  make format-check    ruff lint 與排版檢查，不改檔"
	@echo "  make type-check      mypy"
	@echo "  make test-cov        pytest 加 coverage 門檻（門檻在 pyproject.toml）"
	@echo "  make hygiene-check   掃 git 追蹤的檔案有沒有金鑰與憑證"
	@echo "  make shellcheck      檢查 scripts/ 與 .githooks/ 的 shell"
	@echo "  make rulesync-check  重產 AI 設定並確認跟暫存區一致"
	@echo "  make docs-check      PRD、spec、ADR 的格式與看板檢查"

install:
	uv sync --locked
	git config core.hooksPath .githooks
	@echo "已啟用 .githooks/pre-commit（文件治理）。"

format:
	uv run --locked ruff check --fix .
	uv run --locked ruff format .

format-check:
	uv run --locked ruff check .
	uv run --locked ruff format --check .

type-check:
	@if [ -d $(PY_SRC) ]; then \
		uv run --locked mypy $(PY_SRC); \
	else \
		echo "type-check：還沒有 $(PY_SRC)/，略過。"; \
	fi

test:
	@if [ -d $(PY_TESTS) ]; then \
		uv run --locked pytest; \
	else \
		echo "test：還沒有 $(PY_TESTS)/，略過。"; \
	fi

# 有程式碼卻沒有測試時要失敗，不能印一行「略過」就當通過。
test-cov:
	@if [ -d $(PY_TESTS) ]; then \
		uv run --locked pytest --cov --cov-report=term-missing; \
	elif [ -d $(PY_SRC) ]; then \
		echo "test-cov：有 $(PY_SRC)/ 卻沒有 $(PY_TESTS)/。新增的程式碼要配測試。"; \
		exit 1; \
	else \
		echo "test-cov：還沒有程式碼，略過。"; \
	fi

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

check: format-check type-check test-cov hygiene-check shellcheck rulesync-check docs-check
