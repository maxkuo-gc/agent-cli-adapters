# 用真的 CLI 驗收

適用對象：要發版，或剛升級 Claude Code、Codex CLI 的開發者。需要會用 `go`、`git`，本機已經登入兩支 CLI。

這份文件涵蓋三件事：用 `make acceptance` 對真的 CLI 跑驗收測試、經過 Floci 用 boto3 跑一次完整流程，以及把驗收過的 CLI 版本記進 README。`go test` 用的是假的 CLI，CLI 升版後旗標、輸出格式與錯誤資訊的改變只有這裡抓得到（[`../spec/release.md`](../spec/release.md)〈CLI 升版之後〉）。

**注意：這份會用掉訂閱額度**，全部跑完大約十幾個短請求。

---

## 1. 準備

1. 確認兩支 CLI 都登入了，記下版本：

   ```bash
   claude --version
   codex --version
   claude auth status
   ```

2. 決定 Codex 要用哪個 `CODEX_HOME`。預設是 `~/.codex`；另外登入過一份專門測試用的，就把路徑設給 `AGENT_CLI_ADAPTERS_CODEX_HOME`。測試不會寫進這個資料夾。

3. 要換型號時設 `AGENT_CLI_ADAPTERS_CLAUDE_MODEL`（預設 `anthropic.claude-sonnet-5-5`）或 `AGENT_CLI_ADAPTERS_CODEX_MODEL`（預設 `openai.gpt-6-sol`）。

---

## 2. 跑 `make acceptance`

```bash
make acceptance
```

測試在 `internal/adapter/*/*_acceptance_test.go`，名稱都以 `TestAcceptance` 開頭。全部 `PASS` 才算通過。

| 測試 | 確認什麼 |
|---|---|
| `TestAcceptanceClaudeAnswers`、`TestAcceptanceCodexAnswers` | 系統提示有生效、有 `messageStop` 與 `metadata` |
| `TestAcceptance*RemembersHistory` | 多輪對話：第二輪答得出第一輪的數字 |
| `TestAcceptance*SendsHistoryAsMessages` | 真的 CLI 送給模型的請求裡，歷史是一則一則的訊息，角色、順序與文字都跟呼叫端給的一樣，沒有多出 assistant 訊息，長的歷史沒有被換成摘要（用本機的假伺服器，不用登入、不用額度） |
| `TestAcceptanceClaudeUnknownModel` | 不存在的型號分類成 `validation` |
| `TestAcceptance*SignedOut` | 空的設定資料夾分類成 `accessDenied`；Codex 在 5 秒內，沒有等完 401 的重試 |
| `TestAcceptanceCodexOffersNoTools` | 真的 Codex 送給模型的請求裡沒有任何工具，系統提示只有一份（用本機的假上游，不用登入、不用額度）。對照組：直接跑 `codex exec` 時請求裡有工具 |
| `TestAcceptanceCodexAnswersInsteadOfUsingTools` | 要它執行指令時照樣回文字，沒有卡住 |
| `TestAcceptance*ToolRoundTrip` | 呼叫端的工具跑完兩輪：第一輪一次回兩個以上的呼叫，第二輪的回答含每個結果的標記，沒有再呼叫工具，也沒有殘留的程序 |
| `TestAcceptance*RequiredTool` | `toolChoice` 是 `any`、`tool` 時，問跟工具無關的問題也會呼叫工具，而且沒有文字 |
| `TestAcceptanceClaudeLongToolName`、`TestAcceptanceCodexOffersOnlyCallerTools` | 64 個字元的工具名稱可以用；Codex 那一個同時確認請求裡只有呼叫端的工具 |
| `TestAcceptanceClaudeSendsOnlyCallerTools` | 請求帶工具時，使用者的 `CLAUDE.md` 與 MCP 伺服器不在真的 Claude Code 送出的請求裡（用本機的假伺服器）。對照組：直接跑 `claude` 時兩個都在 |
| `TestAcceptanceCodexTurnsOffMCPServers` | 對照組：直接開 app-server 時 `config.toml` 的標記檔 MCP 伺服器會啟動；經過轉接器則不會，`config.toml` 沒有被改 |

失敗時：

