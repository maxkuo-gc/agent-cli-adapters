---
status: "proposed"
date: 2026-12-16
outcome: "Claude Code 的呼叫端工具由轉接器自帶的 stub MCP 伺服器（同一支執行檔的隱藏子指令）宣告，工具從不執行，模型一要呼叫工具，這一輪就以 tool_use 結束"
notes: "有工具的請求要拿掉 --safe-mode，改靠 --setting-sources=、--strict-mcp-config 與 --tools 空字串隔離使用者的設定（實測擋得住使用者的 CLAUDE.md）；工具名稱會多 mcp__t__ 前綴；binary 多一個不列在 --help 的子指令"
---

# Claude Code 的呼叫端工具透過 stub MCP 伺服器宣告

## Context and Problem Statement

呼叫端在 Converse body 的 `toolConfig` 定義工具，模型決定呼叫時，Bedrock 回 `toolUse` 與 `stopReason: tool_use`，由呼叫端執行工具、下一個請求送回 `toolResult`（#30，[PRD](../PRD/2026-12-16-client-side-tools.md)）。Claude Code 轉接器現在用 `--tools ""` 關掉所有工具、看到 `toolConfig` 就回 `validation`。要讓 Claude Code 的模型「看得到呼叫端的工具、能決定呼叫、但不真的執行」，工具該從哪裡交給 Claude Code？

Floci 的 cli 協定 v1 是一個請求執行一次轉接器：轉接器讀完 stdin、印完事件就結束，沒有辦法在同一個程序裡等呼叫端執行完工具再接著回答。所以這一輪一定在模型要呼叫工具的那一刻結束，問題只剩下工具怎麼交給 Claude Code。

## Decision Drivers

* 回給呼叫端的要是結構化的 `toolUse`（名稱、id、合法的 JSON input），跟 Bedrock 一樣，不能靠解析模型寫的文字。
* 工具絕對不能在轉接器或 Claude Code 裡執行：執行工具是呼叫端的事，而且轉接器跑在使用者自己的電腦上。
* 使用者自己的 MCP 伺服器、plugin、設定不能出現在送給模型的請求裡（[`claude.md`](../spec/claude.md)〈怎麼啟動 claude〉）。
* 不新增要另外安裝或發版的東西：使用者只裝一支 `agent-cli-adapters`。
* 停在 tool_use 時不能多花一次模型呼叫。

## Considered Options

* 轉接器自帶的 stub MCP 伺服器：同一支執行檔的隱藏子指令 `mcp-tools`，用 `--mcp-config` 交給 Claude Code，列出工具、從不回應 `tools/call`
* 只靠提示：把工具定義寫進系統提示，請模型用約定的文字格式表示要呼叫工具，轉接器解析文字
* 會回應的 MCP 伺服器：`tools/call` 收到後真的去取結果（例如轉送給呼叫端，或在轉接器裡執行）
* 另一支獨立發版的 stub MCP 伺服器執行檔

## Decision Outcome

選擇「轉接器自帶的 stub MCP 伺服器」，因為它是唯一讓 Claude Code 產生真正的 tool_use 區塊、又不執行任何工具、也不用多裝東西的做法。

Claude Code 2.1.329 實測支持這個做法：工具在 Claude Code 裡叫 `mcp__<server>__<tool>`；stream-json 照 Anthropic Messages 的串流格式送出 `content_block_start`（`tool_use`，帶 `toolu_` 開頭的 id）與 `input_json_delta`；`--permission-mode dontAsk` 在呼叫送到 MCP 伺服器之前就拒絕，stub 伺服器從沒收到 `tools/call`；`--max-turns 1` 下接著出現的 result 行是 `error_max_turns`，沒有多一次模型呼叫。60 個工具全部直接送給模型，沒有延後載入。

### Consequences

