# Codex 轉接器

這份負責 `agent-cli-adapters codex`：怎麼啟動 `codex app-server`、怎麼關掉使用者的 MCP 伺服器、JSON-RPC 的往來、通知怎麼轉成事件、失敗怎麼分類。

所有轉接器共用的部分在 [`protocol.md`](./protocol.md)，這份不重複。Claude Code 在 [`claude.md`](./claude.md)。用 `app-server` 而不用 `codex exec` 的量測在 `prototype/codex-exec-vs-app-server` 分支的 `prototype/codex/RESULTS.md`。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| Codex CLI | `codex` | OpenAI 的命令列工具 |
| app-server | `codex_app_server` | `codex app-server`，在 stdin 與 stdout 上用 JSON-RPC 溝通的模式；轉接器每個請求開一支，請求結束就結束它 |
| JSON-RPC 訊息 | `rpc_message` | 一行一個 JSON 物件。有 `id` 與 `method` 是請求，只有 `id` 是回應，只有 `method` 是通知 |
| thread、turn | `thread`、`turn` | app-server 的一段對話與其中的一輪；一個轉接請求開一個 thread、一個 turn |
| 錯誤資訊 | `codex_error_info` | `error.codexErrorInfo`，是一個名稱字串，或 `{名稱: {"httpStatusCode": n}}` 這種物件 |
| Codex 資料夾 | `codex_home` | 登入資料與 `config.toml` 所在的資料夾：`--codex-home`，預設 `$HOME/.codex` |

## 2. 系統行為與約束

### 怎麼啟動 app-server `[待實作: 2026-12-09-claude-codex-adapters]`

```bash
CODEX_HOME=<Codex 資料夾> <codex 的路徑> app-server \
  -c 'model_reasoning_summary="none"' -c project_doc_max_bytes=0 \
  -c skills.include_instructions=false -c include_environment_context=false \
  -c include_permissions_instructions=false -c include_apps_instructions=false \
  -c include_collaboration_mode_instructions=false -c 'history.persistence="none"' \
  -c tools.experimental_request_user_input.enabled=false -c analytics.enabled=false \
  --disable plugins --disable apps --disable image_generation --disable goals \
  --disable hooks --disable shell_tool --disable view_image \
  -c mcp_servers.<name>.enabled=false   # config.toml 裡的每一個 MCP 伺服器各一組
```

這組旗標在 codex-cli 0.170.0 實測過（agent-cli-proxy 與原型）。作用分三類：不讀工作目錄的 `AGENTS.md`（`project_doc_max_bytes=0`）、不在請求裡加環境與權限的說明、關掉工具與會卡住的功能（shell、plugins、apps、goals、`request_user_input`）。

> **`--disable goals` 與 `tools.experimental_request_user_input.enabled=false` 少了任何一個，模型就可能呼叫沒有人會回答的工具，回答卡住直到 Floci 逾時，而且不會有錯誤訊息。**

### 關掉使用者的 MCP 伺服器 `[待實作: 2026-12-09-claude-codex-adapters]`

`app-server` 沒有 `codex exec` 的 `--ignore-user-config`，會載入 `<Codex 資料夾>/config.toml` 裡的 MCP 伺服器，而且在開 thread 時就啟動它們（實測）。轉接器在啟動 app-server 之前讀這個檔，**只讀不改**，把 `mcp_servers` 底下的每一個名稱各加一組 `-c mcp_servers.<name>.enabled=false`。加了之後，MCP 伺服器在開 thread 時不會啟動（codex-cli 0.170.0 實測）。

| 情況 | 轉接器的動作 |
|---|---|
| 沒有 `config.toml` | 照常啟動，不加 MCP 的旗標 |
| `config.toml` 讀不到或不是合法的 TOML | `internal` 錯誤：`Could not read <路徑>; fix it or pass --codex-home.`，不啟動 |
| 有 MCP 伺服器的名稱含 `A-Za-z0-9_-` 以外的字元 | `internal` 錯誤，訊息寫出是哪一個名稱，不啟動（`-c` 的鍵怎麼加引號沒有驗證過） |

> **讀不到 `config.toml` 時一定要失敗，不能照常啟動：照常啟動的話，使用者的 MCP 伺服器會被載入，`approvalPolicy` 是 `never`，模型可以不經詢問呼叫那些工具。**

驗證方式：在 `config.toml` 設一個啟動時會寫標記檔的 MCP 伺服器，經轉接器跑完一個請求後標記檔不存在。Codex 升版後要重跑（[`release.md`](./release.md)〈CLI 升版之後〉）。

### JSON-RPC 的往來 `[待實作: 2026-12-09-claude-codex-adapters]`

| 順序 | 訊息 | 內容 |
|---|---|---|
| 1 | `initialize`（請求） | `clientInfo`：`{"name": "agent-cli-adapters", "title": null, "version": <版本>}`；`capabilities`：`{"experimentalApi": true, "requestAttestation": false}` |
| 2 | `initialized`（通知） | 沒有內容 |
| 3 | `thread/start`（請求） | `model`（CLI 型號）、`cwd`（工作目錄的絕對路徑）、`ephemeral: true`、`sandbox: "read-only"`、`approvalPolicy: "never"`、`baseInstructions`（系統提示） |
| 4 | `turn/start`（請求） | `threadId`（第 3 步回應的 `result.thread.id`）、`summary: "none"`、`input: [{"type": "text", "text": <對話稿>, "text_elements": []}]` |

