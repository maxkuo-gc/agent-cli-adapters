---
status: "已實作"
---

# PRD: 第一版轉接器：Claude Code 與 Codex 的純文字對話

## 1. 背景與目標
- 痛點：Floci 的 `cli` 後端（floci-io/floci#10593）只定義協定。它文件裡的範例只送最後一則 user 訊息，不處理系統提示、多輪、串流與錯誤分類，不能直接拿來用。
- 痛點：每支 CLI 的旗標、輸出格式、錯誤訊息都不一樣。各自寫腳本，就要重複實作同一套協定處理：讀轉接請求、印事件、對應錯誤種類、收到 SIGTERM 時結束 CLI。
- 目標：一支 Go 執行檔，下載後不需要任何執行環境。`agent-cli-adapters claude` 與 `agent-cli-adapters codex` 照 Floci 協定 v1，回答 Converse 與 ConverseStream 的純文字對話，包含系統提示與多輪歷史。
- 目標：協定處理集中在共用的程式。新增一支 CLI 只要加一個轉接器套件與它的假 CLI 測試資料，不改共用的部分。
- 成功的樣子：在 macOS 上，Floci 以原生模式啟動、`cli` 後端指向這支程式，boto3 的 `converse` 與 `converse_stream` 用已經登入的 Claude Code 或 Codex 回答；額度用完時，呼叫端收到 429。

## 2. 非目標
- 不做工具呼叫、圖片、文件（PDF）、結構化輸出與思考。帶這些欄位的請求回 `validation` 錯誤，**不默默忽略**。這些留給下一份 PRD。
- 不做 Gemini CLI、Cursor 等其他 CLI。結構要能加，但這一版不加。
- 不模擬 `inferenceConfig`：`maxTokens`、`stopSequences`、`temperature`、`topP` 照收但不生效，回答不會被截斷。
- 不支援 Windows。這一版只發 macOS 與 Linux 的 amd64、arm64。
- 不處理登入：不幫使用者登入 CLI，不讀、不存、不轉送憑證。
- 不做 Docker image 與 Dockerfile 範例，也不保證在容器裡能用。
- 不做 Homebrew 發布，這一版只有 GitHub Release。
- 不改 Floci（Java 那一層）。
- 不保留對話狀態：每個轉接請求都是獨立的一次執行，歷史一律從 Converse body 取。
- 不在轉接器裡限制並行。每個轉接器是獨立的程序，要限制就得跨程序協調；並行上限交給 Floci（已經在 Floci 那支 PR 的內部 review 提出）。
- 不做型號別名表：Claude Code 已經不收的舊型號 ID，用 `--model` 參數指定替代的 CLI 型號。

