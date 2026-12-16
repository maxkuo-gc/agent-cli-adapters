---
status: "草稿"
---

# PRD: 把 Converse 的 toolConfig 當成呼叫端工具

## 1. 背景與目標
- 痛點：Floci 的 cli 協定 v1 已經原樣轉來 Converse body 的 `toolConfig` 與歷史裡的 `toolUse`、`toolResult` 區塊，也接受指令印出 toolUse 事件與 `stopReason: tool_use`。轉接器卻一律回 `validation`（[`protocol.md`](../spec/protocol.md)〈轉接請求怎麼讀、怎麼檢查〉第 5、9 步），所以 Strands、LangChain 這類跑工具迴圈的 agent 框架，在本機接 Floci 時第一個請求就失敗（#30）。
- 使用者：在自己電腦上用 Floci 的 `cli` 後端開發或測試 agent 的工程師。他的程式定義工具、呼叫 Converse 或 ConverseStream，收到 `toolUse` 後自己執行工具，下一個請求把 `toolResult` 送回來，跟打 Bedrock 一樣。
- 為什麼是現在：Floci 這邊不用改；真實的停止原因已經在 #28 的 PR #32 合併，`tool_use` 可以經過同一個 `MessageStop` 印出去。兩支 CLI 的機制已經在本機量過（見〈3. 需求邏輯〉各列的實測註記）。
- 目標：Claude Code 與 Codex CLI 兩個轉接器都支援呼叫端自訂的工具（`toolSpec`）。模型決定呼叫工具時，轉接器印出 toolUse 區塊、以 `stopReason: tool_use` 結束這一輪，**不在轉接器或 CLI 裡執行任何工具**。
- 目標：下一個請求帶著 `toolUse`、`toolResult` 歷史回來時，CLI 看得到上一輪的工具呼叫與結果，接著回答。
- 成功的樣子：`make acceptance` 對真的 Claude Code 與 Codex CLI 各跑一次兩輪的工具迴圈都通過；經過 Floci 用 boto3 的 Converse、ConverseStream 與 InvokeModel（Anthropic body）各跑一次同樣的迴圈也通過。

## 2. 非目標
- 不在轉接器或 CLI 裡執行工具。工具一律由呼叫端執行，轉接器只回報模型要呼叫什麼。
- 不支援 `toolChoice` 的 `any` 與 `tool`：兩支 CLI 都沒辦法強制模型呼叫工具，照收不做會讓呼叫端以為生效了，所以回 `validation`。
- 不支援 `systemTool` 與 `toolSpec` 以外的工具種類。
- 不支援 `toolSpec.strict: true`：Bedrock 用它保證工具的 input 符合 schema，但 Claude Code 的 MCP 工具定義與 Codex 的 `dynamicTools` 都沒有對應的欄位，照收不做會讓呼叫端以為 input 一定合格，所以回 `validation`。
- 這一版不支援 `toolResult` 裡的 `image`、`document` 等非文字內容，只收 `text` 與 `json`。
- 沒有 `toolConfig` 的請求不改：Claude Code 的旗標（包括 `--safe-mode`）、兩支 CLI 的對話稿與輸出都照現狀。純文字的多輪歷史要不要改成原生傳給 CLI 是 #31 的範圍；下面 Claude Code 用的 `--resume` 對純文字歷史也量過可行，可以當 #31 的輸入。
- 不修 Codex 的 #36（模型看得到 collaboration 與 code mode 工具）與 #37（使用者的 `~/.codex/AGENTS.md` 會送進請求）。兩者另外處理，跟這份的關係寫在〈6. 開放問題〉。
- 不改 Floci，也不在轉接器重做 Floci 該做的 Converse 驗證（重複名稱、名稱格式、`toolResult` 的 id 對不上這類）。Floci 預計另外做一個變更，在送到任何後端之前自己驗證 tool 請求；轉接器假設收到的 tool 請求格式正確，只拒絕自己做不到的。
- 不做 Gemini CLI、Cursor 等其他 CLI 的工具。

