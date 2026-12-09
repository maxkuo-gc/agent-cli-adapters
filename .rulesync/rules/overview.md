---
root: true
targets: ["*"]
description: "專案的 AI 協作總則：文件權威順序、開發流程、驗證層級、分支與提交規則、文件地圖"
globs: ["**/*"]
---
<!-- 這份由 rulesync 從 .rulesync/rules/overview.md 產生。要改請改那份，再跑 make rulesync；直接改 CLAUDE.md 會被蓋掉，CI 也會擋。 -->

# CLAUDE.md

<!-- 開新專案時填：專案名稱與一句話定位、誰負責什麼。填完刪掉這行註解。 -->
**<專案名稱>**：<一句話講這個專案做什麼、給誰用>。專案介紹與開發流程見 [`README.md`](./README.md)；動手前先讀 [`CONTEXT.md`](./CONTEXT.md) 建立網域詞彙，用容易歧義的詞之前先對照它的 `_Avoid_` 清單。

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

<!-- 開新專案時檢查：沒有部署環境或外部服務的專案（例如函式庫、本機工具），刪掉前兩段與表格，只留最後一段。 -->

單元測試會 mock 掉外部服務、SDK 與資料庫，所以**權限、SDK 內部行為、冷啟動、網路設定這類問題只有真的部署、打真實請求才看得到**。改動牽涉這些時，測試全過不代表能上線，要在部署環境打一次真實請求才算驗證完成。

注意：**用個人帳號的 CLI 手動驗證會給出假通過。** 個人身分通常是管理員，服務用的是自己的角色。CLI 全過只證明「設定對了」，不證明「服務有權限這樣呼叫」；少一條權限的症狀常常是每個請求都 5xx，看起來像下游壞了。

另外三種「功能看起來正常、設定檢查乾淨、資源狀態健康」的陷阱，各要靠不同的東西抓：

| 要抓什麼 | 靠什麼 |
|---|---|
| 預設值不對（某個選項的預設只支援英文、只開了一半的功能） | 跟參考實作或官方文件**逐欄位比對設定** |
| 權限不足 | **走服務自己身分的真實請求** |
| 規則類設定有一條寫錯 | 跑**完整的測試矩陣**，不要抽樣 |

量一個觀測點得到的結論，不要直接套到其他點上：同一個函式的不同出口、同一個設定的不同環境，行為可能不一樣。寫比對兩個集合的檢查時，一定要同時印出樣本數與失敗數；兩邊都是空集合時差集也是空的，看起來跟「完全一致」一模一樣。

## 分支、commit、PR

- **預設分支是 `dev`。** 功能分支從 `dev` 開，PR 回 `dev`（squash merge）。`dev` → `main` 是 release PR，一律用 merge commit，步驟見 [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md)。
- commit 照 `conventional-commits` skill：英文、祈使句。stage 時列出路徑，不要 `git add -A`。commit 前跑 `make check`。
- PR 標題與描述用 `generate-pr-message` skill。一個功能拆成好幾支互相疊著的 PR 時，照 [`docs/runbook/runbook-stacked-prs.md`](./docs/runbook/runbook-stacked-prs.md)。
- release PR、changelog 這類「一個變更一句話」的清單用 `change-summary` skill。
- 長命分支合併 `dev` 前後，檢查 git 不會報衝突的撞號（migration revision、ADR 編號、索引表的列），見 `development-workflow`〈合併前檢查會靜默撞號的東西〉。
<!-- 開新專案時填：git 作者 email 的規定（例如公司網域），沒有就刪掉這行註解。 -->

## 上線與環境

<!-- 開新專案時填：有哪些環境（例如本機、測試、預發、正式）、怎麼部署、新功能上線要誰同意。沒有部署環境的專案刪掉這一節。 -->

| 項目 | 值 |
|---|---|
| 環境 | <本機／測試／預發／正式，各自的用途> |
| 部署方式 | <誰部署、用什麼部署、部署 runbook 的路徑> |
| 新功能要誰同意才打開 | <利害關係人> |

變更類型與功能開關的規則見 `development-workflow`〈什麼要包功能開關、什麼部署就生效〉。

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

<!-- 開新專案時填：每加一份重要文件就在這裡加一列，讓人與 agent 從「需要什麼」找到「去哪裡」。要改這張表就改 .rulesync/rules/overview.md。 -->

| 需要什麼 | 去哪找 |
|---|---|
| 專案介紹、開發流程、指令 | `README.md`、`make help` |
| 網域詞彙 | `CONTEXT.md` |
| 進行中的需求 | `docs/PRD/` |
| 系統現況規格 | `docs/spec/` |
| 架構決策 | `docs/adr/` |
| 操作步驟（發版、stacked PR） | `docs/runbook/` |
| 角色指南 | `docs/guide/` |
| 調查與量測報告 | `docs/reports/` |
| 協作慣例（溝通、執行、授權邊界） | `.rulesync/rules/working-agreements.md`（產生 `.claude/rules/working-agreements.md`） |
| 這份文件的來源 | `.rulesync/rules/overview.md`，改完跑 `make rulesync` |