| 現象 | 先查什麼 |
|---|---|
| 所有測試都是 `accessDenied` | CLI 沒登入，或 `AGENT_CLI_ADAPTERS_CODEX_HOME` 指錯資料夾 |
| `exit code 1` 加上 `modelError` | 加 `-run <測試名> -v` 重跑，看 stderr；CLI 升版改了輸出格式時，對照 [`../spec/claude.md`](../spec/claude.md) 或 [`../spec/codex.md`](../spec/codex.md) 的〈輸出怎麼讀〉〈通知怎麼轉成事件〉 |
| `OffersNoTools` 列出了工具 | Codex 升版多了工具或換了欄位：用 `codex debug models` 看型號清單，把管那個工具的欄位加進 `internal/adapter/codex/catalog.go` |
| `OffersNoTools` 的對照組失敗 | Codex 換了請求的格式，這個測試已經驗不到東西，要改 `offeredTools` 怎麼讀 |
| `SendsHistoryAsMessages` 失敗，或 `ToolRoundTrip` 第二輪又呼叫工具、答案沒有標記 | CLI 讀不到重播的歷史，多半是格式變了：Claude Code 對照 [`../spec/claude.md`](../spec/claude.md)〈歷史怎麼交給 Claude Code〉，Codex 對照 [`../spec/codex.md`](../spec/codex.md)〈歷史怎麼交給 Codex〉 |
| `ToolRoundTrip` 只回一個呼叫 | 模型有時自己分兩輪，先重跑一次。Codex 的 log 有 `codex_raw_events_missing` 時，是這版拿掉了原始事件 |
| MCP 測試的對照組失敗 | Codex 不再在開 thread 時啟動 MCP 伺服器，這個測試已經驗不到東西，要換驗證方式 |
| 不存在的型號變成 `modelError` | CLI 改了錯誤文字或代碼，照新的輸出改〈失敗怎麼分類〉與測試 |

---

## 3. 經過 Floci 跑一次

這一步確認轉接器在 Floci 的 `cli` 後端底下能用：Floci 執行指令的方式、環境變數放行清單、boto3 收到的回應。Floci 2.7.0 起的正式版有 `cli` 後端，直接用它附的執行檔，不用自己編。

1. 編轉接器：

   ```bash
   make build
   ```

2. 下載 Floci 並核對 checksum。`darwin-arm64` 換成你的平台（`darwin-amd64`、`linux-amd64`、`linux-arm64`）：

   ```bash
   gh release download 2.7.0 -R floci-io/floci -p floci-aws-darwin-arm64 -p sha256sums.txt
   grep ' floci-aws-darwin-arm64$' sha256sums.txt | shasum -a 256 -c -
   chmod +x floci-aws-darwin-arm64
   ```

   印出 `floci-aws-darwin-arm64: OK` 才繼續。

3. 用 `cli` 後端啟動 Floci，`CLI_COMMAND` 是 `bin/agent-cli-adapters` 的絕對路徑：

   ```bash
   FLOCI_SERVICES_BEDROCK_RUNTIME_BACKEND=cli \
   FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_COMMAND=<repo>/bin/agent-cli-adapters \
   FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS=claude \
   ./floci-aws-darwin-arm64
   ```

   等 log 出現 `Listening on: http://127.0.0.1:4566`。