## 3. 需求邏輯

**請求檢查**（沿用 [`protocol.md`](../spec/protocol.md)〈轉接請求怎麼讀、怎麼檢查〉的順序與訊息格式：不過就印 `validation` 錯誤事件、結束碼 1、不啟動 CLI；欄位路徑從 0 起算）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| Converse body 有 `toolConfig`，`tools` 每一項是 `toolSpec`（`name`、選填的 `description`、`inputSchema.json`、沒給或是 `false` 的 `strict`）或 `cachePoint` | 轉接器讀到轉接請求 | 通過檢查。`toolSpec.inputSchema.json` 原樣交給 CLI；`tools` 裡的 `cachePoint` 照收、不做任何事 | `toolConfig` 不是物件、`tools` 不是陣列、`toolSpec` 缺 `name` 或 `inputSchema.json` 不是物件：`toolConfig is not a valid tool configuration.` |
| 同上，`toolChoice` 沒給或是 `auto` | 同上 | 通過檢查 | 無 |
| `toolChoice` 是 `any` 或 `tool` | 同上 | 回 `validation`：`toolConfig.toolChoice.any is not supported by agent-cli-adapters yet.`（`tool` 時路徑是 `toolConfig.toolChoice.tool`） | 無 |
| `tools[i].toolSpec.strict` 是 `true` | 同上 | 回 `validation`：`toolConfig.tools[<i>].toolSpec.strict is not supported by agent-cli-adapters yet.` | 無 |
| `tools[i]` 是 `systemTool`，或有 `toolSpec`、`cachePoint` 以外的 key | 同上 | 回 `validation`：`toolConfig.tools[<i>].systemTool is not supported by agent-cli-adapters yet.`（路徑寫出那個 key） | 無 |
| assistant 訊息有 `toolUse`、user 訊息有 `toolResult` | 同上 | 通過檢查，交給〈歷史怎麼交給 CLI〉 | `toolUse` 出現在 user 訊息、`toolResult` 出現在 assistant 訊息：`messages[<i>].content[<j>] is not a valid content block.` |
| `toolResult.content` 的區塊是 `text` 或 `json` | 同上 | 通過檢查 | 區塊是 `image`、`document` 或其他 key：`messages[<i>].content[<j>].toolResult.content[<k>].image is not supported by agent-cli-adapters yet.`（路徑寫出那個 key） |
| 歷史有 `toolUse` 或 `toolResult`，但沒有 `toolConfig` | 同上 | 回 `validation`，訊息照 Bedrock 的原文：`The toolConfig field must be defined when using toolUse and toolResult content blocks.` | 無 |
| 最後一則 user 訊息只有 `toolResult`，沒有文字 | 同上 | 通過檢查：第 9 步改成「最後一則有文字或至少一個 `toolResult`」 | 只有空白文字、也沒有 `toolResult`：照舊 `The last message has no text.` |
| Converse body 沒有 `toolConfig`，也沒有 tool 區塊 | 同上 | 跟現在完全一樣：Claude Code 照舊帶 `--safe-mode`，兩支 CLI 照舊用對話稿 | 無 |

**Claude Code**（Claude Code 2.1.329 實測；[ADR-0002](../adr/0002-claude-code-tools-through-stub-mcp-server.md)）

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

