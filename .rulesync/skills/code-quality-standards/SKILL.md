---
name: code-quality-standards
description: >-
  寫或審 Go 程式碼與測試時套用：`any` 與型別斷言、錯誤處理與 context 取消、註解與 doc comment、載入套件時不可以有的副作用
  （`init()`、套件層級的可變狀態）、依賴怎麼宣告在 `go.mod`、某個測試該不該寫、替換到哪一層、假 CLI 怎麼寫、
  跑真實 CLI 的測試放哪裡、gofmt／go vet／staticcheck／coverage 門檻怎麼用、`make check` 或 CI 紅燈怎麼查。
  使用者說「這個測試要不要寫」「清掉沒用的測試」「coverage 不夠」「本機綠 CI 紅」「staticcheck 報錯」「品質關卡」
  「加一個依賴」「go mod tidy 有 diff」「init() 裡去讀環境變數」時一定要用。
  不適用於 log 寫法（logging-standards）、檔名與目錄（file-naming-conventions）、
  要不要引入某個 design pattern（design-pattern-selection）。
---

# 程式碼品質與測試

這份管型別、錯誤處理、註解，以及「這個測試該不該寫」。

實際生效的規則值（coverage 門檻、Go 版本、staticcheck 與其他檢查）一律直接讀 `Makefile` 與 `go.mod`。不要在文件或 skill 裡抄一份設定：複本會漂移，讀的人以為自己知道規則，等 CI 紅了才發現不是。

## 品質關卡

指令一律在 repo 根目錄跑。

| 指令 | 做什麼 |
|---|---|
| `make format` | `gofmt -w .` |
| `make check` | 合併前的完整關卡，跑哪些項目見 `Makefile` 的 `check` target |

`make check` 裡跟 Go 有關的幾步，各自抓什麼：

| 步驟 | 抓什麼 |
|---|---|
| `gofmt -l .` | 有任何檔案沒格式化就失敗（印出檔名） |
| `go vet ./...` | 常見的誤用，例如 `slog` 的 key／value 沒成對、`Printf` 格式字串對不上參數 |
| `go tool staticcheck ./...` | 更廣的靜態檢查：沒用到的程式碼、deprecated API、錯誤用法 |
| `go mod tidy -diff` | `go.mod`、`go.sum` 沒整理乾淨就失敗 |
| `go test -race ./...` | 測試，加上資料競爭偵測 |
| coverage 門檻 | 用 `go test -coverprofile` 算出的總覆蓋率低於門檻就失敗 |

每一項實際跑什麼看 `Makefile`，CI 跑哪些步驟看 `.github/workflows/ci.yml`。推之前跑 `make check`。

下面幾種做法會讓本機綠、CI 紅：

- **只格式化自己改的檔。** `gofmt -l .` 檢查整個專案。列出你以為不是你的檔案時，先用 `git log --oneline origin/dev..HEAD -- <檔案>` 查它是不是這條分支帶進來的，不要當成既有問題略過。
- **只跑 `go test ./...`。** coverage 門檻只在 `make check` 的 coverage 步驟評斷，單跑 `go test` 或 `go test ./internal/<套件>` 全綠，不代表整體過得了門檻。沒帶 `-race` 也抓不到資料競爭。
- **把檢查接 pipe 再接 `&&`。** 結束碼會變成 pipe 最後那個指令的，檢查失敗照樣往下走，見協作慣例〈執行指令〉（`.rulesync/rules/working-agreements.md`）。`Makefile` 已經設了 `pipefail`，這條管的是在 shell 直接打的指令。
- **acceptance 測試不在 `make check` 裡。** 它們帶 build tag `acceptance`，一般的 `go vet` 與 `go test` 連編譯都不編。改到它們用到的函式簽名後，跑 `go vet -tags acceptance ./...` 確認還編得過。

**CI 紅在沒改到的測試、本機卻是綠的**，依序查：

