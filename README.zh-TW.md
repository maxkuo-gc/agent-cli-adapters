# agent-cli-adapters

[![Release](https://img.shields.io/github/v/release/maxkuo-gc/agent-cli-adapters)](https://github.com/maxkuo-gc/agent-cli-adapters/releases/latest)
[![License](https://img.shields.io/github/license/maxkuo-gc/agent-cli-adapters)](./LICENSE)
[![Go](https://img.shields.io/github/go-mod/go-version/maxkuo-gc/agent-cli-adapters)](./go.mod)

[English](./README.md) | 繁體中文

讓寫程式用的 CLI 回答 Bedrock Converse 請求的轉接器。一支 Go 執行檔，每支 CLI 一個子指令：

```text
agent-cli-adapters claude   # Claude Code CLI
agent-cli-adapters codex    # Codex CLI
```

[Floci](https://github.com/floci-io/floci)（本機的 AWS 模擬器）的 Bedrock Runtime `cli` 後端，每個請求執行這支程式一次：從 stdin 交出請求，從 stdout 讀回 ConverseStream 事件。用 boto3 這類 SDK 呼叫 Bedrock 的程式，把 endpoint 指到 Floci，就能用你已經登入的 Claude 或 ChatGPT 訂閱回答。協定以 Floci 的 Bedrock Runtime 文件〈[CLI Backend](https://github.com/floci-io/floci/blob/main/docs/services/bedrock-runtime.md#cli-backend)〉為準。Floci 也會把 InvokeModel 與 InvokeModelWithResponseStream 的 body 轉成 Converse 呼叫，所以這兩個也能用：Anthropic Claude Messages 格式的 body 用 `claude`，`openai.*` 型號 ID 的 OpenAI Chat Completions 格式用 `codex`。

**狀態：** 已發布，最新版本見 [Releases](https://github.com/maxkuo-gc/agent-cli-adapters/releases)。Floci 2.7.0 起有 `cli` 後端，2.6.0 以前的版本沒有。轉接器回答純文字對話（系統提示、多輪歷史、串流），也支援[工具](#工具)，所以用 Strands、LangChain 寫的 agent 可以直接用。帶圖片、文件、`outputConfig` 或延伸思考的請求會回 `ValidationException`。

## 安裝

支援 macOS 與 Linux 的 amd64、arm64。用 `curl` 或 `gh release download` 從 [Releases](https://github.com/maxkuo-gc/agent-cli-adapters/releases) 下載你的平台的壓縮檔，把執行檔放進 `PATH`：

```bash
tar -xzf agent-cli-adapters_<版本號>_darwin_arm64.tar.gz agent-cli-adapters
install -m 0755 agent-cli-adapters /usr/local/bin/
agent-cli-adapters --version
```

用瀏覽器下載的執行檔，macOS 第一次執行時會擋下來。改用 `curl` 下載，或執行 `xattr -d com.apple.quarantine agent-cli-adapters`。

驗收過的版本：Claude Code 2.1.337、codex-cli 0.170.0（[驗收步驟](./docs/runbook/runbook-acceptance.md)）。

同一台電腦上還要裝好並登入 CLI 本身：[Claude Code](https://docs.anthropic.com/en/docs/claude-code)（`claude auth login`）或 [Codex CLI](https://github.com/openai/codex)（`codex login`）。

## 搭配 Floci

在自己的電腦上執行 Floci（原生執行檔、JAR 或開發模式都可以；指令在 Floci 所在的地方執行；用容器跑見〈[用容器跑](#用容器跑)〉），設定：

```bash
export FLOCI_SERVICES_BEDROCK_RUNTIME_BACKEND=cli
export FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_COMMAND=/usr/local/bin/agent-cli-adapters
export FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS=claude        # 或 codex
```

Floci 用逗號切開 `CLI_ARGS`，例如 `codex,--codex-home,/path/to/codex-home`。SDK 的讀取逾時要設得比 Floci 的請求逾時（預設 300 秒）長；boto3 預設 60 秒就放棄並重試，會多開一次 CLI。例如：

```python
import boto3
from botocore.config import Config

client = boto3.client(
    "bedrock-runtime",
    endpoint_url="http://localhost:4566",
    region_name="us-east-1",
    aws_access_key_id="test",  # EXAMPLE: Floci does not check credentials
    aws_secret_access_key="test",  # EXAMPLE
    # 比 Floci 的請求逾時長，而且不重試，免得多開一次 CLI。
    config=Config(read_timeout=330, retries={"total_max_attempts": 1}),
)
response = client.converse(
    modelId="us.anthropic.claude-sonnet-5-5-v1:0",  # with codex: openai.gpt-6-sol
    messages=[{"role": "user", "content": [{"text": "Say hi in one word."}]}],
)
print(response["output"]["message"]["content"][0]["text"])
```

每個請求的型號 ID 會換算成一個 CLI 型號。轉接器照下面的順序找，用第一個對上的：

1. `--model <名稱>`：不管型號 ID 是什麼，每個請求都用這個 CLI 型號，也接受 `sonnet` 這類別名。
2. `--model-map <檔案>` 裡的規則。
3. 內建的換算：

   | 子指令 | 型號 ID | CLI 型號 |
   |---|---|---|
   | `claude` | `us.anthropic.claude-sonnet-5-5-v1:0`（Bedrock 的寫法，可帶任何跨區前綴或寫成 ARN） | `claude-sonnet-5-5` |
   | `claude` | `claude-opus-5-5` | `claude-opus-5-5` |
   | `codex` | `openai.gpt-6-sol`（這個專案的約定，Bedrock 上沒有 Codex 的型號 ID） | `gpt-6-sol` |

   `claude` 收所有 Claude 的型號 ID，只擋已退役的型號，例如 Sonnet 4.5、Opus 4.1 與 Claude 3 系列。比轉接器新的型號照原樣交給 Claude Code。退役清單在 [`docs/spec/protocol.md`](./docs/spec/protocol.md)。
4. `--default-model <名稱>`。

都對不上的型號 ID 回 `ValidationException`，不啟動 CLI。已退役的 Claude 型號 ID 也一樣，例如 `us.anthropic.claude-sonnet-4-5-20250929-v1:0`：轉接器不會自己找另一個型號來回答。真的要回答，就在 `--model-map` 加規則，或設 `--default-model`。對照規則或 `--default-model` 選了不是型號 ID 指的那個 CLI 型號時，轉接器在 stderr 記一筆 warn 的 `model_substituted`，帶 `model_id` 與 `cli_model`。`--model` 是明確指定每個請求都用的型號，不記。

`--model-map` 的檔案是一個 JSON 物件，從型號 ID 對到 CLI 型號。key 以 `*` 結尾時是前綴。key 會跟收到的型號 ID 原文比，也跟只去掉 ARN 前綴、以及去掉 ARN 前綴與跨區前綴（`us.`、`us-gov.`、`eu.`、`apac.`、`jp.`、`au.`、`ca.`、`global.`）之後的型號 ID 比。完全相同的 key 優先於任何前綴，前綴之間取最長的；一樣長時取字母順序在前的：

```json
{
  "anthropic.claude-sonnet-4-5-20250929-v1:0": "claude-sonnet-5-5",
  "anthropic.claude-3*": "haiku",
  "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/EXAMPLE": "opus"
}
```

應用程式推論設定檔的 ARN 裡沒有型號名稱，所以 Floci 另外送 `profileModelIds`：設定檔裡每個型號的型號 ID，照設定檔的順序。這時轉接器換算第一個，但先多一步：key 對得上設定檔 ARN 的規則（整個 ARN、最後一個 `/` 之後的 ID，或兩者的前綴）排在 `--model` 之後，優先於其他所有規則。沒有這種規則時，第一個型號 ID 照上面的順序走對照規則、內建的換算、`--default-model`。這時 `model_substituted` 多帶 `profile_model_id`，`model_id` 仍是設定檔 ARN。第一個型號 ID 都對不上時回錯誤，訊息寫出那個型號 ID 與設定檔。沒有 `profileModelIds` 的請求照舊用型號 ID 換算。

注意：在這之前，`claude` 子指令會把任何 `anthropic.claude-*` 的型號 ID 直接交給 Claude Code。現在已退役型號的 ID 會失敗，要加規則或 `--default-model` 才會回答；其他型號 ID 與 `--model` 照舊。

| 參數 | 子指令 | 意思 |
|---|---|---|
| `--model` | 兩個 | 每個請求都用這個 CLI 型號 |
| `--model-map` | 兩個 | 型號 ID 對照規則的 JSON 檔，優先於內建的換算 |
| `--default-model` | 兩個 | 沒有其他規則對上時用的 CLI 型號；預設是拒絕請求 |
| `--claude-path`、`--codex-path` | 各自 | CLI 執行檔的路徑，預設在 `PATH` 找 |
| `--claude-config-dir` | `claude` | 絕對路徑，設成 `CLAUDE_CONFIG_DIR` |
| `--codex-home` | `codex` | 絕對路徑，設成 `CODEX_HOME`，預設 `$HOME/.codex` |
| `--debug` | 兩個 | log 降到 debug，並把 CLI 的 stderr 轉到 stderr |

### 工具

在 `toolConfig` 定義工具，寫法跟 Bedrock 一樣。模型決定要呼叫哪些，轉接器把呼叫回給你的程式、`stopReason` 是 `tool_use`，由你的程式執行，再把結果送回來。轉接器與 CLI 都不執行工具。

- 兩支 CLI 都可以在一個回應裡回好幾個呼叫。由模型決定，有時會分成兩輪。
- `toolChoice` 的 `any` 與 `tool` 是用系統提示要求的，因為兩支 CLI 都沒辦法強制。模型沒照做時，請求會回 `ModelErrorException`。
- 不支援：`systemTool`、`strict: true`，以及 `toolResult` 裡的圖片與文件。
- 經過 Floci 2.7.0，用 Strands 與 LangChain（`with_structured_output`）驗過完整的工具迴圈。

轉接器關掉了哪些東西：

- Claude Code 執行時沒有它自己的工具，不讀設定檔，不載入你的 MCP 伺服器與 plugin，也不保存對話。請求帶工具時，轉接器會另外啟動一支自己的小 MCP 伺服器，只負責列出那些工具。
- Codex 執行時用唯讀 sandbox，沒有它自己的工具，thread 不保存。轉接器會讀你的 `config.toml`，但不會寫入，並關掉裡面每一個 MCP 伺服器；讀不到或解析不了就不執行。
- 有兩樣東西關不掉，模型看得到，回答裡就可能出現。Claude Code 每個請求都會附上你帳號的 email 與基本的系統資訊；Codex 會附上你全域的 `AGENTS.md`，不想送的話，用 `--codex-home` 指到另一個登入過、沒有這個檔的資料夾。
- 兩支 CLI 都收不到 `ANTHROPIC_API_KEY`、`OPENAI_API_KEY`，也收不到 `PATH`、`HOME`、`USER`、`LOGNAME`、`LANG`、`LC_*`、`TMPDIR`、`TZ` 以外的變數，所以用的是你的訂閱登入。

錯誤會以 Bedrock 的錯誤回傳：沒有登入是 `AccessDeniedException`，額度用完是 `ThrottlingException`，型號不存在或輸入太長是 `ValidationException`，CLI 沒有安裝是 `ServiceUnavailableException`。

## 用容器跑

`docker/Dockerfile` 會 build 出一個 image，裡面有 Floci、轉接器、Claude Code 與 Codex CLI，給你在自己的電腦上用 Docker 或 Podman 跑。image 以 Floci 官方發布的 image 為底，兩支 CLI 在容器裡各登入一次，登入資料留在 named volume：

```bash
docker build -f docker/Dockerfile --build-arg FLOCI_IMAGE=docker.io/floci/floci:2.7.0 -t floci-cli .
docker volume create floci-cli-logins
docker run -d --name floci -p 127.0.0.1:4566:4566 -v floci-cli-logins:/app/cli-logins floci-cli
docker exec -it -u 1001 floci claude auth login
```

用 Codex、用 Podman、改從原始碼 build Floci 的 JVM image，以及常見問題，見 [`docs/guide/guide-container.md`](./docs/guide/guide-container.md)。

## 使用範圍

- 給一個人在自己的電腦上開發用，搭配 Floci 的原生執行檔、開發模式，或用這個 repo 的 `docker/Dockerfile` build 的容器。
- 用的是 CLI 本身的訂閱登入。CI、共用的 runner 或多人共用一個訂閱，請改用 Floci 的 `proxy` 後端配 API key；一個訂閱供多人使用違反 Anthropic 與 OpenAI 的條款。
- 這個專案跟 Anthropic、OpenAI、Amazon Web Services 無關，不是它們的官方專案。Claude Code、Codex、Amazon Bedrock 是各自公司的商標，這裡只用來說明相容性。

## 開發

需要：Go（版本見 `go.mod`）、`make`、`git`、`shellcheck`、Node.js（`make rulesync-check` 用 `npx`）。

```bash
make install   # 下載依賴，啟用 .githooks/
make help      # 所有指令
make check     # 提交前跑，CI 跑同一組
```

`make check` 包含 gofmt、`go vet`、staticcheck（版本鎖在 `go.mod` 的 `tool`）、`go mod tidy` 一致性、`go test -race` 加整體覆蓋率門檻，以及金鑰掃描、shellcheck、AI 設定與文件格式的檢查。

## 目錄

```text
.
├── CLAUDE.md                 # 由 .rulesync/rules/overview.md 產生，不要直接改
├── CONTEXT.md                # 網域詞彙
├── LICENSE                   # MIT
├── Makefile                  # 所有指令的入口，make help 看清單
├── go.mod                    # Go 版本、依賴與工具（staticcheck）
├── .rulesync/                # AI 規則與 skill 唯一的來源
├── .githooks/pre-commit      # 文件治理（make install 會啟用）
├── .github/workflows/        # ci.yml：PR 與合併後的檢查；release.yml：手動發版、附執行檔
├── .goreleaser.yaml          # macOS 與 Linux 的發版壓縮檔
├── docker/Dockerfile         # Floci 加上轉接器與兩支 CLI 的 image
├── docs/
│   ├── PRD/                  # 需求：這次要做什麼、怎樣算完成
│   ├── spec/                 # 現況：系統現在怎麼運作
│   ├── adr/                  # 決策：當時為什麼這樣選
│   ├── runbook/              # 步驟：照著做就能完成一件事
│   ├── guide/                # 指南：某個角色讀完建立能力
│   └── reports/              # 報告：一次調查或量測的結論
└── scripts/                  # 文件治理與金鑰掃描腳本
```

程式碼放在 `cmd/agent-cli-adapters/`（只有一行 `main`）與 `internal/`，測試與被測的程式放在一起，假的 CLI 放在 `testdata/`。

## 開發流程

新功能走 PRD → spec → 實作 → 對齊，四步各有一支 skill：

```text
想法 -[create-prd]-> PRD -[prd-to-spec]-> spec 掛施工標籤 -> 實作 -[align-spec]-> 拔標籤、PRD 封存
```

分支是兩層：功能分支 squash 進 `dev`，`dev` 用 merge commit 進 `main`，再手動打 tag。完整規則見 `CLAUDE.md` 與 [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md)。

程式碼裡的文字（註解、錯誤訊息、log）一律英文，README 有中英兩份，PRD、spec、ADR 用中文；規則見 `.rulesync/rules/open-source.md`。

## 授權

MIT，見 [`LICENSE`](./LICENSE)。
