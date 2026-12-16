---
status: "草稿"
---

# PRD: 把 Converse 的 toolConfig 當成呼叫端工具

## 1. 背景與目標
- 痛點：Floci 的 cli 協定 v1 已經原樣轉來 Converse body 的 `toolConfig` 與歷史裡的 `toolUse`、`toolResult` 區塊，也接受指令印出 toolUse 事件與 `stopReason: tool_use`。轉接器卻一律回 `validation`（[`protocol.md`](../spec/protocol.md)〈轉接請求怎麼讀、怎麼檢查〉第 5、9 步），所以 Strands、LangChain 這類跑工具迴圈的 agent 框架，在本機接 Floci 時第一個請求就失敗（#30）。
- 使用者：在自己電腦上用 Floci 的 `cli` 後端開發或測試 agent 的工程師。他的程式定義工具、呼叫 Converse 或 ConverseStream，收到 `toolUse` 後自己執行工具，下一個請求把 `toolResult` 送回來，跟打 Bedrock 一樣。
- 為什麼是現在：Floci 這邊不用改。Floci 2.7.0 正式版用一支假指令跑過完整的工具來回：Converse、ConverseStream、InvokeModel 與 InvokeModelWithResponseStream 都通，一次兩個工具呼叫也通。真實的停止原因（#32）與 Codex 自己的工具（#36，v0.3.1）都已經處理好，兩支 CLI 的機制也在本機量過（見〈3. 需求邏輯〉各列的實測註記）。
- 目標：Claude Code 與 Codex CLI 兩個轉接器都支援呼叫端自訂的工具（`toolSpec`）。模型決定呼叫工具時，轉接器印出 toolUse 區塊、以 `stopReason: tool_use` 結束這一輪，**不在轉接器或 CLI 裡執行任何工具**。
- 目標：下一個請求帶著 `toolUse`、`toolResult` 歷史回來時，CLI 看得到上一輪的工具呼叫與結果，接著回答。
- 成功的樣子：`make acceptance` 對真的 Claude Code 與 Codex CLI 各跑一次兩輪的工具迴圈都通過；經過 Floci 用 boto3 的 Converse、ConverseStream 與 InvokeModel（Anthropic body）各跑一次同樣的迴圈也通過。

## 2. 非目標
- 不在轉接器或 CLI 裡執行工具。工具一律由呼叫端執行，轉接器只回報模型要呼叫什麼。
- 不保證 `toolChoice` 的 `any` 與 `tool` 一定成功：兩支 CLI 都沒有強制呼叫工具的參數，轉接器用系統提示要求模型照做，模型沒照做就回錯誤，不重試，也不假裝成功。
- 不支援 `systemTool` 與 `toolSpec` 以外的工具種類。
- 不支援 `toolSpec.strict: true`：Bedrock 用它保證工具的 input 符合 schema，但 Claude Code 的 MCP 工具定義與 Codex 的 `dynamicTools` 都沒有對應的欄位，照收不做會讓呼叫端以為 input 一定合格，所以回 `validation`。
- 這一版不支援 `toolResult` 裡的 `image`、`document` 等非文字內容，只收 `text` 與 `json`。
- 沒有 `toolConfig` 的請求不改：Claude Code 的旗標（包括 `--safe-mode`）、兩支 CLI 的對話稿與輸出都照現狀。純文字的多輪歷史要不要改成原生傳給 CLI 是 #31 的範圍；這份用的做法對純文字歷史也可行，可以當 #31 的輸入。
- 不修 Codex 的 #37（使用者的 `~/.codex/AGENTS.md` 會送進請求）：Codex 沒有關掉它的設定，設定檔的 schema 與 `thread/start` 的參數都查過（codex-cli 0.178.0）。在意的人用 `--codex-home` 指到另一個登入過、沒有 `AGENTS.md` 的資料夾，寫進 README。
- 不改 Floci，也不在轉接器重做 Bedrock 全部的工具驗證。由 Floci 在送到後端之前先擋是 floci-io/floci#11251，還沒有定案，所以轉接器自己擋其中幾種：擋的是放行之後 CLI 會默默答錯、呼叫端看不出來的請求（〈請求檢查〉標「Bedrock 的訊息」的幾列），訊息用 #11251 在真的 Bedrock 上量到的原文。
- 不做 Gemini CLI、Cursor 等其他 CLI 的工具。