**Codex CLI**（codex-cli 0.174.0 實測）

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 請求有 `toolConfig` | 送 `thread/start` | 多帶 `dynamicTools`：每個 `toolSpec` 一項 `{"type": "function", "name", "description", "inputSchema"}`，`inputSchema` 是 `inputSchema.json` 原樣。`description` 在 Bedrock 是選填，在 codex-cli 0.174.0 的 schema 是必填，沒給時送空字串 | `thread/start` 回 `error`：照現在，`Codex CLI failed: it rejected the thread/start request.` |
| turn 進行中 | app-server 送 server request `item/tool/call` | 不回應這個請求。依序印 `contentBlockStart`（`toolUseId` 是 `callId`，實測格式 `exec-<uuid>`；`name` 是 `tool`）、一個 `contentBlockDelta`（`delta.toolUse.input` 是 `arguments` 序列化成的 JSON 字串）、`contentBlockStop`、`messageStop{tool_use}`；接著送 `turn/interrupt`。實測：`arguments` 一次給完整的物件，沒有參數串流 | `arguments` 不是 JSON 物件：`modelError`，`Codex CLI failed: it called a tool with input that is not a JSON object.` |
| 已送 `turn/interrupt` | `turn/completed`，`status` 是 `interrupted` | 有記到用量就印 `metadata`，然後結束 app-server 的程序群組。這個 `interrupted` 不是失敗；app-server stderr 那行 `dynamic tool call was cancelled` 是預期內的 | app-server 在 `turn/completed` 之前就關掉 stdout：不印 `metadata`，結束碼 0 |
| 模型在 code mode 裡寫了會呼叫多個工具的 JavaScript | 第一個 `item/tool/call` 到達 | 照上一列只回報這一個就結束這一輪。實測：Codex 一次只送一個 `item/tool/call`，下一個要等前一個有答案才出現 | 無 |
| `item/tool/call` 之前已經有 `item/agentMessage/delta` 文字 | 收到 `item/tool/call` | 文字是區塊 0，先印它的 `contentBlockStop`，工具區塊是 1 | 無 |
| app-server 送來其他 server request（核准之類） | 收到 | 照現在回 `-32601 not supported` | 無 |

**輸出合約與歷史**

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 這一輪有 tool_use | 轉接器印事件 | 區塊依印出的順序從 0 編號，不印的區塊（Claude Code 的 thinking）不佔編號。文字區塊照現在直接從 `contentBlockDelta` 開始；後面接著工具區塊時，先印文字區塊的 `contentBlockStop`。順序跟 Bedrock ConverseStream 一樣：文字 delta、`contentBlockStop`(0)、`contentBlockStart`(1)、input delta、`contentBlockStop`(1)、`messageStop{tool_use}`、`metadata` | 無 |
| 這一輪沒有 tool_use | 轉接器印事件 | 跟現在一樣：只有文字 delta、`messageStop`、`metadata`，不印 `contentBlockStart`、`contentBlockStop` | 無 |
| operation 是 `Converse` 或 `ConverseStream` | 轉接器印事件 | 兩種印一樣的事件，`Converse` 由 Floci 組起來 | 無 |
| Claude Code，請求有 tool 歷史 | 啟動 `claude` 之前 | **用 session 檔原生重播**：轉接器在 Claude Code 設定資料夾的 `projects/` 底下，以執行資料夾路徑命名的子資料夾（路徑裡英數字以外的字元換成 `-`）寫一份新的 session 檔（JSONL，一則訊息一行，`parentUuid` 串起來），內容是整段歷史：文字是 `text` 區塊，`toolUse` 是 `tool_use`（名稱加上 `mcp__t__` 前綴），`toolResult` 是 `tool_result`，**最後一則的 `toolResult` 也寫進去**。`claude` 加 `--resume <session-id>`；stdin 交最後一則的文字，最後一則沒有文字時交 `Continue.`。結束時刪掉那個 `projects/` 子資料夾。實測（Claude Code 2.1.329）：`toolResult` 寫進 session 檔時，模型直接用結果回答、沒有再呼叫工具；`toolResult` 改從 stdin 用 stream-json 送時，模型說前一次呼叫被中斷、重新呼叫；stdin 沒有任何文字時 Claude Code 回 `No deferred tool marker found in the resumed session ... Provide a prompt`；帶 `--no-session-persistence` 時這一輪不寫回 session 檔，但 Claude Code 會把那份檔案換成新的 session id，所以要刪整個子資料夾而不是只刪自己寫的檔。`--input-format stream-json` 直接送 assistant 行的做法量過不行：assistant 行只會原樣回傳，不進模型的上下文 | session 檔寫不進去：`internal`，`agent-cli-adapters could not write the session file for Claude Code.`，不啟動 CLI |
| Codex CLI，請求有 `toolConfig` | 開 turn 之前 | **原生重播**：除了最後一則之外，整段歷史用 `thread/inject_items` 送進 thread，文字是 `message`，`toolUse` 是 `function_call`（`call_id` 是 `toolUseId`、`arguments` 是 input 的 JSON 字串），`toolResult` 是 `function_call_output`。最後一則的 `toolResult` 也注入；最後一則的文字放 `turn/start.input`，沒有文字時 `input` 是空陣列。實測：空的 `input` 被接受，模型直接用注入的結果回答，沒有再呼叫工具 | `thread/inject_items` 回 `error`：`modelError`，`Codex CLI failed: it rejected the thread/inject_items request.` |
| Codex CLI，請求沒有 `toolConfig` | 開 turn | 照現在用對話稿（#31 之前不改） | 無 |
| 任一 CLI，工具迴圈進行中 | Floci 逾時或呼叫端斷線，送 SIGTERM | 照現在結束 CLI 程序群組，包括 stub MCP 伺服器 | 無 |
| 多個請求同時執行 | 各自啟動轉接器 | 每支轉接器有自己的執行資料夾、工具定義檔與 stub MCP 伺服器，彼此不共用 | 無 |

