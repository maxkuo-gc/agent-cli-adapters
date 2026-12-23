# Codex 轉接器

這份負責 `agent-cli-adapters codex`：怎麼啟動 `codex app-server`、怎麼關掉使用者的 MCP 伺服器、JSON-RPC 的往來、通知怎麼轉成事件、失敗怎麼分類。

所有轉接器共用的部分在 [`protocol.md`](./protocol.md)，這份不重複。Claude Code 在 [`claude.md`](./claude.md)。為什麼用 `app-server` 而不用 `codex exec`，見 [ADR-0001](../adr/0001-drive-codex-through-app-server.md)。這份只談 Codex CLI，下文單講 Codex 時指的都是它。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| Codex CLI | `codex` | OpenAI 的命令列工具 |
| app-server | `codex_app_server` | `codex app-server`，在 stdin 與 stdout 上用 JSON-RPC 溝通的模式；轉接器每個轉接請求開一支，結束時結束它 |
| JSON-RPC 訊息 | `rpc_message` | 一行一個 JSON 物件。有 `id` 與 `method` 是請求，只有 `id` 是回應，只有 `method` 是通知 |
| thread、turn | `thread`、`turn` | app-server 的一段對話與其中的一輪；一個轉接請求開一個 thread、一個 turn |
| 錯誤資訊 | `codex_error_info` | `error.codexErrorInfo`，是一個名稱字串（例如 `modelNotFound`），或 `{名稱: {"httpStatusCode": n}}` 這種物件 |
| Codex 資料夾 | `codex_home` | 登入資料與 `config.toml` 所在的資料夾：`--codex-home`，預設 `$HOME/.codex` |

## 2. 系統行為與約束

### 怎麼啟動 app-server

```bash
CODEX_HOME=<Codex 資料夾> <codex 的路徑> app-server \
  -c 'model_reasoning_summary="none"' -c 'model_verbosity="medium"' -c 'web_search="disabled"' \
  -c project_doc_max_bytes=0 -c skills.include_instructions=false \
  -c include_environment_context=false -c include_permissions_instructions=false \
  -c include_apps_instructions=false -c include_collaboration_mode_instructions=false \
  -c 'history.persistence="none"' -c tools.experimental_request_user_input.enabled=false \
  -c analytics.enabled=false \
  --disable plugins --disable apps --disable image_generation --disable goals \
  --disable hooks --disable shell_tool --disable view_image \
  --disable multi_agent --disable skill_search --disable unified_exec \
  -c mcp_servers.<name>.enabled=false \  # config.toml 裡的每一個 MCP 伺服器各一組
  -c 'model_catalog_json="<執行資料夾>/models.json"'   # 見〈關掉 Codex 自己的工具〉
```

app-server 在執行資料夾啟動。這組旗標的作用分四類：

| 類別 | 旗標 |
|---|---|
| 不讀執行資料夾的 `AGENTS.md` | `project_doc_max_bytes=0` |
| 不在請求裡加 skill、環境、權限、apps、協作模式的說明 | `skills.include_instructions=false` 與四個 `include_*_instructions=false` |
| 關掉工具與會卡住的功能 | `web_search="disabled"`、`--disable` 的十個功能、`tools.experimental_request_user_input.enabled=false`。光靠這些關不乾淨，見〈關掉 Codex 自己的工具〉 |
| 不留紀錄、不送統計、不回思考摘要、回答長度跟 API 一樣 | `history.persistence="none"`、`analytics.enabled=false`、`model_reasoning_summary="none"`、`model_verbosity="medium"`（型號預設是 `low`，回答比 API 短） |

codex-cli 0.170.0 實測接受這組旗標（`--disable multi_agent`、`--disable skill_search`、`web_search="disabled"` 是 2026-12-09 加的，只確認過 app-server 能正常開 thread；`--disable unified_exec` 是 2026-12-10 加的）。