1. 比對 CI log 的 `go version` 與本機。`go.mod` 的 `go` 行決定需要哪一版，本機的 `GOTOOLCHAIN` 設定可能讓兩邊用到不同版本。重現時用 `GOTOOLCHAIN=go<版本> go test ./...`。
2. 本機有沒有 `go.work`，或 `GOFLAGS` 改了模組解析：`go env GOWORK GOFLAGS`。這兩個只在你的機器上存在，CI 沒有。
3. 測試是不是偷用了本機才有的東西：PATH 上真的 `claude`、`codex`，或 `HOME` 底下的登入設定。CI 沒有這些，測試就失敗。改成傳假 CLI 的路徑，`HOME` 用 `t.Setenv("HOME", t.TempDir())` 隔開（見〈測試：該不該寫〉）。
4. 測試斷言了標準庫的錯誤訊息字串，換 Go 版本訊息就變。改用 `errors.Is`、`errors.As`，不要急著釘版本。

## Coverage 門檻

| 項目 | 做法 |
|---|---|
| 門檻在哪 | `Makefile` 的 coverage 步驟，數字只在那裡改 |
| 量什麼 | `go test -coverprofile` 之後，用 `go tool cover -func` 最後一行的 total。Go 只量 statement coverage。`-coverpkg` 怎麼下、排除哪些路徑都會改變總數，改了要重新推導門檻 |
| 排除什麼 | `cmd/` 不計入：`main.go` 只有一行呼叫 `internal/` 的 `Run`，在 `go test` 裡跑不起來。所以 `main.go` 裡不放任何邏輯 |
| 怎麼啟用 | `make check` 含這一項。單跑 `go test ./internal/<套件>` 不評門檻 |
| 排除自動產生的程式碼 | 在 `Makefile` 算總數之前，把那些檔從 coverprofile 濾掉，不要用補測試硬湊 |

- 新專案從第一支程式碼就照門檻寫測試。
- 接手既有、測試不足的程式時，第一次把門檻改成實測值，不用期望值。比現實高的門檻第一天就讓所有 PR 紅，接著就會被人刪掉。
- **之後只能往上調。** 往上調的方法是去測沒被測到的程式碼，不是移動那條線。為了讓測試過而調低門檻，就算調完仍高於某個歷史值，也違反這條。
- 剩下沒覆蓋的部分如果都是沒有呼叫端的程式碼，那就是天花板。要不要再往上，是「這段程式碼留不留」的決定，不是寫測試的問題。
- 新增子命令（例如 gemini、cursor）時，同一個變更就附上測試。

## 型別

Go 的型別由編譯器檢查，這裡管的是不要把它關掉。

- 目標是零個 `any`（含 `interface{}`），每一處都要在旁邊註解為什麼找不到具體型別。
- 型別斷言一律寫 `v, ok := x.(T)`。單值的 `x.(T)` 遇到別的型別會 panic。
- staticcheck 的抑制註解 `//lint:ignore` 一律帶檢查編號與原因：`//lint:ignore SA1019 the old CLI output format still uses this field`。`go vet` 沒有抑制語法，要修，不要繞。

可以接受 `any` 的情況：

```go
// Tool input differs per tool and has no fixed schema; forward it as-is.
Input json.RawMessage `json:"input"`
```

任意 JSON 優先用 `json.RawMessage`，需要檢視內容時才用 `map[string]any`，並加註解。

其他情況找出真正的型別：

| 情況 | 改用 |
|---|---|
| 參數其實是某個具體型別 | 那個型別的 struct |
| 回傳值的形狀固定 | struct，不回傳 `map[string]any` |
| 可能是幾種型別之一 | 只描述需要行為的小 interface，或每種各一個欄位 |
| 泛型容器、通用函式 | 型別參數：`func Keys[K comparable, V any](m map[K]V) []K` |
| 任意 JSON | `json.RawMessage`，或 `map[string]any` 加註解 |