## 3. 需求邏輯

**請求檢查**（沿用 [`protocol.md`](../spec/protocol.md)〈轉接請求怎麼讀、怎麼檢查〉的順序與訊息格式：不過就印 `validation` 錯誤事件、結束碼 1、不啟動 CLI；欄位路徑從 0 起算）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| Converse body 有 `toolConfig`，`tools` 每一項是 `toolSpec`（`name`、選填的 `description`、`inputSchema.json`、沒給或是 `false` 的 `strict`）或 `cachePoint` | 轉接器讀到轉接請求 | 通過檢查。`toolSpec.inputSchema.json` 原樣交給 CLI；`tools` 裡的 `cachePoint` 照收、不做任何事 | `toolConfig` 不是物件、`tools` 不是陣列、`toolSpec` 缺 `name` 或 `inputSchema.json` 不是物件：`toolConfig is not a valid tool configuration.` |
| 同上，`toolChoice` 沒給或是 `auto` | 同上 | 通過檢查 | 無 |
| `toolChoice` 是 `any` 或 `tool` | 同上 | 通過檢查，照〈強制用工具〉處理 | `tool.name` 不在 `tools` 裡：回 `validation`，Bedrock 的訊息：`The tool <name> at toolConfig.toolChoice.name is not defined in tools.` |
| `toolChoice` 有 `auto`、`any`、`tool` 以外的 key | 同上 | 回 `validation`：`toolConfig.toolChoice.<key> is not supported by agent-cli-adapters yet.` | 無 |
| `tools[i].toolSpec.strict` 是 `true` | 同上 | 回 `validation`：`toolConfig.tools[<i>].toolSpec.strict is not supported by agent-cli-adapters yet.` | 無 |
| `tools[i]` 是 `systemTool`，或有 `toolSpec`、`cachePoint` 以外的 key | 同上 | 回 `validation`：`toolConfig.tools[<i>].systemTool is not supported by agent-cli-adapters yet.`（路徑寫出那個 key） | 無 |
| assistant 訊息有 `toolUse`、user 訊息有 `toolResult` | 同上 | 通過檢查，交給〈歷史怎麼交給 CLI〉 | `toolUse` 出現在 user 訊息、`toolResult` 出現在 assistant 訊息：`messages[<i>].content[<j>] is not a valid content block.` |
| `toolResult.content` 的區塊是 `text` 或 `json` | 同上 | 通過檢查 | 區塊是 `image`、`document` 或其他 key：`messages[<i>].content[<j>].toolResult.content[<k>].image is not supported by agent-cli-adapters yet.`（路徑寫出那個 key） |
| 歷史有 `toolUse` 或 `toolResult`，但沒有 `toolConfig` | 同上 | 回 `validation`，Bedrock 的訊息：`The toolConfig field must be defined when using toolUse and toolResult content blocks.` | 無 |
| `tools` 是空陣列 | 同上 | 回 `validation`，Bedrock 的訊息：`The provided request is not valid` | 無 |
| 兩個 `toolSpec` 同名 | 同上 | 回 `validation`，Bedrock 的訊息：`The tool <name> is already defined at toolConfig.tools.<i>.`（`<i>` 是後面那一個，從 0 起算）。放行的話，分不出模型要呼叫哪一個 | 無 |
| `toolSpec.name` 含 `a-zA-Z0-9_-` 以外的字元，或超過 64 個字元 | 同上 | 回 `validation`，Bedrock 的訊息：`1 validation error detected: Value '<name>' at 'toolConfig.tools.<n>.member.toolSpec.name' failed to satisfy constraint: ` 加上 `Member must satisfy regular expression pattern: [a-zA-Z0-9_-]+` 或 `Member must have length less than or equal to 64`（`<n>` 從 1 起算）。放行的話，Claude Code 會把其他字元換成 `_`，換不回原名 | 無 |
| 一則 assistant 訊息的每個 `toolUse`，在下一則 user 訊息裡沒有剛好各一個 `toolResult` | 同上 | 回 `validation`，Bedrock 的訊息：`Expected toolResult blocks at messages.<i>.content for the following Ids: <missing ids>`，有多出來的 id 時再接 `, but found: <extra ids>`。實測放行的結果：Claude Code 2.1.337 不報錯，重新呼叫已經呼叫過的工具；codex-cli 0.170.0 也不報錯，模型說工具呼叫被中止 | 無 |
| 最後一則 user 訊息只有 `toolResult`，沒有文字 | 同上 | 通過檢查：第 9 步改成「最後一則有文字或至少一個 `toolResult`」 | 只有空白文字、也沒有 `toolResult`：照舊 `The last message has no text.` |
| Converse body 沒有 `toolConfig`，也沒有 tool 區塊 | 同上 | 跟現在完全一樣：Claude Code 照舊帶 `--safe-mode`，兩支 CLI 照舊用對話稿 | 無 |