*  **`unified_exec` 要另外關**：它是跟 `shell_tool` 分開的執行指令工具，預設開啟。codex-cli 0.170.0 關掉 `shell_tool` 之後，不管有沒有關 `unified_exec`，請模型執行指令時 turn 裡都沒有執行指令的項目（本機與容器各實測一次）；但兩個開關之後可能不再連動，所以明確關掉。模型能執行指令的話，唯讀 sandbox 擋不住它讀取電腦上的檔案。

> **`--disable goals` 與 `tools.experimental_request_user_input.enabled=false` 少了任何一個，模型就可能呼叫沒有人會回答的工具，回答卡住直到 Floci 逾時，而且不會有錯誤訊息。**

### 關掉 Codex 自己的工具

Codex 給模型哪些工具，除了旗標還看它的型號清單。**只用上面的旗標時，模型仍然拿得到 `exec`（code mode，執行 JavaScript）、`wait`、`sleep`、`spawn_agent` 等工具**（codex-cli 0.170.0、0.174.0、0.178.0，用本機的假上游看請求）。所以轉接器每次啟動 app-server 之前：

1. 用同一個 Codex 資料夾、在執行資料夾執行 `codex debug models`，讀它印出的型號清單。
2. 把每一個型號的下列欄位改掉，其他欄位（包括不認得的）照原樣保留，寫成執行資料夾的 `models.json`。
3. 用 `-c model_catalog_json=` 交給 app-server。

| 欄位 | 改成 | 關掉什麼 |
|---|---|---|
| `tool_mode` | `null` | code mode 的 `exec`、`wait` |
| `multi_agent_version` | `"disabled"` | `spawn_agent`、`send_message` 等協作工具，與請求裡約 2,600 個字元的協作說明 |
| `experimental_supported_tools` | `[]` | `sleep` 這類實驗性的工具 |
| `shell_type`、`apply_patch_tool_type`、`supports_search_tool` | `"disabled"`、`null`、`false` | 執行指令、改檔案、搜尋工具 |
| `use_responses_lite` | `false` | 不是工具。是 `true` 時，沒有工具可以列的請求會把系統提示送兩次，有工具的請求一次只能呼叫一個工具（送出的 `parallel_tool_calls` 是 `false`） |

改完之後，三個版本送給模型的請求都沒有任何工具，系統提示與使用者的訊息各只有一份。真的後端接受這份清單（0.170.0、0.178.0，`gpt-6-sol` 與 `gpt-5.6-luna`），同一個請求的輸入 token 從 5,332 降到 1,533（0.170.0，各一次）。

*  **每個請求都重做**：Codex 升版後清單的欄位與型號會變，重做才不會用到舊的。清單用 Codex 自己的快取時約 20 毫秒；快取過期時 Codex 會先上網更新，約 0.7 秒。
*  **拿不到清單就不能啟動**：`codex debug models` 結束碼不是 0、印的不是預期的 JSON，或一個型號都沒有時，印 `modelError`：`Codex CLI failed: agent-cli-adapters could not read its model list, which it needs to turn off Codex's own tools.`，不啟動 app-server。照常啟動的話，模型就拿得到呼叫端沒給的工具，而且回答看不出來。`codex` 找不到或不能執行時，訊息同 app-server（[`protocol.md`](./protocol.md)〈錯誤種類怎麼選〉）。
*  **清單裡沒有的型號**：Codex 用它自己的預設值，請求裡也沒有工具（0.170.0、0.178.0，假上游）。
*  **驗證方式**：`TestAcceptanceCodexOffersNoTools` 讓真的 Codex 把請求送到本機的假上游，檢查請求裡沒有工具。**不能用「請模型執行指令，看它有沒有做」來驗**：模型有工具卻沒用，回答看起來跟沒有工具一樣。

### 關掉使用者的 MCP 伺服器

`app-server` 沒有 `codex exec` 的 `--ignore-user-config`，會載入 `<Codex 資料夾>/config.toml` 裡的 MCP 伺服器，而且在開 thread 時就啟動它們（實測）。轉接器在啟動 app-server 之前讀這個檔，**只讀不改**，把 `mcp_servers` 底下的每一個名稱各加一組 `-c mcp_servers.<name>.enabled=false`。加了之後，MCP 伺服器在開 thread 時不會啟動（codex-cli 0.170.0 實測）。

