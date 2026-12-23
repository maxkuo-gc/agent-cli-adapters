# Claude Code 轉接器

這份負責 `agent-cli-adapters claude`：怎麼啟動 Claude Code CLI（`claude`）、把系統提示與對話交給它、讀它的輸出、把失敗分類成錯誤種類。

所有轉接器共用的部分（讀轉接請求、型號 ID、事件、錯誤種類、環境變數、執行資料夾、結束方式、log）在 [`protocol.md`](./protocol.md)，這份不重複。Codex 在 [`codex.md`](./codex.md)。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| Claude Code CLI | `claude` | Anthropic 的命令列工具，用 `-p` 跑一次就結束 |
| stream-json 行 | `stream_json_line` | `--output-format stream-json` 時 `claude` 印到 stdout 的一行 JSON，`type` 是 `system`、`stream_event`、`assistant`、`user`、`rate_limit_event` 或 `result` |
| result 行 | `result_line` | `type` 是 `result` 的那一行，一次執行只有一行，在最後，帶成敗、錯誤文字與用量 |
| 系統提示檔 | `system_prompt_file` | 轉接器寫在執行資料夾的 `system.txt`，用 `--system-prompt-file` 交給 `claude` |
| 額度事件 | `rate_limit_event` | `type` 是 `rate_limit_event` 的那一行，帶 `rate_limit_info`（`status`、`resetsAt`） |

## 2. 系統行為與約束

### 怎麼啟動 claude

```bash
<claude 的路徑> -p \
  --model <CLI 型號> \
  --system-prompt-file <執行資料夾的絕對路徑>/system.txt \
  --tools "" --setting-sources= --strict-mcp-config --safe-mode \
  --disable-slash-commands --no-chrome --permission-mode dontAsk \
  --no-session-persistence \
  --output-format stream-json --verbose --include-partial-messages \
  --max-turns 1
```

`--model` 的值寫成同一個參數（`--model=<CLI 型號>`），值以 `-` 開頭時也不會被當成另一個旗標。最後一則訊息從 stdin 交，寫完就關閉 stdin；有歷史時多兩個參數，見〈歷史怎麼交給 Claude Code〉。Claude Code 2.1.337 實測接受這組旗標；`--max-turns` 沒有列在 `claude --help` 裡，但有作用。各旗標的作用：

| 旗標 | 作用 |
|---|---|
| `--tools ""` | 關掉所有內建工具（讀寫檔、執行指令、上網） |
| `--setting-sources=` | 不讀任何層級的 `settings.json` |
| `--strict-mcp-config`、`--safe-mode` | 不載入使用者設定的 MCP 伺服器與 plugin |
| `--disable-slash-commands`、`--no-chrome` | 不啟用 slash command 與瀏覽器整合 |
| `--permission-mode dontAsk` | 不在執行中詢問權限，直接拒絕。沒有工具時不會用到；有呼叫端的工具時，是它在呼叫送到工具伺服器之前擋下來 |
| `--no-session-persistence` | 不把這次對話存進 Claude Code 的對話紀錄 |
| `--output-format stream-json --verbose --include-partial-messages` | 逐段輸出回答，見〈輸出怎麼讀〉 |
| `--max-turns 1` | 只跑一回合 |

*  **系統提示檔每次都寫**：沒有系統提示時寫一個空的 `system.txt`。不給 `--system-prompt-file` 的話，`claude` 會用它自己寫程式用的系統提示，回答會像一個 coding agent。空檔案不會讓它退回那份系統提示：Claude Code 2.1.337 實測，空檔與一句 `You are a helpful assistant.` 的回答都只自稱是 Claude、說自己沒有工具，結束碼 0。
*  **登入**：用 Claude Code 自己的登入，macOS 是鑰匙圈，轉接器不讀也不傳 token。`--claude-config-dir` 有給時設成子程序的 `CLAUDE_CONFIG_DIR`。

> **沒有呼叫端的工具、用使用者自己的 `~/.claude` 時，`--safe-mode`、`--setting-sources=`、`--strict-mcp-config` 是唯一擋住使用者 MCP 伺服器與 plugin 的東西：少了任何一個，使用者的工具就可能出現在送給模型的請求裡，回答照常成功，不會有任何錯誤。** 這三個旗標擋不擋得住使用者設定的 MCP 伺服器，只在空的設定資料夾實測過，用有 MCP 伺服器的 `~/.claude` 還沒驗證（未驗證）；驗證方式同 [`codex.md`](./codex.md)〈關掉使用者的 MCP 伺服器〉的標記檔做法，列在驗收步驟裡。