**Claude Code**（沒有另外註明的是 Claude Code 2.1.329 實測；[ADR-0002](../adr/0002-claude-code-tools-through-stub-mcp-server.md)）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 請求有 `toolConfig` | 轉接器啟動 `claude` | 在執行資料夾寫一份工具定義檔與一份 MCP 設定檔；MCP 設定只有一個 stdio 伺服器，名稱 `t`，指令是轉接器自己的執行檔加隱藏子指令 `mcp-tools <spec-file>`。`claude` 加 `--mcp-config <mcp-config-file>`、**拿掉 `--safe-mode`**，其他旗標照舊（`--tools ""`、`--setting-sources=`、`--strict-mcp-config`、`--permission-mode dontAsk`、`--no-session-persistence`、`--max-turns 1` 都保留）。實測：帶 `--safe-mode` 時 `--mcp-config` 的伺服器根本不會啟動；Claude Code 2.1.337 實測，不帶 `--safe-mode` 時單靠 `--setting-sources=` 就擋住使用者的 `CLAUDE.md` | `claude` 的 init 行裡伺服器 `t` 的狀態不是 `connected`：`internal`，`agent-cli-adapters could not start its tool server for Claude Code.`，結束 CLI 程序群組 |
| stub MCP 伺服器已啟動 | `claude` 送 `initialize`、`tools/list` | 回應工具清單：名稱、描述、`inputSchema` 都照 `toolSpec` 原樣 | 工具定義檔讀不到或解析失敗：伺服器以非 0 結束，`claude` 那邊看到的是上一列的 Fallback |
| stub MCP 伺服器已啟動 | 收到 `tools/call` | 不回應、不執行任何東西。實測：`--permission-mode dontAsk` 在呼叫送出前就拒絕，伺服器從沒收到 `tools/call` | 無 |
| `claude` 在串流 | stream-json 有 `content_block_start`，`content_block.type` 是 `tool_use` | 印 `contentBlockStart`：`start.toolUse.toolUseId` 是 `content_block.id`（`toolu_` 開頭，符合 Bedrock 的格式），`name` 是去掉 `mcp__t__` 前綴的名稱。實測：工具在 Claude Code 裡叫 `mcp__<server>__<tool>`；Claude Code 2.1.337 實測，Bedrock 上限的 64 個字元加上前綴照樣可用，轉接器不用另外限制長度 | 名稱沒有 `mcp__t__` 前綴：`modelError`，`Claude Code failed: it called a tool it was not given.` |
| tool_use 區塊開著 | `content_block_delta`，`delta.type` 是 `input_json_delta` | `partial_json` 不是空字串就印成 `contentBlockDelta` 的 `delta.toolUse.input`；空字串不印。實測：第一段常是空字串 | 區塊結束時一段都沒印過：補印一段 `{}`，否則 Floci 組 Converse 時拼不出 JSON 物件 |
| tool_use 區塊開著 | `content_block_stop` | 印這個區塊的 `contentBlockStop` | 無 |
| 收到 tool_use 區塊 | stream-json 出現 `type` 是 `assistant` 的行（完整的 tool_use 訊息） | 不印、不結束。實測：這一行在 `content_block_stop` 之前就出現，而且一則訊息有多個 tool_use 時是逐區塊送出，看到它就停會切掉後面的工具呼叫；Claude Code 2.1.337 實測，一則訊息有兩個 tool_use 時事件照這個順序出現 | 無 |
| 已經印過 tool_use 區塊 | `message_delta` 的 `delta.stop_reason` 是 `tool_use` | 印 `messageStop{tool_use}`（PR #32 的 `MessageStop(reason)`）；之後只再讀到 result 行為止，用 result 行的 `usage` 印 `metadata`（算法同現在），然後結束 CLI 程序群組 | stdout 在 result 行之前就關了：不印 `metadata`，結束碼 0（Floci 會補 0） |
| 這一輪是 `tool_use` | result 行 `is_error: true`、`subtype: error_max_turns`、`stop_reason: tool_use` | 當成正常結束，不印錯誤事件。實測：`--max-turns 1` 加 `dontAsk` 時收到的就是這個組合，而且沒有多一次模型呼叫 | 這一輪不是 `tool_use` 而 `is_error` 是 true：照現在的〈失敗怎麼分類〉 |
| 這一輪是 `tool_use` | 出現 `system` 的 `permission_denied` 行，或 `user` 行裡合成的 `tool_result`（dontAsk 拒絕的結果） | 不印。它們不是模型的輸出 | 無 |
| 模型只回文字 | `message_delta` 的 `stop_reason` 是 `end_turn` 等 | 跟現在一樣（停止原因照 PR #32） | 無 |

