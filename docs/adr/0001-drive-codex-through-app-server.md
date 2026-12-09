---
status: "accepted"
date: 2026-12-09
outcome: "Codex 轉接器用 codex app-server（JSON-RPC），每個轉接請求開一支，不用 codex exec"
notes: "程式量約是 exec 做法的兩倍；app-server 沒有 --ignore-user-config，要讀 config.toml 逐一關掉使用者的 MCP 伺服器"
---

# Codex 轉接器用 app-server，不用 codex exec

## Context and Problem Statement

Codex CLI 有兩種可以從程式驅動的模式：`codex exec --json` 跑一次就結束，在 stdout 印事件；`codex app-server` 在 stdin 與 stdout 上講 JSON-RPC，能開 thread、開 turn、收逐段的通知。Codex 轉接器要回答 Converse 與 ConverseStream（[PRD](../PRD/__ARCHIVED__/2026-12-09-claude-codex-adapters.md)），該驅動哪一種？

## Decision Drivers

* ConverseStream 的呼叫端要逐段收到文字，不能等整段回答生成完。
* 未登入、額度用完這類失敗要分類成正確的錯誤種類，而且要快。
* 系統提示要真的取代 Codex 內建的那份，不是疊在上面。
* 下一版要做呼叫端定義的工具。
* 使用者的 MCP 伺服器不能出現在送給模型的請求裡。

## Considered Options

* `codex app-server`，每個轉接請求開一支
* `codex exec --json`

## Decision Outcome

選擇「`codex app-server`，每個轉接請求開一支」，因為它是唯一能逐段輸出、給結構化錯誤資訊、之後又能接呼叫端工具的做法。

### Consequences

* 好處：長回答第一段文字的時間跟短回答差不多，不必等整段生成完。
* 好處：`baseInstructions` 取代 Codex 內建的系統提示，每個請求的輸入 token 少了大約三分之一。
* 好處：錯誤帶 `codexErrorInfo` 與 HTTP 狀態碼，不必比對訊息文字。
* 代價：要實作 JSON-RPC 的往來、回絕 app-server 送來的請求、自己結束 app-server，程式量約是 exec 做法的兩倍。
* 代價：app-server 沒有 `--ignore-user-config`，要讀使用者的 `config.toml`，把每個 MCP 伺服器用 `-c mcp_servers.<name>.enabled=false` 關掉；讀不到就不能啟動。

### Confirmation

[`docs/spec/codex.md`](../spec/codex.md) 描述 app-server 的旗標與往來。驗收用真的 Codex 跑一個長回答，確認收到不只一個 `contentBlockDelta`；另外用設了標記檔 MCP 伺服器的 `config.toml` 確認伺服器沒有啟動。

## Pros and Cons of the Options

### `codex app-server`，每個轉接請求開一支

* 好處：`item/agentMessage/delta` 逐段送出文字。
* 好處：`error` 通知帶 `codexErrorInfo` 與 `willRetry`。未登入時是帶 401 的重試通知，大約 1 秒出現，轉接器看到就能停。
* 好處：`baseInstructions` 取代內建的系統提示。
* 好處：thread 可以帶呼叫端定義的工具（dynamic tools），下一版用得到。
* 壞處：程式量多；要處理 app-server 送來的核准請求；app-server 不會自己結束。
* 壞處：沒有 `--ignore-user-config`，關掉使用者 MCP 伺服器要自己讀 `config.toml`。

### `codex exec --json`

* 好處：跑一次就結束，程式量少，大約是 app-server 做法的一半。
* 好處：`--ignore-user-config` 一個旗標就不載入使用者的設定。
* 壞處：沒有逐段輸出，每則 agent message 整段才送出。長回答要等到整段生成完，第一段文字的時間是 app-server 的兩倍多。
* 壞處：錯誤只有文字，要比對訊息才能分類。
* 壞處：只能用 `developer_instructions` 疊在內建的系統提示上面，每個請求多送幾千個輸入 token。
* 壞處：不能給模型呼叫端定義的工具。

## More Information

2026-12-09 用 codex-cli 0.170.0 做了兩支用完即丟的原型，對真的 Codex 各跑同一組案例，每個案例只跑一次、雜訊沒有估：長回答（約 250 字）第一段文字 exec 約 10.3 秒、app-server 約 4.7 秒；短回答的輸入 token exec 約 9,900、app-server 約 6,300；系統提示、多輪、未登入的分類、使用者 MCP 伺服器沒有啟動、收到 SIGTERM 後沒有殘留程序，兩邊都達成。
