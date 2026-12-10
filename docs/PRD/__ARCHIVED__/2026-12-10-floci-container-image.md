---
status: "已實作"
---

# PRD: 在容器裡跑 Floci 與轉接器

## 1. 背景與目標
- 痛點：Floci 最常見的跑法是容器（Docker、Podman、compose），但 `cli` 後端在 **Floci 所在的環境** 執行指令。官方 image 沒有 `agent-cli-adapters`、`claude`、`codex`，Floci 啟動時就因為找不到指令而停下。v0.1.1 只能在本機直接跑 Floci 的 jar。
- 痛點：容器拿不到主機的登入。macOS 的 Claude Code 登入在鑰匙圈，Linux 容器讀不到；把 Codex 的 `auth.json` 複製進去，刷新 token 時主機那份會被登出。
- 目標：提供一份 Dockerfile 範例，以 Floci 的 JVM image 為底，裝進 Linux 版的 `agent-cli-adapters`、Claude Code 與 Codex CLI，使用者在自己的電腦 build。
- 目標：兩支 CLI 在容器裡各登入一次，登入資料存在 named volume，刪掉容器重建也不用再登入。
- 目標：一份使用指南，從 build、登入、啟動到用 boto3 呼叫，照著做就能用。
- 成功的樣子：在 macOS（Apple 晶片，Podman）與 Windows 的 WSL2（x86_64，Docker Desktop）上照指南 build 與登入，boto3 的 `converse` 與 `converse_stream` 經過容器裡的 Floci，用 Claude Code 與 Codex 都回答成功；刪掉容器、用同一個 volume 重建後，不用登入就能回答。

## 2. 非目標
- 不發布現成的 image，也不放上任何 registry：不重新散布 Claude Code，也不維護 image 的發版。使用者自己 build。
- 不支援 Testcontainers、共用的伺服器或 CI。一個訂閱給多人或自動化共用違反 Anthropic 與 OpenAI 的條款，這類情境繼續用 Floci 的 `proxy` 後端配 API key。
- 不使用主機的登入：不把主機的 `~/.claude`、`~/.codex` 掛進容器，不複製 `auth.json`，不讀鑰匙圈。
- 不改轉接器的程式。實測發現容器裡的登入非改程式不可時，先回頭改這份 PRD。
- 不做以 Floci 原生 image（`ubi9-micro`）為底的版本。
- 不改 Floci。
- 不把登入資料、token 或任何憑證寫進 image 的任何一層。

## 3. 需求邏輯

| 當前狀態 (Given) | 觸發條件 (When) | 系統行為 (Then) | 錯誤處理 (Fallback) |
| :--- | :--- | :--- | :--- |
| 使用者有這個 repo 與一個含 `cli` 後端的 Floci JVM image（Floci 合併前用 floci-io/floci#10593 的分支自己 build） | 用 Dockerfile build，build 引數指定 Floci image、Claude Code 與 Codex CLI 的版本 | 多階段 build：先用 Go 從 repo 原始碼編出 Linux 版的轉接器（版本號由 build 引數寫進），再以 Floci image 為底，從官方來源裝兩支 CLI；三支程式都在 `PATH` 上，uid 1001 可以執行 | 任一個下載失敗或校驗不符：build 失敗，不產生 image |
| 沒有指定 CLI 版本 | build | 用 Dockerfile 預設的版本，預設值釘在最近一次驗收過的版本 | 無 |
| image 已經 build | 用指南的指令啟動容器，掛一個 named volume 到登入資料夾 | image 預設 `cli` 後端指向轉接器，參數帶上 volume 裡的設定資料夾（`--claude-config-dir`、`--codex-home`）；Floci 照常以 uid 1001 執行 | volume 的權限不讓 uid 1001 寫入：Floci 的請求回 CLI 的錯誤，指南寫明怎麼修 |
| 容器在跑、CLI 還沒登入 | 呼叫 Converse | 回 `AccessDeniedException`，訊息寫出登入指令與設定資料夾 | 無 |
| 容器在跑 | 使用者照指南用 `docker exec -it -u 1001` 在容器裡登入 Claude Code，或用 `codex login --device-auth` 登入 Codex | 登入資料只寫進 volume 裡的設定資料夾，檔案擁有者是 uid 1001 | 用 root 登入（沒帶 `-u 1001`）：Floci 讀不到登入資料，回 `AccessDeniedException`；指南寫明要帶 `-u 1001` |
| 已經登入 | 刪掉容器，用同一個 volume 重建 | 不用再登入就能回答 | 無 |
| 要從 Claude Code 換成 Codex | 用另一組 `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS` 重建容器 | 換成 `codex` 子指令，兩支 CLI 的登入都保留在同一個 volume | 無 |
| Floci 的請求逾時或呼叫端斷線 | Floci 結束轉接器 | 容器裡不留下任何 CLI 程序，行為與本機相同 | 無 |
| 同時有多個請求 | Floci 並行執行多支轉接器（預設最多 4 支） | 各支 CLI 共用 volume 裡的同一份登入 | 刷新 token 時互搶的風險與本機相同，指南寫明 |
| CLI 出了新版 | 用新的版本引數重新 build | 新 image 用新版 CLI，volume 裡的登入照用 | 新版 CLI 不認舊的登入資料：照未登入處理，重新登入 |