**Codex CLI**（codex-cli 0.170.0、0.174.0、0.178.0 用本機的假上游量，真的後端用 0.170.0 量 `gpt-6-sol`）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 請求有 `toolConfig` | 送 `thread/start` | 多帶 `experimentalRawEvents: true` 與 `dynamicTools`：每個 `toolSpec` 一項 `{"type": "function", "name", "description", "inputSchema"}`，`inputSchema` 是 `inputSchema.json` 原樣，沒有 `description` 時送空字串。實測：有了 v0.3.1 的型號清單，模型直接看到這些工具、沒有 code mode，也沒有 Codex 自己的工具；空的 `description`、64 個字元而且含 `-` 的名稱都可以 | `thread/start` 回 `error`：照現在，`Codex CLI failed: it rejected the thread/start request.` |
| turn 進行中 | 通知 `rawResponseItem/completed`，`item.type` 是 `function_call` | 印一個工具區塊：`contentBlockStart`（`toolUseId` 是 `call_id`，實測是 `call_` 開頭；`name` 是 `name`）、一個 `contentBlockDelta`（`delta.toolUse.input` 是 `arguments` 原樣）、`contentBlockStop`。參數一次給完整的，沒有串流。**重播歷史時注入的 `function_call` 也會以同一種通知出現，`call_id` 是注入過的就不理會**，不然舊的呼叫會被當成新的 | `arguments` 不是 JSON 物件：`modelError`，`Codex CLI failed: it called a tool with input that is not a JSON object.`；`name` 不在 `toolConfig` 裡：`modelError`，`Codex CLI failed: it called a tool it was not given.`。這兩種 Codex 都不送 `item/tool/call`，會自己補一個錯誤結果再問一次模型，所以要在這裡就停（JSON 合法但不是物件時例外，它照常送） |
| 已經印過工具區塊 | 通知 `rawResponse/completed` | 這一輪的呼叫都到齊了：印 `messageStop{tool_use}`，用這個通知的 `usage` 印 `metadata`，**馬上**結束 app-server 的程序群組，不等 `turn/completed`，也不用送 `turn/interrupt`。實測（真的後端，一次三個呼叫，12 次）：每次的 `usage` 都有；有量原始項目的 8 次裡，三個 `function_call` 都在這個通知之前到齊 | 無 |
| turn 進行中 | app-server 送 server request `item/tool/call` | 不回應。同一個 `callId` 已經從原始項目印過就不理會。**不能用它判斷呼叫到齊了沒**：真的後端 12 次裡有 2 次，最後一個 `item/tool/call` 比 `rawResponse/completed` 還晚到 | 沒有同一個 `callId` 的原始項目：這版 Codex 已經不送原始事件。用這個請求的 `tool`、`arguments`、`callId` 印一個工具區塊與 `messageStop{tool_use}`，馬上結束，一個回應就只有這一個呼叫；`arguments` 的檢查同上一列 |
| 已經從原始項目印過工具區塊，沒有收到 `rawResponse/completed` | 離最後一則原始項目 10 秒 | 當成這一輪結束：印 `messageStop{tool_use}`，不印 `metadata`，結束 app-server 的程序群組。實測：呼叫送出後上游斷線或回 `response.failed`，Codex 不送任何通知，一直等工具結果（三個版本都一樣）。正常時完成通知在最後一個呼叫之後 0.2 秒內就到 | 無 |
| 模型一次要呼叫好幾個工具 | 收到好幾個 `function_call` 原始項目 | 每個各印一個工具區塊，照收到的順序。實測（真的後端，0.170.0 與 0.178.0 合計）：要比較三個城市的天氣時 10 次都一次回三個；兩個城市時 10 次裡 7 次一次回兩個，另外 3 次模型自己分兩輪 | 無 |
| 印工具區塊之前已經印過 `item/agentMessage/delta` 的文字 | 收到第一個工具呼叫 | 文字是區塊 0，先印它的 `contentBlockStop`，工具區塊從 1 開始 | 無 |
| app-server 送來其他 server request（核准之類） | 收到 | 照現在回 `-32601 not supported` | 無 |

