---
root: true
targets: ["*"]
description: "專案的 AI 協作總則：文件權威順序、開發流程、驗證層級、分支與提交規則、文件地圖"
globs: ["**/*"]
---
<!-- 這份由 rulesync 從 .rulesync/rules/overview.md 產生。要改請改那份，再跑 make rulesync；直接改 CLAUDE.md 會被蓋掉，CI 也會擋。 -->

# CLAUDE.md

**agent-cli-adapters**：讓寫程式用的 CLI（Claude Code、Codex，之後加 Gemini CLI、Cursor 等）回答 Bedrock Converse 請求的轉接器。一支 Go 執行檔，每支 CLI 一個子指令；Floci 的 `cli` 後端每個請求執行它一次，從 stdin 交出請求、從 stdout 讀回 ConverseStream 事件。協定由 Floci 定義，這個 repo 只實作轉接器，Floci 那一層（Java）不在這裡。專案介紹與開發流程見 [`README.md`](./README.md)；動手前先讀 [`CONTEXT.md`](./CONTEXT.md) 建立網域詞彙，用容易歧義的詞之前先對照它的 `_Avoid_` 清單。

## 文件權威順序

- **系統現況以 `docs/spec/` 為準。** 每份 spec 固定三節（核心名詞定義／系統行為與約束／相依與資料合約），子標題不編號，引用時寫標題名稱。
- **任何文件與實際程式碼或設定衝突時，以程式碼與設定為準**，然後回頭修文件。
- `docs/PRD/` 是當次需求與驗收條件，`docs/adr/` 是決策當時的理由。兩者都是歷史記載：裡面提到的檔案路徑可能已經不存在，不要照著去找。
- **不要讀 `docs/PRD/__ARCHIVED__/`**，除非使用者明確要你看已封存的需求。進行中的需求只看 `docs/PRD/` 根目錄。
- 文件只描述現況。敘述不成立就直接改掉，**不要用「保留原文、上方加註推翻」的疊層寫法**：疊久了同一主題會有好幾段互相矛盾的敘述並存，照字面做就會做錯。

## 開發新需求：PRD → spec → 實作 → 對齊

新功能一律走這個循環，不要直接改程式，也不要另開一份隨手的規格文件。bug fix 與 refactor 不走。

```
想法 -[create-prd]-> PRD（草稿→已確認） -[prd-to-spec]-> spec 掛施工標籤 -> 實作 -[align-spec]-> 拔標籤、PRD 標已實作並封存
```

1. `create-prd`：把需求問成標準 PRD，寫進 `docs/PRD/`，狀態留在「草稿」，提出者確認後才改「已確認」。
2. `prd-to-spec`：已確認的 PRD 寫進 `docs/spec/`（一個功能領域一份），還沒做的行為掛 `` `[待實作: YYYY-MM-DD-slug]` ``。
3. 實作、測試、驗證，見 `development-workflow` skill。
4. `align-spec`：核對實作與 spec，拔掉做完的標籤（不符時以實作為準改 spec），PRD 標「已實作」並 `git mv` 進 `docs/PRD/__ARCHIVED__/`。

## 驗證信心的層級

`go test` 用假的 CLI（`testdata/` 裡的假執行檔），印的是我們以為 CLI 會印的東西，所以**全綠只證明轉接器照我們的假設運作，不證明真的 `claude`、`codex` 也這樣輸出**。CLI 升版常常無聲地改旗標與輸出格式。改動牽涉 CLI 的旗標、輸出解析、錯誤分類或協定時，要對真的 CLI 跑一次驗收，並且接上 Floci 的 `cli` 後端打一次真實的 Converse 與 ConverseStream 請求，才算驗證完成。

量一個觀測點得到的結論，不要直接套到其他點上：同一個函式的不同出口、同一個設定的不同環境，行為可能不一樣。寫比對兩個集合的檢查時，一定要同時印出樣本數與失敗數；兩邊都是空集合時差集也是空的，看起來跟「完全一致」一模一樣。