## 3. 需求邏輯

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 任一子指令 | stdin 收到 `protocolVersion` 是 1、`operation` 是 `Converse` 或 `ConverseStream` 的轉接請求 | 執行對應的 CLI，把回答印成事件，一行一個，每行印完立刻 flush；成功時結束碼 0 | stdin 不是合法 JSON 或缺必要欄位：印 `validation` 錯誤，結束碼非 0，不啟動 CLI |
| 任一子指令 | `protocolVersion` 不是 1，或 `operation` 不認得 | 印 `validation` 錯誤，訊息寫明支援的版本與 operation，結束碼非 0 | 不啟動 CLI |
| 任一子指令 | Converse body 帶 `toolConfig`、`image`、`document`、`outputConfig` 或非空的 `additionalModelRequestFields` | 印 `validation` 錯誤，訊息指出是哪個欄位、這一版不支援 | 不啟動 CLI |
| 任一子指令 | 訊息的 role 不是 `user` 或 `assistant`，或最後一則不是 `user` | 印 `validation` 錯誤 | 不啟動 CLI |
| `claude` 子指令 | 型號 ID 是 Claude 型號，可以帶跨區前綴、`anthropic.` 前綴與版本後綴（例如 `-v1:0`） | 換算成 CLI 型號交給 `claude`；有 `--model` 參數時改用參數的值 | 型號 ID 認不出來、又沒有 `--model`：印 `validation` 錯誤 |
| `codex` 子指令 | 型號 ID 是 `openai.` 前綴加 CLI 型號名稱，可以帶跨區前綴 | 去掉前綴，開 thread 時交給 `codex app-server`；有 `--model` 參數時改用參數的值 | 同上 |
| 任一子指令 | Converse body 有 `system`，或有多則訊息（歷史） | 系統提示交給 CLI 的系統指示（Claude Code 寫成工作目錄裡的檔案、用 `--system-prompt-file` 交；Codex 放在開 thread 時的 `baseInstructions`）；整段對話攤平成一份對話稿，Claude Code 從 stdin 交，Codex 放在開 turn 時的 `input`。**提示詞不放在指令參數裡** | 無 |
| 任一子指令 | CLI 回報型號不存在或沒有權限使用 | 印 `validation` 錯誤，訊息寫出交給 CLI 的型號與換算前的型號 ID | 無 |
| 任一子指令 | 啟動 CLI | 環境變數從空的開始組，只放 `PATH`、`HOME`、`USER`、`LOGNAME`、`LANG`、`LC_*`、`TMPDIR`、`TZ`，加上參數指定的 CLI 設定資料夾；工作目錄用 Floci 給的暫存資料夾；Claude Code 關掉內建工具、不讀設定檔、不載入 MCP 伺服器、不保存對話；Codex 用 `codex app-server`，thread 設成 ephemeral、唯讀 sandbox、不詢問核准，關掉 shell 工具、plugins、apps、hooks、skills，不讀工作目錄的 `AGENTS.md` | 環境裡有 `ANTHROPIC_API_KEY`、`OPENAI_API_KEY` 也不傳給 CLI，確保用的是訂閱登入 |
| `claude` 子指令、`ConverseStream` | Claude Code 逐段輸出回答 | 每收到一段就印一個 `contentBlockDelta`，不等 CLI 結束 | 無 |
| `codex` 子指令、`ConverseStream` | app-server 逐段送出 `item/agentMessage/delta` | 每收到一段就印一個 `contentBlockDelta`，不等 turn 結束 | 無 |
| `codex` 子指令 | 啟動 `codex app-server` 之前 | 讀 `CODEX_HOME`（預設 `~/.codex`，可以用 `--codex-home` 指定）裡的 `config.toml`，**只讀不改**；裡面每一個 MCP 伺服器都用 `-c mcp_servers.<name>.enabled=false` 關掉，送給模型的請求裡只有轉接器給的內容 | `config.toml` 讀不到或解析失敗：印 `internal` 錯誤，不啟動 Codex。沒有 `config.toml`：照常啟動 |
| `codex` 子指令 | app-server 送來要轉接器回應的請求（例如要求核准） | 一律回 JSON-RPC 錯誤，不核准任何動作 | 無 |
| 任一 operation | CLI 正常結束 | 印 `messageStop`（`end_turn`）；CLI 有回報 token 用量就印 `metadata.usage` | CLI 沒回報用量：不印 `metadata`，由 Floci 補 0 |
| `codex` 子指令 | app-server 送出 `willRetry` 是 true 的 `error` 通知（它會自己重試） | 不當成失敗，繼續等 | 帶 401：見下面未登入那一列 |
| 任一子指令 | CLI 回報額度用完 | 印 `throttling` 錯誤，CLI 有給重置時間就寫進訊息 | 已經印過內容事件：照樣印錯誤，由 Floci 轉成串流例外。Codex 看 `codexErrorInfo` 是不是 `usageLimitExceeded`、`rateLimitExceeded`，或帶 `httpStatusCode` 429；Claude Code 比對用量上限、rate limit、429 這類字樣。兩支 CLI 額度用完時的實際輸出都還沒看過，遇到時補進測試 |
| 任一子指令 | CLI 回報沒有登入或登入失效 | 印 `accessDenied`，訊息寫明要先在同一台機器登入哪一支 CLI | Codex 沒登入時回報的不是 `unauthorized`，而是 `willRetry` 為 true、`codexErrorInfo` 為 `{"responseStreamDisconnected": {"httpStatusCode": 401}}` 的 `error` 通知，約 1 秒出現，之後重試 16 秒才放棄（codex-cli 0.170.0 實測）。轉接器**第一次看到 `httpStatusCode` 401（或名稱是 `unauthorized`）就結束 `codex`**，不等它重試完 |
| 任一子指令 | CLI 回報輸入太長 | 印 `validation`，訊息含 `Input is too long for requested model.` | Codex 看 `codexErrorInfo` 是不是 `contextWindowExceeded`；Claude Code 比對 `prompt is too long`、`context window` 這類字樣。實際輸出還沒看過，遇到時補進測試 |
| 任一子指令 | 找不到 CLI 執行檔 | 印 `unavailable`，訊息寫明在 `PATH` 找不到哪一支、可以用哪個參數指定路徑 | 不重試 |
| 任一子指令 | CLI 以其他原因失敗（非 0 結束、輸出無法解析） | 印 `modelError`，訊息只寫 CLI 名稱、結束碼與失敗分類，**不放 CLI 的原始 stderr** | 帶 `--debug` 時才把 CLI 的 stderr 轉到轉接器的 stderr |
| CLI 執行中 | 轉接器收到 SIGTERM（Floci 逾時或呼叫端斷線） | 對 CLI 的整個程序群組送 SIGTERM，1.5 秒內沒結束就送 SIGKILL，然後退出，不留下任何 CLI 程序 | 轉接器自己被 SIGKILL：由 Floci 結束它看過的子程序 |
| CLI 執行中 | 寫 stdout 失敗（Floci 已經關掉讀取端） | 結束 CLI 的程序群組並退出 | 無 |
| 同時有多個轉接器在跑 | Floci 並行執行多個請求 | 每支轉接器只用自己的工作目錄，彼此不共用檔案 | 無 |
| 任一子指令 | 執行期間寫 log | 只寫 stderr，預設只記警告與錯誤；**不記提示詞、訊息內容與憑證** | `--debug` 才記 debug，同樣不記內容 |
| 任何狀態 | 沒有子指令、子指令不認得，或參數錯誤 | stdout 印 `internal` 錯誤，stderr 印用法，結束碼 2 | 無 |
| 任何狀態 | 執行 `agent-cli-adapters --version` | 印版本號，結束碼 0 | 無 |