4. 另開一個終端機，在這個 repo 執行（需要 [uv](https://docs.astral.sh/uv/)，boto3 由腳本自己宣告）：

   ```bash
   scripts/acceptance/floci-converse.py --model-id us.anthropic.claude-sonnet-5-5-v1:0
   scripts/acceptance/floci-agents.py --model-id us.anthropic.claude-sonnet-5-5-v1:0
   ```

   第一支檢查六項：三種純文字對話，以及經過 Converse、ConverseStream、InvokeModel 的工具迴圈。第二支讓 Strands 的 agent 跑完工具迴圈，並用 LangChain 的 `with_structured_output` 拿一個物件。每一行都是 `ok`、結束碼 0 才算通過。

5. 停掉 Floci，把 `CLI_ARGS` 換成 `codex`（要用另一個 `CODEX_HOME` 時寫成 `codex,--codex-home,<資料夾>`）重新啟動，再跑一次。路徑有空白時只把值包進引號，例如 `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS="codex,--codex-home,$HOME/My Codex"`；整個 `"變數=值"` 包進引號的話，zsh 會把它當成指令名稱：

   ```bash
   scripts/acceptance/floci-converse.py --model-id openai.gpt-6-sol
   scripts/acceptance/floci-agents.py --model-id openai.gpt-6-sol
   ```

| 現象 | 原因 |
|---|---|
| `ServiceUnavailableException`，訊息提到 `was not found on PATH` | Floci 的 `PATH` 找不到 CLI；在轉接器的參數加 `--claude-path` 或 `--codex-path` |
| `AccessDeniedException` | Floci 執行時的 `HOME` 跟你登入 CLI 時不同，或指錯 `--codex-home` |
| `ValidationException`，訊息是 `cannot use model` | 你的訂閱用不了這個型號（例如較舊的型號），換一個型號 ID |
| `ValidationException`，訊息是 `does not name a current Claude model` | 型號 ID 在轉接器的退役清單裡，換一個目前的型號 ID |
| `ModelErrorException`，`stderr` 欄位有內容 | 轉接器沒有印錯誤事件就失敗了；讀 `stderr` 欄位，再用 `--debug` 重跑 |
| boto3 `ReadTimeoutError` | boto3 的讀取逾時比 Floci 的請求逾時短；腳本已經設成 330 秒，自己的程式也要調 |

---

## 4. 在容器裡跑一次

改了 `docker/Dockerfile`、換了 CLI 的版本，或 Floci 的 image 有變時做這一節。平台各跑一次：macOS（Apple 晶片）用 Podman、x86_64 用 Docker Desktop 或 Linux 的 Docker Engine，指令把 `docker` 換成 `podman` 即可。

驗收腳本在主機上跑，經過 4566 呼叫容器。Floci 官方的原生版 image 沒有 Python、`find`、`ps`，所以下面的檢查都不依賴容器裡的工具，原生版與 JVM 版都能照做。

1. 照 [`../guide/guide-container.md`](../guide/guide-container.md) 第 2 節用官方的 image build，三行版本都要印得出來。改了 `docker/Dockerfile` 時，JVM 版也 build 一個（指南第 1 節），兩種各跑一次。

2. 確認 image 裡沒有任何登入資料：

   ```bash
   docker create --name floci-files floci-cli
   docker export floci-files | tar -tf - | grep -cE '(^|/)(\.credentials|auth)\.json$'
   docker rm -v floci-files
   ```

   中間那行輸出 `0` 才算通過。

3. 用新的 volume 啟動（照指南第 3 節），還沒登入時先呼叫一次：

   ```bash
   scripts/acceptance/floci-converse.py --model-id us.anthropic.claude-sonnet-5-5-v1:0
   ```

   要看到 `AccessDeniedException`，訊息含 `CLAUDE_CONFIG_DIR=/app/cli-logins/claude claude auth login`。

4. 確認容器只掛了登入用的 volume，沒有掛主機的資料夾：

   ```bash
   docker inspect floci --format '{{range .Mounts}}{{.Type}} {{.Name}} {{.Destination}}{{"\n"}}{{end}}'
   ```

   只會列出 `volume floci-cli-logins /app/cli-logins`，以及 Floci 自己的 `/app/data`。

5. 照指南第 4 節登入兩支 CLI，再跑兩支腳本，每一行都要是 `ok`：

   ```bash
   scripts/acceptance/floci-converse.py --model-id us.anthropic.claude-sonnet-5-5-v1:0
   scripts/acceptance/floci-agents.py --model-id us.anthropic.claude-sonnet-5-5-v1:0
   ```

   改成 Codex 的 `CLI_ARGS` 重建容器後，用 `--model-id openai.gpt-6-sol` 再跑一次。

6. `docker rm -f floci`，用同一個 volume 重新啟動，不登入直接跑第 5 步：每一行都是 `ok`。

7. 逾時：用 `-e FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_REQUEST_TIMEOUT_SECONDS=2` 重建容器，加 `--expect-timeout` 跑驗收腳本：

   ```bash
   scripts/acceptance/floci-converse.py --model-id us.anthropic.claude-sonnet-5-5-v1:0 --expect-timeout
   ```

   印出 `timeout: ok (ModelTimeoutException after ...)` 才算通過。5 秒後 `docker top floci | grep -cE 'claude|codex'` 印出 `0`。

   **不要用第 5 步的指令驗逾時**：那幾個請求很短，常常 2 秒內就回答完，沒有觸發逾時也照樣每行 `ok`，等於什麼都沒驗。`--expect-timeout` 改請模型寫一篇 600 字的故事，一定超過 2 秒。macOS 的 Podman 上，三次都在約 3 秒時拿到 `ModelTimeoutException`；同樣的設定跑一般的檢查，兩次裡有一次第一個請求在 2 秒內就完成了。

---

## 5. 記錄驗收過的版本

兩份 README 的〈Install〉／〈安裝〉段落各記一行驗收過的 CLI 版本，在同一個 PR 改。