### 有工具時怎麼啟動

Converse body 有 `toolConfig` 時，`claude` 的參數有兩處不同，其他照〈怎麼啟動 claude〉：

| 參數 | 沒有工具時 | 有工具時 |
|---|---|---|
| `--safe-mode` | 有 | **沒有**：帶著它時 `--mcp-config` 的伺服器不會啟動（Claude Code 2.1.329 實測） |
| `--mcp-config <執行資料夾>/mcp.json` | 沒有 | 有 |

工具由轉接器自帶的 stub MCP 伺服器宣告（[ADR-0002](../adr/0002-claude-code-tools-through-stub-mcp-server.md)），Claude Code 照 `mcp.json` 啟動它，跟 `claude` 在同一個程序群組，一起結束：

```json
{"mcpServers": {"t": {"command": "<轉接器執行檔的絕對路徑>", "args": ["mcp-tools", "<執行資料夾>/tools.json"]}}}
```

`tools.json` 是 `[{"name", "description", "inputSchema"}]`，沒有描述時 `description` 是空字串。工具在 Claude Code 裡叫 `mcp__t__<name>`，系統提示與歷史檔裡也用這個名稱；64 個字元的名稱加上前綴照樣可用（Claude Code 2.1.337 實測，第一輪與歷史檔都量過）。

`mcp-tools` 從 stdin 一行一則讀 JSON-RPC，stdin 關閉就以結束碼 0 結束。`tools.json` 讀不到或解析失敗時以結束碼 1 結束，Claude Code 的 init 行就會顯示沒有連上。

| 收到 | 回應 |
|---|---|
| `initialize` | 對方送來的 `protocolVersion`、`tools` 能力、伺服器名稱與版本號 |
| `tools/list` | 全部的工具：`name`、`description`、`inputSchema`，照 `toolConfig` 原樣 |
| `ping` | 空物件 |
| `tools/call` | **不回應**。`--permission-mode dontAsk` 在呼叫送出前就拒絕，實測伺服器沒有收到過 |
| 其他請求 | 錯誤 `-32601` |
| 通知 | 不理會 |

> **拿掉 `--safe-mode` 之後，擋住使用者設定的是 `--setting-sources=`、`--strict-mcp-config`、`--tools ""` 與 `--disable-slash-commands`。** Claude Code 2.1.337 實測：`--setting-sources=` 單獨就擋住使用者的 `CLAUDE.md`（對照組不帶它時讀得到），init 行只列出伺服器 `t`。

init 行（`type` 是 `system`、`subtype` 是 `init`）的 `mcp_servers` 裡，`t` 不在或 `status` 不是 `connected` 時，回 `internal`：`agent-cli-adapters could not start its tool server for Claude Code.`，結束。不結束的話，模型看不到任何工具，會當成沒有工具來回答。伺服器晚 3 秒才啟動時，Claude Code 會等它（2.1.337 實測）。

### 歷史怎麼交給 Claude Code

`messages` 有兩則以上時，轉接器在執行資料夾寫一份 `history.jsonl`，`claude` 多加 `--input-format stream-json --resume <執行資料夾>/history.jsonl`（絕對路徑），環境變數多設 `DISABLE_AUTO_COMPACT=1`。有沒有工具都一樣，`--safe-mode` 也能跟它一起用（2.1.337 實測）。Claude Code 把檔案裡的訊息當成自己經歷過的對話，原樣送給模型。

檔案一行一則訊息。連續同角色的訊息合成一行，區塊照順序放：

```json
{"parentUuid": null, "isSidechain": false, "type": "user", "uuid": "<v4>", "timestamp": "2026-12-16T12:00:00.000Z", "sessionId": "<v4>", "cwd": "<執行資料夾>", "message": {"role": "user", "content": [{"type": "text", "text": "Weather in Taipei?"}]}}
```

| 欄位 | 寫什麼 |
|---|---|
| `parentUuid` | 第一行是 `null`，之後是上一行的 `uuid` |
| `type`、`message.role` | `user` 或 `assistant` |
| `sessionId` | 整份檔案同一個 |
| `message` | assistant 訊息另外有 `type: "message"`、`model`（CLI 型號）、`usage: {"input_tokens": 5, "output_tokens": 3}` |
| `message.content` | `text` 是 `{"type": "text", "text"}`，只有空白的不寫；`toolUse` 是 `{"type": "tool_use", "id", "name", "input"}`；`toolResult` 是 `{"type": "tool_result", "tool_use_id", "content"}`，`content` 是一段文字，`status` 是 `error` 時加 `"is_error": true`。照原本的順序，但 user 訊息的 `tool_result` 排在文字前面：Anthropic 的 API 要求這樣。一個區塊都沒有的訊息整行不寫 |