**強制用工具**（`toolChoice` 是 `any` 或 `tool`，兩支 CLI 都一樣）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| `toolChoice` 是 `any` | 轉接器組系統提示 | 最後加一段，要求這一輪一定要呼叫給的工具、不要寫其他內容。實測（系統提示指定一個工具，工具清單只有它）：從句子抽資料、講笑話、算 2+2 三種問題，`gpt-6-sol`、`claude-haiku-5-5`、`claude-sonnet-5-5` 各 15 次，45 次都剛好呼叫一次、沒有多寫文字 | 無 |
| `toolChoice` 是 `tool` | 同上 | 同上，寫明是哪一個工具。Claude Code 用加了 `mcp__t__` 前綴的名稱 | 無 |
| 強制用工具 | 模型在呼叫工具之前寫了文字 | 先不印；收到合格的工具呼叫時丟掉那段文字，只印工具區塊，跟 Bedrock 一樣 | 無 |
| 強制用工具 | 這一輪結束，沒有任何工具呼叫 | 回 `modelError`：`<CLI name> failed: it did not call a tool, although toolChoice requires one.`，前面寫的文字不印 | 無 |
| `toolChoice` 是 `tool` | 模型呼叫了別的工具 | 回 `modelError`：`<CLI name> failed: it called a tool other than the one toolChoice requires.` | 無 |

