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

### 版本號從哪來

版本號在建置時用 `-ldflags "-X main.version=<版本號去掉 v>"` 寫進執行檔，`agent-cli-adapters --version` 印 `agent-cli-adapters 1.2.3` 這樣的一行。`make build` 這類本機建置沒有給版本號，印 `agent-cli-adapters dev`。版本號也放進 Codex `initialize` 的 `clientInfo.version`（[`codex.md`](./codex.md)〈JSON-RPC 的往來〉）。

### 發版產出什麼

用 GoReleaser 建置，設定在 `.goreleaser.yaml`：

| 項目 | 值 |
|---|---|
| 平台 | 四個目標平台，`CGO_ENABLED=0` |
| 壓縮檔 | 每個平台一個 `agent-cli-adapters_<版本號去掉 v>_<os>_<arch>.tar.gz`，裡面是執行檔、`README.md`、`README.zh-TW.md` 與授權條款 `LICENSE`（MIT）。v0.1.0 的壓縮檔還沒有 `LICENSE`，下一版起才有 |
| 校驗 | `checksums.txt`（SHA-256） |
| 發布到哪 | 這個 repo 的 GitHub Release |

不出 Windows 版，也不發 Homebrew。執行檔是靜態連結，使用者下載後不需要 Go、Python 或其他執行環境。

macOS 用瀏覽器下載的檔案會被標上隔離屬性，第一次執行會被擋；用 `curl` 或 `gh release download` 下載不會。README 的安裝步驟用 `curl`，並寫出被擋時怎麼解除。

### 發版的流程

`.github/workflows/release.yml` 是手動執行的 workflow，全部在同一個 job 裡，依序：

1. 檢查版號、解析 `main` 的 HEAD。
2. 在 job 的本機為那個 commit 建 tag（不推上去），用 GoReleaser 只建置、不發布（`goreleaser release --clean --skip=publish`），產物在 `dist/`。試算模式也跑這一步，確認建置會過。
3. 不是試算時，用 `gh release create --draft` 建一個草稿 Release，同時上傳 `dist/` 的壓縮檔與 `checksums.txt`，再用 `gh release edit --draft=false` 公開。tag 在公開時才建立在那個 commit 上。

| 在哪一步失敗 | 留下什麼 | 怎麼恢復 |
|---|---|---|
| 第 2 步建置 | 什麼都沒有 | 修好後重跑 workflow |
| 第 3 步上傳 | 一個沒有 tag 的草稿 Release | 刪掉草稿（`gh release delete <版本號> --yes`），重跑 workflow |
| 第 3 步公開 | 一個有全部產物的草稿 Release | 在 GitHub 上公開它，或刪掉重跑 |

> **GoReleaser 要在建 tag 的同一個 job 裡跑，不能另外寫一支「推 tag 就觸發」的 workflow：用 `GITHUB_TOKEN` 建的 tag 不會觸發其他 workflow，那支永遠不會跑，Release 上就沒有執行檔，而且不會有任何錯誤。**

先建置、最後才建 tag，是為了讓建置失敗時 GitHub 上不留下沒有執行檔的版本；這個 workflow 拒絕覆蓋已經存在的 tag，留下的話就得先刪 tag 才能重發。

這個 workflow 還沒在 GitHub Actions 上執行過：v0.1.0 發版時，這個 repo 的 Actions 因為帳號付款問題無法啟動，改在本機照同樣的步驟手動發（[`../runbook/runbook-release.md`](../runbook/runbook-release.md)〈GitHub Actions 跑不起來時手動發版〉），產物與上表一致。

### CLI 升版之後

`claude` 或 `codex` 升版後，旗標、輸出格式與錯誤資訊都可能無聲地改變，`go test` 用的是假的 CLI，抓不到。升版後照驗收的 runbook 跑一遍（用真的 CLI，會用掉訂閱額度）：`make acceptance`，以及經過 Floci 的兩支腳本。多輪對話與工具靠兩個 CLI 沒有公開的格式（[`claude.md`](./claude.md) 的歷史檔、[`codex.md`](./codex.md) 的原始事件），升版時最可能壞的是它們。驗收過的 CLI 版本寫在兩份 README。

## 3. 相依與資料合約

### GoReleaser

*  **設定檔**：`.goreleaser.yaml`
*  **在哪裡跑**：`.github/workflows/release.yml`，建 Release 之前
*  **版本號**：GoReleaser 從 job 本機的 tag 取，透過 `ldflags` 把 `{{.Version}}`（去掉 `v`）寫進 `main.version`
