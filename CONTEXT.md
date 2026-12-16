# agent-cli-adapters

讓寫程式用的 CLI 回答 Bedrock Converse 請求的轉接器。Floci 的 `cli` 後端每個請求執行一次這支執行檔；協定由 Floci 定義，這個 repo 只實作轉接器。

這份是網域詞彙表，只收會被誤用或有歧義的詞。每條是粗體的詞、一段定義、_Avoid_ 列出不要用的說法與原因。

## 用語

**CLI**：轉接器在背後呼叫的命令列工具，目前是 Claude Code CLI（`claude`）與 Codex CLI（`codex`），之後會加 Gemini CLI、Cursor 等。講其中一支時寫全名或指令名稱。錯誤訊息裡的固定稱呼是 `Claude Code` 與 `Codex CLI`。只談一支 CLI 的文件（例如 `docs/spec/codex.md`）在開頭寫明之後，可以單講 Codex。
_Avoid_：單講「Claude」「Codex」（分不清是模型、雲端 API 還是 CLI）；「agent」（太廣）

**轉接器**：這個 repo 的一個子指令，負責一支 CLI，例如 `agent-cli-adapters claude`。它讀 Floci 交來的轉接請求，執行那支 CLI，再把 CLI 的輸出轉成事件印到 stdout。
_Avoid_：「包裝腳本」（指 Floci 文件裡的 Python 範例，不是這裡的 Go 程式）；「plugin」「driver」

**`cli` 後端**：Floci 的 Bedrock Runtime 後端之一（另外兩個是 `stub` 與 `proxy`），每個請求執行設定好的指令一次。轉接器就是給它執行的指令。
_Avoid_：寫成「CLI 後端」或單講「後端」（跟上面的 CLI 混在一起；Floci 的設定值是小寫的 `cli`）

**呼叫端**：打 Floci 的程式，例如用 boto3 呼叫 Converse 的應用程式或 agent 框架。從轉接器的角度，執行它的是 Floci，不是呼叫端。
_Avoid_：「client」「使用者」（使用者是人）；把 Floci 叫成呼叫端

**轉接請求**：Floci 寫進轉接器 stdin 的那一個 JSON 物件，含 `protocolVersion`、`operation`、`requestId`、`modelId` 與 `request`。
_Avoid_：單講「請求」（分不清是轉接請求、它裡面的 Converse body，還是呼叫端打 Floci 的 HTTP 請求）

**Converse body**：轉接請求裡的 `request` 欄位，是呼叫端送給 Floci 的 Converse 請求本文，Floci 原封不動轉過來。
_Avoid_：「payload」「prompt」（轉接器從 Converse body 組出來、交給 CLI 的是系統提示與對話）

**系統提示**：Converse body 的 `system` 組成的文字，轉接器交給 CLI 的系統指示（Claude Code 是系統提示檔，Codex 是開 thread 時的 `baseInstructions`）。
_Avoid_：「system message」（Converse 的訊息只有 user 與 assistant）；「提示詞」（分不清是系統提示還是使用者的訊息）

**歷史**：Converse body 的 `messages` 裡，最後一則以外的訊息。轉接器用各 CLI 的原生格式重播，模型看到的是一則一則的訊息；最後一則是這一輪的輸入。
_Avoid_：「對話稿」（把整段對話攤平成一段文字，0.4.1 以前的做法，已經不用）；「prompt」

**事件**：轉接器印到 stdout 的一行 JSON，只有一個 key：ConverseStream 的事件名稱（`messageStart`、`contentBlockDelta` 等），或失敗時的 `error`（這一行叫**錯誤事件**）。兩種 operation 都印事件，`Converse` 由 Floci 組成完整回應。
_Avoid_：「chunk」「訊息」（訊息是對話裡的一則 message）

**呼叫端的工具**：Converse body 的 `toolConfig` 定義的工具，由呼叫端執行；轉接器只回報模型要呼叫哪一個。跟 CLI 自己的工具（讀寫檔、執行指令，轉接器一律關掉）是兩回事。
_Avoid_：單講「工具」而分不出是哪一種；「function」（只有 Codex 的通知這樣叫）

**工具區塊**：一個工具呼叫印出的那組事件：`contentBlockStart`、一段以上的參數、`contentBlockStop`。
_Avoid_：「工具事件」（分不清是整組還是其中一行）

**工具歷史**：`messages` 裡的 `toolUse` 與 `toolResult` 區塊，也就是前幾輪的工具呼叫與結果。
_Avoid_：「工具紀錄」（容易跟 log 混在一起）

**型號 ID**、**CLI 型號**：型號 ID 是轉接請求的 `modelId`，Floci 從呼叫端的 URL 原樣轉來，例如 `us.anthropic.claude-sonnet-5-5-v1:0`；CLI 型號是轉接器換算後交給 CLI 的，例如去掉跨區前綴、廠商前綴與版本後綴之後的 `claude-sonnet-5-5`，或 `--model`、`--model-map`、`--default-model` 指定的型號。型號 ID 是應用程式推論設定檔 ARN 時，換算的是轉接請求 `profileModelIds` 的第一個型號 ID，但對得上設定檔 ARN 的對照規則優先。換算規則寫在 spec。
_Avoid_：單講「模型」「model」

**執行資料夾**：轉接器每次執行在暫存位置自己建的資料夾，CLI 在這裡啟動，結束時刪掉。不是轉接器的工作目錄，也不是 Floci 開的那個資料夾。
_Avoid_：「工作目錄」（分不清是轉接器的還是 CLI 的）

**登入方式**：CLI 用哪種身分呼叫模型服務。**訂閱登入**是用 Claude 或 ChatGPT 的付費方案帳號登入 CLI；**API key** 是用各家的 API 金鑰，照用量計費。轉接器只用 CLI 本身已經有的登入，不讀、不存、不轉送任何憑證。
_Avoid_：單講「帳號」「金鑰」

## 協定

以 Floci 文件的〈[CLI Backend](https://github.com/floci-io/floci/blob/main/docs/services/bedrock-runtime.md#cli-backend)〉為準，這裡只列會在程式與文件裡反覆出現的值。

| 項目 | 值 |
|---|---|
| 協定版本 | `protocolVersion: 1` |
| `operation` | `Converse`、`ConverseStream` |
| 事件名稱 | `messageStart`、`contentBlockStart`、`contentBlockDelta`、`contentBlockStop`、`messageStop`、`metadata` |
| 錯誤種類（`error.kind`） | `validation`、`accessDenied`、`throttling`、`timeout`、`unavailable`、`modelError`、`internal` |
| 結束方式 | 逾時或呼叫端斷線時 Floci 送 SIGTERM，2 秒後 SIGKILL |