**輸出合約與歷史**

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 這一輪有 tool_use | 轉接器印事件 | 區塊依印出的順序從 0 編號，不印的區塊（Claude Code 的 thinking）不佔編號。文字區塊照現在直接從 `contentBlockDelta` 開始；後面接著工具區塊時，先印文字區塊的 `contentBlockStop`。順序跟 Bedrock ConverseStream 一樣：文字 delta、`contentBlockStop`(0)、`contentBlockStart`(1)、input delta、`contentBlockStop`(1)、`messageStop{tool_use}`、`metadata` | 無 |
| 這一輪沒有 tool_use | 轉接器印事件 | 跟現在一樣：只有文字 delta、`messageStop`、`metadata`，不印 `contentBlockStart`、`contentBlockStop` | 無 |
| operation 是 `Converse` 或 `ConverseStream` | 轉接器印事件 | 兩種印一樣的事件，`Converse` 由 Floci 組起來 | 無 |
| Claude Code，請求有 tool 歷史 | 啟動 `claude` 之前 | **用歷史檔原生重播**：在執行資料夾寫一份 `history.jsonl`，一則訊息一行，`parentUuid` 串起來：文字是 `text` 區塊，`toolUse` 是 `tool_use`（名稱加上 `mcp__t__` 前綴），`toolResult` 是 `tool_result`（`status` 是 `error` 時 `is_error` 為 true）。**最後一則的 `toolResult` 也寫進去**，後面再補一行標了 `isVirtual` 的 assistant 訊息。`claude` 加 `--resume <run-dir>/history.jsonl`（絕對路徑，`<run-dir>` 是執行資料夾） 與 `--input-format stream-json`；stdin 交一行 user 訊息，內容是最後一則的文字，沒有文字時是空陣列。Claude Code 2.1.337 實測：兩個工具結果都讀得到，沒有再呼叫工具；標成錯誤的結果模型會當成錯誤；`--no-session-persistence` 時歷史檔沒有被改，使用者的 `~/.claude/projects` 也沒有多出東西 | 歷史檔寫不進去：`internal`，`agent-cli-adapters could not write the history file for Claude Code: <reason>.`，不啟動 CLI |
| 同上 | 補的那一行 `isVirtual` | 不會送給模型。沒有這一行時，Claude Code 看到歷史停在工具結果，會自己多補一則 `No response requested.`，模型會看到 | 無 |
| Claude Code，請求有 `toolConfig`、沒有 tool 歷史 | 啟動 `claude` 之前 | 照現在用對話稿從 stdin 交，不寫歷史檔 | 無 |
| Codex CLI，請求有 `toolConfig` | 開 turn 之前 | **原生重播**：除了最後一則之外，整段歷史用 `thread/inject_items` 送進 thread，文字是 `message`，`toolUse` 是 `function_call`（`call_id` 是 `toolUseId`、`arguments` 是 input 的 JSON 字串），`toolResult` 是 `function_call_output`，`status` 是 `error` 時 `output` 前面加 `Error: `（它沒有表示錯誤的欄位）。最後一則的 `toolResult` 也注入；最後一則的文字放 `turn/start.input`，沒有文字時 `input` 是空陣列。實測（0.170.0、0.178.0）：空的 `input` 被接受，模型用注入的兩個結果回答，沒有再呼叫工具；`Error: ` 開頭的結果模型會當成錯誤 | `thread/inject_items` 回 `error`：`modelError`，`Codex CLI failed: it rejected the thread/inject_items request.` |
| Codex CLI，請求沒有 `toolConfig` | 開 turn | 照現在用對話稿（#31 之前不改） | 無 |
| 任一 CLI，工具迴圈進行中 | Floci 逾時或呼叫端斷線，送 SIGTERM | 照現在結束 CLI 程序群組，包括 stub MCP 伺服器 | 無 |
| 多個請求同時執行 | 各自啟動轉接器 | 每支轉接器有自己的執行資料夾、工具定義檔與 stub MCP 伺服器，彼此不共用 | 無 |

**跟 Bedrock 的差別**：模型要不要在一個回應裡叫好幾個工具由它自己決定，Codex 的模型有時會分兩輪。Agent 框架本來就要處理這種情況，多的只是一次往返。

## 4. 影響範圍
- 規格：`docs/spec/protocol.md`（請求檢查表、toolUse 事件與區塊編號、歷史的處理）、`docs/spec/claude.md`（有工具時的旗標、stub MCP 伺服器、stream-json 的 tool_use 事件、result 行的例外、歷史檔的格式）、`docs/spec/codex.md`（`dynamicTools`、原始事件、`item/tool/call`、`thread/inject_items`）
- 決策：`docs/adr/0002-claude-code-tools-through-stub-mcp-server.md`（新）
- 程式（共用的基礎，A1）：`internal/protocol/writer.go`（toolUse 開始、input delta、區塊結束與區塊編號；`MessageStop(reason)` 來自 PR #32）、`internal/conversation/conversation.go`（解析 `toolConfig`、tool 歷史、只有 `toolResult` 的最後一則）、`internal/adapter/adapter.go`（`Request` 帶工具與歷史）
- 程式（Claude Code）：`internal/adapter/claude/claude.go`、`internal/cli/cli.go`（隱藏子指令 `mcp-tools`，不列在 `--help`）、stub MCP 伺服器的新套件
- 程式（Codex CLI）：`internal/adapter/codex/codex.go`
- 測試：`internal/adapter/claude/testdata/fake-claude-tool-use.sh`、`internal/adapter/codex/testdata/fake-codex-dynamic-tool-call.sh`（新）、兩支轉接器的 `*_acceptance_test.go`、`scripts/acceptance/floci-converse.py`
- 文件：`README.md`、`README.zh-TW.md`（支援範圍、跟 Bedrock 的差別、#37 怎麼避開）、`docs/runbook/runbook-acceptance.md`；發版後到 Floci 的 `docs/services/bedrock-runtime.md`〈Example: agent-cli-adapters〉補上支援工具
- 實作順序：共用的基礎（A1）、Claude Code、Codex，各一支 PR。兩支轉接器都做完才發版。

