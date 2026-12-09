---
name: logging-standards
description: >-
  寫或審 log 呼叫、新增會寫 log 的子命令或進入點、設定 slog、在測試裡斷言 log 時套用：
  logger 從哪裡取、event name 與欄位怎麼寫、level 怎麼選、哪些東西不能進 log、logger 在哪裡建、
  為什麼 log 只能寫 stderr、錯誤回應裡看到的 log 是哪一段。
  使用者說「log 沒出現」「stdout 多了一行 log」「錯誤回應裡出現 prompt」「log 格式不對」「看不到前面的 log」「測試的 log 斷言失敗」時一定要用。
  不適用於在 log 平台上怎麼查的操作步驟（runbook）、哪些安全事件要留稽核紀錄的判斷（security-hints）、
  型別與測試判準（code-quality-standards）。
---

# Logging 規範

用標準庫的 `log/slog`：程式碼寫結構化事件，JSON handler 渲染成一行一筆 JSON，寫到 stderr。

這個專案的 log 有兩個限制，其他規則都從這裡來：

- **stdout 是協定通道。** adapter 的 stdout 只能有 ConverseStream 事件（JSON Lines），多印一行 log，Floci 就解析失敗，整個請求跟著失敗。log 只寫 stderr。
- **stderr 的最後 8 KiB 會被 Floci 放進錯誤回應，交給呼叫端。** 寫進 log 的東西等於回給呼叫端，所以不能有 prompt 與訊息內容；log 量也不能多到把真正的錯誤擠出那 8 KiB。

## 取得 logger

logger 在最上層的 `Run`（`internal/` 裡，由只有一行的 `cmd/agent-cli-adapters/main.go` 呼叫）建立，作為參數或 struct 欄位往下傳：

```go
logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: level}))
```

下層的套件用傳進來的 `*slog.Logger`：

```go
type Runner struct {
	logger *slog.Logger
	// ...
}
```

不用 `slog.Default()`、`slog.Info(...)` 這類全域函式，不用 `log.Printf`，不呼叫 `slog.SetDefault`，也不在套件層級宣告 logger 變數。其他套件不自己建 logger。全域的 logger 繞過 `Run` 設定的 handler 與 level，那一行會用別的格式、寫到別的地方，混進 stderr 的最後 8 KiB。

## 呼叫寫法

第一個參數是 event name：**snake_case 字面值，不嵌變數**。欄位用 `slog.String`、`slog.Int` 這類有型別的 `slog.Attr`，欄位名稱也是 snake_case。

```go
logger.Info("request_started", slog.String("cli", "claude"), slog.Int("message_count", len(req.Messages)))
logger.Warn("cli_output_skipped", slog.String("reason", "unparsable_line"))

// Do not write these
logger.Info(fmt.Sprintf("request %s started", id))   // fmt.Sprintf
logger.Info("request started: " + id)                 // string concatenation
logger.Info("request_started", "cli", "claude", "n")  // unpaired key/value, renders as !BADKEY
log.Printf("request started")                         // the standard log package
```

- 變數嵌進 event name 之後，沒辦法用 event name 分組或過濾，那個值也不是能查詢的欄位。
- `fmt.Sprintf` 在 level 被過濾掉時仍然會先算一次。
- 交錯的 key／value 寫法漏一個值，`go vet` 會抓；一律用有型別的 `slog.Attr`，這種錯就不會發生。
- 有 `ctx` 時用 `logger.WarnContext(ctx, ...)` 這類帶 context 的版本。

錯誤場景帶上定位得到問題的欄位：

```go
logger.Error("cli_exited",
	slog.String("cli", "claude"),
	slog.Int("exit_code", exitErr.ExitCode()),
	slog.String("error", err.Error()),
)
```

## Level

logger 預設 level 是 `warn`：`info` 與 `debug` 預設不會輸出。只有明確傳了 log level 旗標（旗標名稱看 `agent-cli-adapters --help`）才降到 `info` 或 `debug`。預設用 `warn`，是為了讓真正的錯誤留在那 8 KiB 裡。所以**一定要讓呼叫端看到的失敗用 `warn` 或 `error`**，不要寫成 `info`。

| Level | 用途 | 例子 |
|---|---|---|
| `debug` | 開發除錯，只在明確開 debug 時輸出 | 子行程的結束碼、轉了幾個事件、內部狀態轉換（不含 prompt 與訊息內容） |
| `info` | 關鍵的生命週期事件 | 開始處理請求、子行程啟動、請求完成 |
| `warn` | 非致命，有 fallback 可走，請求沒中斷 | 子行程輸出一行無法解析的內容而略過 |
| `error` | 功能受損，需要有人處理 | 子行程以非零狀態結束、啟動失敗、寫 stdout 失敗 |

- `warn` 與 `error` 的分界：有 fallback 可走是 `warn`，功能受損是 `error`。
- slog 沒有 `exception` 這一級，也不會自動附 stack trace。需要定位時帶 `error` 欄位與出錯的步驟，不要把 stack trace 印進 log：它會佔掉那 8 KiB。
- 不在每個串流事件上寫 log。一個請求可能有幾百個事件，只在 `debug` 記數量。

