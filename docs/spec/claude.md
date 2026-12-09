# Claude Code 轉接器

這份負責 `agent-cli-adapters claude`：怎麼啟動 Claude Code CLI（`claude`）、把系統提示與對話稿交給它、讀它的輸出、把失敗分類成錯誤種類。

所有轉接器共用的部分（讀轉接請求、對話稿、型號 ID、事件、錯誤種類、環境變數、結束方式、log）在 [`protocol.md`](./protocol.md)，這份不重複。Codex 在 [`codex.md`](./codex.md)。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| Claude Code CLI | `claude` | Anthropic 的命令列工具，用 `-p` 跑一次就結束 |
| stream-json 行 | `stream_json_line` | `--output-format stream-json` 時 `claude` 印到 stdout 的一行 JSON，`type` 是 `system`、`stream_event`、`assistant`、`user`、`rate_limit_event` 或 `result` |
| result 行 | `result_line` | `type` 是 `result` 的那一行，一次執行只有一行，在最後，帶成敗、錯誤文字與用量 |
| 系統提示檔 | `system_prompt_file` | 轉接器寫在工作目錄的 `system.txt`，用 `--system-prompt-file` 交給 `claude` |
| 額度事件 | `rate_limit_event` | `type` 是 `rate_limit_event` 的那一行，帶 `rate_limit_info`（`status`、`resetsAt`） |

## 2. 系統行為與約束

### 怎麼啟動 claude `[待實作: 2026-12-09-claude-codex-adapters]`

```bash
<claude 的路徑> -p \
  --model <CLI 型號> \
  --system-prompt-file <工作目錄的絕對路徑>/system.txt \
  --tools "" --setting-sources= --strict-mcp-config --safe-mode \
  --disable-slash-commands --no-chrome --permission-mode dontAsk \
  --no-session-persistence \
  --output-format stream-json --verbose --include-partial-messages \
  --max-turns 1
```

對話稿從 stdin 交，寫完就關閉 stdin。各旗標的作用：

| 旗標 | 作用 |
|---|---|
| `--tools ""` | 關掉所有內建工具（讀寫檔、執行指令、上網） |
| `--setting-sources=` | 不讀任何層級的 `settings.json` |
| `--strict-mcp-config`、`--safe-mode` | 不載入使用者設定的 MCP 伺服器與 plugin |
| `--disable-slash-commands`、`--no-chrome` | 不啟用 slash command 與瀏覽器整合 |
| `--permission-mode dontAsk` | 不在執行中詢問權限；沒有工具時不會用到，避免卡在等待輸入 |
| `--no-session-persistence` | 不把這次對話存進 Claude Code 的對話紀錄 |
| `--output-format stream-json --verbose --include-partial-messages` | 逐段輸出回答，見〈輸出怎麼讀〉 |
| `--max-turns 1` | 只跑一回合 |

*  **系統提示檔每次都寫**：Converse body 沒有 `system` 時寫一個空的 `system.txt`。不給 `--system-prompt-file` 的話，`claude` 會用它自己寫程式用的系統提示，回答會像一個 coding agent。
*  **工作目錄**：在 Floci 給的工作目錄啟動，`system.txt` 寫在那裡（[`protocol.md`](./protocol.md)〈工作目錄〉）。`--system-prompt-file` 用絕對路徑。
*  **登入**：用 Claude Code 自己的登入，macOS 是鑰匙圈，轉接器不讀也不傳 token。`--claude-config-dir` 有給時設成子程序的 `CLAUDE_CONFIG_DIR`。

> **用使用者自己的 `~/.claude` 時，`--safe-mode`、`--setting-sources=`、`--strict-mcp-config` 是唯一擋住使用者 MCP 伺服器與 plugin 的東西：少了任何一個，使用者的工具就可能出現在送給模型的請求裡，回答照常成功，不會有任何錯誤。** 這三個旗標擋得住使用者設定的 MCP 伺服器，目前只在空的設定資料夾實測過，用有 MCP 伺服器的 `~/.claude` 還沒驗證（未驗證）；驗證方式同 [`codex.md`](./codex.md)〈關掉使用者的 MCP 伺服器〉的標記檔做法。

### 輸出怎麼讀 `[待實作: 2026-12-09-claude-codex-adapters]`

stdout 一行一個 JSON，依 `type` 處理：

| 行 | 轉接器的動作 |
|---|---|
| `stream_event`，`event.type` 是 `content_block_delta`、`event.delta.type` 是 `text_delta` | 把 `event.delta.text` 印成一個 `contentBlockDelta` |
| `stream_event` 的其他種類（`message_start`、`content_block_start`、`thinking_delta`、`signature_delta` 等） | 不印 |
| `assistant`、`user`、`system` | 不印；完整的 assistant 訊息已經逐段印過 |
| `rate_limit_event` | 記下 `rate_limit_info.status` 與 `resetsAt`，失敗時判斷額度用（〈失敗怎麼分類〉） |
| `result`，`is_error` 是 false | 印 `messageStop`，再印 `metadata` 的用量，結束 |
| `result`，`is_error` 是 true | 照〈失敗怎麼分類〉印錯誤事件，結束 |
| 不是合法 JSON | 跳過這一行，記一筆 `cli_output_unparsable` |

