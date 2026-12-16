# 容器 image

這份負責 `docker/Dockerfile` 做出來的 image：裡面有什麼、從哪裡來、檔案放在哪、用哪個使用者執行、預設參數，以及 CLI 的登入資料存在哪裡。

不負責轉接器本身的行為（[`protocol.md`](./protocol.md)、[`claude.md`](./claude.md)、[`codex.md`](./codex.md)），也不負責 Floci 的 image（Floci 的 `docker/` 目錄）。怎麼 build、怎麼登入、怎麼啟動的步驟在 [`../guide/guide-container.md`](../guide/guide-container.md)。

## 1. 核心名詞定義

| 名詞 | 英文對照 | 系統定義與範疇 |
|---|---|---|
| Floci 基底 image | `floci_base_image` | Dockerfile 的 `FLOCI_IMAGE` build 引數指定的 image，必須含 `cli` 後端。Floci 官方發布的原生版與從 Floci 原始碼 build 的 JVM 版都驗證過 |
| 轉接器 image | `adapter_image` | 用 `docker/Dockerfile` 以 Floci 基底 image 為底 build 出來的 image |
| 登入資料夾 | `login_dir` | image 裡的 `/app/cli-logins`，掛一個 named volume，兩支 CLI 的設定與登入資料都在這裡 |
| 容器使用者 | `container_user` | uid 1001、主要群組 0，Floci 的 entrypoint 降權後用這個身分執行 Floci 與它啟動的轉接器 |

## 2. 系統行為與約束

### image 裡有什麼

| 路徑 | 內容 | 來源 |
|---|---|---|
| `/usr/local/bin/agent-cli-adapters` | 轉接器，靜態連結 | 第一階段用 Go 從 build context 的原始碼編，版本號由 `ADAPTER_VERSION` build 引數寫進（預設 `dev`） |
| `/usr/local/bin/claude` | Claude Code CLI，單一執行檔 | 第二階段用 Claude Code 官方安裝腳本（`https://claude.ai/install.sh`）裝 `CLAUDE_CODE_VERSION` 指定的版本，用 Dockerfile 裡寫死的 SHA-256 核對（值是官方 `manifest.json` 的 checksum），再複製出來 |
| `/usr/local/bin/codex` | Codex CLI，靜態連結的 musl 版 | 第二階段從 `github.com/openai/codex` 的 Release 下載 `codex-<架構>-unknown-linux-musl.tar.gz`，用 Dockerfile 裡寫死的 SHA-256 核對 |
| `/app/cli-logins/claude`、`/app/cli-logins/codex` | 空資料夾，擁有者 1001:0，權限 0700（上一層 `/app/cli-logins` 是 0755，只看得到這兩個名稱） | 第二階段建好再複製過來 |

| `/etc/ssl/certs/ca-certificates.crt` | 系統的 CA 憑證 | 第二階段 Ubuntu 的 `ca-certificates` 套件，蓋掉基底 image 的同名檔案 |

其他檔案都來自 Floci 基底 image，Dockerfile 不改。

*  **最後一階段只有 `COPY`、`ENV`、`VOLUME`**：不執行任何指令，所以不依賴基底 image 裡有沒有 shell 或套件管理工具。
*  **CA 憑證是給 Codex 用的**：Codex 用系統的 CA 憑證連 HTTPS，Floci 官方的原生版 image（以 `ubi9-micro` 為底）裡一個都沒有，少了它 Codex 的每個請求都是 `modelError`。Claude Code 自己帶了一份，不受影響（2.7.0 的 arm64 image 實測）。基底 image 加過自己的 CA（例如公司的代理伺服器）時會被這份蓋掉，要在 build 完之後再加一次。
*  **不放任何登入資料**：image 的任何一層都**不得（MUST NOT）** 含 `.credentials.json`、`auth.json`、token 或 API key。登入只在容器執行後發生，寫進登入資料夾的 volume。
*  **CLI 的版本與 SHA-256 寫死**：沒給 build 引數時用 Dockerfile 的預設版本，預設值是最近一次驗收過的版本。換版本時要一起換兩支 CLI 各兩個架構的 SHA-256，對不上 build 就失敗。
*  **其他來源沒有釘死**：`golang:1.27`、`ubuntu:24.04` 這兩個建置用的 image 與 apt 套件跟著上游更新，Floci 基底 image 由使用者自己 build。

| build 引數 | 預設 | 作用 |
|---|---|---|
| `FLOCI_IMAGE` | 沒有，必填 | Floci 基底 image |
| `ADAPTER_VERSION` | `dev` | 寫進轉接器的版本號 |
| `CLAUDE_CODE_VERSION` | `2.1.337` | Claude Code 的版本 |
| `CODEX_VERSION` | `0.170.0` | Codex CLI 的版本 |
| `CLAUDE_CODE_SHA256_AMD64`、`CLAUDE_CODE_SHA256_ARM64` | 2.1.337 的值 | 兩個架構的 Claude Code 執行檔 SHA-256 |
| `CODEX_SHA256_AMD64`、`CODEX_SHA256_ARM64` | 0.170.0 的值 | 兩個架構的 Codex 壓縮檔 SHA-256 |