```go
// Bad: the function reads req.Model, so the parameter is not "anything",
// and the result has a fixed shape.
func buildArgs(req any) (map[string]any, error)
```

```go
// Good.
type Request struct {
	Model    string    `json:"model"`
	Messages []Message `json:"messages"`
}

func buildArgs(req Request) ([]string, error)
```

commit 前自查：`grep -rnwE 'any|interface\{\}' cmd internal --include='*.go'`，每一筆都要有註解或是 `json.RawMessage` 以外確實找不到型別的理由。

## 錯誤處理

- 預期內的失敗（子行程非零結束、輸入 JSON 不合法、逾時）一律回傳 `error`，不 `panic`。`panic` 只留給程式本身的錯誤，例如不可能到達的分支。
- 只處理你預期而且會處理的錯誤，用 `errors.Is`、`errors.As` 判斷，不比對 `err.Error()` 字串。不寫 `_ = f()` 吞掉錯誤；真的要忽略（例如 `defer` 裡的 `Close`），在旁邊註解原因。
- 往上傳時用 `fmt.Errorf("start claude: %w", err)` 包起來，保留原本的錯誤鏈。訊息寫這一層在做什麼，不重複下層已經說過的話。
- 自訂 sentinel error 或錯誤型別，只在有人會用 `errors.Is`／`errors.As` 分流處理時才加。不要為了讓結構看起來完整，先蓋一層「丟出再翻譯」的機制，門檻見 software-engineering-principles〈只做目前需求要的（YAGNI）〉。
- 會等待或阻塞的函式，第一個參數是 `ctx context.Context`，收到取消就停下來，回傳 `ctx.Err()`。子行程用 `exec.CommandContext` 啟動，context 一取消子行程就跟著結束。Floci 送 SIGTERM 之後 2 秒就 SIGKILL，所以最上層的 `Run` 要接 SIGTERM（`signal.NotifyContext`）並取消 context，不留孤兒行程。
- adapter 的 stderr 最後 8 KiB 會被 Floci 放進錯誤回應交給呼叫端。錯誤訊息不帶 prompt、訊息內容、token（見 security-hints）。log 的寫法照 logging-standards。

```go
var ErrCLIExited = errors.New("cli exited with non-zero status")

// Map a child-process failure to this package's own error.
if err := cmd.Wait(); err != nil {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return fmt.Errorf("%w: code %d", ErrCLIExited, exitErr.ExitCode())
	}
	return fmt.Errorf("wait for claude: %w", err)
}
```

## 註解與 doc comment

- 註解寫「為什麼」，不寫程式碼已經說了的「做什麼」。
- 公開（首字大寫）的函式、型別與每個套件都寫 doc comment，以名稱開頭：做什麼、不顯而易見的參數、回傳哪些 `errors.Is` 判斷得到的錯誤。改簽名時一起改 comment，名稱要對得上。
- 不留註解掉的程式碼，git 有歷史。
- 程式碼裡的所有文字（註解、doc comment、錯誤訊息、log 訊息、測試與子測試名稱）都用英文，註解怎麼寫、什麼內容不能進 repo 見 `.rulesync/rules/open-source.md`。

```go
// RunClaude starts claude -p and writes its output to w as ConverseStream events.
// When ctx is canceled it stops the child process and returns ctx.Err().
// If the child exits with a non-zero status, the returned error satisfies
// errors.Is(err, ErrCLIExited).
func RunClaude(ctx context.Context, w io.Writer, req Request, cliPath string) error
```

## 載入套件時不可以有副作用

套件層級（載入時就會執行的程式碼，包含 `init()` 與 `var x = f()` 的初始化）不可以：