| 情況 | 轉接器的動作 |
|---|---|
| Codex 資料夾不存在 | `accessDenied`（〈失敗怎麼分類〉的未登入訊息），不啟動。Codex 遇到不存在的 `CODEX_HOME` 會直接以結束碼 1 結束（codex-cli 0.170.0 實測），沒有資料夾就代表沒在那裡登入過 |
| 沒有 `config.toml` | 照常啟動，不加 MCP 的旗標 |
| `config.toml` 讀不到（權限不足、是資料夾） | `internal`：`Could not read <路徑>. Fix the file or pass --codex-home.`，不啟動 |
| `config.toml` 不是合法的 TOML，或 `mcp_servers` 不是表 | `internal`：`Could not parse <路徑>. Fix the file or pass --codex-home.`，不啟動 |
| 有 MCP 伺服器的名稱含 `A-Za-z0-9_-` 以外的字元 | `internal`：`MCP server name <名稱> in <路徑> cannot be turned off by agent-cli-adapters. Rename it or pass --codex-home.`，不啟動 |

> **讀不到 `config.toml` 時一定要失敗，不能照常啟動：照常啟動的話，使用者的 MCP 伺服器會被載入，`approvalPolicy` 是 `never`，模型可以不經詢問呼叫那些工具。**

*  **只讀 `<Codex 資料夾>/config.toml`**：系統層的設定檔（例如 `/etc/codex/`）不讀，Codex 會不會載入那裡的 MCP 伺服器沒有驗證過（未驗證）。`config.toml` 裡的 `profile = "<名稱>"` 不用處理：codex-cli 0.170.0 遇到它會把整份 `config.toml` 當成無效、改用預設值（實測），轉接器也不傳 `--profile`。
*  **名稱有特殊字元時不啟動**：名稱裡的 `.` 會被 `-c` 當成鍵的分隔，`-c` 的鍵怎麼加引號沒有驗證過。關不掉就不能啟動，理由同上。
*  **驗證方式**：在 `config.toml` 設一個啟動時會寫標記檔的 MCP 伺服器，經轉接器跑完一個轉接請求後標記檔不存在，`config.toml` 沒有被改動。Codex 升版後要重跑（[`release.md`](./release.md)〈CLI 升版之後〉）。

### JSON-RPC 的往來

轉接器依序送下面幾則，每個請求等到它的回應才送下一則。`id` 從 1 開始依序加 1。

| 順序 | 訊息 | 內容 |
|---|---|---|
| 1 | `initialize`（請求） | `clientInfo`：`{"name": "agent-cli-adapters", "title": null, "version": <版本號>}`；`capabilities`：`{"experimentalApi": true}` |
| 2 | `initialized`（通知） | 沒有內容 |
| 3 | `thread/start`（請求） | `model`（CLI 型號）、`cwd`（執行資料夾的絕對路徑）、`ephemeral: true`、`sandbox: "read-only"`、`approvalPolicy: "never"`、`baseInstructions`（系統提示） |
| 4 | `thread/inject_items`（請求），有歷史時才送 | `threadId`（第 3 步回應的 `result.thread.id`）與 `items`，見〈歷史怎麼交給 Codex〉 |
| 5 | `turn/start`（請求） | `threadId`、`summary: "none"`、`input: [{"type": "text", "text": <最後一則的文字>, "text_elements": []}]` |

送完之後讀通知，直到〈通知怎麼轉成事件〉說結束為止，接著結束 app-server 的程序群組（[`protocol.md`](./protocol.md)〈收到 SIGTERM 或 stdout 寫不出去時〉）。app-server 自己不會結束。