### 預設怎麼啟動

image 設好下面的環境變數，沿用 Floci 基底 image 的 entrypoint 與指令。

| 環境變數 | 值 | 給誰用 |
|---|---|---|
| `FLOCI_SERVICES_BEDROCK_RUNTIME_BACKEND` | `cli` | Floci |
| `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_COMMAND` | `/usr/local/bin/agent-cli-adapters` | Floci |
| `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS` | `claude,--claude-config-dir,/app/cli-logins/claude` | Floci。改用 Codex 時，啟動容器時設成 `codex,--codex-home,/app/cli-logins/codex` |
| `CLAUDE_CONFIG_DIR` | `/app/cli-logins/claude` | 在容器裡手動執行的 `claude`，例如登入 |
| `CODEX_HOME` | `/app/cli-logins/codex` | 在容器裡手動執行的 `codex`，例如登入 |
| `DISABLE_AUTOUPDATER` | `1` | 在容器裡手動執行的 `claude`：不要自己下載新版，版本由 image 決定 |

Floci 只把 `PATH`、`HOME` 這類固定的環境變數轉傳給轉接器（[`protocol.md`](./protocol.md)〈子程序的環境變數〉），所以後三個變數到不了轉接器。轉接器靠 `CLI_ARGS` 裡的 `--claude-config-dir`、`--codex-home` 找登入資料夾，兩邊指向同一個地方。

### 登入資料存在哪

`/app/cli-logins` 宣告成 volume。使用者用 named volume 掛上去，刪掉容器重建時登入還在。新建的 named volume 沿用 image 裡這個資料夾的擁有者 1001:0（WSL2 的 Docker Desktop、Linux 的 Docker Engine 與 macOS 的 Podman 實測）與權限。

| 資料夾 | 內容 |
|---|---|
| `/app/cli-logins/claude` | Claude Code 的設定（含 `.claude.json`）與登入資料 |
| `/app/cli-logins/codex` | Codex 的 `CODEX_HOME`：登入資料、`config.toml`（預設沒有，所以沒有 MCP 伺服器）、Codex 自己的狀態資料庫 |

*  **登入要用 uid 1001**：`docker exec` 預設用 root。用 root 登入的話，寫出來的檔案 uid 1001 讀不到，Floci 的請求會回 `AccessDeniedException`。
*  **不用主機的登入**：image 與指南都不把主機的 `~/.claude`、`~/.codex` 掛進容器。macOS 的 Claude Code 登入在鑰匙圈，Linux 容器讀不到；複製 Codex 的 `auth.json`，刷新 token 時主機那份會被登出。
*  **登入資料是明文檔案**：能操作 Docker 的人都讀得到 volume 的內容。這個 image 只給一個人在自己的電腦上用。

### 架構

image 跟著 build 的平台：Apple 晶片上是 linux/arm64，x86_64 上是 linux/amd64。Claude Code 安裝腳本自己判斷架構，Dockerfile 依 `TARGETARCH` 選對應的 SHA-256；Codex 依 `TARGETARCH` 選 `aarch64` 或 `x86_64` 的壓縮檔與對應的 SHA-256。其他架構 build 失敗。

## 3. 相依與資料合約

### Floci 基底 image

*  **需要什麼**：含 `cli` 後端的 Floci（2.7.0 起的正式版；2026-12-11 合進 Floci 的 `main`），以 uid 1001 執行 Floci，`HOME` 是 `/app`
*  **怎麼取得**：原生版直接用官方發布的 `docker.io/floci/floci:<版本>`。JVM 版 Floci 沒有發布，從 Floci 原始碼用它的 `docker/Dockerfile` build；它在容器裡跑 Maven，沒有設定 Java 的記憶體上限：約 5.8 GiB 的 Podman VM 會 `OutOfMemoryError`，加 `--env MAVEN_OPTS=-Xmx4g` 或改用 `docker/Dockerfile.jvm-package` 包本機編譯的結果都能過（macOS 的 Podman 實測），約 15.5 GiB 的 Docker Desktop 不用調
*  **兩種的差別**：原生版沒有 Python、AWS CLI、`find` 與 `ps`；轉接器與兩支 CLI 都不需要它們
*  **驗證過的**：2.7.0 的官方原生版（macOS 的 Podman，arm64；WSL2 的 Docker Desktop，x86_64）與 JVM 版（macOS 的 Podman，arm64），兩支 CLI 都跑過一般對話與工具迴圈。在官方原生版的容器裡登入兩支 CLI，是在 WSL2 的 Docker Desktop 上驗的。較早的 Floci 只驗過 JVM 版：`main` 的 `cb78d038b`，用它的 `docker/Dockerfile`（x86_64 Linux 的 Docker Engine）。合併前的 PR 分支 `45085fa94` 驗證過 `docker/Dockerfile`（WSL2 的 Docker Desktop 與 x86_64 Linux 的 Docker Engine）與 `docker/Dockerfile.jvm-package`（macOS 的 Podman，Floci 先在本機編譯）。JVM 版都以 `eclipse-temurin:25-jre-noble` 為底