## 4. 影響範圍
- 範例：`docker/Dockerfile`（新）、`.dockerignore`（新）
- 文件：`docs/guide/guide-container.md`（新，使用指南）、`README.md` 與 `README.zh-TW.md`（〈Use with Floci〉加上容器的連結，「Docker 之後另外做」的說法改掉）、`docs/runbook/runbook-acceptance.md`（加容器的驗收步驟）
- 規格：`docs/spec/container.md`（新：image 的內容、路徑、使用者、預設參數、登入資料的位置）
- 程式：不改

## 5. 驗收條件
- [x] 在 macOS（Apple 晶片）上用 Podman、在 Windows 的 WSL2（x86_64）上用 Docker Desktop 各 build 成功；兩邊都在容器裡以 uid 1001 執行 `agent-cli-adapters --version`、`claude --version`、`codex --version`，都印出版本。
- [x] image 的檔案系統與每一層都沒有 `.credentials.json`、`auth.json` 或任何 token。
- [x] 容器啟動、CLI 還沒登入時，`scripts/acceptance/floci-converse.py` 收到 `AccessDeniedException`，訊息含 `claude auth login`（Codex 是 `codex login`）與 volume 裡的設定資料夾。
- [x] 照指南在容器裡登入兩支 CLI 之後，`scripts/acceptance/floci-converse.py` 對 `claude` 與 `codex` 各跑一次，三項都通過。至少在一個平台完整跑過；另一個平台至少跑過 build、未登入的 `AccessDeniedException` 與 `claude` 的一次成功呼叫。
- [x] 刪掉容器、用同一個 volume 重建後，不再登入，`floci-converse.py` 對 `claude` 仍然通過。
- [x] 主機的 `~/.claude` 與 `~/.codex` 在整個驗收前後內容不變。
- [x] 一個請求進行中把 Floci 的請求逾時設成很短（例如 2 秒）讓它逾時，逾時後 5 秒內容器裡沒有 `claude` 程序。
- [x] 指南從 build 到第一次成功呼叫的每一個指令，都照著執行過一次。

實作進度（2026-12-10）：macOS（Apple 晶片）的 Podman 上，兩支 CLI 的整條路都驗過：在容器裡登入（Claude Code 貼授權碼、Codex 用 `--device-auth`）、經過 Floci 的 `floci-converse.py` 對 `claude` 與 `codex` 三項都通過、重建容器不用重登、2 秒逾時後沒有殘留程序、指南第 5 節的範例原樣執行成功；要 Codex 執行指令時，turn 裡沒有任何執行指令的項目，回答文字、沒有卡住。WSL2 的 Docker Desktop（x86_64）上驗到 build、image 內容、volume 擁有者與沒登入的 `AccessDeniedException`。x86_64 的 Linux（Ubuntu 26.04、Docker Engine 29.10.0）上照指南從頭做一次：從 Floci 原始碼 build、build 轉接器的 image 並印出三行版本、image 裡沒有登入檔案、沒登入時的 `AccessDeniedException`、在容器裡登入兩支 CLI、`floci-converse.py` 對 `claude` 與 `codex` 三項都通過、重建容器不用重登、2 秒逾時約 3.0 秒觸發且之後沒有殘留程序、指南第 5 節的範例從主機原樣執行成功。主機的 `~/.claude`、`~/.codex` 用容器的掛載確認：只掛了登入用的 named volume 與 Floci 的資料 volume。指南第 6 節的換 CLI 照做過；移除登入資料那一列沒有執行，因為提出者要保留登入。

## 6. 開放問題
- 無。驗收平台：macOS 的 Podman（arm64），以及 Windows WSL2 的 Docker Desktop（amd64，build 與沒登入的檢查）與 x86_64 Linux 的 Docker Engine（amd64，登入後的整條路）。
- 2026-12-10 在 WSL2 的 Docker Desktop（x86_64）以 `eclipse-temurin:25-jre-noble`（Floci JVM image 的底）實測，以下可行：Claude Code 官方安裝腳本可以指定版本（`2.1.337`），裝出單一執行檔；Codex 用 GitHub Release 的 `codex-x86_64-unknown-linux-musl.tar.gz`（0.170.0），SHA-256 可以釘在 Dockerfile；兩支 CLI 與轉接器放在 `/usr/local/bin`，uid 1001 都能執行；新建的 named volume 沿用 image 裡掛載點的擁有者（1001:0）；沒登入時兩個子指令都在約 1 秒內回 `accessDenied`，Codex 的 app-server 與唯讀 sandbox 在容器裡能開 thread；CLI 寫的檔案都落在 volume 裡、擁有者是 uid 1001；結束後沒有殘留的 CLI 程序。
- 在容器裡登入（`claude auth login`、`codex login --device-auth`，提出者本人操作）與登入後的回答，在 Mac 的 Podman 與 x86_64 Linux 的 Docker Engine 上都實測過，見〈驗收條件〉的實作進度。
