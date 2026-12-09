# engineering-template

開新專案用的起點。裡面沒有程式碼，只有一套已經接好的開發流程：

- **文件治理**：PRD → spec → 實作 → 對齊的循環、ADR、runbook、調查報告，各有範本、寫作規範與檢查腳本
- **AI 協作規則**：`CLAUDE.md`、協作慣例與 27 支 skill，用 rulesync 從同一份來源產生給 Claude Code 與 Cursor
- **品質關卡與 CI/CD**：`make check` 一條指令跑完所有檢查、依路徑觸發的 CI、合併後重跑、手動發版 workflow

工具鏈以 Python 3.12＋uv＋ruff＋mypy＋pytest 為例。程式碼放進 `src/<套件>/` 與 `tests/` 之後，檢查會自動涵蓋它們。

## 開新專案

1. 從範本建 repo 並 clone：

   ```bash
   gh repo create <owner>/<名稱> --private --template maxkuo-gc/engineering-template --clone
   cd <名稱>
   ```

2. 安裝依賴並啟用 git hook：

   ```bash
   make install
   ```

3. 填待填的地方。只改來源，不要改 `CLAUDE.md`、`.claude/`、`.cursor/`（那些是產生的副本）：

   ```bash
   grep -rn "開新專案時" --exclude-dir=.git --exclude-dir=.venv --exclude-dir=.claude --exclude-dir=.cursor --exclude=CLAUDE.md .
   ```

   主要是 `pyproject.toml` 的專案名稱、`.rulesync/rules/overview.md`（產生 `CLAUDE.md`）、`.rulesync/rules/working-agreements.md`、`CONTEXT.md`。這份 `README.md` 也要改寫成新專案的介紹，範本的說明不用留，需要時回範本 repo 看。改了專案名稱要重鎖：

   ```bash
   uv lock
   ```

4. 刪掉用不到的 skill。以下幾支依專案型態決定：

   | skill | 不需要的情況 |
   |---|---|
   | `llm-agent-development`、`fix-agent-bug` | 不是 LLM agent 專案 |
   | `python-fastapi-development` | 不是 Web API |
   | `database-design-management` | 沒有關聯式資料庫 |
   | `md-to-pdf`、`slide-svg` | 不產出 PDF 或簡報圖。`slide-svg` 需要 macOS、Chrome 與 PowerPoint，而且跟個人的 `~/.claude/skills/slide-svg` 同名，兩份會分頭演進，用個人版就刪掉專案這份 |

   刪完重產：

   ```bash
   rm -r .rulesync/skills/<名稱>
   make rulesync
   ```

   其他 skill 對它的引用都是條件式的，例如「動關聯式資料庫照 `database-design-management`」，專案用不到那個情境就不會走到，不用清。

5. 把所有改動加進暫存區、跑 `make check`，全綠就做第一個 commit 並推上 `main`。初始化的這一個 commit 直接進 `main`，之後都走 PR：

   ```bash
   make rulesync
   git add -A
   make check
   git commit -m "chore: initialize from engineering-template" && git push
   ```

   `rulesync-check` 比對的是工作區與暫存區，所以要先 `git add` 再跑 `make check`。

6. 建 `dev` 並設成預設分支，之後開 PR 的 base 預設就是 `dev`：

   ```bash
   git switch -c dev && git push -u origin dev
   gh repo edit --default-branch dev
   ```

7. GitHub 設定：

   ```bash
   gh repo edit --enable-squash-merge --enable-merge-commit --enable-rebase-merge=false --delete-branch-on-merge
   gh api -X PATCH "repos/{owner}/{repo}" -f squash_merge_commit_title=PR_TITLE -f squash_merge_commit_message=PR_BODY
   ```

   第二行讓 squash 進 `dev` 的 commit 一律用 PR 標題。不設的話，GitHub 對只有一個 commit 的 PR 會改用 commit 標題，`dev` 上會混著兩種格式。

   要擋住沒過 CI 的合併，在 `dev` 與 `main` 的 branch protection（或 ruleset）把 `ci-ok` 設成必要檢查。私有 repo 能不能設 branch protection 依 GitHub 方案而定。

8. 放進第一支程式碼時，照 `pyproject.toml` 裡 `[tool.uv]` 的註解把專案改成可安裝。

## 目錄

```text
.
├── CLAUDE.md                 # 由 .rulesync/rules/overview.md 產生，不要直接改
├── CONTEXT.md                # 網域詞彙
├── Makefile                  # 所有指令的入口，make help 看清單
├── pyproject.toml            # 依賴與 ruff／mypy／pytest／coverage 設定
├── .rulesync/                # AI 規則與 skill 唯一的來源
│   ├── rules/                #   overview.md → CLAUDE.md；其他 → .claude/rules/、.cursor/rules/
│   └── skills/               #   → .claude/skills/、.cursor/skills/
├── .githooks/pre-commit      # 文件治理（make install 會啟用）
├── .github/
│   ├── workflows/ci.yml      # PR 與合併後的檢查
│   ├── workflows/release.yml # 手動打 tag 與 GitHub Release
│   └── pull_request_template.md
├── docs/
│   ├── PRD/                  # 需求：這次要做什麼、怎樣算完成
│   ├── spec/                 # 現況：系統現在怎麼運作
│   ├── adr/                  # 決策：當時為什麼這樣選
│   ├── runbook/              # 步驟：照著做就能完成一件事
│   ├── guide/                # 指南：某個角色讀完建立能力
│   └── reports/              # 報告：一次調查或量測的結論
└── scripts/                  # 文件治理與金鑰掃描腳本
```

