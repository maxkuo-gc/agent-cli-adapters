---
name: file-naming-conventions
description: >-
  要新建或改名檔案與目錄、還沒決定叫什麼或放哪裡時套用：Go 套件與檔案怎麼命名、`cmd/` 與 `internal/` 的配置、
  測試檔怎麼對應被測檔、假 CLI 與 fixture 放哪裡、跑真實 CLI 的測試檔名、interface 放哪裡、shell 腳本的檔名。
  使用者說「這個檔案叫什麼」「要放哪個目錄」「命名規則」「套件要叫什麼」時使用。只改既有檔案的內容時不需要。
  不適用於 PRD、spec、ADR、runbook、report 的檔名（看各自的 skill），也不適用於程式內的變數與函式命名
  （照 Effective Go 與 Go Code Review Comments，格式交給 gofmt）。
---

# 檔案與目錄命名

## 基本規則

- 套件名稱全小寫、一個單字、沒有底線與大小寫混用：`claude`、`codex`，不是 `claude_adapter` 或 `claudeAdapter`。套件名稱與它所在的目錄名稱一樣。
- 套件名稱用單數，照內容取名。不建 `util`、`common`、`helpers`、`types` 這種裝雜物的套件：需要共用就以用途命名（例如放假 CLI 相關 helper 的 `fakecli`）。
- 檔名全小寫、單字之間用底線（snake_case）：`stream_events.go`。不用連字號與大寫。
- 注意：檔名結尾是 `_linux`、`_windows`、`_arm64` 這類作業系統或架構名稱時，Go 會把它當成 build constraint，那個檔案只在對應平台編譯。`event_linux.go` 在 macOS 上不存在，編譯與測試都不報錯，程式卻缺一塊。檔名不要用這些字當結尾。檔名以 `_` 或 `.` 開頭的檔案會被 Go 工具忽略。
- 套件的說明（package doc comment）寫在套件裡一個檔案的 `package` 上方，放 `doc.go` 或最主要的那個檔。

## 目錄配置

| 路徑 | 放什麼 |
|---|---|
| `cmd/agent-cli-adapters/` | `main` 套件，只有 `main.go` 一個檔、一行：呼叫 `internal/` 裡的 `Run`。旗標解析與接線都在 `Run` 裡，這樣才測得到 |
| `internal/<套件>/` | 所有邏輯，一個職責一個套件，例如每支 CLI 一個套件（`claude`、`codex`），共用的請求與事件型別放獨立的套件，名稱照內容取 |
| `testdata/` | fixture 與假 CLI。放在用到它的套件目錄下；多個套件共用的放 repo 根目錄的 `testdata/`。Go 工具會略過名為 `testdata` 的目錄 |
| `scripts/` | shell 腳本 |
| `docs/` | 文件，各類文件的檔名看各自的 skill |

- 邏輯放 `internal/`，不放 repo 根目錄，也不用 `pkg/`。編譯器不允許 module 外的程式 import `internal/`，這個專案是執行檔，沒有要給別人 import 的 API。
- 不在 `cmd/agent-cli-adapters/` 裡放其他 `.go` 檔。

## Interface

- interface 定義在使用它的那一側，由需要協作者的套件決定介面長什麼樣，不放在實作那一側。
- 宣告放在用到它的那個檔案裡，名稱描述行為（`Runner`、`EventWriter`），不加 `I` 前綴，也不加 `_interface` 之類的後綴。
- 不建 `interfaces/`、`types/` 這種集中目錄。
- 多個套件共用的 interface 放它們共用的那個套件。
- 什麼時候才定 interface，見 software-engineering-principles〈只做目前需求要的（YAGNI）〉。

## 測試檔

- 一個被測檔一個測試檔，同目錄、同名加 `_test`：`runner.go` 的測試是 `runner_test.go`。不用領域概念命名（`request_test.go` 測的卻是 `parse.go`），否則看檔名猜不到它測哪個檔。
- 跑真實 CLI 的測試用 `_acceptance_test.go` 結尾（例如 `runner_acceptance_test.go`），檔案開頭帶 `//go:build acceptance`，不在 `make check` 裡跑。
- 同一個測試檔共用的 helper 留在那個檔裡，名稱用小寫開頭。同一個套件多個測試檔共用的，放 `helpers_test.go`。
- 假 CLI 與 fixture 放 `testdata/`，檔名以它扮演的角色與情境命名，shell 腳本照下表用 kebab-case：`testdata/fake-claude-success.sh`、`testdata/fake-claude-exit1.sh`。

## Go 以外

| 種類 | 規則 | 例子 |
|---|---|---|
| shell 腳本 | kebab-case，副檔名 `.sh` | `scripts/docs-governance-prd.sh` |
| PRD、spec、ADR、runbook、report | 照各自的 skill：create-prd、prd-to-spec、adr-madr、runbook、report | |
