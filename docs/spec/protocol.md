# 協定處理

這份負責每個轉接器都一樣的部分：指令與參數、怎麼讀與檢查轉接請求、對話怎麼交給 CLI、型號 ID 怎麼換算、事件怎麼印、錯誤種類怎麼選、子程序的環境變數與工作目錄、怎麼結束，以及 log。

各支 CLI 怎麼啟動、輸出怎麼讀、失敗怎麼分類，分別在 [`claude.md`](./claude.md) 與 [`codex.md`](./codex.md)；建置與發版在 [`release.md`](./release.md)。協定本身由 Floci 定義，以 Floci 文件 [`docs/services/bedrock-runtime.md`](https://github.com/floci-io/floci/blob/main/docs/services/bedrock-runtime.md#cli-backend) 的〈CLI Backend〉為準，這份只寫轉接器這一側怎麼做。InvokeModel 與 InvokeModelWithResponseStream 由 Floci 先轉成 Converse，轉接器收到的 `operation` 一樣只有 `Converse` 與 `ConverseStream`。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| 轉接器 | `adapter` | `agent-cli-adapters` 的一個子指令，負責一支 CLI：`claude`、`codex` |
| CLI 名稱 | `cli_display_name` | 錯誤訊息裡稱呼 CLI 的固定寫法：`Claude Code`、`Codex CLI` |
| 轉接請求 | `adapter_call` | Floci 寫進 stdin 的那一個 JSON 物件，見〈轉接請求的格式〉 |
| Converse body | `converse_body` | 轉接請求的 `request` 欄位，呼叫端送給 Floci 的 Converse 請求本文，原封不動 |
| 事件 | `event` | 轉接器印到 stdout 的一行 JSON，只有一個 key：ConverseStream 的事件名稱，或 `error` |
| 錯誤事件 | `error_event` | key 是 `error` 的那一行，帶錯誤種類與訊息 |
| 停止原因 | `stop_reason` | `messageStop` 的 `stopReason`，模型為什麼停下來，值是 Bedrock Converse 的停止原因，見〈停止原因〉 |
| 錯誤種類 | `error_kind` | `validation`、`accessDenied`、`throttling`、`timeout`、`unavailable`、`modelError`、`internal`，七種，Floci 依它對到 Bedrock 的錯誤 |
| 系統提示 | `system_prompt` | Converse body 的 `system` 組成的文字，交給 CLI 的系統指示 |
| 歷史 | `history` | `messages` 裡最後一則以外的訊息。最後一則是這一輪的輸入 |
| 型號 ID | `model_id` | 轉接請求的 `modelId`，Floci 從呼叫端的 URL 原樣轉來 |
| 設定檔型號 ID | `profile_model_ids` | 轉接請求的 `profileModelIds`：`modelId` 是應用程式推論設定檔 ARN 時，設定檔裡每個型號的型號 ID，照設定檔的順序，可能重複；其他型號 ID 不帶這個欄位 |
| CLI 型號 | `cli_model` | 轉接器換算後交給 CLI 的型號名稱 |
| 呼叫端的工具 | `caller_tools` | Converse body 的 `toolConfig.tools` 裡的 `toolSpec`。由呼叫端執行，轉接器與 CLI 都不執行 |
| 工具歷史 | `tool_history` | `messages` 裡的 `toolUse` 與 `toolResult` 區塊 |
| 執行資料夾 | `run_dir` | 轉接器每次執行自己建的暫存資料夾，CLI 在這裡啟動，結束時刪掉 |
| CLI 程序群組 | `cli_process_group` | 轉接器啟動 CLI 時開的新程序群組，CLI 與它開的子程序都在裡面 |

## 2. 系統行為與約束

### 指令與參數

```text
agent-cli-adapters claude [--model <CLI 型號>] [--model-map <檔案>] [--default-model <CLI 型號>] [--claude-path <路徑>] [--claude-config-dir <資料夾>] [--debug]
agent-cli-adapters codex  [--model <CLI 型號>] [--model-map <檔案>] [--default-model <CLI 型號>] [--codex-path <路徑>] [--codex-home <資料夾>] [--debug]
agent-cli-adapters --version
agent-cli-adapters --help
```

另外有一個不列在 `--help` 的子指令 `mcp-tools <檔案>`，只由 Claude Code 執行（[`claude.md`](./claude.md)〈有工具時怎麼啟動〉）。

| 參數 | 子指令 | 預設 | 作用 |
|---|---|---|---|
| `--model` | 兩個 | 沒有，從型號 ID 換算 | 不管型號 ID 是什麼，一律用這個 CLI 型號 |
| `--model-map` | 兩個 | 沒有 | 型號 ID 對照規則的 JSON 檔，優先於內建的換算，見〈型號 ID 怎麼換算〉 |
| `--default-model` | 兩個 | 沒有，拒絕請求 | 其他規則都對不上時用的 CLI 型號 |
| `--claude-path` | `claude` | 在 `PATH` 找 `claude` | `claude` 執行檔的路徑 |
| `--claude-config-dir` | `claude` | 不設，用 Claude Code 自己的預設 | 設成子程序的 `CLAUDE_CONFIG_DIR` |
| `--codex-path` | `codex` | 在 `PATH` 找 `codex` | `codex` 執行檔的路徑 |
| `--codex-home` | `codex` | `$HOME/.codex` | 設成子程序的 `CODEX_HOME`，也是讀 `config.toml` 的位置 |
| `--debug` | 兩個 | 關 | log 降到 debug，並把 CLI 的 stderr 同時轉到轉接器的 stderr |

Floci 不轉傳額外的環境變數，所以轉接器的設定一律從參數來，寫在 Floci 的 `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS`。Floci 直接執行指令、不經過 shell，所以參數裡的 `~` 不會被展開。

*  **`--model` 由執行轉接器的人決定，不套用型號 ID 的換算規則**：可以是 `sonnet` 這類 CLI 自己的別名。值不能是空字串、不能有空白或控制字元、不能以 `-` 開頭，不符合就是參數錯誤。`--default-model` 與 `--model-map` 檔案裡的每個值套用同一條檢查。
*  **`--model-map` 在啟動時讀**：檔案讀不到、不是字串對字串的 JSON 物件、key 是空字串或只有 `*`、`*` 不在 key 的最後、值不合上一條，都是參數錯誤，訊息是 `--model-map <檔案>: <哪裡不對>`。Floci 每個請求執行一次轉接器，所以改了檔案從下一個請求開始生效。
*  **執行檔路徑可以是相對路徑**：`--claude-path`、`--codex-path` 的相對路徑以轉接器的工作目錄為準，在切到執行資料夾之前換成絕對路徑。
*  **兩個資料夾參數要是絕對路徑**：`--claude-config-dir`、`--codex-home` 給相對路徑或以 `~` 開頭時是參數錯誤。轉接器在執行資料夾啟動 CLI，相對路徑會指到錯的地方。
*  **參數錯誤**：沒有子指令、子指令不認得、參數不認得、缺值或值不合上面的規則時，stdout 印一個 `internal` 錯誤事件，訊息是 `Invalid arguments: <哪裡不對>. Run agent-cli-adapters --help for usage.`；stderr 印用法；結束碼 2。不讀 stdin、不啟動 CLI。
*  **`--version`**：stdout 印一行 `agent-cli-adapters <版本號>`（見 [`release.md`](./release.md)〈版本號從哪來〉），結束碼 0。
*  **`--help`、`-h`**：放在子指令前印整體用法，放在子指令後印那個子指令的參數，都印到 stderr，結束碼 0。

### 一個轉接請求從頭到尾

```mermaid
sequenceDiagram
    participant F as Floci
    participant A as 轉接器
    participant C as CLI
    F->>A: 執行，stdin 寫入轉接請求後關閉
    A->>A: 讀轉接請求、檢查、換算型號 ID、整理對話
    alt 檢查不過
        A-->>F: 錯誤事件，結束碼 1
    else 檢查通過
        A->>C: 在執行資料夾、新的程序群組啟動 CLI
        C-->>A: 逐段輸出
        A-->>F: contentBlockDelta（每段一行）
        C-->>A: 結束與用量
        A-->>F: messageStop、metadata，結束碼 0
    end
```

一個轉接請求只用一支 CLI 程序（Codex 是一支 `codex app-server`）。轉接器結束時 CLI 程序群組一定已經結束，不在背景留下任何程序。

並行由 Floci 管：Floci 的 `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_MAX_CONCURRENCY` 限制同時執行幾支轉接器。每支轉接器是獨立的程序，彼此不協調。

### 轉接請求怎麼讀、怎麼檢查

轉接器讀到 stdin 結束為止，整段解析成一個 JSON 物件，依序檢查，遇到第一個不過的就停。不過時印 `validation` 錯誤事件、結束碼 1，**不得（MUST NOT）** 啟動 CLI：檢查不過還啟動的話，會用掉訂閱額度回答一個註定失敗的請求。

| 順序 | 檢查 | 錯誤訊息 |
|---|---|---|
| 1 | stdin 是一個合法的 JSON 物件 | `The request on standard input is not a JSON object.` |
| 2 | `protocolVersion` 是整數 1（字串 `"1"`、`1.0`、沒有這個欄位都不算） | `Unsupported protocolVersion <原始的 JSON 值，沒有時寫 missing>; this adapter supports 1.` |
| 3 | `operation` 是字串 `Converse` 或 `ConverseStream` | `Unsupported operation <原始的 JSON 值，沒有時寫 missing>; expected Converse or ConverseStream.` |
| 4 | `modelId` 是非空字串，`request` 是 JSON 物件 | `The request is missing modelId or request.` |
| 5 | Converse body 沒有不支援的欄位（見下表）；`system` 是區塊的陣列；每個區塊是物件、`text` 是字串 | `<欄位路徑> is not supported by agent-cli-adapters yet.`；`system is not a list of system blocks.`；`<區塊路徑> is not a valid content block.` |
| 5a | `toolConfig` 合格，見〈呼叫端的工具〉 | 見那一節 |
| 5b | `inferenceConfig` 合格，見〈輸出上限與停止字串〉 `[待實作: 2026-12-23-max-tokens-stop-sequences]` | 見那一節 |
| 6 | `messages` 是非空的陣列 | `The request has no messages.` |
| 7 | 每則訊息是物件、`content` 是陣列，`role` 是 `user` 或 `assistant`，從第一則開始檢查 | `messages[<i>] is not a valid message.`；`messages[<i>].role must be user or assistant.` |
| 8 | 最後一則的 `role` 是 `user` | `The last message must come from the user.` |
| 9 | 最後一則的文字不是空的，也不是只有空白；或至少有一個 `toolResult` | `The last message has no text.` |
| 9a | 工具歷史合格，見〈呼叫端的工具〉 | 見那一節 |
| 10 | 型號 ID 換得到 CLI 型號（〈型號 ID 怎麼換算〉） | 見那一節 |

欄位路徑用 Converse body 裡的 JSON 路徑，陣列索引從 0 開始，例如 `toolConfig`、`messages[1].content[0].image`、`system[0].guardContent`。`<i>` 也從 0 開始。

這一版不支援、遇到就回錯誤的內容：

| 位置 | 不支援的 |
|---|---|
| Converse body 的欄位 | `outputConfig`、`guardrailConfig`、`promptVariables`；`additionalModelRequestFields` 不是 `null` 也不是 `{}` 時；下表以外、不認得的欄位 |
| 訊息的內容區塊 | 區塊裡 `text`、`cachePoint`、`toolUse`、`toolResult` 以外的 key，包括 `image`、`document`、`video`、`reasoningContent`、`guardContent`、`citationsContent` |
| `system` 的區塊 | 區塊裡 `text` 與 `cachePoint` 以外的 key |

照收但不做任何事的欄位：`messages`、`system` 以外，只有 `inferenceConfig`、`requestMetadata`、`performanceConfig`、`serviceTier`、`additionalModelResponseFieldPaths`。區塊裡的 `cachePoint` 也照收（CLI 自己管快取）。`inferenceConfig` 的 `maxTokens`、`stopSequences`、`temperature`、`topP` 都沒有交給 CLI 的地方，回答不會被截斷。

以下為目標行為：`[待實作: 2026-12-23-max-tokens-stop-sequences]`：`inferenceConfig` 的 `maxTokens` 與 `stopSequences` 照〈輸出上限與停止字串〉處理；`temperature`、`topP` 與其他 key 照收不用，兩支 CLI 都沒有交的地方。

`toolConfig`、`toolUse`、`toolResult` 的規則見〈呼叫端的工具〉。

*  **`guardrailConfig` 擋下而不忽略**：忽略的話，呼叫端會以為內容有經過 guardrail 過濾。
*  **不認得的欄位也擋下**：Bedrock 之後新增的欄位可能改變回答的意思，照收不理會讓呼叫端以為它生效了。

### 對話怎麼交給 CLI

`system` 的各個 `text` 區塊用一個空行（`"\n\n"`）接起來，成為系統提示。只有一個區塊時，系統提示就是那個區塊的文字，一字不改。系統提示交給 CLI 的系統指示（各 CLI 交法見 [`claude.md`](./claude.md)、[`codex.md`](./codex.md)）。沒有 `system` 時系統提示是空字串。

歷史用各 CLI 的原生格式重播：呼叫端的一則 user 或 assistant 訊息，送到模型時還是那個角色的訊息，不加任何標記或說明。Claude Code 靠歷史檔（[`claude.md`](./claude.md)〈歷史怎麼交給 Claude Code〉），Codex 靠 `thread/inject_items`（[`codex.md`](./codex.md)〈歷史怎麼交給 Codex〉）。最後一則的文字是這一輪的輸入。只有一則訊息時沒有歷史，輸入就是那則的文字，多個 `text` 區塊用換行（`"\n"`）接起來。

角色的順序不檢查，跟 Bedrock 一樣照收：連續兩則 user、連續兩則 assistant、第一則是 assistant，Converse 配 Claude 與 GPT 型號都回答（2026-11 實測）。最後一則不是 user 時擋下（〈轉接請求怎麼讀、怎麼檢查〉），Bedrock 的 Claude 型號也不收預先寫好開頭的 assistant 訊息。沒有內容的訊息，以及只有空白的 `text` 區塊，不交給 CLI。

> **歷史少了一則時 CLI 不會報錯，模型照樣回答，只是忘了那一輪。** 兩份格式都沒有公開，CLI 升版時靠 `make acceptance` 的 `SendsHistoryAsMessages` 抓，它讀真的 CLI 送出的請求。

對話只從 stdin、執行資料夾裡的檔案（Claude Code）或 JSON-RPC 的參數（Codex）交給 CLI，**不得（MUST NOT）** 放進指令參數：參數用 `ps` 就看得到，太長會超過作業系統的參數長度上限，以 `-` 開頭的文字還會被 CLI 當成旗標。

### 呼叫端的工具

呼叫端在 `toolConfig` 定義工具，模型決定呼叫時，轉接器把呼叫印成工具區塊、以 `stopReason: tool_use` 結束。工具由呼叫端執行，結果放在下一個轉接請求的 `toolResult`。**轉接器與 CLI 都不得（MUST NOT）執行呼叫端的工具**：轉接器跑在使用者自己的電腦上，執行的話等於讓模型直接操作那台電腦。

沒有 `toolConfig` 也沒有工具歷史的請求，交給 CLI 的參數、輸入與印出的事件都跟這一節無關。

#### toolConfig 怎麼檢查

照 `tools` 的順序一個一個工具檢查，每個工具照下表由上往下，遇到第一個不過的就停；`tools` 都過了才看 `toolChoice`。

| 情況 | 訊息 |
|---|---|
| `toolConfig`、`tools` 的項目、`toolSpec`、`inputSchema`、`toolChoice`、`toolChoice.tool` 有不認得的 key，不管還有沒有其他問題 | `<欄位路徑> is not supported by agent-cli-adapters yet.`，例如 `toolConfig.tools[0].systemTool`、`toolConfig.toolChoice.none` |
| `toolConfig` 不是物件、`tools` 不是陣列、`tools` 的項目不是物件或不是剛好一個 key、`toolSpec` 沒有字串的 `name`、`description` 不是字串、`inputSchema.json` 不是物件、`strict` 不是布林、`toolChoice` 不是剛好一個 key 的物件、`toolChoice.tool` 沒有字串的 `name` | `toolConfig is not a valid tool configuration.` |
| `strict` 是 `true` | `toolConfig.tools[<i>].toolSpec.strict is not supported by agent-cli-adapters yet.` |
| `tools` 是空陣列，或只有 `cachePoint` | `The provided request is not valid` |
| `name` 含 `[a-zA-Z0-9_-]` 以外的字元，或是空字串 | `1 validation error detected: Value '<name>' at 'toolConfig.tools.<n>.member.toolSpec.name' failed to satisfy constraint: Member must satisfy regular expression pattern: [a-zA-Z0-9_-]+`，`<n>` 從 1 起算 |
| `name` 超過 64 個字元，而且沒有上一列的問題 | 同上，最後是 `Member must have length less than or equal to 64` |
| 兩個工具同名 | `The tool <name> is already defined at toolConfig.tools.<i>.`，`<i>` 是後面那一個，從 0 起算 |
| `toolChoice.tool.name` 不在 `tools` 裡 | `The tool <name> at toolConfig.toolChoice.name is not defined in tools.` |

`cachePoint` 照收不做任何事，不會出現在交給 CLI 的工具清單裡。`strict: false` 等於沒給。`toolConfig`、`toolChoice`、`description`、`strict` 是 `null` 時當成沒帶。

#### 工具歷史怎麼檢查

| 情況 | 訊息 |
|---|---|
| `toolUse` 不在 assistant 訊息、`toolResult` 不在 user 訊息、缺字串的 `toolUseId` 或 `name`、`input` 不是物件、`content` 不是陣列、`status` 不是 `success` 或 `error`，或一個區塊同時有 `text`、`toolUse`、`toolResult` 裡的兩個以上 | `<區塊路徑> is not a valid content block.` |
| `toolUse`、`toolResult` 有不認得的 key（例如 `type`），或 `toolResult.content` 的區塊不是 `text` 或 `json` | `<欄位路徑> is not supported by agent-cli-adapters yet.`，例如 `messages[2].content[0].toolResult.content[0].image` |
| 有工具歷史，但沒有 `toolConfig` | `The toolConfig field must be defined when using toolUse and toolResult content blocks.` |
| 一則訊息的 `toolResult` 比前一則訊息的 `toolUse` 多（同一個 id 出現兩次算兩個；沒有前一則、或前一則沒有 `toolUse` 時算 0 個） | `The number of toolResult blocks at messages.<i>.content exceeds the number of toolUse blocks of previous turn.` |
| 沒有多，但有 `toolUse` 在下一則訊息裡沒有對應的 `toolResult` | `Expected toolResult blocks at messages.<i>.content for the following Ids: <缺的 id，用逗號加空格隔開>`，有對不上的 `toolResult` 時再接 `, but found: <對不上的 id>`。`<i>` 是下一則的索引，從 0 起算 |

> **少一個 `toolResult`，或 `toolUseId` 對不上時一定要擋：放行的話兩支 CLI 都不報錯。** 實測 Claude Code 2.1.337 會重新呼叫已經呼叫過的工具，codex-cli 0.170.0 的模型會說工具呼叫被中止，呼叫端看不出是請求寫錯。

沒有 `is not supported`、`is not a valid` 字樣的訊息都是 Bedrock 的原文，在真的 Bedrock 上量過（大部分見 floci-io/floci#11251）。例外是空字串的名稱，Bedrock 回哪一句沒有量（未驗證）。

#### 強制用工具

`toolChoice` 沒給或是 `auto` 時，要不要呼叫由模型決定。是 `any` 或 `tool` 時：

*  **在系統提示最後加一段**，跟前面的內容隔一個空行；沒有系統提示時，Claude Code 只有這一段，Codex 接在預設的系統提示後面。`any` 是 `You must respond with a call to one of the provided tools in this turn, and with nothing else.`；`tool` 是 ``You must respond with a call to the tool `<name>` in this turn, and with nothing else.``，`<name>` 用 CLI 裡的名稱。兩支 CLI 都沒有強制呼叫工具的參數。實測三個型號各 15 次，45 次都照做，包括跟工具無關的問題（`gpt-6-sol`、`claude-haiku-5-5`、`claude-sonnet-5-5`，只給一個工具）。
*  **模型寫的文字一律丟掉**，跟 Bedrock 一樣只回工具區塊。各 CLI 的 spec 裡「印成 `contentBlockDelta`」的文字，在這時都不印。
*  **模型沒有照做就是失敗**，不重試：沒有呼叫任何工具，或 `toolChoice.tool` 時有任何一個呼叫是別的工具，都回 `modelError`（〈錯誤種類怎麼選〉）。前面的呼叫已經印出去時，錯誤事件接在後面。

#### 工具的資料怎麼交給 CLI

| 資料 | 交法 |
|---|---|
| 工具清單 | 名稱、描述、`inputSchema.json` 原樣。怎麼交見 [`claude.md`](./claude.md)〈有工具時怎麼啟動〉與 [`codex.md`](./codex.md)〈呼叫端的工具怎麼交給 Codex〉 |
| `toolResult.content` | 一段文字：各個 `text` 原樣、`json` 用原本的 JSON 文字，中間用換行接起來。空陣列是空字串 |
| `toolUse.input` | 原本的 JSON，key 的順序不變 |
| 工具歷史 | 跟文字的歷史一起重播，見〈對話怎麼交給 CLI〉 |

### 輸出上限與停止字串 `[待實作: 2026-12-23-max-tokens-stop-sequences]`

這一節處理 Converse body 的 `inferenceConfig.maxTokens` 與 `inferenceConfig.stopSequences`，行為照 Bedrock 在 Claude Sonnet 5.5 與 Haiku 5.5 上的實測（2026-12-23）。`<n>` 是 `maxTokens`，沒帶或是 `null` 時是 `4096`：Bedrock 沒帶 `maxTokens` 時也在 4096 個輸出 token 停下，回 `max_tokens`。

#### inferenceConfig 怎麼檢查

在〈轉接請求怎麼讀、怎麼檢查〉的第 5b 步，由上往下，遇到第一個不過的就停，印 `validation`，不啟動 CLI：

| 情況 | 訊息 |
|---|---|
| `inferenceConfig` 不是物件；`maxTokens` 不是整數；`stopSequences` 不是字串陣列 | `inferenceConfig is not a valid inference configuration.` |
| `maxTokens` 小於 1 | `1 validation error detected: Value '<maxTokens>' at 'inferenceConfig.maxTokens' failed to satisfy constraint: Member must have value greater than or equal to 1` |
| `stopSequences` 裡有空字串 | `1 validation error detected: Value '[]' at 'inferenceConfig.stopSequences' failed to satisfy constraint: Member must satisfy constraint: [Member must have length greater than or equal to 1]` |
| `stopSequences` 裡有只含空白的字串 | `The stop sequence value at inferenceConfig.stopSequences.<i> is blank. Try again with a non blank stop sequence.`，`<i>` 從 0 起算 |

*  `inferenceConfig`、`maxTokens`、`stopSequences` 是 `null` 時當成沒帶。`stopSequences` 是空陣列時沒有停止字串。`temperature`、`topP` 與不認得的 key 照收不用。
*  空字串與空白的字串都有時，回排在前面的那個。後三列是 Bedrock 的原文，只量過 `maxTokens` 是 0、清單只有一個 `""` 或一個 `" "` 的情況；負數與清單裡還有其他字串時的寫法照同一句（未驗證）。
*  `maxTokens` 超過型號的上限、停止字串的個數，這一版不檢查（Bedrock 對前者回 `The maximum tokens you requested exceeds the model limit of 128000. ...`）。

#### 輸出上限

`<n>` 只算呼叫端收到的東西：文字與工具參數，跟 Bedrock 沒帶 `thinking` 時一樣。兩支 CLI 都由轉接器用〈token 估計〉數已印出的文字與工具參數，到 `<n>` 就截斷：這一段文字只印到預算為止；印 `messageStop`（`max_tokens`）與 `metadata`；結束 CLI 程序群組，結束碼 0。工具參數會超過預算時不印那一段，回 `modelError`：`<CLI 名稱> failed: it reached maxTokens in the middle of a tool call.`。呼叫端這時會先看到一個已經開始的工具區塊（`contentBlockStart`，可能還有幾段參數），接著是錯誤：這是刻意跟 Bedrock 不同的地方。Bedrock 推測是回 `max_tokens` 與一段不完整的工具參數（未驗證），但 Floci 的 Converse 要求工具參數接起來是一個 JSON 物件，不完整的參數會讓整個回應變成協定錯誤。

| CLI | 交給 CLI 的上限 |
|---|---|
| Claude Code | 子程序的 `CLAUDE_CODE_MAX_OUTPUT_TOKENS` 是 `<n>` 加 32000，最多 128000。多的部分留給思考，這兩個數字怎麼來的見 [`claude.md`](./claude.md)〈停止原因怎麼換算〉；Claude Code 還是先到這個上限時，照那裡回 `max_tokens` |
| Codex | 沒有。Codex 沒有輸出上限的設定（codex-cli 0.173.0 的 `--help`、設定鍵名與 app-server 的 JSON schema 都沒有，靜態查核） |

> **Claude Code 的思考關不掉，而且算在它自己的上限裡：只把 `<n>` 交給 Claude Code 的話，長的回答會在思考時就用完上限，回 `max_tokens` 與空的文字，沒有任何錯誤。** 2.1.329 實測，上限 4096 時思考用掉 4095 個 token；`MAX_THINKING_TOKENS=0`、`CLAUDE_CODE_DISABLE_THINKING=1` 都關不掉。所以 32000 留給思考，理由與限制見 [`claude.md`](./claude.md)〈停止原因怎麼換算〉。

#### 停止字串

有 `stopSequences` 時，轉接器在印出文字之前比對，兩支 CLI 都一樣，因為兩支都沒有交停止字串的地方：

1. CLI 給出的每一段文字接在保留的文字後面，從頭找每個停止字串第一次出現的位置。
2. 沒有匹配：印出除了最後 `L-1` 個字元以外的部分，`L` 是最長的停止字串的字元數（Unicode code point）。留下的字元等下一段，因為一個停止字串可能被切在兩段之間。
3. 有匹配：用開始位置最前面的那個；同一個位置開始的有好幾個時用最長的，跟清單順序無關。還有一個會贏的停止字串只收到開頭時（文字的結尾，從匹配的位置或更前面算起，是某個停止字串的開頭，而且它開始得更早，或一樣早但更長），先不切，照第 2 步保留，等下一段再比。例如清單是 `["xyz", "y"]`、先收到 `xy` 時還不能切在 `y`，下一段是 `z` 就切在 `xyz`、什麼都不印。文字結束（工具區塊開始、CLI 正常結束、Claude Code 到了自己的上限）時不再等，用已經完整的那個匹配。匹配之前的文字（不是空字串時）印成 `contentBlockDelta`，接著印 `messageStop`，`stopReason` 是 `stop_sequence`、`additionalModelResponseFields.stop_sequence` 是匹配到的停止字串，再印 `metadata`，最後結束 CLI 程序群組，結束碼 0。停止字串與它後面的文字都不印。

| 情況 | 轉接器的動作 |
|---|---|
| CLI 正常結束 | 保留的文字裡有還在等的匹配時照第 3 步切；沒有就印出保留的文字，再照原本的方式印 `messageStop` 與 `metadata`，不帶 `additionalModelResponseFields` |
| 先到了輸出上限 | 保留的文字照上限印出，`max_tokens`。只比對預算以內的文字 |
| 工具區塊開始 | 保留的文字裡有還在等的匹配時照第 3 步切，不印工具區塊；沒有就先印出保留的文字，再印工具區塊。工具參數不比對 |
| CLI 回報失敗 | 保留的文字不印，照〈錯誤種類怎麼選〉印錯誤事件 |
| `toolChoice` 是 `any` 或 `tool` | 文字本來就不印（〈強制用工具〉），也不比對 |

Bedrock 實測：清單是 `["a ###", "###"]`、文字是 `alpha ### beta` 時，回答是 `alph`、回報 `a ###`；清單是 `["##", "###"]`、`["###", "##"]` 或 `["#", "###"]` 時，回答都是 `alpha `、回報 `###`。Converse 與 InvokeModel 一致。

> **`additionalModelResponseFields.stop_sequence` 只有轉接器知道：Floci 從截斷後的文字推不出是哪一個匹配，少了它，InvokeModel 的 `stop_sequence` 會是 `null`，而且不會有任何錯誤。** Floci 把這個欄位填進 InvokeModel 的 `stop_sequence`；AWS 的 Converse 不回這個欄位，Floci 那邊另有變更把它從 Converse 與 ConverseStream 的回應拿掉，那個變更上線前，Converse 的呼叫端會在回應裡看到它。

#### 截斷時的用量

轉接器自己截斷時先印事件，再結束 CLI 程序群組。Floci 在 `metadata` 之後等指令 2 秒，結束程序群組最多 1.5 秒（〈收到 SIGTERM 或 stdout 寫不出去時〉）。這時 CLI 還沒回報這一輪的總用量，`metadata` 照下表填：

| 情況 | `inputTokens` | `outputTokens` |
|---|---|---|
| Claude Code 到了自己的上限 | 那則 `message_delta` 的 `usage`，加總方式同 result 行 | 同左的 `output_tokens`，含思考 |
| Claude Code，轉接器的預算或停止字串截斷 | 最後一則 `message_start` 或 `message_delta` 的 `usage`，加總方式同 result 行；都沒有時是 0 | 印出的文字與工具參數照〈token 估計〉換算；到了預算時就是 `<n>` |
| Codex，轉接器的預算或停止字串截斷 | 這一輪之前收過的 `thread/tokenUsage/updated` 的 `inputTokens`；Codex 通常在 turn 結束時才送，所以實際上多半是 0 | 同上一列 |

**這些數字不是 CLI 實際用掉的量：模型在切點之後已經產生的 token、兩支 CLI 的思考 token 都算進訂閱用量，但不在 `metadata` 裡。** Claude Code 回答前可能先思考數千個 token（上面的實測是 4129）。 CLI 正常結束時照原本的方式用 CLI 回報的用量。

#### token 估計

字元數（Unicode code point）除以 4，無條件進位。4 是 OpenAI 對英文文字的經驗值；中文、日文的一個字通常不只 0.25 個 token，所以這類文字會被低估，轉接器會比 `<n>` 多印一些才截斷。不用 tokenizer：Claude 的 tokenizer 沒有公開，Codex 的型號在 Bedrock 上沒有對應，算得再準也對不上 Bedrock 的數字。

### 型號 ID 怎麼換算

轉接請求帶非空的 `profileModelIds` 時，換算的型號 ID 是它的第一個，不是 `modelId` 的設定檔 ARN，而且第 1 步之後先比對設定檔 ARN（〈應用程式推論設定檔〉）。沒帶、是 `null` 或空陣列時，照 `modelId` 換算。照下面的順序找，用第一個對上的：

| 順序 | 來源 | 對上的條件 |
|---|---|---|
| 1 | `--model` | 有給就用，不看型號 ID |
| 2 | `--model-map` 的規則 | 見〈對照規則怎麼比對〉 |
| 3 | 內建的換算 | 型號 ID 換算得出這個轉接器家族的名稱，而且這個名稱不在退役清單裡，見〈內建的換算〉 |
| 4 | `--default-model` | 有給就用 |

四個都對不上時印 `validation` 錯誤，**不得（MUST NOT）** 啟動 CLI，也**不得（MUST NOT）** 自己挑一個相近的型號回答：呼叫端指定了型號，換成另一個型號回答而不說，呼叫端無從得知答案出自哪個型號。要換的人自己加 `--model-map` 規則或 `--default-model`。錯誤訊息：

| 情況 | 訊息 |
|---|---|
| 型號 ID 換算得出 Claude 的名稱，但在退役清單裡（只有 `claude`） | `Model ID <型號 ID> does not name a current Claude model. Map it with --model-map, or start the adapter with --default-model or --model.` |
| 型號 ID 不是這個家族的寫法 | `Model ID <型號 ID> is not a <Claude\|Codex> model. Use a <Claude\|Codex> model ID, map it with --model-map, or start the adapter with --default-model or --model.` |

換算的是 `profileModelIds` 的第一個時，上表的 `<型號 ID>` 寫成 `<第一個型號 ID>, the first model of application inference profile <設定檔 ARN>,`，例如 `Model ID us.anthropic.claude-sonnet-4-5-20250929-v1:0, the first model of application inference profile arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE, does not name a current Claude model. ...`。

*  **換成別的型號都記 log**：用的 CLI 型號跟型號 ID 換算出來的名稱不同時（第 2、4 步，或型號 ID 根本換算不出名稱），記一筆 warn 的 `model_substituted`（〈log 寫什麼〉）。內建換算出來的名稱就是型號 ID 指的型號，不記。`--model`（第 1 步）是操作者明確指定每個請求都用的型號，也不記：每個請求記一筆只是雜訊，而 Floci 只保留 stderr 最後 8 KiB。

#### 對照規則怎麼比對

`--model-map` 的檔案是一個 JSON 物件，key 是型號 ID，值是 CLI 型號：

```json
{
  "anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5",
  "anthropic.claude-3*": "haiku",
  "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE": "opus"
}
```

*  key 以 `*` 結尾時是前綴規則，其他是完全相同才算的規則。`*` 只能出現在最後；只有 `*` 的 key 等於對所有型號 ID 生效，用 `--default-model` 或 `--model`，不收。
*  每條 key 跟三種寫法的型號 ID 比：收到的原文、只去掉 ARN 前綴（只取最後一個 `/` 之後）的寫法，以及再去掉跨區前綴之後的寫法。跨區前綴只認 Bedrock 跨區推論設定檔用的 `us.`、`us-gov.`、`eu.`、`apac.`、`jp.`、`au.`、`ca.`、`global.`：清單是封閉的，不然 `openai.` 這類廠商前綴會被當成跨區前綴去掉。所以 `anthropic.claude-sonnet-4-5-20250929-v1:0` 這條規則也對得上 `us.anthropic.claude-sonnet-4-5-20250929-v1:0` 與它的推論設定檔 ARN，`us.anthropic.claude-*` 這條規則也對得上 `us.` 推論設定檔的 ARN。
*  **完全相同的規則優先於任何前綴規則；前綴規則之間取最長的，一樣長時取字母順序在前的**。所以一條寬的前綴規則可以兜底，個別的型號 ID 再用完全相同的規則改寫。JSON 物件的 key 沒有順序，一樣長的兩條前綴都對得上時（例如 `us.anthropic.claude-*` 對上跨區寫法、`anthropic.claude-3-h*` 對上去掉跨區前綴的寫法），用字母順序決定，同一個型號 ID 每次都對到同一條。
*  比對分大小寫。
*  應用程式推論設定檔的 ARN（`application-inference-profile/<亂數 ID>`）裡沒有型號名稱，可以用整個 ARN 或 `<亂數 ID>` 寫一條規則，見下一節。

#### 應用程式推論設定檔

Floci 在 `modelId` 是應用程式推論設定檔 ARN 時，另外送 `profileModelIds`。設定檔可以存好幾個型號（從跨區推論設定檔複製的，一個 Region 一個，同一個 ID 可能重複），轉接器只取第一個，照這個順序找：

| 順序 | 來源 | 比對的型號 ID |
|---|---|---|
| 1 | `--model` | 不看 |
| 2 | `--model-map` 的規則 | 設定檔 ARN，比法同〈對照規則怎麼比對〉：整個 ARN、`<亂數 ID>`、或兩者的前綴規則 |
| 3 | `--model-map` 的規則 | `profileModelIds` 的第一個 |
| 4 | 內建的換算 | `profileModelIds` 的第一個 |
| 5 | `--default-model` | 不看 |

*  **對得上設定檔 ARN 的規則優先於第一個型號的規則**：操作者為某個設定檔寫規則，是要指定這個設定檔用哪個型號，不管設定檔裡存的是什麼。用 `--model-map` 原有的比對方式，所以在 `profileModelIds` 出現之前寫好的 ARN 規則照舊生效。代價是一條寬到對得上設定檔 ARN 的前綴規則（例如 `arn:*`）會蓋過第一個型號的完全相同規則。
*  **只取第一個**：一個請求只由一支 CLI 的一個型號回答，不輪流也不挑。從跨區推論設定檔複製的設定檔，每個型號都是同一個型號在不同 Region 的副本，取哪一個都一樣。
*  **log**：`model_substituted` 的 `model_id` 仍是設定檔 ARN（呼叫端送的），另加 `profile_model_id` 記第一個型號 ID。是否記 log 照〈型號 ID 怎麼換算〉，用第一個型號 ID 換算出的名稱比。
*  **欄位格式不對時當成沒帶**：`profileModelIds` 不是字串陣列時不回錯誤，照 `modelId` 換算，跟其他不認得的欄位一樣照收。Floci 對其他型號 ID 不送這個欄位。

#### 內建的換算

1. 型號 ID 是 ARN（以 `arn:` 開頭）時，只取最後一個 `/` 之後的部分。例如 `arn:aws:bedrock:us-east-1:123456789012:inference-profile/us.anthropic.claude-sonnet-5-5` 取成 `us.anthropic.claude-sonnet-5-5`。
2. 去掉接在廠商前綴前面的跨區前綴：一段小寫英數字與 `-`，以 `.` 結尾，而且後面緊接著廠商前綴，例如 `us.`、`eu.`、`apac.`、`global.`。
3. 照下表換算出名稱。
4. `claude` 子指令再查退役清單，名稱在清單裡就算沒對上。`codex` 沒有清單，換算得出名稱就算對上。

| 子指令 | 型號 ID 的寫法 | 名稱 | 例子 |
|---|---|---|---|
| `claude` | `anthropic.claude-` 開頭，可帶結尾的版本後綴 | 去掉 `anthropic.` 與符合 `-v\d+(:\d+)*$` 的後綴 | `us.anthropic.claude-sonnet-5-5-v1:0` → `claude-sonnet-5-5` |
| `claude` | `claude-` 開頭 | 原樣 | `claude-opus-5-5` → `claude-opus-5-5` |
| `codex` | `openai.` 開頭 | 去掉 `openai.` | `openai.gpt-6-sol` → `gpt-6-sol` |

換算出的名稱要符合 `^[a-z0-9][a-z0-9.-]*$`，而且對 `claude` 子指令要以 `claude-` 開頭，不然就是「不是這個家族的寫法」。

`claude` 的退役清單是 Anthropic 已退役的型號（[Model deprecations](https://platform.claude.com/docs/en/about-claude/model-deprecations)），其他名稱照原樣交給 Claude Code：

| 系列 | 名稱 |
|---|---|
| Sonnet | `claude-sonnet-4-5-20250929`、`claude-sonnet-4-5`、`claude-sonnet-4-20250514`、`claude-sonnet-4-0`、`claude-3-7-sonnet-20250219`、`claude-3-5-sonnet-20241022`、`claude-3-5-sonnet-20240620`、`claude-3-sonnet-20240229` |
| Opus | `claude-opus-4-1-20250805`、`claude-opus-4-1`、`claude-opus-4-20250514`、`claude-opus-4-0`、`claude-3-opus-20240229` |
| Haiku | `claude-3-5-haiku-20241022`、`claude-3-haiku-20240307` |
| Claude 2 與更早 | `claude-2.1`、`claude-2.0`、`claude-1.3`、`claude-1.2`、`claude-1.1`、`claude-1.0`、`claude-instant-1.2`、`claude-instant-1.1`、`claude-instant-1.0`、`claude-instant`（`anthropic.claude-instant-v1` 換算出的名稱） |

*  **新型號不用等轉接器發版**：Anthropic 大約每個月發布新型號，清單只列退役的，所以新型號的 ID 直接交給 Claude Code。
*  **型號退役之後才加進清單**：只是公告要退役、還在服務的型號（例如 2027-01-22 退役的 Opus 4.5）不加。退役時改 `internal/adapter/claude/models.go`。不帶日期的名稱也要加。漏加的退役型號會交給 Claude Code，多半回報型號不能用，但不一定：Claude Code 2.1.337 實測，`claude-opus-4-1` 與 `claude-opus-4-0` 由 `claude-opus-5-5` 回答，而且不報錯，呼叫端不會知道換了型號。
*  **Claude Code 回報型號不能用時**：例如不認得的名稱，或只開放給驗證過的組織的 Mythos，照〈錯誤種類怎麼選〉回 `validation`。
*  **Codex 的型號沒有清單**：Bedrock 上沒有 Codex 型號的 ID，`openai.` 是這個 repo 的約定，Codex 型號的名稱空間跟 Bedrock 的 Claude 型號 ID 分開。呼叫端送 Claude 的型號 ID 給 `codex` 時，要用 `--model-map` 或 `--default-model` 對到一個 Codex 型號。
*  **字元限制不能放寬**：CLI 型號會成為 CLI 的參數或 JSON-RPC 的參數，允許空白或換行的話，一個轉接請求就能改變 CLI 的參數。
*  **`openai.` 是這個 repo 的約定**：Bedrock 上真的有的 `openai.gpt-oss-120b-1:0` 這類 ID 因為含 `:`，換算後不符合字元限制，不算 Codex 的寫法。

### 事件怎麼印

stdout 只印事件，一行一個 JSON 物件，**每印一行就整行寫出、不經過緩衝**：有緩衝的話，ConverseStream 的呼叫端要等到緩衝區滿或程序結束才收到文字，看起來跟沒有串流一樣，而且不會有任何錯誤。

| 時機 | 印的事件 |
|---|---|
| CLI 給出一段回答文字 | `{"contentBlockDelta": {"contentBlockIndex": <n>, "delta": {"text": "<這一段>"}}}` |
| 模型呼叫一個呼叫端的工具 | `{"contentBlockStart": {"contentBlockIndex": <n>, "start": {"toolUse": {"toolUseId": "<id>", "name": "<name>"}}}}`；參數一段或好幾段的 `{"contentBlockDelta": {"contentBlockIndex": <n>, "delta": {"toolUse": {"input": "<JSON 的片段>"}}}}`；`{"contentBlockStop": {"contentBlockIndex": <n>}}` |
| CLI 正常結束 | `{"messageStop": {"stopReason": "<停止原因>"}}`，見〈停止原因〉 |
| 碰到停止字串 `[待實作: 2026-12-23-max-tokens-stop-sequences]` | `{"messageStop": {"stopReason": "stop_sequence", "additionalModelResponseFields": {"stop_sequence": "<匹配到的停止字串>"}}}`，見〈輸出上限與停止字串〉 |
| CLI 回報了用量，在 `messageStop` 之後 | `{"metadata": {"usage": {"inputTokens": <n>, "outputTokens": <n>, "totalTokens": <n>}}}` |
| 失敗 | `{"error": {"kind": "<錯誤種類>", "message": "<訊息>"}}`，見〈錯誤種類怎麼選〉 |

兩種 operation 印一樣的事件，`Converse` 由 Floci 組成完整回應。純文字的區塊不印 `contentBlockStart`，`messageStart` 與 `contentBlockStop` 由 Floci 補上。CLI 沒有回報用量時不印 `metadata`，Floci 會補 0。`totalTokens` 一律是 `inputTokens` 加 `outputTokens`。

區塊依印出的順序從 0 編號，不印的區塊（例如 Claude Code 的思考）不佔編號。文字後面接著工具區塊時，先印文字區塊的 `contentBlockStop`，其他時候文字區塊照舊不印。一個工具區塊的參數片段接起來一定是一個 JSON 物件，沒有參數時是 `{}`。

stdout 除了事件**不得（MUST NOT）** 有任何其他內容，包括 log 與除錯訊息：Floci 讀到不認得的一行會讓整個轉接請求失敗。

### 停止原因

`messageStop` 的 `stopReason` 照 CLI 回報的結束狀態換算成 Bedrock Converse 的值，讓呼叫端分得出回答是自己講完、被長度截斷，還是被拒絕。

| `stopReason` | 意思 | 從哪裡來 |
|---|---|---|
| `end_turn` | 回答講完了 | Claude Code 的 `end_turn`；Codex 正常結束的 turn；CLI 沒給停止原因時 |
| `max_tokens` | 到了輸出長度上限，回答被截斷 | Claude Code 的 `max_tokens`；轉接器估計的預算用完（兩支 CLI） `[待實作: 2026-12-23-max-tokens-stop-sequences]` |
| `stop_sequence` | 碰到停止字串 | Claude Code 的 `stop_sequence`；轉接器在文字裡找到停止字串 `[待實作: 2026-12-23-max-tokens-stop-sequences]` |
| `tool_use` | 模型要呼叫工具 | Claude Code 的 `tool_use`；Codex 這一輪有工具呼叫時 |
| `content_filtered` | 模型拒絕回答 | Claude Code 的 `refusal` |
| `model_context_window_exceeded` | 輸入加輸出超過型號的 context window | Claude Code 的 `model_context_window_exceeded` |
| `guardrail_intervened` | guardrail 擋下 | 不會出現：Converse body 帶 `guardrailConfig` 時轉接器直接回錯誤 |

各 CLI 怎麼換算見 [`claude.md`](./claude.md)〈停止原因怎麼換算〉與 [`codex.md`](./codex.md)〈通知怎麼轉成事件〉。

*  **CLI 沒給停止原因就是 `end_turn`**：Floci 替沒有印 `messageStop` 的指令補上時也用這個值（回答裡沒有工具呼叫時），兩邊一致。
*  **認不得的值也印 `end_turn`，並記一筆 `cli_stop_reason_unmapped`**：Floci 只收上表與 `malformed_model_output`、`malformed_tool_use` 這幾個值，原樣轉出 CLI 的新值會讓整個轉接請求失敗。log 讓 CLI 升版後多出來的值看得到。
*  **只有正常結束才有停止原因**：CLI 回報失敗時照〈錯誤種類怎麼選〉印錯誤事件，不印 `messageStop`。

### 錯誤種類怎麼選

失敗時印一行錯誤事件，然後結束 CLI 程序群組、以結束碼 1 退出。Floci 一讀到錯誤事件就依種類回錯誤，之後的結束碼不影響結果；結束碼非 0 是給不經過 Floci、直接執行轉接器的人看的。

訊息裡的 `<CLI 名稱>` 是 `Claude Code` 或 `Codex CLI`，`<指令>` 是 `claude` 或 `codex`。

| 情況 | 錯誤種類 | 訊息 |
|---|---|---|
| 轉接請求檢查不過、型號 ID 換不到 CLI 型號 | `validation` | 見〈轉接請求怎麼讀、怎麼檢查〉〈型號 ID 怎麼換算〉 |
| CLI 回報型號不存在或沒有權限用 | `validation` | `<CLI 名稱> cannot use model <CLI 型號> (from model ID <型號 ID>).`；用 `--model` 時括號裡寫 `(set with --model)` |
| CLI 回報輸入太長 | `validation` | `Input is too long for requested model.`（Strands 這類 SDK 靠這句判斷要不要縮短歷史） |
| CLI 沒有登入或登入失效 | `accessDenied` | `<CLI 名稱> is not signed in on this machine. Run "<登入指令>" and try again.` |
| CLI 回報額度用完 | `throttling` | `The <CLI 名稱> usage limit is reached.`，CLI 有給重置時間就接 ` It resets at <RFC 3339 UTC>.` |
| 在 `PATH` 找不到 CLI | `unavailable` | `<指令> was not found on PATH. Install <CLI 名稱> or pass --<指令>-path.` |
| 用參數指定的 CLI 路徑不存在或不能執行 | `unavailable` | `<路徑> cannot be run. Check --<指令>-path.` |
| 參數錯誤 | `internal` | 見〈指令與參數〉 |
| Codex 的 `config.toml` 讀不到、解析失敗或有不支援的名稱 | `internal` | 見 [`codex.md`](./codex.md)〈關掉使用者的 MCP 伺服器〉 |
| 轉接器自己出錯（建不了執行資料夾、寫不了系統提示檔） | `internal` | `agent-cli-adapters could not <做什麼>: <作業系統的錯誤>.` |
| 其他失敗 | `modelError` | 見下表 |

登入指令：`claude auth login`、`codex login`。有給 `--claude-config-dir` 或 `--codex-home` 時，前面加上那個環境變數，例如 `CODEX_HOME=<資料夾> codex login`。

`modelError` 的訊息只寫 CLI 名稱、失敗分類與結束碼：

| 失敗分類 | 訊息 |
|---|---|
| CLI 回報了錯誤，但不在上面任何一類 | `<CLI 名稱> failed: it reported <錯誤代碼>.`，錯誤代碼見各 CLI 的 spec，沒有代碼時寫 `an error` |
| CLI 沒給最後結果就結束 | `<CLI 名稱> failed: it ended without a final result (exit code <n>).` |
| 強制用工具，但模型沒有呼叫任何工具 | `<CLI 名稱> failed: it did not call a tool, although toolChoice requires one.` |
| `toolChoice.tool` 指定了工具，但模型呼叫別的 | `<CLI 名稱> failed: it called a tool other than the one toolChoice requires.` |
| 模型呼叫的工具不在 `toolConfig` 裡 | `<CLI 名稱> failed: it called a tool it was not given.` |
| CLI 拒絕了轉接器送的 JSON-RPC 請求（只有 Codex） | `<CLI 名稱> failed: it rejected the <方法名稱> request.` |

已經印過 `contentBlockDelta` 之後才失敗，照樣印錯誤事件，Floci 會把它轉成串流例外。這一版不用 `timeout`：逾時由 Floci 判斷，轉接器只會收到 SIGTERM。

*  **不放 CLI 的原始輸出**：錯誤訊息只用上面的固定句子，**不得（MUST NOT）** 夾帶 CLI 的 stderr 或錯誤原文。Floci 會把錯誤訊息回給呼叫端，原文裡有 request id、內部網址，甚至對話的片段。
*  **只比對失敗的輸出**：分類只看 CLI 回報失敗時的訊息與代碼，不看成功的回答。回答裡出現「429」「usage limit」不代表額度用完。

### 子程序的環境變數

CLI 的環境變數從空的開始組，只放下表的變數，不從轉接器自己的環境整份複製。

| 變數 | 來源 |
|---|---|
| `PATH`、`HOME`、`USER`、`LOGNAME`、`LANG`、`TMPDIR`、`TZ`，以及 `LC_` 開頭的 | 轉接器自己的環境，有才放 |
| `CLAUDE_CONFIG_DIR` | `--claude-config-dir`，只給 `claude` |
| `DISABLE_AUTO_COMPACT` | 固定是 `1`，只給 `claude`，而且只在有歷史時，見 [`claude.md`](./claude.md)〈歷史怎麼交給 Claude Code〉 |
| `CLAUDE_CODE_MAX_OUTPUT_TOKENS` | `inferenceConfig.maxTokens`（沒帶時 `4096`）加 32000，最多 128000，只給 `claude`，見〈輸出上限與停止字串〉 `[待實作: 2026-12-23-max-tokens-stop-sequences]` |
| `CODEX_HOME` | `--codex-home` 或預設的 `$HOME/.codex`，只給 `codex` |

> **`ANTHROPIC_API_KEY`、`OPENAI_API_KEY` 這類變數不能傳給 CLI：環境裡有它們時，CLI 會改用 API key 照用量計費，而不是用訂閱，而且回答照常成功，不會有任何提示。** 從 Floci 執行時這些變數本來就不在（Floci 也用放行清單），但直接執行轉接器時可能在。

### 執行資料夾

轉接器每次執行在 `TMPDIR`（沒有就用系統預設的暫存位置）底下建一個自己的資料夾，名稱以 `agent-cli-adapters-` 開頭，權限只有自己能讀寫。CLI 在這裡啟動，轉接器要寫的檔（例如 Claude Code 的系統提示檔）只寫在這裡。轉接器結束時刪掉它，失敗與收到 SIGTERM 時也一樣。

不用轉接器自己的工作目錄：從 Floci 執行時那是 Floci 為這個轉接請求開的空資料夾，但直接執行時是使用者所在的資料夾，寫進去會蓋掉使用者的檔案，兩支同時執行的轉接器也會互相覆蓋。

轉接器被 SIGKILL 時來不及刪，資料夾會留在暫存位置，由作業系統的暫存清理處理。

### 收到 SIGTERM 或 stdout 寫不出去時

CLI 一律在新的程序群組啟動。轉接器要結束 CLI 時，對整個程序群組送 SIGTERM，1.5 秒內沒有全部結束就送 SIGKILL。

| 情況 | 轉接器的動作 | 結束碼 |
|---|---|---|
| 收到 SIGTERM（Floci 逾時或呼叫端斷線） | 結束 CLI 程序群組，不再印任何事件 | 143 |
| 收到 SIGINT（直接執行時按 Ctrl-C） | 同上 | 130 |
| 寫 stdout 失敗（Floci 已經關掉讀取端） | 結束 CLI 程序群組，刪掉執行資料夾 | 1 |
| CLI 正常結束、印完事件 | 確認 CLI 程序群組已經結束（Codex 要自己結束 `codex app-server`） | 0 |
| CLI 自己結束了，但程序群組裡還有它開的子程序 | 對剩下的程序群組做同樣的 SIGTERM、SIGKILL | 不變 |

轉接器忽略 SIGPIPE：沒忽略的話，Floci 關掉讀取端之後的第一次寫入就會讓轉接器被 SIGPIPE 直接結束（結束碼 141），來不及結束 CLI 程序群組，也不會刪執行資料夾。

Floci 送 SIGTERM 之後 2 秒會送 SIGKILL 給轉接器與它看過的子孫程序，1.5 秒留了餘裕。只結束 CLI 本身、不結束程序群組的話，CLI 開的子程序（例如 Node 的工作程序）會留在背景繼續用掉額度。轉接器自己被 SIGKILL 時，CLI 雖然在另一個程序群組，仍是轉接器的子孫程序，由 Floci 結束。

### log 寫什麼

log 用 `log/slog` 的 JSON 格式，只寫 stderr，預設只記 warn 以上，`--debug` 時記 debug。

Floci 在轉接器沒有印錯誤事件就失敗時（非 0 結束、輸出不合協定、stdout 提早關閉），把 stderr 的最後 8 KiB 放進錯誤回應的 `stderr` 欄位；印了錯誤事件時只用事件的訊息。所以 log 量要少，不能把真正的錯誤擠出那 8 KiB。

| event | level | 欄位 |
|---|---|---|
| `cli_failed` | warn | `cli`、`error_kind`、`exit_code`（CLI 已經結束時才有） |
| `model_substituted` | warn | `cli`、`model_id`、`profile_model_id`（換算的是 `profileModelIds` 的第一個時才有）、`cli_model`，見〈型號 ID 怎麼換算〉 |
| `cli_output_unparsable` | warn | `cli`、`line_number` |
| `cli_stop_reason_unmapped` | warn | `cli`、`stop_reason`（CLI 回報的原始值） |
| `codex_raw_events_missing` | warn | `cli`，見 [`codex.md`](./codex.md)〈通知怎麼轉成事件〉 |
| `cli_started` | debug | `cli`、`cli_model`、`operation`、`request_id` |
| `cli_finished` | debug | `cli`、`duration_ms`、`input_tokens`、`output_tokens` |
| `run_dir_remove_failed` | warn | `error` |

log **不得（MUST NOT）** 記系統提示、訊息內容與憑證：Floci 會把 stderr 的尾端原樣回給呼叫端。

CLI 的 stderr 一律收進記憶體（只留最後 64 KiB），只拿來分類失敗（[`claude.md`](./claude.md)〈失敗怎麼分類〉），不寫進轉接器的 stderr。`--debug` 時另外原樣轉到轉接器的 stderr，這是使用者自己開的除錯模式，不受上一條限制。

## 3. 相依與資料合約

### 轉接請求的格式

*  **傳輸方式**：stdin，一個 JSON 物件，Floci 寫完就關閉
*  **資料結構**：

```go
type rawCall struct {
	ProtocolVersion json.RawMessage `json:"protocolVersion"` // must be the integer 1
	Operation       json.RawMessage `json:"operation"`       // "Converse" or "ConverseStream"
	RequestID       json.RawMessage `json:"requestId"`
	ModelID         json.RawMessage `json:"modelId"`
	ProfileModelIDs json.RawMessage `json:"profileModelIds"` // only for an application inference profile ARN
	Request         json.RawMessage `json:"request"` // the Converse body, unchanged
}
```

每個欄位先保留原始的 JSON，依〈轉接請求怎麼讀、怎麼檢查〉的順序逐一檢查型別；錯誤訊息才能照原樣寫出收到的值。`requestId` 不是字串時當成空的，只用在 log。`profileModelIds` 不是字串陣列、是 `null` 或空陣列時當成沒帶。其他不認得的欄位照收不理。

### 事件的格式

*  **傳輸方式**：stdout，JSON Lines，一行一個物件，唯一的 key 是事件名稱或 `error`
*  **資料結構**（key 底下的值）：

```go
type ContentBlockDelta struct {
	ContentBlockIndex int       `json:"contentBlockIndex"`
	Delta             TextDelta `json:"delta"`
}

type TextDelta struct {
	Text string `json:"text"`
}

// ContentBlockStart opens a block for a tool call. The block's deltas are
// ToolUseDelta, and ContentBlockStop ends it.
type ContentBlockStart struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
	Start             struct {
		ToolUse struct {
			ToolUseID string `json:"toolUseId"`
			Name      string `json:"name"`
		} `json:"toolUse"`
	} `json:"start"`
}

type ToolUseDelta struct {
	ToolUse struct {
		Input string `json:"input"` // a piece of the JSON text
	} `json:"toolUse"`
}

type ContentBlockStop struct {
	ContentBlockIndex int `json:"contentBlockIndex"`
}

type MessageStop struct {
	StopReason string `json:"stopReason"` // a Converse stop reason; end_turn when the CLI gives none
	// Only when a stop sequence cut the answer; absent otherwise.
	AdditionalModelResponseFields *struct {
		StopSequence string `json:"stop_sequence"` // the sequence that matched
	} `json:"additionalModelResponseFields,omitempty"`
}

type Metadata struct {
	Usage Usage `json:"usage"`
}

type Usage struct {
	InputTokens  int `json:"inputTokens"`
	OutputTokens int `json:"outputTokens"`
	TotalTokens  int `json:"totalTokens"`
}

type ErrorBody struct {
	Kind    string `json:"kind"` // validation, accessDenied, throttling, timeout, unavailable, modelError, internal
	Message string `json:"message"`
}
```

### 協定的版本

Floci 協定 v1。Floci 換協定版本時，〈轉接請求怎麼讀、怎麼檢查〉的第 2 步要跟著改。