最後一段連續的 user 訊息（通常就是最後一則）分兩邊放：

| 最後一段 | 歷史檔 | stdin |
|---|---|---|
| 有 `toolResult` | 寫到這一段的 `tool_result`（不含文字）為止，後面再加一行 assistant：`content` 是 `[{"type": "text", "text": "."}]`，最外層有 `"isVirtual": true` | 這一段的文字，沒有文字時 `content` 是空陣列 |
| 只有文字 | 寫到前一段為止 | 這一段的文字 |

stdin 是一行 `{"type": "user", "message": {"role": "user", "content": [...]}}`，寫完就關閉。前面沒有任何有內容的訊息時（例如全部都是 user），不寫歷史檔，也不加那兩個參數，文字用一個空行接起來從 stdin 交。

*  **`isVirtual` 那一行不會送給模型**：沒有它時，Claude Code 看到歷史停在工具結果，會自己多補一則 assistant 訊息 `No response requested.`，模型會看到。
*  **`usage` 寫小的固定數字，加上 `DISABLE_AUTO_COMPACT=1`**：Claude Code 看最後一則 assistant 的 `usage` 判斷對話有多長，不是自己數（2.1.310 實測）。它認為太長時會先把歷史換成摘要再問模型，不會有任何提示。約 1.3 MB 的歷史實測原樣送出（2.1.337）。
*  **最後一段 user 訊息不能留在歷史檔的結尾**：那看起來像一個還沒有人回答的問題。
*  **工具結果不能從 stdin 交**：Claude Code 載入歷史時，會把沒有結果的 `tool_use` 當成被中斷，stdin 送來的結果不算數，模型會重新呼叫工具（2.1.329 實測）。
*  **`--no-session-persistence` 不能拿掉**：有它時 Claude Code 只讀歷史檔不寫；實測檔案沒有被改，使用者的 `~/.claude/projects` 也沒有多出東西（2.1.337）。
*  **這個格式沒有公開**，升版可能改掉。2.1.337 實測必要的只有 `parentUuid`、`type`、`uuid`、`message` 的 `role` 與 `content`，其他欄位照 Claude Code 自己寫的樣子補上。格式失效時模型讀不到歷史，`make acceptance` 的 `SendsHistoryAsMessages` 與工具迴圈會失敗。

### 輸出怎麼讀

stdout 一行一個 JSON，依 `type` 處理：