## 5. 驗收條件
- [ ] 請求檢查：`toolChoice.tool.name` 不在 `tools` 裡，`tools` 有 `systemTool`，`toolResult` 有 `image`、`document`，以及有 tool 歷史卻沒有 `toolConfig` 時，各回〈3. 需求邏輯〉寫的 `validation` 訊息，假的 CLI 沒有被啟動。
- [ ] `toolChoice` 是 `any`、`tool` 時，兩支假 CLI 收到的系統提示最後有那段要求；假 CLI 只回文字時回 `modelError`，stdout 沒有任何文字事件；先寫文字再呼叫工具時，只印工具區塊。
- [ ] `tools` 裡有 `cachePoint` 的請求通過檢查，交給 CLI 的工具清單裡沒有它。
- [ ] 沒有 `toolConfig` 的請求，兩支轉接器交給 CLI 的參數、JSON-RPC 請求與印出的事件，跟這次變更之前逐位元組相同（既有的假 CLI 測試不改就通過）。
- [ ] 用 `fake-claude-tool-use.sh`（照實測的 stream-json 順序印一個 tool_use，含空字串的第一段 input、先出現的 `assistant` 行、`permission_denied` 行、`error_max_turns` 的 result 行）：轉接器印出的事件依序是 `contentBlockStart`（名稱沒有 `mcp__t__` 前綴、`toolUseId` 是假 CLI 給的 id）、非空的 input delta、`contentBlockStop`、`messageStop{tool_use}`、`metadata`，結束碼 0，沒有錯誤事件。
- [ ] 同一支假 CLI 先印一段文字再印 tool_use 時，文字在區塊 0、印了 `contentBlockStop`(0)，工具在區塊 1。
- [ ] 同一支假 CLI 在一則訊息裡印兩個 tool_use 時，兩個都印出來，區塊編號連續。
- [ ] 有 `toolConfig` 時，交給假 `claude` 的參數有 `--mcp-config`、沒有 `--safe-mode`，而且 `--strict-mcp-config`、`--setting-sources=`、`--tools ""` 都還在；MCP 設定檔指向轉接器自己的執行檔與 `mcp-tools` 子指令。
- [ ] `agent-cli-adapters mcp-tools <spec-file>` 對 `initialize`、`tools/list` 回應工具清單；收到 `tools/call` 不寫任何回應。
- [ ] 請求檢查：`tools` 是空陣列、兩個工具同名、名稱含空白、名稱 65 個字元、少一個 `toolResult`、`toolResult` 的 id 對不上，各回〈3. 需求邏輯〉寫的 Bedrock 訊息，假的 CLI 沒有被啟動；名稱 64 個字元時通過。
- [ ] 用 `fake-codex-dynamic-tool-call.sh`：`thread/start` 帶了 `dynamicTools` 與 `experimentalRawEvents`；收到兩個 `function_call` 原始項目與 `rawResponse/completed` 後，轉接器印兩個工具區塊（`toolUseId` 是 `call_id`，input 是 `arguments` 原樣）、`messageStop{tool_use}`、`metadata`，沒有回應 `item/tool/call`，結束碼 0、沒有錯誤事件。
- [ ] 同一支假 CLI 先送歷史裡的 `function_call` 原始項目（`call_id` 是注入過的）時，不會印成工具區塊。模型呼叫不存在的工具、或參數不是 JSON 物件時，回〈3. 需求邏輯〉寫的 `modelError`。
- [ ] 同一支假 CLI 把最後一個 `item/tool/call` 放在 `rawResponse/completed` 之後時，每個呼叫都剛好印一次。
- [ ] 假 CLI 只送 `item/tool/call`、不送原始事件時，轉接器印那一個工具區塊與 `messageStop{tool_use}`，1 秒內結束，結束碼 0。
- [ ] 假 CLI 送了 `function_call` 原始項目之後就不再送任何東西時，等待上限到了就印 `messageStop{tool_use}`，結束碼 0（測試把等待上限調短）。
- [ ] Codex 的請求帶 tool 歷史時，假 CLI 收到的 `thread/inject_items` 依序是 `message`、`function_call`、`function_call_output`，`call_id` 等於歷史裡的 `toolUseId`；最後一則只有 `toolResult` 時 `turn/start.input` 是空陣列。
- [ ] Claude Code 的請求帶 tool 歷史時，假 `claude` 收到 `--resume <run-dir>/history.jsonl` 與 `--input-format stream-json`；檔案內容依序是歷史的每一則訊息，`tool_use` 名稱有 `mcp__t__` 前綴、id 等於 `toolUseId`，最後一則的 `tool_result` 與 `isVirtual` 那一行也在裡面；最後一則只有 `toolResult` 時 stdin 那一行的 `content` 是空陣列。設定資料夾沒有多出任何檔案。
- [ ] `toolSpec.strict` 是 `true` 時回〈3. 需求邏輯〉寫的 `validation` 訊息，`false` 時通過檢查。
- [ ] Codex 的 `toolSpec` 沒有 `description` 時，`thread/start` 的 `dynamicTools` 那一項帶空字串的 `description`。
- [ ] `make acceptance`：Claude Code 與 Codex CLI 各跑一個兩輪的工具迴圈。第一輪問天氣、給一個 `get_weather` 工具，回應的 `stopReason` 是 `tool_use`，`toolUse.name` 是 `get_weather`、input 有 `city`；第二輪送回含標記字串的 `toolResult`，回應的 `stopReason` 是 `end_turn`，文字含那個標記字串。
- [ ] `make acceptance`：Claude Code 的工具名稱是 64 個字元時，第一輪照樣回 `tool_use`。
- [ ] `make acceptance`：Claude Code 與 Codex CLI 各問一個需要三個工具呼叫的問題（比較三個城市的天氣），第一輪的 `toolUse` 超過一個；送回每個呼叫各自的標記字串後，第二輪的回答含每一個標記。
- [ ] `make acceptance`：每個工具請求結束後 5 秒內，沒有殘留的 `claude`、`codex` 或 `agent-cli-adapters mcp-tools` 程序。
- [ ] `make acceptance`：Claude Code 拿掉 `--safe-mode` 時，用一份有標記檔 MCP 伺服器、在 `CLAUDE.md` 寫了標記字句的設定資料夾跑工具請求，標記檔不存在，回答裡也沒有那句標記字句。
- [ ] 經過 Floci 2.7.0 的正式執行檔用 `scripts/acceptance/floci-converse.py`：Converse、ConverseStream、InvokeModel（`claude` 用 Anthropic body，`codex` 用 OpenAI body）各跑一次兩輪的工具迴圈，都通過。
- [ ] 用 Strands 寫一個有兩個工具的 agent，經過 Floci 對 `claude` 與 `codex` 各跑完一次工具迴圈，答案用到工具的結果。
- [ ] 用 LangChain 的 `ChatBedrockConverse.with_structured_output`（它送 `toolChoice.tool`），經過 Floci 對 `claude` 與 `codex` 各拿回一個符合 schema 的物件。

## 6. 開放問題
請維護者確認：

- **依賴兩個沒有公開的格式，接不接受。** Claude Code 的歷史檔格式，與 Codex 的 `experimentalRawEvents` 通知，都是 CLI 內部的東西，升版可能改掉。建議接受：目前沒有公開的做法可以代替，而且壞掉時 `make acceptance` 的兩輪工具迴圈一定會失敗。spec 寫明驗過的 CLI 版本，升版照 release runbook 跑驗收。Codex 拿掉原始事件時還有退路：照樣能用，只是一個回應剩一個工具呼叫。
- **stub MCP 伺服器做成同一支執行檔的隱藏子指令，接不接受。** 理由與其他做法見 [ADR-0002](../adr/0002-claude-code-tools-through-stub-mcp-server.md)，建議接受。