## 不能進 log 的東西

prompt、訊息內容、工具的引數、檔案內容、token、API key、憑證檔的內容。需要關聯時記數量、位元組數或雜湊值，例如 `message_count`、`prompt_bytes`。完整清單見 security-hints。

JSON handler 會跳脫換行，欄位值不會偽造出另一行 log；但值本身仍然不能是上面那些內容。

稽核類的紀錄（一次操作的結果、耗時、狀態）在 `defer` 裡寫，發生錯誤時也留得下紀錄：

```go
start := time.Now()
outcome := "error"
defer func() {
	logger.Info("request_audit",
		slog.String("outcome", outcome),
		slog.Int64("duration_ms", time.Since(start).Milliseconds()),
	)
}()

if err := handle(ctx, req); err != nil {
	return err
}
outcome = "ok"
```

預設 level 是 `warn`，這一行預設不會輸出。要在預設也留下失敗的紀錄，失敗時改用 `warn` 或 `error`。耗時用 `time.Since(start)` 量，`start` 不要先呼叫 `.UTC()`，那會丟掉單調時鐘讀數。

## 欄位沒有值就不要出現

沒有 request ID 這類識別值時，欄位直接不寫，不要用隨機產生的值或空字串補上。補了之後「每一行都有 `request_id`」看起來成立，但那些 ID 對不到任何真的請求：出事時拿它去 join 會查到空集合，分不出是 ID 掉了還是本來就是假的。一個欄位只在它的值有意義時出現。

## 在哪裡設定 logging

- **只在最上層的 `Run` 建立 logger，不在載入套件時設定。** `init()` 與套件層級的變數不能碰 logger（見 code-quality-standards〈載入套件時不可以有副作用〉）。logger 建一次、往下傳，沒有「設定第二次」的問題；測試自己建一個寫進 `bytes.Buffer` 的 logger。
- **handler 寫 `stderr`，不寫 stdout。** 傳進 `Run` 的 stderr 是 `os.Stderr`，測試傳 buffer。套件裡也不用 `fmt.Println`、`fmt.Printf`、`println` 或直接寫 `os.Stdout`：寫 stdout 的程式集中在輸出事件的那一處。症狀是 Floci 回報事件解析失敗，stdout 的內容夾了一行不是事件的文字。
- **輸出 JSON。** 用 `slog.NewJSONHandler`，不用 `slog.NewTextHandler`。Floci 的錯誤回應與事後的過濾都靠一行一筆 JSON；handler 換成文字格式，事件照樣寫出來，過濾卻一筆都對不上。新增子命令時，實際跑一次、看 stderr 渲染出來的那一行是不是一行 JSON。
- **level 在 `Run` 解析旗標時決定。** 預設 `warn`，debug 只在明確的旗標下開。其他套件不讀環境變數或 `os.Args` 來決定 level。

## 讀 log 時要知道看到的是哪一段

錯誤回應裡的 stderr 只有最後 8 KiB，最早寫的行可能已經被截掉。看不到某一行，不代表它沒發生。排查時：

- 先確認被截掉了沒有：回應裡第一行是不是完整的 JSON。被截斷的第一行會是半截。
- 根因常在被截掉的前面。要重現時在本機把 log level 開到 `debug`，直接看 stderr 完整輸出，不要靠錯誤回應裡的片段推論。

## 測試裡的 logging

- 測試自己建 logger，寫進 `bytes.Buffer`：`slog.New(slog.NewJSONHandler(&buf, nil))`。斷言時把每一行用 `json.Unmarshal` 解成 map，檢查 `msg` 與欄位值，不斷言渲染後的整個字串。
- 要測「不能進 log」這條，把一個辨識度高的字串當 prompt 送過整個流程，斷言 buffer 與 stdout 裡都找不到它。
- 「取得 logger」與「呼叫寫法」兩節可以靜態判定。專案有程式碼之後，把它們寫成用 `go/ast` 掃描的測試（有沒有 `log.Print*`、`fmt.Print*`、`slog.Default`；event name 是不是 snake_case 字面值）；既有違反怎麼列 allowlist 見 code-quality-standards〈檢查型測試〉。

## 收尾清單

- [ ] logger 從參數或 struct 欄位來，沒有 `slog.Default()`、`log.Printf` 與套件層級的 logger
- [ ] event name 是 snake_case 字面值，欄位用有型別的 `slog.Attr`
- [ ] level 照上表；會讓呼叫端看到的失敗用 `warn` 或 `error`
- [ ] 沒有 prompt、訊息內容、工具引數、檔案內容、token
- [ ] 沒有用假值補欄位
- [ ] stdout 只有事件；handler 寫 stderr，輸出 JSON，預設 level 是 `warn`
- [ ] 新的子命令實際跑過一次，看過 stderr 渲染出來的那一行