| 行 | 轉接器的動作 |
|---|---|
| `stream_event`，`event.type` 是 `content_block_delta`、`event.delta.type` 是 `text_delta` | 把 `event.delta.text` 印成一個 `contentBlockDelta`。有停止字串時先比對，見 [`protocol.md`](./protocol.md)〈輸出上限與停止字串〉 `[待實作: 2026-12-23-max-tokens-stop-sequences]` |
| `stream_event`，`event.type` 是 `message_start` `[待實作: 2026-12-23-max-tokens-stop-sequences]` | 不印，記下 `event.message.usage`，停止字串截斷時用 |
| `stream_event`，`event.type` 是 `message_delta`、`event.delta.stop_reason` 是 `max_tokens`，第一則 `[待實作: 2026-12-23-max-tokens-stop-sequences]` | Claude Code 自己的上限先到了。印出保留的文字，印 `messageStop`（`max_tokens`）與 `metadata`（`event.usage`，加總方式同 result 行），結束。不等 result 行，見〈停止原因怎麼換算〉。這時有工具區塊還沒結束：`modelError`：`Claude Code failed: it reached maxTokens in the middle of a tool call.` |
| `stream_event`，`event.type` 是 `message_delta`、`event.delta.stop_reason` 不是 `null` | 不印，記下 `stop_reason`，有好幾則時用最後一則（〈停止原因怎麼換算〉） |
| 其他 `stream_event` | 不印。包括 `message_start`、`content_block_start`、`content_block_stop`、`message_stop`，以及 `delta.type` 是 `thinking_delta`、`signature_delta` 的 `content_block_delta` |
| `stream_event`，`event.type` 是 `content_block_start`、`content_block.type` 是 `tool_use` | 印 `contentBlockStart`：`toolUseId` 是 `content_block.id`，`name` 是去掉 `mcp__t__` 的名稱。名稱不是呼叫端的工具時回 `modelError`（[`protocol.md`](./protocol.md)〈錯誤種類怎麼選〉），結束 |
| 工具區塊裡的 `content_block_delta`，`delta.type` 是 `input_json_delta` | `partial_json` 不是空字串就印成一段參數。算進 `maxTokens` 的預算，超過時回 `modelError`（[`protocol.md`](./protocol.md)〈輸出上限與停止字串〉） `[待實作: 2026-12-23-max-tokens-stop-sequences]` |
| 工具區塊的 `content_block_stop` | 一段參數都沒印過就先印 `{}`，再印 `contentBlockStop` |
| 印過工具區塊之後，`message_delta` 的 `stop_reason` 是 `tool_use` | 印 `messageStop`。之後只等 `result` 行，其他的行都不看 |
| 已經因為 `tool_use` 印過 `messageStop` 之後的 `result`，不管 `is_error` | 印 `metadata` 的用量，結束。這時的 result 行是 `is_error: true`、`subtype: error_max_turns`，是 `--max-turns 1` 的正常結果，沒有多呼叫一次模型（2.1.329 與 2.1.337 實測）。模型的回應在 `message_delta` 就完整了，所以這一行說什麼都不改變結果。stdout 先關閉時不印 `metadata`，照樣算成功 |
| `rate_limit_event` | 記下 `rate_limit_info.status` 與 `resetsAt`，失敗時判斷額度用（〈失敗怎麼分類〉） |
| `result`，`is_error` 是 false | 印 `messageStop`（`stopReason` 見〈停止原因怎麼換算〉），再印 `metadata` 的用量，結束。前面一段文字都沒印過、`result` 卻有文字時，先把 `result` 印成一個 `contentBlockDelta` |
| `result`，`is_error` 是 true | 照〈失敗怎麼分類〉印錯誤事件，結束 |
| `assistant`、`user`、`system`，或其他 `type` | 不印；完整的 assistant 訊息已經逐段印過。有工具時也不能看到 `assistant` 行就結束：它在 `content_block_stop` 之前就出現，後面可能還有別的工具區塊 |
| 不是合法 JSON | 跳過這一行，記一筆 `cli_output_unparsable`。是 JSON 但有欄位型別不對時不跳過，其他欄位照用 |

用量從 result 行的 `usage` 算：

| `metadata.usage` | 來源 |
|---|---|
| `inputTokens` | `input_tokens`、`cache_read_input_tokens`、`cache_creation_input_tokens` 三個加總 |
| `outputTokens` | `output_tokens` |
| `totalTokens` | 上面兩個相加 |

`claude` 的 stdout 結束時還沒有 result 行，就是失敗：`modelError`，訊息 `Claude Code failed: it ended without a final result (exit code <n>).`。result 行的 `subtype` 失敗時也可能是 `success`，**不得（MUST NOT）** 拿 `subtype` 判斷成敗，只看 `is_error`：看錯的話，失敗的請求會被當成成功、回一個空的答案。

### 停止原因怎麼換算

`message_delta` 的 `stop_reason` 是 Anthropic Messages API 的值，Claude Code 在 `--include-partial-messages` 時原樣轉出。轉接器在 result 行（`is_error` 是 false）換成 Converse 的停止原因（[`protocol.md`](./protocol.md)〈停止原因〉）：

| `stop_reason` | `stopReason` | 依據 |
|---|---|---|
| `end_turn` | `end_turn` | 同名 |
| `max_tokens` | `max_tokens` | 同名 |
| `stop_sequence` | `stop_sequence` | 同名 |
| `tool_use` | `tool_use` | 同名 |
| `refusal` | `content_filtered` | Bedrock 的 Converse 把 Claude 的拒絕回報成 `content_filtered`；Floci 走 Anthropic Messages API 時再換回 `refusal`（未驗證，還沒在真的 Bedrock 帳號量過） |
| `model_context_window_exceeded` | `model_context_window_exceeded` | 同名 |
| 沒有 `message_delta`，或 `stop_reason` 一直是 `null` | `end_turn` | 見 [`protocol.md`](./protocol.md)〈停止原因〉 |
| 其他值，例如 `pause_turn` | `end_turn`，記一筆 `cli_stop_reason_unmapped` | `pause_turn` 只在用 server tool 時出現，轉接器關掉了所有工具 |

這張表除了 `end_turn`、`tool_use` 與 `max_tokens`，只在假的 CLI 上驗證過。目前實際上只會看到其中幾個：