- 呼叫外部 API 或雲端服務、讀 secret
- 啟動子行程、開檔案或網路連線
- 讀或寫環境變數（`os.Getenv`、`os.Setenv`）、讀 `os.Args`、宣告全域的 `flag`
- 建立或設定 logger（包含 `slog.SetDefault`）
- 啟動 goroutine
- 寫任何東西到 stdout 或 stderr：stdout 是協定通道，多一行就讓請求失敗

不寫 `init()`。允許的套件層級 `var` 只有不會再被改的值：`errors.New` 做的 sentinel error、`regexp.MustCompile` 的結果、查表用的 map。會被改的狀態（計數器、快取、「目前的 logger」）不放套件層級，放進 struct，由呼叫端建立並傳進來。

這些全部放進明確的初始化路徑：`cmd/agent-cli-adapters/main.go` 只有一行，呼叫 `internal/` 裡的 `Run(ctx, args, stdin, stdout, stderr)`；解析旗標、建立 logger 與各個協作者都在 `Run` 裡，再往下傳。其他套件不讀 `os.Args`、不自己建 logger。

載入時的副作用把「載入程式碼」跟「啟動程式」綁在一起：測試一載入套件就去讀環境變數、啟動子行程；設定在載入那一刻就凍結，測試用 `t.Setenv` 改已經來不及；多個 `init()` 的執行順序變成沒寫出來的依賴。

判準：在沒有網路、沒有憑證、PATH 上沒有 `claude` 與 `codex` 的環境，`go test ./...` 要能通過，而且載入套件時不發出任何請求、不啟動行程、不輸出任何東西。自查：`grep -rn 'func init()' cmd internal` 沒有結果。

## 依賴宣告

- 唯一的宣告來源是 `go.mod`（與它的 `go.sum`）。不新增第二份清單，也不用 `tools.go` 那種空白 import 的寫法。
- 標準庫優先。要加第三方 module 時，PR 描述寫標準庫缺什麼、為什麼不自己寫，門檻見 software-engineering-principles〈先用成熟方案〉。
- 加依賴：`go get <module>@<版本>`，再跑 `go mod tidy`，`go.mod` 與 `go.sum` 一起 commit。
- 開發工具（staticcheck）用 `go.mod` 的 `tool` 指令釘版本，用 `go tool staticcheck` 執行，不 `go install` 到全域。
- `go mod tidy -diff` 失敗，代表 `go.mod` 或 `go.sum` 跟程式碼用到的 import 不一致：跑 `go mod tidy`，把結果一起 commit。`go build` 預設不會自己改 `go.mod`，沒整理的話 CI 會直接失敗。

## 測試：該不該寫

先問一句：**刪掉這個測試，我寫的程式碼出 bug 時會不會沒人發現？** 不會的話，這個測試是雜訊。

測試驗的是你的程式碼在邊界上的行為：轉換、分支、錯誤處理、你定下的契約。不驗語言、標準庫或第三方套件有沒有照它的文件運作。

測試一律寫成 table-driven（一張表列出輸入與預期，用 `t.Run` 跑每一列）。需要暫存檔就用 `t.TempDir()`，需要環境變數就用 `t.Setenv`。注意：呼叫過 `t.Setenv` 的測試不能同時呼叫 `t.Parallel()`，否則會 panic。

### 決策樹

```
這個行為是你的程式碼實作的嗎？
├─ 不是（標準庫、第三方套件、薄包裝）→ 不寫
└─ 是 → 裡面有轉換、分支或錯誤處理嗎？
    ├─ 沒有（單純賦值、原樣傳遞）→ 不寫
    └─ 有 → 寫
        ├─ 轉換 → 斷言輸出的形狀與值
        ├─ 分支 → 每個分支各一列
        ├─ 錯誤處理 → 斷言 errors.Is／errors.As 判斷得到，並檢查帶出的資訊
        └─ 契約邊界 → 斷言不合法的值會被拒絕
```

JSON 用的 struct：