**成本**：Codex 的工具經過 code mode，模型呼叫的是 `exec`（在 V8 isolate 執行的 JavaScript），再由 JavaScript 呼叫呼叫端的工具。轉接器在第一個呼叫就結束這一輪，所以模型寫的 JavaScript 裡的第二個以後的呼叫，要等呼叫端送回結果、下一個請求重播歷史之後，模型重新決定才會出現：**同一段 JavaScript 裡每多一個工具呼叫，就多一次模型呼叫**。Bedrock 可以在一個回應裡給好幾個 `toolUse`，這裡一個回應只有一個。

## 4. 影響範圍
- 規格：`docs/spec/protocol.md`（請求檢查表、toolUse 事件與區塊編號、歷史的處理）、`docs/spec/claude.md`（有工具時的旗標、stub MCP 伺服器、stream-json 的 tool_use 事件、result 行的例外）、`docs/spec/codex.md`（`dynamicTools`、`item/tool/call`、`turn/interrupt`、`thread/inject_items`）
- 決策：`docs/adr/0002-claude-code-tools-through-stub-mcp-server.md`（新）
- 程式（共用的基礎，A1）：`internal/protocol/writer.go`（toolUse 開始、input delta、區塊結束與區塊編號；`MessageStop(reason)` 來自 PR #32）、`internal/conversation/conversation.go`（解析 `toolConfig`、tool 歷史、只有 `toolResult` 的最後一則）、`internal/adapter/adapter.go`（`Request` 帶工具與歷史）
- 程式（Claude Code）：`internal/adapter/claude/claude.go`、`internal/cli/cli.go`（隱藏子指令 `mcp-tools`，不列在 `--help`）、stub MCP 伺服器的新套件
- 程式（Codex CLI）：`internal/adapter/codex/codex.go`
- 測試：`internal/adapter/claude/testdata/fake-claude-tool-use.sh`、`internal/adapter/codex/testdata/fake-codex-dynamic-tool-call.sh`（新）、兩支轉接器的 `*_acceptance_test.go`、`scripts/acceptance/floci-converse.py`
- 文件：`README.md`、`README.zh-TW.md`（支援範圍與跟 Bedrock 的差別）、`docs/runbook/runbook-acceptance.md`
- 實作順序：先做共用的基礎（A1）與 Claude Code；Codex 等 #36、#37 處理完再做。