* 好處：`toolUse` 的名稱、id、input 都來自模型的結構化輸出，input 一定是 Claude Code 解析過的 JSON。
* 好處：工具從不執行。`dontAsk` 擋在前面，stub 伺服器就算收到 `tools/call` 也不回應。
* 好處：只發一支執行檔。MCP 設定檔寫在執行資料夾，指令是轉接器自己的絕對路徑。
* 代價：**有工具的請求要拿掉 `--safe-mode`**：實測帶著它時 `--mcp-config` 的伺服器根本不會啟動。之後擋住使用者設定的只剩 `--setting-sources=`、`--strict-mcp-config`、`--tools ""` 與 `--disable-slash-commands`。實測 init 行只列出 stub 伺服器、沒有 skill 與 slash command；Claude Code 2.1.337 實測，單靠 `--setting-sources=` 就擋住使用者的 `CLAUDE.md`，驗收時仍用標記字句再驗一次。
* 代價：名稱多了 `mcp__t__` 前綴（伺服器名稱取一個字母），Bedrock 允許 64 個字元的名稱，加上前綴最長 72。Claude Code 2.1.337 實測 64 個字元的名稱加上前綴可用。
* 代價：轉接器要讀完 tool_use 區塊、`message_delta` 的 `stop_reason: tool_use` 與 result 行，並把 `is_error: true` 的 `error_max_turns`、`permission_denied` 行與合成的 `tool_result` 當成正常結束的一部分。完整的 `assistant` 行在 `content_block_stop` 之前就出現，看到它就停會切掉同一則訊息裡後面的工具呼叫（Claude Code 2.1.337 實測一則訊息兩個工具呼叫的順序如此）。
* 代價：binary 多一個不列在 `--help` 的子指令，它的輸入只有執行資料夾裡的工具定義檔，不開任何連線埠。

### Confirmation

[`docs/spec/claude.md`](../spec/claude.md) 寫出有工具時的旗標、MCP 設定檔與 stream-json 的對應。假 CLI 測試確認有工具時參數裡有 `--mcp-config`、沒有 `--safe-mode`，`--strict-mcp-config` 等旗標還在；`mcp-tools` 子指令收到 `tools/call` 不回應。`make acceptance` 對真的 Claude Code 跑兩輪的工具迴圈，並用一份有標記檔 MCP 伺服器與標記字句 `CLAUDE.md` 的設定資料夾確認兩者都沒有進到請求。

## Pros and Cons of the Options

### 轉接器自帶的 stub MCP 伺服器

* 好處：結構化的 tool_use，名稱、id、input 都不用從文字猜。
* 好處：不執行工具，也不用另外安裝。
* 壞處：有工具的請求不能帶 `--safe-mode`，隔離使用者設定少了一層。
* 壞處：名稱前綴吃掉長度；轉接器要處理 dontAsk 拒絕後的 `error_max_turns` 這類 Claude Code 特有的收尾。

### 只靠提示

* 好處：不用 MCP，`--safe-mode` 與現在的旗標都不動。
* 壞處：模型不保證照格式寫，input 不保證是合法的 JSON，跟 Bedrock 的行為差最多。
* 壞處：模型可能在同一段文字裡假裝拿到結果、接著回答，轉接器分不出來。

### 會回應的 MCP 伺服器

* 好處：Claude Code 可以在同一個程序裡跑完多個工具呼叫。
* 壞處：cli 協定一個請求執行一次轉接器，結果要等呼叫端下一個請求才會送來，同一個程序裡等不到；在轉接器裡執行工具則違反「工具由呼叫端執行」。
* 壞處：要拿掉 `dontAsk` 或核准呼叫，工具真的會被執行。

### 另一支獨立發版的 stub MCP 伺服器執行檔

* 好處：轉接器的指令列不多出隱藏子指令。
* 壞處：使用者要多裝一支、版本要跟轉接器對齊，容器 image 與發版流程都要多處理一支。

## More Information

* 需求與驗收條件：[PRD](../PRD/2026-12-16-client-side-tools.md)。
* Codex CLI 不需要這個做法：app-server 有原生的 `dynamicTools` 與 `item/tool/call`。但 codex-cli 0.174.0 把工具包進 code mode，歷史又可以用 `thread/inject_items` 原生重播，這兩件事要不要接受、怎麼做，列在 PRD 的〈開放問題〉，還沒定案，這份 ADR 不涵蓋。
* 相關 issue：#30（這個功能）、#28 與 PR #32（真實的停止原因）、#31（多輪歷史原生傳給 CLI）。tool 歷史怎麼交給 Claude Code 不在這份 ADR：PRD 用轉接器寫的 session 檔加 `--resume` 原生重播，因為 `--input-format stream-json` 實測不會把 assistant 行放進模型的上下文。