用量從 result 行的 `usage` 算：

| `metadata.usage` | 來源 |
|---|---|
| `inputTokens` | `input_tokens`、`cache_read_input_tokens`、`cache_creation_input_tokens` 三個加總 |
| `outputTokens` | `output_tokens` |
| `totalTokens` | 上面兩個相加 |

`claude` 結束時還沒有 result 行，就是失敗（`modelError`，訊息 `Claude Code ended without a final result.`）。result 行的 `subtype` 失敗時也可能是 `success`，**不得（MUST NOT）** 拿 `subtype` 判斷成敗，只看 `is_error`：看錯的話，失敗的請求會被當成成功、回一個空的答案。

### 失敗怎麼分類 `[待實作: 2026-12-09-claude-codex-adapters]`

只在失敗時分類：result 行 `is_error` 是 true、沒有 result 行就結束，或結束碼非 0。比對的是 result 行的 `result` 文字，沒有 result 行時看 stderr，兩者都只拿來分類，不放進錯誤訊息（[`protocol.md`](./protocol.md)〈錯誤種類怎麼選〉）。

| 看到什麼 | 錯誤種類 | 依據 |
|---|---|---|
| `Not logged in` | `accessDenied` | 實測（agent-cli-proxy，Claude Code 2.1.x） |
| `Failed to authenticate`，或 `401` 加上 `OAuth`（`claude` 會先自己重試約 4 秒才放棄） | `accessDenied` | 實測（同上） |
| `There's an issue with the selected model` | `validation`（型號不能用） | 實測（同上） |
| 用量上限、`rate limit`、`429` 這類字樣 | `throttling` | 未驗證，沒有真的用完過 |
| `prompt is too long`、`context window`、`context length` 這類字樣 | `validation`（`Input is too long for requested model.`） | 未驗證，沒看過實際的文字 |
| 分不出原因，而且這次的額度事件 `status` 是 `rejected` | `throttling` | 未驗證，`rejected` 是否代表用完沒有查證 |
| 其他 | `modelError` | — |

`throttling` 的訊息有 `resetsAt` 時，換成 RFC 3339 UTC 接在後面。已經知道原因的失敗（型號、輸入太長、未登入）不因額度事件改分類：輸入太長被說成額度用完，呼叫端會白等到重置時間。

### 跟直接呼叫 API 的差別 `[待實作: 2026-12-09-claude-codex-adapters]`

這些是 Claude Code 自己加的，轉接器拿不掉：

*  送給模型的請求裡有一句固定的身分句與一段環境資訊（工作目錄、平台、日期），系統提示檔的內容接在後面。
*  回答前一定會思考，思考的內容不回給呼叫端。
*  文字裡含 `ultrathink` 時會觸發更深的推理。

### 已知風險 `[待實作: 2026-12-09-claude-codex-adapters]`

*  **`--bare` 可能變成 `-p` 的預設**：Claude Code 官方說之後 `-p` 會預設 `--bare`，`--bare` 不使用訂閱登入。真的改了之後，這個轉接器每個請求都會回 `accessDenied`。升級 Claude Code 之前先看 release note，必要時改成明確不用 bare 的寫法（待確認：官方還沒提供對應的旗標名稱）。
*  **旗標與輸出格式會隨版本變**：上面的旗標與 stream-json 的欄位在 Claude Code 2.1.x 實測過，升版後要跑驗收測試（[`release.md`](./release.md)〈CLI 升版之後〉）。

## 3. 相依與資料合約

### claude 的 stream-json 行

*  **傳輸方式**：`claude` 的 stdout，一行一個 JSON
*  **資料結構**（只列轉接器讀的欄位）：

```go
type streamLine struct {
	Type          string        `json:"type"` // stream_event, result, rate_limit_event, ...
	Event         *streamEvent  `json:"event,omitempty"`
	IsError       bool          `json:"is_error"`
	Result        string        `json:"result"`
	Usage         *resultUsage  `json:"usage,omitempty"`
	RateLimitInfo *rateLimitInfo `json:"rate_limit_info,omitempty"`
}

type streamEvent struct {
	Type  string `json:"type"` // content_block_delta, ...
	Delta struct {
		Type string `json:"type"` // text_delta, thinking_delta, ...
		Text string `json:"text"`
	} `json:"delta"`
}

type resultUsage struct {
	InputTokens              int `json:"input_tokens"`
	CacheReadInputTokens     int `json:"cache_read_input_tokens"`
	CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
	OutputTokens             int `json:"output_tokens"`
}

type rateLimitInfo struct {
	Status   string `json:"status"`   // "allowed" observed; "rejected" assumed for exhausted (unverified)
	ResetsAt int64  `json:"resetsAt"` // Unix seconds
}
```
