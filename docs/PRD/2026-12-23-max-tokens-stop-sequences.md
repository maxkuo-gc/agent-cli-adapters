---
status: "已確認"
---

# PRD: 照 Bedrock 處理 inferenceConfig 的 maxTokens 與 stopSequences

注意：確認後於 2026-12-23 修訂過一次，Claude Code 的 `maxTokens` 改成只算回答，呼叫端看到的需求不變，見〈[Claude Code 的思考](#claude-code-的思考)〉的「決定（2026-12-23）」。

## 1. 背景與目標
- 痛點：轉接器照收 `inferenceConfig`，但不做任何事（[`protocol.md`](../spec/protocol.md)〈轉接請求怎麼讀、怎麼檢查〉）。呼叫端設了 `maxTokens`，回答照樣比上限長；設了 `stopSequences`，回答照樣包含停止字串與它後面的文字，`stopReason` 不會是 `stop_sequence`。靠停止字串切回答的 agent 框架（例如在 `Observation:` 停下來）會讀到模型自己編的後文。
- 痛點：沒帶 `maxTokens` 時，Claude Code 用它自己的輸出上限，比 Bedrock 的預設長；到了上限 Claude Code 會自己接著重試，最後回報失敗，呼叫端收到部分文字加 `modelError`（[`claude.md`](../spec/claude.md)〈停止原因怎麼換算〉）。Bedrock 這時回 `max_tokens`。
- 時機：issue #28 的第 1 項（真的停止原因，#32）已經讓 `Writer.MessageStop` 帶任意停止原因。這份是 #28 的第 2、3 項，都接在它後面。
- 目標：帶 `maxTokens` 時，回答到上限就停，`stopReason` 是 `max_tokens`；沒帶時上限是 4096，跟 Bedrock 一樣。
- 目標：帶 `stopSequences` 時，回答停在最早出現的停止字串前面，停止字串本身不在文字裡，`stopReason` 是 `stop_sequence`。
- 成功標準：第 3 節每一列都有假 CLI 的測試；兩支真的 CLI 經過 Floci 的 `cli` 後端各跑過第 5 節的真機驗收。

Bedrock 的行為（2026-12-23 在真的帳號實測，Claude Sonnet 5.5 與 Haiku 5.5，Converse 與 ConverseStream）是這份的基準：

| 情況 | Bedrock 的行為 |
|---|---|
| 沒帶 `maxTokens` | 輸出到 4096 個 token 停，`stopReason` 是 `max_tokens` |
| 到了 `maxTokens` | `stopReason` 是 `max_tokens`，`usage.outputTokens` 等於 `maxTokens`；ConverseStream 先送 `messageStop`（`max_tokens`）再送 `metadata` |
| 文字出現停止字串 | 文字停在第一個匹配的前面，不含停止字串；清單裡最早出現在文字裡的那個生效，跟清單順序無關；兩個從同一個位置開始時回報較長的那個；`stopReason` 是 `stop_sequence`；Converse 與 ConverseStream 都不回報是哪一個（沒有 `additionalModelResponseFields`），InvokeModel 在 `stop_sequence` 回報 |
| 沒有匹配 | 完整的文字，`end_turn` |
| 先到 `maxTokens` 才可能出現停止字串 | `max_tokens` |
| 五個停止字串 | 照收 |

## 2. 非目標
- 不做：`temperature`、`topP`、`additionalModelRequestFields.top_k`。照 #28，CLI 沒有交的地方，維持照收不用。
- 不做：#28 的驗證項（第 5 項）的完整驗證表，例如 `maxTokens` 超過型號上限（Bedrock 回 `The maximum tokens you requested exceeds the model limit of 128000. ...`）、停止字串的個數上限。理由：要先量每個 Claude 系列的上限並建表，不影響這份的截斷邏輯。這份只收三個形狀檢查（`maxTokens` 小於 1、停止字串是空字串、只有空白），因為不擋的話轉接器得自己發明行為（預算 0 的回答、處處匹配的空字串），而 Bedrock 的訊息已經量到。超過型號上限的 `maxTokens` 照收：Claude Code 會壓到它自己的上限（未驗證），Codex 照 `maxTokens` 截。
- 不做：思考（`thinking`、`reasoningContent`），是 #28 的第 4 項。
- 不做：精確的 token 數，也不加 tokenizer 的相依。Claude 的 tokenizer 沒有公開；Codex 的型號在 Bedrock 上沒有對應，算得再準也對不上 Bedrock 的數字。轉接器需要 token 數時用字數換算，見第 3 節〈token 估計〉。
- 不做：Floci 那一側的變更。相關的 Floci PR 會把 `additionalModelResponseFields.stop_sequence` 從 Converse 與 ConverseStream 的回應拿掉（AWS 的 Converse 不回這個欄位），InvokeModel 照舊讀它。那支 PR 不在這個 repo，上線之前，Converse 的呼叫端會在回應裡看到這個欄位。

## 3. 需求邏輯

`<n>` 是 `maxTokens`，沒帶時是 4096。停止字串的比對單位是 Unicode 字元（Go 的 rune），`L` 是清單裡最長的停止字串的字元數。

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 檢查轉接請求（第 5 步之後） | `inferenceConfig` 不是物件，或 `maxTokens` 不是整數，或 `stopSequences` 不是字串陣列 | `validation`：`inferenceConfig is not a valid inference configuration.`，不啟動 CLI。欄位是 `null` 時當成沒帶 | 無 |
| 同上 | `maxTokens` 小於 1 | `validation`：`1 validation error detected: Value '<maxTokens>' at 'inferenceConfig.maxTokens' failed to satisfy constraint: Member must have value greater than or equal to 1`，不啟動 CLI | 只量過 0，負數的訊息照同一句（未驗證） |
| 同上 | `stopSequences` 有空字串 | `validation`：`1 validation error detected: Value '[]' at 'inferenceConfig.stopSequences' failed to satisfy constraint: Member must satisfy constraint: [Member must have length greater than or equal to 1]`，不啟動 CLI | 只量過單一個 `""`，清單還有其他字串時 `Value` 那段寫什麼沒有量（未驗證） |
| 同上 | `stopSequences` 有只含空白的字串 | `validation`：`The stop sequence value at inferenceConfig.stopSequences.<i> is blank. Try again with a non blank stop sequence.`，`<i>` 從 0 起算，不啟動 CLI | 空字串與空白都有時，回第一個出問題的那個 |
| Claude Code | 啟動 `claude` | 子程序的環境變數多一個 `CLAUDE_CODE_MAX_OUTPUT_TOKENS`，值是 `<n>` 加 32000、最多 128000，留給思考（見〈Claude Code 的思考〉） | 無 |
| Claude Code 串流中 | 已印出的文字與工具參數照〈token 估計〉換算到了 `<n>` 個 token | 同 Codex 那一列：這一段只印到預算為止，印 `messageStop`（`max_tokens`）與 `metadata`，結束 CLI 程序群組，結束碼 0 | 預算落在工具參數中間：`modelError`：`Claude Code failed: it reached maxTokens in the middle of a tool call.` |
| Claude Code 串流中 | 轉接器的預算還沒到，第一則 `message_delta` 的 `stop_reason` 就是 `max_tokens`（Claude Code 自己的上限，通常是思考用掉的） | 不再印任何文字；印 `messageStop`（`max_tokens`）與 `metadata`：照那則 `message_delta` 的 `usage`；結束 CLI 程序群組，結束碼 0。不等 result 行：Claude Code 會自己接著重試，再印出超過上限的文字，最後回報失敗 | 這時有工具區塊還沒結束：`modelError`：`Claude Code failed: it reached maxTokens in the middle of a tool call.`（Bedrock 這時回什麼沒有量） |
| Codex 串流中 | 已印出的文字與工具參數照〈token 估計〉換算到了 `<n>` 個 token | 這一段只印到預算為止；印 `messageStop`（`max_tokens`）與 `metadata`：`outputTokens` 是 `<n>`、`inputTokens` 是 0；結束 app-server 的程序群組，結束碼 0。Codex 沒有輸出上限的設定，見第 6 節 | 預算剛好落在工具區塊中間：同上一列，`Codex CLI failed: ...` |
| Codex | turn 在預算內結束 | 照現狀：`end_turn`，用量照 Codex 回報的 | 無 |
| 有 `stopSequences`、還沒匹配 | CLI 給出一段文字 | 接在保留的文字後面，找所有停止字串最早的匹配位置。沒有匹配：印出除了最後 `L-1` 個字元以外的部分，最後 `L-1` 個字元留著等下一段 | 無 |
| 同上 | 找到匹配 | 匹配之前的文字（不是空字串時）印成 `contentBlockDelta`；印 `messageStop`，`stopReason` 是 `stop_sequence`，`additionalModelResponseFields.stop_sequence` 是匹配到的那個停止字串；再印 `metadata`（見〈用量〉）；結束 CLI 程序群組，結束碼 0。匹配之後的文字不印。只有轉接器知道是哪一個匹配，Floci 從截斷後的文字推不出來；Floci 的 InvokeModel 讀這個欄位填 `stop_sequence` | 兩個停止字串從同一個位置開始時，切點一樣，回報較長的那個，跟清單順序無關（Bedrock 實測，Converse 與 InvokeModel 一致） |
| 沒有停止字串截斷 | 印 `messageStop`（`end_turn`、`max_tokens` 等） | 不帶 `additionalModelResponseFields` | 無 |
| 同上 | CLI 正常結束，一直沒有匹配 | 先印出保留的文字，再照現狀印 `messageStop`（CLI 的停止原因）與 `metadata` | 無 |
| 同上 | 先到了 `max_tokens`（上面兩列） | 保留的文字照預算印出，`max_tokens` | 無 |
| 同上 | 工具區塊開始 | 先印出保留的文字，再印工具區塊。停止字串只比對文字，不比對工具參數 | Bedrock 會不會在工具參數裡匹配沒有量（未驗證） |
| 同上 | CLI 回報失敗 | 保留的文字不印，照現狀印錯誤事件 | 無 |
| `toolChoice` 是 `any` 或 `tool` | CLI 給出文字 | 照現狀不印，也不比對停止字串 | 無 |
| 任何時候 | 收到 SIGTERM、SIGINT，或 stdout 寫不出去 | 照現狀：不再印事件，結束 CLI 程序群組 | 無 |
| 兩種 operation | 同一個 Converse body | `Converse` 與 `ConverseStream` 印一樣的事件 | 無 |

### 事件順序

轉接器截斷時，先印事件再結束 CLI：

```text
{"contentBlockDelta":{"contentBlockIndex":0,"delta":{"text":"Hello, world. "}}}
{"messageStop":{"stopReason":"stop_sequence","additionalModelResponseFields":{"stop_sequence":"STOP"}}}
{"metadata":{"usage":{"inputTokens":0,"outputTokens":4,"totalTokens":4}}}
```

印完 `metadata` 後 Floci 等指令 2 秒，結束 CLI 程序群組最多 1.5 秒（[`protocol.md`](../spec/protocol.md)〈收到 SIGTERM 或 stdout 寫不出去時〉），放得下。`messageStop` 之後不印任何內容事件。

### 用量

轉接器自己截斷時，CLI 還沒回報用量，`metadata` 照這張表填，**不是 CLI 實際用掉的量**：

| 情況 | `inputTokens` | `outputTokens` |
|---|---|---|
| Claude Code 到了自己的上限 | 那則 `message_delta` 的 `usage` | 同左，含思考 |
| 轉接器的預算截斷、停止字串截斷（兩支 CLI） | Claude Code 是 `message_start` 的 `usage`，沒有就 0；Codex 是 0 | 印出的文字與工具參數照〈token 估計〉換算的 token 數 |

已知的落差：模型在切點之後已經產生的 token、兩支 CLI 的思考 token 都算進訂閱用量，但不在 `metadata` 裡。CLI 正常結束時照現狀用 CLI 回報的用量。

### Claude Code 的思考

決定（2026-12-23）：Claude Code 的 `maxTokens` 也只算呼叫端收到的文字與工具參數，跟 Bedrock 沒帶 `thinking` 時一樣。理由是實測：Claude Code 2.1.329 寫長文時會先思考，上限 4096 時思考用掉 4095 個 token，回答是空的；`MAX_THINKING_TOKENS=0` 與 `CLAUDE_CODE_DISABLE_THINKING=1` 都關不掉。同一題上限 64000 時思考 4129 個 token。所以交給 Claude Code 的上限多留 32000 給思考，最多 128000（Bedrock 對這兩個型號的上限），截斷由轉接器照〈token 估計〉做。

### token 估計

兩支 CLI 的預算與截斷時的 `outputTokens`，都用字數換算：字元數乘上一個固定比例，不加 tokenizer 的相依。比例在 `prd-to-spec` 時寫進 spec，測試照 spec 的比例算。理由：Codex 的型號在 Bedrock 上沒有對應，算得再準也對不上 Bedrock 的數字。

## 4. 影響範圍
- 規格：`docs/spec/protocol.md`（檢查表加 `inferenceConfig` 的檢查、照收欄位那段、〈停止原因〉的來源欄、〈事件怎麼印〉、〈子程序的環境變數〉加 `CLAUDE_CODE_MAX_OUTPUT_TOKENS`）
- 規格：`docs/spec/claude.md`（〈停止原因怎麼換算〉的「`stop_sequence` 不會出現」「到了輸出長度上限是失敗」兩條、〈輸出怎麼讀〉的 `message_delta` 與 `message_start`）
- 規格：`docs/spec/codex.md`（〈通知怎麼轉成事件〉加預算與停止字串的截斷）
- 程式：`internal/conversation/conversation.go`（讀 `inferenceConfig` 放進 `Prompt`，三個形狀檢查）
- 程式：`internal/adapter/limits.go`（新檔：兩支 CLI 共用的停止字串比對、保留字元與 token 估計）
- 程式：`internal/adapter/claude/claude.go`、`internal/adapter/codex/codex.go`
- 測試：`internal/conformance/conformance.go`、`internal/adapter/claude/testdata/`、`internal/adapter/codex/testdata/`（新的假 CLI）
- 程式：`internal/protocol/writer.go`（`messageStop` 能帶 `additionalModelResponseFields.stop_sequence`）
- 相關變更（不在這個 repo）：Floci 的 PR，把 `additionalModelResponseFields.stop_sequence` 從 Converse 與 ConverseStream 的回應拿掉，InvokeModel 照舊讀它

## 5. 驗收條件
- [ ] 當 `maxTokens` 是 0 時，stdout 只有一個 `validation` 錯誤事件，訊息與第 3 節逐字相同，假 CLI 沒有被執行（`$HOME/argv` 不存在）
- [ ] 當 `stopSequences` 是 `[""]` 與 `[" "]` 時，各回第 3 節對應的訊息，假 CLI 沒有被執行
- [ ] 當 `maxTokens` 是 `"20"`（字串）時，回 `inferenceConfig is not a valid inference configuration.`
- [ ] 當沒帶 `maxTokens` 時，假 `claude` 記下的環境變數有 `CLAUDE_CODE_MAX_OUTPUT_TOKENS=36096`；帶 `maxTokens: 20` 時是 `=32020`，`120000` 時是 `=128000`
- [ ] 當假 `claude` 印 `Hello`、`message_delta`（`max_tokens`），之後再印 `again` 與 `is_error: true` 的 result 行時，轉接器印出的文字是 `Hello`、`messageStop` 是 `max_tokens`、`metadata.outputTokens` 等於 `maxTokens`，結束碼 0，假 CLI 的程序群組已經結束
- [ ] 當假 CLI（兩支）印出的文字估計超過 `maxTokens` 時，印出的文字估計等於 `maxTokens`、`messageStop` 是 `max_tokens`，CLI 程序群組已經結束
- [ ] 當 `stopSequences` 是 `["STOP"]`、假 CLI 分三段印 `Hello, world. ST`、`OP here`、`more` 時，印出的文字接起來是 `Hello, world. `，`messageStop` 是 `{"stopReason":"stop_sequence","additionalModelResponseFields":{"stop_sequence":"STOP"}}`，沒有任何一段含 `ST`
- [ ] 當 `stopSequences` 是 `["later", "earlier"]`、文字是 `an earlier and a later` 時，印出的文字是 `an `，`additionalModelResponseFields.stop_sequence` 是 `earlier`
- [ ] 當文字是 `alpha ### beta`、`stopSequences` 是 `["a ###", "###"]` 時，印出的文字是 `alph`，`stop_sequence` 是 `a ###`
- [ ] 當文字是 `alpha ### beta`、`stopSequences` 分別是 `["##", "###"]`、`["###", "##"]`、`["#", "###"]` 時，三次印出的文字都是 `alpha `，`stop_sequence` 都是 `###`
- [ ] 當沒有匹配時，印出的文字與假 CLI 印的完全相同，`messageStop` 是 `{"stopReason":"end_turn"}`（沒有 `additionalModelResponseFields`），`metadata` 是假 CLI 回報的用量
- [ ] 當假 `claude` 在匹配之前回 `max_tokens` 時，`stopReason` 是 `max_tokens`，保留的文字有印出
- [ ] 當文字後面接著工具區塊時，保留的文字在 `contentBlockStart` 之前全部印出
- [ ] 當同一個 Converse body 分別用 `Converse` 與 `ConverseStream` 執行時，兩次的 stdout 相同
- [ ] 真機驗收（[`runbook-acceptance.md`](../runbook/runbook-acceptance.md)〈經過 Floci 跑一次〉，兩支 CLI 各一次）：Converse 帶 `maxTokens: 20` 回 `max_tokens`，兩支的 `outputTokens` 都是 20；ConverseStream 最後兩個事件是 `messageStop`（`max_tokens`）與 `metadata`；請模型從 1 數到 10、`stopSequences: ["5"]`，回答不含 `5` 與之後的數字，`stopReason` 是 `stop_sequence`，同一題用 InvokeModel 時回應的 `stop_sequence` 是 `"5"`；沒帶 `maxTokens` 請模型寫長文，回答不是空的，`outputTokens` 是 4096
- [ ] 真機驗收時記下第 6 節「要量測」的每一項結果，寫回 spec

## 6. 開放問題

沒有要提出者決定的問題。以下要量測才知道，實作時一併驗：

- Claude Code 的 stream-json 有沒有原樣轉出 `message_start` 與 `message_delta` 的 `usage`。沒有的話，`inputTokens` 一律是 0。
- `CLAUDE_CODE_MAX_OUTPUT_TOKENS` 的下限：上限會被 Claude Code 壓到型號的上限（2.1.329 的程式碼這樣寫，未實測），1 這類很小的值有沒有作用沒有量；spec 記的是 2.1.337 用 60 實測過。
- Codex 確實沒有輸出上限的設定：`codex --help` 沒有，codex-cli 0.173.0 執行檔的設定鍵名裡只有 `model_context_window`、`model_auto_compact_token_limit` 這類，找不到輸出上限（靜態查核，未對照官方文件與 0.178.0）。