*  **`tool_use` 只在有呼叫端的工具時出現**：轉接器用 `--tools ""` 關掉 Claude Code 自己的工具。
*  **`stop_sequence` 不會出現**：Claude Code 沒有參數可以交停止字串，`inferenceConfig.stopSequences` 照收不用。
*  **到了輸出長度上限是失敗，不是 `max_tokens`**：Claude Code 2.1.337 實測（用環境變數把上限設成 60 個 token），`message_delta` 帶 `max_tokens`，但 Claude Code 會自己接著重試，共 4 次，最後 result 行 `is_error` 為 true。呼叫端先收到部分文字，再收到 `modelError`。

以下為目標行為：`[待實作: 2026-12-23-max-tokens-stop-sequences]`

*  **`stop_sequence` 由轉接器回報**：Claude Code 沒有參數可以交停止字串，轉接器自己在文字裡比對（[`protocol.md`](./protocol.md)〈輸出上限與停止字串〉）。Claude Code 自己回報的 `stop_sequence` 照上表換算，實際上不會出現。
*  **`maxTokens` 由轉接器數**：轉接器數印出的文字與工具參數，到 `maxTokens` 就截斷（[`protocol.md`](./protocol.md)〈輸出上限與停止字串〉）。交給 Claude Code 的 `CLAUDE_CODE_MAX_OUTPUT_TOKENS` 多留 32000 給思考，所以 Claude Code 自己回 `max_tokens` 只在思考特別長時發生。
*  **Claude Code 自己到了上限也是 `max_tokens`**：轉接器在第一則 `stop_reason` 是 `max_tokens` 的 `message_delta` 就結束，不等 result 行：Claude Code 之後會自己接著重試，每次印出更多超過上限的文字，最後 result 行 `is_error` 為 true（2.1.329 實測，上限 20 與 1 都重試到第 4 次）。這則 `message_delta` 帶完整的 `usage`，`output_tokens` 等於上限（2.1.329 實測）。
*  **`CLAUDE_CODE_MAX_OUTPUT_TOKENS` 的範圍**：1 有作用（2.1.329 實測，回答 1 個 token 就停）；64000 也照用，一個長文回答輸出 18994 個 token 後 `end_turn`（2.1.329 實測）。Claude Code 的程式碼會把它壓到型號的上限，壓到多少沒有量（靜態查核）。

> **思考關不掉，而且算在 Claude Code 的上限裡：上限只留給回答的話，長的回答會在思考時就用完，回 `max_tokens` 與空的文字。** 2.1.329 實測，簡單的問題不思考；請它寫 6000 字的長文、上限 4096 時，思考用掉 4095 個 token，文字是空的；上限 64000 時思考 4129 個 token。`MAX_THINKING_TOKENS=0` 與 `CLAUDE_CODE_DISABLE_THINKING=1` 都關不掉（各一次，思考 3404 與 4096 個 token）。所以上限多留 32000，見 [`protocol.md`](./protocol.md)〈輸出上限與停止字串〉。

*  **32000 是量出來的餘裕，不是推導出來的上界**：依據只有 Claude Code 2.1.329 寫一篇長文的一次實測（思考 4129 個 token，約 7 倍餘裕）。更長的思考仍可能先用完上限，這時照上面回 `max_tokens`。
*  **`maxTokens` 不再限制思考**：Claude Code 每個請求最多可以思考約 32000 個 token，呼叫端設小的 `maxTokens` 也一樣，所以等待時間與訂閱用量可能比 `maxTokens` 看起來的多。
*  **128000 只對 Claude Sonnet 5.5 與 Haiku 5.5 量過**：它是 Bedrock 對這兩個型號回的輸出上限；其他型號的上限沒有量，Claude Code 會再壓到它自己的型號上限（靜態查核）。

### 失敗怎麼分類

只在失敗時分類：result 行 `is_error` 是 true，或沒有 result 行就結束。比對的文字是 result 行的 `result`；沒有 result 行時是 CLI 的 stderr（[`protocol.md`](./protocol.md)〈log 寫什麼〉收進記憶體的那份）。這段文字只拿來分類，不放進錯誤訊息（[`protocol.md`](./protocol.md)〈錯誤種類怎麼選〉）。

比對不分大小寫，看文字裡有沒有出現表裡的字串。由上往下，第一個對上的就是答案：