之後讀通知到 `turn/completed` 為止，接著結束 app-server 的程序群組（[`protocol.md`](./protocol.md)〈收到 SIGTERM 或 stdout 寫不出去時〉）。app-server 自己不會結束。

*  **`ephemeral: true`**：不帶的話，每個對話的內容都會寫進 Codex 資料夾，程序結束後還在。
*  **`baseInstructions` 取代 Codex 內建的系統提示**：Converse body 有 `system` 時放它；沒有時放 `You are a helpful assistant.`。用 `baseInstructions` 而不是附加的指示，每個請求的輸入 token 少約 37%（原型實測）。
*  **app-server 送來的請求**（有 `id` 也有 `method`，例如要求核准）一律回 `{"id": <同一個>, "error": {"code": -32601, "message": "not supported"}}`，不核准任何動作。
*  **請求的回應帶 `error`**：`modelError`，訊息 `Codex refused the request.`。

### 通知怎麼轉成事件 `[待實作: 2026-12-09-claude-codex-adapters]`

| 通知 | 轉接器的動作 |
|---|---|
| `item/agentMessage/delta` | `params.delta` 印成一個 `contentBlockDelta`。`params.itemId` 跟上一段不同、而且已經印過文字時，先印一段 `"\n\n"`，避免兩則訊息黏在一起 |
| `thread/tokenUsage/updated` | 記下 `params.tokenUsage.last` 的 `inputTokens` 與 `outputTokens` |
| `account/rateLimits/updated` | 記下 `rateLimits.primary.resetsAt`，額度用完時寫進訊息 |
| `error`，`willRetry` 是 true | 照〈失敗怎麼分類〉看是不是 401；不是就繼續等，app-server 會自己重試 |
| `error`，`willRetry` 是 false | 照〈失敗怎麼分類〉印錯誤事件，結束 |
| `turn/completed`，`turn.status` 是 `completed` | 印 `messageStop`，有用量就印 `metadata`，結束 |
| `turn/completed`，`turn.status` 是 `failed` | 照〈失敗怎麼分類〉看 `turn.error`，結束 |
| `turn/completed`，其他 status | `modelError`，結束 |
| 其他通知 | 不處理 |

### 失敗怎麼分類 `[待實作: 2026-12-09-claude-codex-adapters]`

看 `codexErrorInfo` 的名稱與 `httpStatusCode`，不看訊息文字。

| 錯誤資訊 | 錯誤種類 | 依據 |
|---|---|---|
| `httpStatusCode` 是 401，或名稱是 `unauthorized` | `accessDenied` | 實測：沒登入時是 `{"responseStreamDisconnected": {"httpStatusCode": 401}}`、`willRetry` 為 true，約 1 秒出現 |
| `httpStatusCode` 是 429，或名稱是 `usageLimitExceeded`、`rateLimitExceeded` | `throttling` | 靜態查核，沒有真的用完過 |
| 名稱是 `contextWindowExceeded` | `validation`（`Input is too long for requested model.`） | 靜態查核 |
| 其他 | `modelError` | — |

> **看到 401 要立刻停，即使 `willRetry` 是 true：沒登入時 Codex 不會送 `unauthorized`，而是帶 401 的重試通知，重試約 16 秒才放棄，最後的錯誤資訊是 `httpConnectionFailed`。只認 `unauthorized` 的話，呼叫端要白等 16 秒，最後還被分類成 `modelError`。**

### Codex 的串流與 Claude Code 的差別 `[待實作: 2026-12-09-claude-codex-adapters]`

Codex 只送回答文字的片段，沒有思考內容；一個回答可能有好幾則 agent message（例如先一句開場白再接正文），每則都照上表逐段印出，中間以空行隔開。

## 3. 相依與資料合約

### app-server 的通知

*  **傳輸方式**：`codex app-server` 的 stdout，一行一個 JSON-RPC 訊息
*  **資料結構**（只列轉接器讀的欄位）：

```go
type rpcMessage struct {
	ID     *int64          `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *rpcError       `json:"error,omitempty"`
}

type agentMessageDelta struct {
	ItemID string `json:"itemId"`
	Delta  string `json:"delta"`
}

type errorNotification struct {
	WillRetry bool       `json:"willRetry"`
	Error     codexError `json:"error"`
}

type codexError struct {
	Message        string          `json:"message"`
	CodexErrorInfo json.RawMessage `json:"codexErrorInfo"` // a name, or {name: {"httpStatusCode": n}}
}

type turnCompleted struct {
	Turn struct {
		Status string      `json:"status"` // completed, failed, interrupted
		Error  *codexError `json:"error,omitempty"`
	} `json:"turn"`
}
```

### config.toml

*  **讀哪裡**：`<Codex 資料夾>/config.toml`，只讀
*  **讀什麼**：`mcp_servers` 表底下的名稱。TOML 的寫法很多種（`[mcp_servers.x]`、行內表、點分鍵），用 TOML 函式庫解析，不自己比對字串