*  **`ephemeral: true`**：不帶的話，每個對話的內容都會寫進 Codex 資料夾，程序結束後還在。
*  **`baseInstructions` 取代 Codex 內建的系統提示**：有系統提示時放它；沒有時放 `You are a helpful assistant.`。放空字串的效果沒有驗證過。
*  **app-server 送來的請求**（有 `id` 也有 `method`，例如要求核准）一律回 `{"id": <同一個>, "error": {"code": -32601, "message": "not supported"}}`，不核准任何動作。`id` 原樣帶回，字串也一樣。
*  **轉接器的請求收到 `error` 回應**：`modelError`，訊息 `Codex CLI failed: it rejected the <方法名稱> request.`。`id` 不是轉接器送過的請求時不理會。
*  **空白行**：略過，不記 log。
*  **app-server 在結束之前就關掉 stdout**：`modelError`，訊息 `Codex CLI failed: it ended without a final result (exit code <n>).`。

### 歷史怎麼交給 Codex

`thread/inject_items` 把歷史放進剛開的 thread，有沒有工具都一樣。最後一則以外的訊息照順序變成項目，最後一則的 `toolResult` 也是：

| 內容 | 項目 |
|---|---|
| user 的文字 | `{"type": "message", "role": "user", "content": [{"type": "input_text", "text"}]}` |
| assistant 的文字 | `{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text"}]}` |
| `toolUse` | `{"type": "function_call", "name", "arguments", "call_id"}`，`arguments` 是 `input` 的 JSON 文字，`call_id` 是 `toolUseId` |
| `toolResult` | `{"type": "function_call_output", "call_id", "output"}`，`status` 是 `error` 時 `output` 前面加 `Error: `：這個項目沒有表示錯誤的欄位 |

最後一則的文字放 `turn/start` 的 `input`，沒有文字時是空陣列。實測（0.170.0、0.178.0）空的 `input` 照樣開始這一輪，模型用重播的結果回答，沒有再呼叫工具。只有空白的文字不變成項目。

*  **一個區塊一個項目，同角色的訊息不合併**：真的 Codex 送出的請求裡，訊息的角色、順序與文字跟呼叫端給的一樣（0.170.0 實測，含連續兩則同角色與第一則是 assistant）。
*  **沒有項目時不送這一則**：app-server 不收空的 `items`。
*  **有工具時，重播的 `function_call` 會再出現一次**，要濾掉，見〈通知怎麼轉成事件〉。

### 呼叫端的工具怎麼交給 Codex

Converse body 有 `toolConfig` 時，`thread/start` 多兩個欄位：

| 欄位 | 內容 |
|---|---|
| `dynamicTools` | 每個工具一項 `{"type": "function", "name", "description", "inputSchema"}`，沒有描述時 `description` 是空字串 |
| `experimentalRawEvents` | `true` |

有了〈關掉 Codex 自己的工具〉的型號清單，模型直接看到這些工具，名稱就是原名（codex-cli 0.170.0、0.174.0、0.178.0 實測；64 個字元、含 `-` 的名稱與空的描述都可以）。

### 通知怎麼轉成事件

| 通知 | 轉接器的動作 |
|---|---|
| `item/agentMessage/delta` | `params.delta` 印成一個 `contentBlockDelta`。`params.itemId` 跟上一段不同、而且已經印過文字時，先印一段 `"\n\n"`，避免兩則訊息黏在一起 |
| 同上，以下為目標行為 `[待實作: 2026-12-23-max-tokens-stop-sequences]` | 印之前（含 `"\n\n"`）先照 [`protocol.md`](./protocol.md)〈輸出上限與停止字串〉比對停止字串、數預算；碰到停止字串或到了預算就印 `messageStop` 與 `metadata`，結束 |
| `thread/tokenUsage/updated` | 記下 `params.tokenUsage.last` 的 `inputTokens` 與 `outputTokens`；沒有 `last` 時保留上一次記的 |
| `account/rateLimits/updated` | 看 `params.rateLimits` 的 `primary` 與 `secondary` 兩個額度視窗，`usedPercent` 到 100 的那些取最晚的 `resetsAt`，額度用完時寫進訊息；沒有用完的視窗就不寫時間（欄位意義未驗證，沒有真的用完過） |
| `error`，`params.willRetry` 是 true | 照〈失敗怎麼分類〉看是不是未登入，是就印錯誤事件、結束；不是就繼續等，app-server 會自己重試 |
| `error`，`params.willRetry` 是 false | 照〈失敗怎麼分類〉印錯誤事件，結束 |
| `turn/completed`，`params.turn.status` 是 `completed` | 印 `messageStop`（`stopReason` 一律是 `end_turn`），有記到用量就印 `metadata`，結束 |
| `turn/completed`，`params.turn.status` 是 `failed` | 照〈失敗怎麼分類〉看 `params.turn.error`，印錯誤事件，結束 |
| `turn/completed`，其他 status | `modelError`：`Codex CLI failed: it reported <status 的值>.`，結束 |
| `error` 或 `turn/completed` 的 `params` 讀不懂 | `modelError`：`Codex CLI failed: it reported an error.`，結束。不結束的話要等到 Floci 逾時 |
| 其他通知 | 不處理 |