| 順序 | 文字裡有 | 錯誤種類 | 依據 |
|---|---|---|---|
| 1 | `not logged in`、`failed to authenticate`、`invalid api key`；或同時有 `401` 與 `oauth` | `accessDenied` | `Not logged in` 與 `Failed to authenticate` 實測（Claude Code 2.1.x；2.1.337 用空的設定資料夾再確認是 `accessDenied`）；`401` 加 `OAuth` 實測，出現前 `claude` 會先自己重試約 4 秒；`invalid api key` 未驗證 |
| 2 | `issue with the selected model` | `validation`（型號不能用） | 實測（Claude Code 2.1.x；2.1.337 驗收時再確認） |
| 3 | `prompt is too long`、`context window`、`context length`、`too many tokens` | `validation`（`Input is too long for requested model.`） | 未驗證，沒看過實際的文字 |
| 4 | `usage limit`、`rate limit`、`rate_limit`，或前後都不是數字的 `429` | `throttling` | 未驗證，沒有真的用完過 |
| 5 | 都沒對上，而且這次的額度事件 `status` 是 `rejected` | `throttling` | 未驗證，`rejected` 是否代表用完沒有查證 |
| 6 | 都沒對上 | `modelError` | 有 result 行：`Claude Code failed: it reported an error.`；沒有：見〈輸出怎麼讀〉 |

*  **輸入太長排在額度前面**：輸入太長被說成額度用完，呼叫端會白等到重置時間。已經知道原因的失敗（未登入、型號、輸入太長）也不因額度事件改分類。
*  **重置時間**：`throttling` 的訊息在這次的額度事件有 `resetsAt` 時，把它換成 RFC 3339 UTC 接在後面。

### 跟直接呼叫 API 的差別

這些是 Claude Code 自己加的，轉接器拿不掉：

*  送給模型的請求裡有一句固定的身分句，系統提示檔的內容接在後面。Claude Code 2.1.337 實測，不管系統提示寫什麼，被問到身分時模型都說自己是用 Claude Agent SDK 做的 Claude agent。
*  第一則 user 訊息前面多一段 `<system-reminder>`，寫著**登入帳號的 email**；後面多一段環境資訊：工作目錄（執行資料夾）、平台、作業系統版本、型號名稱，與幾句給 coding agent 的提醒。Claude Code 2.1.337 用本機的假上游抓請求，有沒有呼叫端的工具都一樣，也沒有找到關掉的旗標或環境變數。模型因此答得出這些內容，呼叫端問「我的 email 是什麼」時可能拿到操作者的。
*  回答前可能會思考，思考的內容不回給呼叫端（未驗證，沒有量過每個型號預設開不開思考）。
*  文字裡含 `ultrathink` 時會觸發更深的推理（未驗證，Claude Code 的文件這樣寫）。

### 已知風險

*  **`--bare` 可能變成 `-p` 的預設**：Claude Code 官方說之後 `-p` 會預設 `--bare`，`--bare` 不使用訂閱登入。真的改了之後，這個轉接器每個請求都會回 `accessDenied`。升級 Claude Code 之前先看 release note，必要時改成明確不用 bare 的寫法（待確認：官方還沒提供對應的旗標名稱）。
*  **旗標與輸出格式會隨版本變**：上面的旗標與 stream-json 的欄位在 Claude Code 2.1.x 實測過，升版後要跑驗收（[`release.md`](./release.md)〈CLI 升版之後〉）。

## 3. 相依與資料合約

### claude 的 stream-json 行

*  **傳輸方式**：`claude` 的 stdout，一行一個 JSON
*  **資料結構**（只列轉接器讀的欄位）：

```go
type streamLine struct {
	Type          string         `json:"type"` // stream_event, result, rate_limit_event, ...
	Event         *streamEvent   `json:"event,omitempty"`
	IsError       bool           `json:"is_error"`
	Result        string         `json:"result"`
	Usage         *resultUsage   `json:"usage,omitempty"`
	RateLimitInfo *rateLimitInfo `json:"rate_limit_info,omitempty"`
}

type streamEvent struct {
	Type  string `json:"type"` // content_block_delta, message_delta, ...
	Delta struct {
		Type       string `json:"type"` // text_delta, thinking_delta, ...
		Text       string `json:"text"`
		StopReason string `json:"stop_reason"` // message_delta only; null decodes as ""
	} `json:"delta"`
	Usage   *resultUsage `json:"usage,omitempty"` // message_delta only
	Message *struct {
		Usage *resultUsage `json:"usage,omitempty"`
	} `json:"message,omitempty"` // message_start only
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