型號 ID 的換算（寫進使用說明）：先去掉接在廠商前綴前面的跨區前綴；`anthropic.claude-` 去掉 `anthropic.` 與 `-v1:0` 這類版本後綴，例如 `us.anthropic.claude-sonnet-4-5-20250929-v1:0` 換成 `claude-sonnet-4-5-20250929`；`openai.` 後面直接接 Codex 的型號名稱，例如 `openai.gpt-6-sol` 換成 `gpt-6-sol`。Bedrock 上沒有對應 Codex 型號的官方 ID，`openai.` 這個寫法是我們的約定。

## 4. 影響範圍
- 規格：`docs/spec/protocol.md`（轉接請求、事件、錯誤種類、結束方式的共用處理）、`docs/spec/claude.md`（Claude Code 轉接器）、`docs/spec/codex.md`（Codex 轉接器）、`docs/spec/release.md`（建置與發版）
- 程式：`cmd/agent-cli-adapters/main.go`（一行，呼叫 `internal/cli` 的 `Run`）
- 程式：`internal/cli/`（子指令、參數、logger）、`internal/protocol/`（讀轉接請求、寫事件、錯誤種類）
- 程式：`internal/conversation/`（檢查不支援的欄位、組系統提示與對話稿）、`internal/modelid/`（型號 ID 換算）、`internal/proc/`（啟動 CLI、環境變數、程序群組與 SIGTERM）
- 程式：`internal/adapter/`（轉接器的共同介面與註冊）、`internal/adapter/claude/`、`internal/adapter/codex/`，以及各自 `testdata/` 裡的假 CLI
- 程式：`internal/conformance/`（每個轉接器都要通過的協定測試）
- 發版：`.goreleaser.yaml`、`.github/workflows/release.yml`