## 分支、commit、PR

- **預設分支是 `dev`。** 功能分支從 `dev` 開，PR 回 `dev`（squash merge）。`dev` → `main` 是 release PR，一律用 merge commit，步驟見 [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md)。
- commit 照 `conventional-commits` skill：英文、祈使句。stage 時列出路徑，不要 `git add -A`。commit 前跑 `make check`。
- PR 標題與描述用 `generate-pr-message` skill。一個功能拆成好幾支互相疊著的 PR 時，照 [`docs/runbook/runbook-stacked-prs.md`](./docs/runbook/runbook-stacked-prs.md)。
- release PR、changelog 這類「一個變更一句話」的清單用 `change-summary` skill。
- 長命分支合併 `dev` 前後，檢查 git 不會報衝突的撞號（ADR 編號、索引表的列），見 `development-workflow`〈合併前檢查會靜默撞號的東西〉。

## 寫文件

| 內容 | 放哪 | 用哪支 skill |
|---|---|---|
| 這次要做什麼、怎樣算完成 | `docs/PRD/` | `create-prd` |
| 系統現在怎麼運作 | `docs/spec/` | `prd-to-spec`、`align-spec` |
| 為什麼這樣選 | `docs/adr/` | `adr-madr` |
| 照著做就能完成一件事 | `docs/runbook/` | `runbook` |
| 某個角色讀完建立能力 | `docs/guide/` | `runbook` |
| 一次調查、量測、比較的結果 | `docs/reports/` | `report` |
| 網域詞彙與用語邊界 | `CONTEXT.md` | |

- 中文照 `zh-tw-natural-writing` 寫。書面文件不用 emoji，要強調就用粗體或「注意：」「關鍵：」開頭。
- 報告是歷史紀錄，結論被推翻時在檔頭追加「後續進度」，原文留著。
- 一個設計決定同時寫在 PRD、spec、ADR 時，改了決定就把每份受影響的文件從頭逐句重讀。只 grep 舊關鍵字會漏掉措辭不精確、影響範圍漏列這類不含舊詞的地方。

## AI 規則與 skill

- **`.rulesync/` 是唯一的來源。** `CLAUDE.md`、`.claude/rules/`、`.claude/skills/`、`.cursor/` 都由 `make rulesync` 產生，直接改會被蓋掉，CI 的 `rulesync-check` 也會擋。
- rulesync 會刪掉 `.claude/skills/` 裡沒有來源的 skill。個人用、不屬於這個專案的 skill 放 `~/.claude/skills/`。
- 寫或改 CLAUDE.md、rule、skill 時用 `writing-agent-instructions` skill。

## 文件地圖

| 需要什麼 | 去哪找 |
|---|---|
| 專案介紹、開發流程、指令 | `README.md`、`make help` |
| 網域詞彙 | `CONTEXT.md` |
| 轉接器要遵守的協定（外部，Floci 定義） | Floci repo 的 `docs/services/bedrock-runtime.md`〈CLI Backend〉，還在 floci-io/floci#10593 |
| 進行中的需求 | `docs/PRD/` |
| 系統現況規格 | `docs/spec/` |
| 架構決策 | `docs/adr/` |
| 操作步驟（真的 CLI 驗收、發版、stacked PR） | `docs/runbook/` |
| 用容器跑 Floci 與轉接器 | `docs/guide/guide-container.md` |
| 角色指南 | `docs/guide/` |
| 調查與量測報告 | `docs/reports/` |
| 協作慣例（溝通、執行、授權邊界） | `.rulesync/rules/working-agreements.md`（產生 `.claude/rules/working-agreements.md`） |
| 開源規則（用什麼語言、註解怎麼寫、什麼不能進 repo） | `.rulesync/rules/open-source.md`（產生 `.claude/rules/open-source.md`） |
| 這份文件的來源 | `.rulesync/rules/overview.md`，改完跑 `make rulesync` |