有呼叫端的工具時，另外處理這幾則：

| 通知或請求 | 轉接器的動作 |
|---|---|
| `rawResponseItem/completed`，`params.item.type` 是 `function_call`，`call_id` 不是重播進去的 | 先印出停止字串比對保留的文字 `[待實作: 2026-12-23-max-tokens-stop-sequences]`，再印一個工具區塊：`toolUseId` 是 `call_id`，參數是 `arguments`（一段字串）原樣的一段。`name` 不合（[`protocol.md`](./protocol.md)〈錯誤種類怎麼選〉），或 `arguments` 不是 JSON 物件（`Codex CLI failed: it called a tool with input that is not a JSON object.`）時回 `modelError`，結束 |
| 印過工具區塊之後的 `rawResponse/completed` | 印 `messageStop`（`tool_use`），用 `params.usage` 的 `inputTokens` 與 `outputTokens` 印 `metadata`，馬上結束，不送 `turn/interrupt`。不等 `turn/completed`：Codex 在等工具的結果，不會送 |
| app-server 送來的 `item/tool/call` 請求 | 不回應。同一個 `callId` 已經印過就不理會；沒印過代表這版 Codex 不送原始事件，用 `tool`、`arguments`（這裡是 JSON 值，不是字串）、`callId` 印這一個工具區塊與 `messageStop`，馬上結束，並記一筆 `codex_raw_events_missing`。名稱與參數的檢查同第一列 |
| 離最後一個印出的工具區塊 10 秒，還沒有 `rawResponse/completed` | 印 `messageStop`（`tool_use`），不印 `metadata`，結束 |

> **不能用 `item/tool/call` 判斷工具叫完了沒：它可能比 `rawResponse/completed` 還晚到，看到完成就結束會漏掉最後一個呼叫，而且沒有任何錯誤。** 真的後端 12 次裡有 2 次這樣（0.170.0，一次三個呼叫）。原始項目一定在 `rawResponse/completed` 之前到齊。

> **重播進去的 `function_call` 也會變成 `rawResponseItem/completed`，要用 `call_id` 濾掉：不濾的話，上一輪的呼叫會被當成這一輪的，再回給呼叫端一次。**

*  **10 秒的等待只在上游出錯時用到**：呼叫送出後上游斷線或回 `response.failed`，Codex 不送任何通知，一直等工具結果（三個版本用假上游實測）。正常時完成通知通常在呼叫之後 0.2 秒內就到，20 次裡量到一次 1.5 秒（0.170.0，從第一個呼叫起算）。
*  **工具名稱或參數不對時要在原始項目就停**：名稱不存在，或 `arguments` 不是合法的 JSON 時，Codex 不送 `item/tool/call`，會自己補一個錯誤結果、再問一次模型。是合法的 JSON 但不是物件時，它照常送。
*  **一個回應可以有好幾個呼叫**，靠型號清單的 `use_responses_lite: false`。實測要比較三個城市時 10 次都一次回三個；兩個城市時 10 次裡 7 次一次回兩個，3 次模型自己分兩輪（0.170.0 與 0.178.0 合計）。
*  **`experimentalRawEvents` 沒有公開**，不在 `codex app-server generate-json-schema` 的輸出裡，升版可能拿掉。拿掉時還能用，只是一個回應剩一個工具呼叫，`make acceptance` 的三個工具呼叫那一題會失敗。