## 5. 驗收條件
- [ ] 請求檢查：`toolChoice` 是 `any`、`tool`，`tools` 有 `systemTool`，`toolResult` 有 `image`、`document`，以及有 tool 歷史卻沒有 `toolConfig` 時，各回〈3. 需求邏輯〉寫的 `validation` 訊息，假的 CLI 沒有被啟動。
- [ ] `tools` 裡有 `cachePoint` 的請求通過檢查，交給 CLI 的工具清單裡沒有它。
- [ ] 沒有 `toolConfig` 的請求，兩支轉接器交給 CLI 的參數、JSON-RPC 請求與印出的事件，跟這次變更之前逐位元組相同（既有的假 CLI 測試不改就通過）。
- [ ] 用 `fake-claude-tool-use.sh`（照實測的 stream-json 順序印一個 tool_use，含空字串的第一段 input、先出現的 `assistant` 行、`permission_denied` 行、`error_max_turns` 的 result 行）：轉接器印出的事件依序是 `contentBlockStart`（名稱沒有 `mcp__t__` 前綴、`toolUseId` 是假 CLI 給的 id）、非空的 input delta、`contentBlockStop`、`messageStop{tool_use}`、`metadata`，結束碼 0，沒有錯誤事件。
- [ ] 同一支假 CLI 先印一段文字再印 tool_use 時，文字在區塊 0、印了 `contentBlockStop`(0)，工具在區塊 1。
- [ ] 同一支假 CLI 在一則訊息裡印兩個 tool_use 時，兩個都印出來，區塊編號連續。
- [ ] 有 `toolConfig` 時，交給假 `claude` 的參數有 `--mcp-config`、沒有 `--safe-mode`，而且 `--strict-mcp-config`、`--setting-sources=`、`--tools ""` 都還在；MCP 設定檔指向轉接器自己的執行檔與 `mcp-tools` 子指令。
- [ ] `agent-cli-adapters mcp-tools <spec-file>` 對 `initialize`、`tools/list` 回應工具清單；收到 `tools/call` 不寫任何回應。
- [ ] 用 `fake-codex-dynamic-tool-call.sh`：`thread/start` 帶了 `dynamicTools`；收到 `item/tool/call` 後轉接器印 `contentBlockStart`（`toolUseId` 是 `callId`）、一個 input delta（內容是 `arguments` 的 JSON）、`contentBlockStop`、`messageStop{tool_use}`，送出 `turn/interrupt`，沒有回應那個 server request；`turn/completed` 是 `interrupted` 時結束碼 0、沒有錯誤事件。
- [ ] Codex 的請求帶 tool 歷史時，假 CLI 收到的 `thread/inject_items` 依序是 `message`、`function_call`、`function_call_output`，`call_id` 等於歷史裡的 `toolUseId`；最後一則只有 `toolResult` 時 `turn/start.input` 是空陣列。
- [ ] Claude Code 的請求帶 tool 歷史時，假 `claude` 收到 `--resume <id>`，啟動時設定資料夾裡有那份 session 檔：依序是歷史的每一則訊息，`tool_use` 名稱有 `mcp__t__` 前綴、id 等於 `toolUseId`，最後一則的 `tool_result` 也在裡面；最後一則只有 `toolResult` 時 stdin 是 `Continue.`。轉接器結束後那個 `projects/` 子資料夾不存在。
- [ ] `toolSpec.strict` 是 `true` 時回〈3. 需求邏輯〉寫的 `validation` 訊息，`false` 時通過檢查。
- [ ] Codex 的 `toolSpec` 沒有 `description` 時，`thread/start` 的 `dynamicTools` 那一項帶空字串的 `description`。
- [ ] `make acceptance`：Claude Code 與 Codex CLI 各跑一個兩輪的工具迴圈。第一輪問天氣、給一個 `get_weather` 工具，回應的 `stopReason` 是 `tool_use`，`toolUse.name` 是 `get_weather`、input 有 `city`；第二輪送回含標記字串的 `toolResult`，回應的 `stopReason` 是 `end_turn`，文字含那個標記字串。
- [ ] `make acceptance`：Claude Code 的工具名稱是 64 個字元時，第一輪照樣回 `tool_use`。
- [ ] `make acceptance`：Claude Code 一則訊息呼叫兩個工具時，兩個 `toolUse` 都印出來，第二輪送回兩個 `toolResult` 後模型用兩個結果回答。
- [ ] `make acceptance`：每個工具請求結束後 5 秒內，沒有殘留的 `claude`、`codex` 或 `agent-cli-adapters mcp-tools` 程序。
- [ ] `make acceptance`：Claude Code 拿掉 `--safe-mode` 時，用一份有標記檔 MCP 伺服器、在 `CLAUDE.md` 寫了標記字句的設定資料夾跑工具請求，標記檔不存在，回答裡也沒有那句標記字句。
- [ ] 經過 Floci（`main`）用 `scripts/acceptance/floci-converse.py`：Converse、ConverseStream、InvokeModel（Anthropic body）各跑一次兩輪的工具迴圈，對 `claude` 與 `codex` 都通過。

