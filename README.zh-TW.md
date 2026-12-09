# agent-cli-adapters

[English](./README.md) | 繁體中文

讓寫程式用的 CLI 回答 Bedrock Converse 請求的轉接器。一支 Go 執行檔，每支 CLI 一個子指令：

```text
agent-cli-adapters claude   # Claude Code CLI
agent-cli-adapters codex    # Codex CLI
```

[Floci](https://github.com/floci-io/floci)（本機的 AWS 模擬器）的 Bedrock Runtime `cli` 後端，每個請求執行這支程式一次：從 stdin 交出請求，從 stdout 讀回 ConverseStream 事件。用 boto3 這類 SDK 呼叫 Bedrock 的程式，把 endpoint 指到 Floci，就能用你已經登入的 Claude 或 ChatGPT 訂閱回答。協定以 Floci 的 `docs/services/bedrock-runtime.md`〈CLI Backend〉為準。

**狀態：設計中，還沒有可以用的版本。** 第一版的需求見 [`docs/PRD/`](./docs/PRD/)。

## 使用範圍

- 給一個人在自己的電腦上開發用，搭配 Floci 的原生執行檔或開發模式。
- 用的是 CLI 本身的訂閱登入。CI、共用的 runner 或多人共用一個訂閱，請改用 Floci 的 `proxy` 後端配 API key；一個訂閱供多人使用違反 Anthropic 與 OpenAI 的條款。
- 這個專案跟 Anthropic、OpenAI、Amazon Web Services 無關，不是它們的官方專案。Claude Code、Codex、Amazon Bedrock 是各自公司的商標，這裡只用來說明相容性。

## 開發

需要：Go（版本見 `go.mod`）、`make`、`git`、`shellcheck`、Node.js（`make rulesync-check` 用 `npx`）。

```bash
make install   # 下載依賴，啟用 .githooks/
make help      # 所有指令
make check     # 提交前跑，CI 跑同一組
```

`make check` 包含 gofmt、`go vet`、staticcheck（版本鎖在 `go.mod` 的 `tool`）、`go mod tidy` 一致性、`go test -race` 加整體覆蓋率門檻，以及金鑰掃描、shellcheck、AI 設定與文件格式的檢查。

## 目錄

```text
.
├── CLAUDE.md                 # 由 .rulesync/rules/overview.md 產生，不要直接改
├── CONTEXT.md                # 網域詞彙
├── Makefile                  # 所有指令的入口，make help 看清單
├── go.mod                    # Go 版本、依賴與工具（staticcheck）
├── .rulesync/                # AI 規則與 skill 唯一的來源
├── .githooks/pre-commit      # 文件治理（make install 會啟用）
├── .github/workflows/        # ci.yml：PR 與合併後的檢查；release.yml：手動打 tag
├── docs/
│   ├── PRD/                  # 需求：這次要做什麼、怎樣算完成
│   ├── spec/                 # 現況：系統現在怎麼運作
│   ├── adr/                  # 決策：當時為什麼這樣選
│   ├── runbook/              # 步驟：照著做就能完成一件事
│   ├── guide/                # 指南：某個角色讀完建立能力
│   └── reports/              # 報告：一次調查或量測的結論
└── scripts/                  # 文件治理與金鑰掃描腳本
```

程式碼放在 `cmd/agent-cli-adapters/`（只有一行 `main`）與 `internal/`，測試與被測的程式放在一起，假的 CLI 放在 `testdata/`。

## 開發流程

新功能走 PRD → spec → 實作 → 對齊，四步各有一支 skill：

```text
想法 -[create-prd]-> PRD -[prd-to-spec]-> spec 掛施工標籤 -> 實作 -[align-spec]-> 拔標籤、PRD 封存
```

分支是兩層：功能分支 squash 進 `dev`，`dev` 用 merge commit 進 `main`，再手動打 tag。完整規則見 `CLAUDE.md` 與 [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md)。

程式碼裡的文字（註解、錯誤訊息、log）一律英文，README 有中英兩份，PRD、spec、ADR 用中文；規則見 `.rulesync/rules/open-source.md`。