`turn/completed` 只有 `status` 與 `error`，沒有停止原因的欄位（codex-cli 0.174.0 用 `codex app-server generate-json-schema` 產出的 schema 靜態查核），所以正常結束的 turn 一律回報 `end_turn`（[`protocol.md`](./protocol.md)〈停止原因〉）。Codex 因為安全政策擋下的回答（錯誤資訊是 `cyberPolicy`、`bioPolicy` 這類名稱）是 `failed` 的 turn，照〈失敗怎麼分類〉印錯誤事件，不換成 `content_filtered`。

codex-cli 0.170.0 實測：用量通知在 `turn/completed` 之前送到；失敗時先送 `willRetry` 為 false 的 `error`，再送 `status` 是 `failed` 的 `turn/completed`，兩則的錯誤資訊相同。轉接器處理第一則就結束，不等第二則。

已經印過文字之後才收到 `willRetry` 為 true 的錯誤時，轉接器照樣等 app-server 重試。重試如果從頭重新串流，前面印過的文字收不回來，呼叫端會看到重複的開頭（未驗證，沒有看過串流中途斷線）。

Codex 只送回答文字的片段：`summary` 是 `none`，思考過程不會變成 `item/agentMessage/delta`。一個回答可能有好幾則 agent message（例如先一句開場白再接正文），每則都照上表逐段印出，中間以空行隔開。

### 失敗怎麼分類

看錯誤資訊的名稱與 `httpStatusCode`，不看 `message` 的文字。由上往下，第一個對上的就是答案：

| 錯誤資訊 | 錯誤種類 | 依據 |
|---|---|---|
| `httpStatusCode` 是 401，或名稱是 `unauthorized` | `accessDenied` | 實測：沒登入時是 `{"responseStreamDisconnected": {"httpStatusCode": 401}}`、`willRetry` 為 true，約 1 秒出現 |
| 名稱是 `modelNotFound` | `validation`（型號不能用） | 實測：codex-cli 0.170.0 用 ChatGPT 帳號登入、型號 `gpt-nonexistent-9`，`thread/start` 成功，約 3 秒後送出 |
| 名稱是 `contextWindowExceeded` | `validation`（`Input is too long for requested model.`） | 靜態查核 |
| `httpStatusCode` 是 429，或名稱是 `usageLimitExceeded`、`rateLimitExceeded` | `throttling` | 靜態查核，沒有真的用完過 |
| 其他 | `modelError`：`Codex CLI failed: it reported <名稱>.`，沒有錯誤資訊時寫 `an error` | — |

> **看到 401 要立刻停，即使 `willRetry` 是 true：沒登入時 Codex 不會送 `unauthorized`，而是帶 401 的重試通知，重試約 16 秒才放棄，最後的錯誤資訊是 `httpConnectionFailed`。只認 `unauthorized` 的話，呼叫端要白等 16 秒，最後還被分類成 `modelError`。**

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

// rawResponseItem is in the params of rawResponseItem/completed.
type rawResponseItem struct {
	Item struct {
		Type      string `json:"type"` // function_call, message, ...
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		CallID    string `json:"call_id"`
	} `json:"item"`
}

// rawResponse is the params of rawResponse/completed.
type rawResponse struct {
	Usage *struct {
		InputTokens  int `json:"inputTokens"`
		OutputTokens int `json:"outputTokens"`
	} `json:"usage"`
}

// toolCall is the params of the item/tool/call request.
type toolCall struct {
	CallID    string          `json:"callId"`
	Tool      string          `json:"tool"`
	Arguments json.RawMessage `json:"arguments"`
}

type errorNotification struct {
	WillRetry bool       `json:"willRetry"`
	Error     codexError `json:"error"`
}

type codexError struct {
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
*  **讀什麼**：`mcp_servers` 表底下的名稱。TOML 的寫法很多種（`[mcp_servers.x]`、行內表、點分鍵），用 TOML 函式庫（`github.com/BurntSushi/toml`）解析，不自己比對字串