```
這個 struct 有自己的邏輯嗎？
├─ 沒有（只有欄位與 json tag）→ 不寫（既有的空洞測試刪掉）
└─ 有
    ├─ 自訂的 UnmarshalJSON／MarshalJSON → 測解析與輸出格式
    ├─ Validate 這類驗證方法 → 測驗證規則與跨欄位檢查
    └─ 建構函式裡的預設值邏輯 → 測預設值
```

### 不要寫的

- `encoding/json` 的內建行為：缺欄位得到零值、tag 改名後欄位對得上、plain struct 序列化再解析得回來。
- 沒有自訂邏輯的 struct 與錯誤型別：`err.Error() == "msg"`、欄位等於傳進去的值。
- 薄包裝與 type alias：被包的那個套件測一次就好，引用端不重測。引用端加了自己的邏輯時，只測加上去的那段。
- 標準庫的預設行為：`exec.Command` 會把參數傳給子行程、`slog` 的 JSON handler 輸出 JSON。

### 要寫的

```go
// Custom rule: messages must not be empty.
func TestParseRequest(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		wantErr error
	}{
		{"empty messages", `{"messages":[]}`, ErrNoMessages},
		{"valid", `{"messages":[{"role":"user","content":"hi"}]}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := ParseRequest(strings.NewReader(tt.input))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("ParseRequest() error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

// Error wrapping: a non-zero exit must become ErrCLIExited.
func TestRunClaude_NonZeroExit(t *testing.T) {
	cli := filepath.Join("testdata", "fake-claude-exit1.sh")
	err := RunClaude(context.Background(), io.Discard, validRequest(), cli)
	if !errors.Is(err, ErrCLIExited) {
		t.Fatalf("RunClaude() error = %v, want ErrCLIExited", err)
	}
}
```

另外三類各給一列就夠：分支（沒有 system 訊息時，輸出裡不帶系統提示）、轉換（CLI 的一行輸出變成哪個事件）、契約邊界（stop reason 只收列出來的值，未知的值被拒絕）。

### 替換到哪一層

| 測試對象 | 替換什麼 | 驗什麼 |
|---|---|---|
| 子命令的執行流程（`internal/claude`、`internal/codex` 這類） | 子行程：用 `testdata/` 裡的假 CLI，路徑明確傳進去 | 參數怎麼組、stdin 怎麼餵、輸出怎麼轉成事件、結束碼與取消怎麼對應成錯誤 |
| 事件轉換、解析這類純函式 | 不替換，直接餵輸入 | 輸出的形狀與順序 |
| 最上層的 `Run` | stdin、stdout、stderr 傳 `bytes.Buffer`，CLI 路徑指向假 CLI | 旗標解析、接線、stdout 只有事件、錯誤時的結束碼 |

- 邊界只有一個：子行程。在行程邊界換成假的可執行檔，不對每個協作者各定一個 interface 再手寫 mock。interface 要至少兩個真的會用到的實作才定，見 software-engineering-principles〈只做目前需求要的（YAGNI）〉。
- 協作者（CLI 路徑、`io.Writer`、logger、時間來源）從參數或 struct 欄位傳入。替換協作者的唯一辦法是在測試裡改套件層級的變數時（例如把 `var execCommand = exec.Command` 換掉），代表沒有接縫：先改設計，改成由 `Run` 建立再往下傳（見〈載入套件時不可以有副作用〉）。
- 不靠改 `PATH` 讓程式找到假 CLI；把假 CLI 的路徑當參數傳進去。
- **假 CLI 的輸出與行為要跟真的一樣。** stdout 的格式、錯誤時的結束碼與 stderr、收到 SIGTERM 時怎麼收尾，都照真實 CLI 實測的樣子寫，不憑想像。想像出來的假 CLI 讓單元測試全過，真實 CLI 卻走到另一條路，這種落差只有 acceptance 測試抓得到。

### 跑真實 CLI 的測試

放在檔案開頭帶 `//go:build acceptance` 的測試檔，用自己的 make target（名稱看 `make help`）跑，**不屬於 `make check`**。`go test` 與 CI 不跑真的 `claude`、`codex`，也不連網路。

- 沒帶 tag、卻用到真實 CLI 的測試，在沒有安裝 CLI 的 CI 會直接失敗。不要用 `t.Skip` 掩蓋，這種測試要補上 tag 或改成假 CLI。
- 真實 CLI 會用到登入憑證與額度：只用測試專用的帳號；測試輸出不印 token，也不複製憑證檔。
- 只檢查參數怎麼組、不需要真的 CLI 的測試不放這裡。

### 檢查型測試

把文件上的規則寫成測試（用 `go/parser` 與 `go/ast` 掃程式碼、比對兩個集合）時：

- **先斷言掃到東西。** 路徑寫錯、名稱填反時，掃描結果是空集合，「沒有違反」照樣通過。加一條斷言：掃到的檔案數或項目數大於零。比對集合的檢查要印出樣本數與失敗數，理由見 CLAUDE.md〈驗證信心的層級〉。
- **既有違反用 allowlist 記下來，清單只能刪不能加。** 再加一條測試：清單裡的項目已經修好卻沒刪時失敗，免得它之後掩護同一位置的新違反。
- **新增或修改「順序」「存在」這類斷言時，用突變測試證明它抓得到。** 把原始碼改壞，跑測試，再還原。綠燈不代表檢查有在跑。
  - `go test` 的快取依檔案內容判斷，改了原始碼就會重跑。懷疑結果是舊的，加 `-count=1` 強制重跑。
  - 還原之後用 `git diff` 確認工作區回到原狀，再繼續。

### 測試檔的組織

- 一個被測檔一個測試檔：`runner.go` 的測試是同目錄的 `runner_test.go`，檔名規則見 file-naming-conventions。
- 檔頭註解寫測什麼，以及哪些東西刻意不測、為什麼。
- 重複的建構寫成小 helper（`newTestRunner(t)`，第一行呼叫 `t.Helper()`）。

### 清理既有測試

刪掉這些：

- 只斷言欄位值等於輸入（struct）
- 只斷言沒有自訂邏輯的錯誤型別的 `Error()` 字串
- 測 `encoding/json` 的內建行為：缺欄位、型別、序列化再解析
- 重複被包套件那邊已經有的測試
- 測標準庫的預設行為

刪完之後 coverage 掉到門檻以下，代表那段程式碼只有空洞測試在碰。補一條測它真正行為的測試，或確認它沒有呼叫端之後把程式碼刪掉。

### 單元測試能證明到哪裡

單元測試全綠只證明邏輯對。假 CLI 全綠不代表真實 CLI 的行為相同；權限、冷啟動、真實 CLI 的輸出要怎麼驗，見 CLAUDE.md〈驗證信心的層級〉（來源是 `.rulesync/rules/overview.md`）與 acceptance 測試。

## 收尾清單

- [ ] 在 repo 根目錄跑 `make check` 全過，結束碼沒有被 pipe 吃掉
- [ ] 新程式碼有測試，coverage 門檻沒有調低
- [ ] 沒有新的 `any`，或每一個都有註解說明
- [ ] `//lint:ignore` 都帶檢查編號與原因
- [ ] 沒有 `init()`，套件層級沒有會被改的狀態；邏輯不在 `main.go`
- [ ] 預期內的失敗都回傳 `error`，用 `%w` 包過；會等待的函式收 `ctx`
- [ ] 新依賴已用 `go get` 加入、`go mod tidy` 乾淨，`go.mod` 與 `go.sum` 一起 commit
- [ ] 沒有只在測標準庫或 JSON 內建行為的測試
- [ ] 假 CLI 的行為抄自真實 CLI 的實測
- [ ] 用到真實 CLI 的測試都帶 `acceptance` tag
- [ ] 檢查型測試有「掃到東西」的斷言