## 5. 驗收條件
- [x] `make check` 全過，整體覆蓋率至少 85%（不含 `cmd/`）。
- [x] 協定測試對 `claude` 與 `codex` 兩個轉接器都跑過，涵蓋純文字、多輪、系統提示、串流、每一種錯誤與 SIGTERM，全部通過。
- [x] 帶 `toolConfig` 的轉接請求：stdout 只有一行 `validation` 錯誤，結束碼非 0，假 CLI 沒有被執行。
- [x] `protocolVersion` 是 2 的轉接請求：stdout 只有一行 `validation` 錯誤，訊息含 `protocolVersion`。
- [x] 假 CLI 模擬額度用完、未登入、輸入太長、其他失敗時，stdout 的錯誤種類依序是 `throttling`、`accessDenied`、`validation`（訊息含 `Input is too long for requested model.`）、`modelError`。
- [x] 找不到 CLI 執行檔時，stdout 的錯誤種類是 `unavailable`。
- [x] 假的 `codex app-server` 送出一則 `codexErrorInfo` 是 `{"responseStreamDisconnected": {"httpStatusCode": 401}}`、`willRetry` 是 true 的 `error` 通知後卡住不動：轉接器在 1 秒內印出 `accessDenied`，假 CLI 已經結束。
- [x] 系統提示有交給 CLI：假 CLI 收到的 Claude Code 系統提示檔、Codex 開 thread 時的 `baseInstructions`，內容與 Converse body 的 `system` 相同。
- [x] 假的 `codex app-server` 收到的啟動參數裡，`CODEX_HOME/config.toml` 列出的每一個 MCP 伺服器都有對應的 `enabled=false`；`config.toml` 解析失敗時 stdout 是 `internal` 錯誤，假 CLI 沒有被執行。
- [x] 真的 Codex：`config.toml` 設一個啟動時會寫標記檔的 MCP 伺服器，經轉接器跑完一個請求後，標記檔不存在，而且 `config.toml` 的內容沒有被改動。
- [x] 送出 SIGTERM 後 2 秒內，轉接器、假 CLI 與假 CLI 開的子程序都已經結束。
- [x] 環境裡有 `ANTHROPIC_API_KEY` 與 `OPENAI_API_KEY` 時，假 CLI 收到的環境沒有這兩個變數。
- [x] 假 CLI 印出自己的參數，裡面不含訊息的文字。
- [x] Converse body 含一段特殊字串時，轉接器自己寫的 stderr 不含這段字串，有沒有 `--debug` 都一樣。
- [x] 真的 CLI：Floci（`cli` 後端合併前用 floci-io/floci#10593 的分支）以原生模式啟動、`cli` 後端指向這支程式，`claude` 與 `codex` 各跑一次。boto3 `converse` 回 200 且 `output.message.content[0].text` 不是空的；`converse_stream` 收到至少一個 `contentBlockDelta` 與一個 `messageStop`。驗收紀錄寫下兩支 CLI 的版本。
- [x] 真的 CLI 多輪：第一輪請模型記住一個數字，第二輪問那個數字，回答包含它。
- [x] GitHub Release 有 macOS 與 Linux、amd64 與 arm64 共四個執行檔，以及 checksum 檔。在沒有安裝 Go 與 Python 的 macOS 上，下載後可以直接執行 `agent-cli-adapters --version`。

實作進度：2026-12-09 全部完成。v0.1.0 的 GitHub Release 有四個平台的壓縮檔與 `checksums.txt`，下載 macOS arm64 那份、核對 checksum 後，在 `PATH` 沒有 Go 的環境直接執行 `--version` 印出 `agent-cli-adapters 0.1.0`。這一版因為 GitHub Actions 的帳號付款問題，在本機照 `release.yml` 的步驟手動發，workflow 本身還沒在 Actions 上跑過。真的 CLI 的驗收用 Claude Code 2.1.337、codex-cli 0.170.0，Floci 用 floci-io/floci#10593 的 `45085fa94`。

## 6. 開放問題
- 無，以下兩點已經實測定案。
- Codex 用 `app-server` 而不用 `codex exec`，是兩支原型用真的 Codex 比過的結果：長回答的第一段文字 4.7 秒對 10.3 秒、每個請求的輸入 token 少約 37%，代價是程式量約兩倍。數據在 `prototype/codex-exec-vs-app-server` 分支的 `prototype/codex/RESULTS.md`。
- `-c mcp_servers.<name>.enabled=false` 已經用 codex-cli 0.170.0 實測：不關的話，MCP 伺服器在開 thread 時就會啟動；加上之後不會啟動。`app-server` 沒有 `codex exec` 的 `--ignore-user-config`，所以用這個做法。Codex 升版後，用上面真的 Codex 那條驗收重新確認。
