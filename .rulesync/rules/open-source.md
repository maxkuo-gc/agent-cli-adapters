---
root: false
targets: ["*"]
description: "開源規則：程式碼與文件用什麼語言、註解怎麼寫、哪些內容絕不能進 repo 或公開留言"
globs: ["**/*"]
---
# 開源規則

這個 repo 會公開。**commit 進來的每一行、PR 描述、issue 與 review 留言，都當成全世界看得到來寫**；git 歷史裡的東西刪不乾淨，寫進去就當作已經公開。

## 語言

| 內容 | 語言 |
|---|---|
| 程式碼裡的文字：註解、godoc、錯誤訊息、log 訊息與欄位、測試與子測試名稱、指令的 help 與輸出 | 英文 |
| commit message、PR 標題與描述、issue 與 review 留言 | 英文 |
| `README.md` | 英文，是預設的那一份 |
| `README.zh-TW.md` | 中文，內容跟 `README.md` 一致 |
| PRD、spec、ADR、報告、runbook、`CONTEXT.md`、`.rulesync/` 底下的規則與 skill | 中文，照 `zh-tw-natural-writing` |

- 兩份 README 開頭互相連結。**改一份就在同一個 PR 改另一份**，不要留到之後補。
- 錯誤訊息會經過 Floci 回到全世界的呼叫端，用英文、講清楚哪裡不對與怎麼修，不夾帶內部用語。
- 從 engineering-template 帶進來的 `Makefile`、`scripts/`、`.github/` 註解目前是中文，公開前一次翻成英文。在那之前修改這些檔案時，沿用檔案原本的語言，不要一個檔案裡中英混雜。

## 註解怎麼寫

- **exported 的識別字都要有 godoc**，第一個字是識別字本身（`// Run reads ...`）。
- **寫「為什麼」與限制，不寫「做什麼」**。程式看得出來的事不用註解；要寫的是協定的要求、CLI 的怪行為、不這樣寫會壞在哪裡。
- **記錄 CLI 的實測行為時寫出 CLI 與版本**，例如 `// claude 2.1.337 prints the init line before reading stdin.`。CLI 升版時才知道要重新確認哪幾條。
- 引用外部規格時附公開的連結（AWS API reference、CLI 的官方文件、Floci 的文件），不要長篇轉述。
- 不寫：
  - 被註解掉的程式碼。
  - 沒有 issue 編號的 `TODO`。要留就寫 `TODO(#12): ...`，並且真的開那張 issue。
  - 變更歷史：「修正了…」「原本是…」「為了 PR #… 加的」。這些是 git 的事，寫在 commit message。
  - 對話、會議、聊天紀錄或 AI 助手的引用（「如討論的」「依照 Claude 的建議」）。
  - 作者名字、emoji。

## 絕不能出現的內容

以下內容不能出現在任何 commit 的檔案、commit message、PR、issue 或留言裡：

- **客戶與內部專案的名稱**，以及只有內部看得懂的代號。需要舉例時用 `example`、`acme` 這類通用名稱。公司名稱只放在刻意要放的地方（授權條款的著作權人、README 的維護者），不出現在程式碼、測試資料與範例裡。
- **個人資訊**：寫在檔案裡的真實姓名、email、電話、帳號 ID。GitHub 帳號只在需要指派或致謝時使用。commit 的作者資訊用平常的 git 設定，不另外處理。
- **本機與內部環境的資訊**：絕對路徑（`/Users/...`、`/home/...`）、主機名稱、內網網址、私有 repo 或內部文件（Slack、Confluence、雲端硬碟）的連結。
- **憑證**：token、API key、cookie、`auth.json` 或 CLI 設定資料夾的內容。範例值一律用明顯的假值，並讓那一行帶 `EXAMPLE` 字樣。
- **真實的對話與輸出**：從自己帳號錄下來的 CLI 輸出，裡面有 session id、帳號或組織資訊、工作目錄、提示詞與回答。`testdata/` 能手寫就手寫；真的要用錄下來的輸出，先把這些全部換成假值。
- **沒有公開的量測數據、額度與成本**，以及內部報告的內容。

## 借用其他程式碼

- **沒有開源的程式碼不能複製進來**，包括我們自己公司內部的專案。可以參考做法與踩過的坑，用自己的話與自己的寫法重寫，註解也重寫，不要整段搬。
- 開源的第三方程式碼：先確認授權相容，保留原本的授權聲明，並在註解寫明出處的公開連結。
- Floci 的協定以 Floci 的文件為準，連結過去，不要整份複製進來。

## 商標與使用範圍

- Anthropic、OpenAI、AWS 等名稱只用來說明相容性（「works with Claude Code」），不用它們的 logo。README 要寫明這個專案跟這些公司無關、不是官方專案。
- 不加任何讓別人共用一個訂閱的功能，例如對外開 port、轉送其他人的請求。轉接器只被同一台電腦上的 Floci 當成子程序執行。

## 自動檢查與手動把關

- `make hygiene-check`（`make check` 與 CI 都會跑）掃金鑰、本機絕對路徑與 email。誤判時讓那一行帶 `EXAMPLE` 字樣。
- 客戶名稱與內部代號沒辦法寫進公開的檢查清單。每個人把自己要擋的詞寫在 repo 根目錄的 `.hygiene-private-terms`（一行一個詞，已經在 `.gitignore` 裡，不會被 commit），`make hygiene-check` 會一起掃。
- 送 PR 前自己看一次 diff，特別是 `testdata/`、註解與文件。