## 開發流程

新功能走 PRD → spec → 實作 → 對齊，四步各有一支 skill：

```
想法 -[create-prd]-> PRD -[prd-to-spec]-> spec 掛施工標籤 -> 實作 -[align-spec]-> 拔標籤、PRD 封存
```

分支是兩層：功能分支 squash 進 `dev`，`dev` 用 merge commit 進 `main`，再手動打 tag。完整規則見 `CLAUDE.md`、`development-workflow` skill 與 [`docs/runbook/runbook-release.md`](./docs/runbook/runbook-release.md)。

## 指令

| 指令 | 做什麼 |
|---|---|
| `make install` | `uv sync` 並啟用 `.githooks/` |
| `make format` | ruff 自動修正與排版 |
| `make check` | CI 會跑的全部檢查，項目見 `Makefile` 的 `check` target |
| `make rulesync` | 從 `.rulesync/` 重產 `CLAUDE.md`、`.claude/`、`.cursor/` |
| `make docs` | 重產 PRD、spec、ADR 的看板；PRD 已實作的施工標籤會被拔掉，被改到的 spec 要自己 `git add` |
| `make shellcheck` | 檢查 `scripts/` 與 `.githooks/` 的 shell |

## CI/CD

| workflow | 觸發 | 做什麼 |
|---|---|---|
| `ci.yml` | 任何 PR（含 stacked PR 中間那幾支） | 依改動的路徑跑 python、docs、agent-config、shell 檢查，金鑰掃描每次都跑；`ci-ok` 彙總結果 |
| `ci.yml` | push 到 `dev`／`main` | 全部重跑。PR 的 CI 跑在舊的 base 上，合併後的組合只有這次驗得到 |
| `release.yml` | 手動 | 檢查版號、在 `main` 的 HEAD 建 tag 與 GitHub Release；可以先試算 |

部署流程依專案而定，範本沒有放。要加的話另寫一份 workflow 與部署 runbook。

## Skill 一覽

| 類別 | skill | 用途 |
|---|---|---|
| 文件治理 | `create-prd` | 把想法問成 PRD |
| | `prd-to-spec` | 已確認的 PRD 寫進 spec、掛施工標籤 |
| | `align-spec` | 開發完收尾；spec 的寫作規範 |
| | `adr-madr` | 架構決策記錄 |
| | `runbook` | 步驟書與角色指南 |
| | `report` | 調查、量測、比較報告 |
| 開發流程 | `development-workflow` | 從任務到 PR 的流程與完成定義 |
| | `conventional-commits` | commit 格式與拆分 |
| | `generate-pr-message` | PR 標題與描述 |
| | `change-summary` | release PR、changelog 的一句話清單 |
| | `handoff` | context 快滿時寫交接文件 |
| | `writing-agent-instructions` | 寫 CLAUDE.md、rule、skill |
| 工程原則 | `software-engineering-principles` | 設計與實作的判斷準則 |
| | `design-pattern-selection` | 從已出現的問題反查該用哪個 pattern、該不該用 |
| | `performance-engineering` | 效能面向的評估 |
| | `security-hints` | 安全準則 |
| Python | `code-quality-standards` | 測試決策、lint、型別、coverage |
| | `logging-standards` | 結構化 log |
| | `file-naming-conventions` | 檔案與目錄命名 |
| | `python-fastapi-development` | FastAPI 服務的結構與約束 |
| | `database-design-management` | SQLAlchemy／Alembic 與 schema 變更 |
| 寫作與工具 | `zh-tw-natural-writing` | 把中文寫得像台灣人寫的 |
| | `mermaid-and-timestamp-standards` | Mermaid 圖與時間格式 |
| | `md-to-pdf` | Markdown 轉交付用的 A4 PDF |
| | `slide-svg` | 簡報用的 SVG 圖 |
| LLM agent | `llm-agent-development` | agent 的 prompt、工具與評測 |
| | `fix-agent-bug` | 有人回報 agent 答錯時的修復流程 |

## 維護這個範本

- 改 skill 或規則只改 `.rulesync/`，跑 `make rulesync` 後把產出一起 commit。寫法見 `writing-agent-instructions`。
- 範本本身也走 dev → main：在功能分支改、PR 回 `dev`，累積一批再發版。**範本 repo 的預設分支要維持 `main`**：`--template` 只會帶預設分支過去，設成 `dev` 的話新專案只有 `dev`，上面的步驟與 `release.yml` 的 `ref: main` 都會對不上。
- 從專案回饋到範本的東西，要先拿掉專案專屬的名稱、帳號與路徑。