## 6. 開放問題
- 最後一則只有 `toolResult` 時 stdin 交的 `Continue.`：Bedrock 的請求裡沒有這句，模型會多看到一則使用者訊息。Claude Code 的錯誤訊息提到 deferred tool marker，看起來有一種從暫停的工具呼叫直接接著跑、不用 prompt 的 session 寫法，格式還沒找到。建議第一版用 `Continue.`，在 README 寫明差異，之後找到 marker 的寫法再換掉。
- session 檔的格式是 Claude Code 內部的，不是公開的介面，升版可能無聲地改。建議在 spec 鎖定測過的 Claude Code 版本，升版時跑驗收（沿用 release runbook）；驗收的兩輪工具迴圈就會抓到重播失效（模型會重新呼叫工具）。
- session 檔寫在使用者的 Claude Code 設定資料夾（`--claude-config-dir` 或預設的那個），不是執行資料夾：Claude Code 只在那裡找 `--resume` 的 session。轉接器結束時刪掉自己的子資料夾；轉接器被 SIGKILL 時會留下一個用不到的子資料夾，名稱裡有執行資料夾的路徑，不含請求內容以外的東西。
- Codex 的 code mode：codex-cli 0.174.0 把 `dynamicTools` 包進 code mode，模型呼叫 `exec`，再由 JavaScript 呼叫工具；`--disable code_mode_host`、`--disable sleep_tool`、`--disable multi_agent_v2` 都沒辦法讓工具直接以 function 出現。模型因此可能在 JavaScript 裡組合多個呼叫或加工結果，而轉接器只回報第一個。建議：第一版接受 code mode，在 README 寫明差異與〈成本〉那段，Codex 升版時再找關掉的方法。
- Codex 的歷史用 `thread/inject_items` 原生重播，還是攤平成文字：建議原生重播，因為實測模型直接用注入的結果回答。代價是 `thread/inject_items` 屬於實驗性的 API。
- Codex 的 `description` 送空字串，app-server 接不接受沒有量；Codex 的 PR 要量。
- Codex code mode 下名稱含 `-` 的工具：Bedrock 允許 `[a-zA-Z0-9_-]+`，但 JavaScript 的識別字不能有 `-`，模型能不能呼叫這種名稱的工具沒有量。
- `toolResult` 的 `status: error` 怎麼表達：Claude Code 的 `tool_result` 有 `is_error`；Codex 的 `function_call_output` 沒有 status 欄位，要在 `output` 文字前面標示。確切寫法在 spec 定。
- stub MCP 伺服器做成同一支執行檔的隱藏子指令，見 [ADR-0002](../adr/0002-claude-code-tools-through-stub-mcp-server.md)。
