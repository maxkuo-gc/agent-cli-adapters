# 建置與發版

這份負責 `agent-cli-adapters` 怎麼編成執行檔、版本號從哪來、發版時產出什麼，以及 CLI 升版之後要做什麼。

發版的操作步驟在 [`../runbook/runbook-release.md`](../runbook/runbook-release.md)；轉接器的行為在 [`protocol.md`](./protocol.md)、[`claude.md`](./claude.md)、[`codex.md`](./codex.md)。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| 發版產物 | `release_artifact` | 掛在 GitHub Release 上的執行檔壓縮檔與 `checksums.txt` |
| 目標平台 | `target_platform` | `darwin/amd64`、`darwin/arm64`、`linux/amd64`、`linux/arm64`，這一版只有這四個 |
| 版本號 | `version` | git tag，格式 `v<major>.<minor>.<patch>`，可加 `-<prerelease>` |

## 2. 系統行為與約束

### 版本號從哪來 `[待實作: 2026-12-09-claude-codex-adapters]`

版本號在建置時用 `-ldflags "-X main.version=<版本號>"` 寫進執行檔，`agent-cli-adapters --version` 印它。`make build` 這類本機建置沒有給版本號時印 `dev`。版本號也放進 Codex `initialize` 的 `clientInfo.version`（[`codex.md`](./codex.md)〈JSON-RPC 的往來〉）。

### 發版產出什麼 `[待實作: 2026-12-09-claude-codex-adapters]`

用 GoReleaser，設定在 `.goreleaser.yaml`：

| 項目 | 值 |
|---|---|
| 平台 | 四個目標平台，`CGO_ENABLED=0` |
| 壓縮檔 | 每個平台一個 `agent-cli-adapters_<版本號>_<os>_<arch>.tar.gz`，裡面是執行檔、`README.md`、授權條款 |
| 校驗 | `checksums.txt`（SHA-256） |
| 發布到哪 | 這個 repo 的 GitHub Release |

不出 Windows 版，也不發 Homebrew。執行檔是靜態連結，使用者下載後不需要 Go、Python 或其他執行環境。

### 發版的流程 `[待實作: 2026-12-09-claude-codex-adapters]`

`.github/workflows/release.yml` 是手動執行的 workflow：檢查版號、在 `main` 的 HEAD 建 tag 與 GitHub Release，現況已經有。以下為目標行為：建好 tag 之後，**在同一個 job 裡**跑 GoReleaser，把發版產物掛上那個 Release。

> **GoReleaser 要在建 tag 的同一個 workflow 裡跑，不能另外寫一支「推 tag 就觸發」的 workflow：用 `GITHUB_TOKEN` 建的 tag 不會觸發其他 workflow，那支永遠不會跑，Release 上就沒有執行檔，而且不會有任何錯誤。**

### CLI 升版之後 `[待實作: 2026-12-09-claude-codex-adapters]`

`claude` 或 `codex` 升版後，旗標、輸出格式與錯誤資訊都可能無聲地改變，`go test` 用的是假的 CLI，抓不到。升版後要跑 `make acceptance`（用真的 CLI，會用掉訂閱額度），並重做 [`codex.md`](./codex.md)〈關掉使用者的 MCP 伺服器〉的標記檔驗證。驗收過的 CLI 版本寫在 README。

## 3. 相依與資料合約

### GoReleaser

*  **設定檔**：`.goreleaser.yaml`
*  **在哪裡跑**：`.github/workflows/release.yml` 建好 tag 之後的步驟
*  **版本號**：GoReleaser 從 tag 取，透過 `ldflags` 寫進 `main.version`
