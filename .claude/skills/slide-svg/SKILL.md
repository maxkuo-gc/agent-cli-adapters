---
name: slide-svg
description: >-
  畫要貼進 PowerPoint 的簡報 SVG 圖（流程圖、架構圖、示意圖、時間軸、甘特與時間組成、數據圖），或修改既有的簡報圖、處理 SVG 在
  PowerPoint 裡出現缺字方框時使用。含低飽和商務色盤、共用元件函式庫
  svgkit、交付前自動檢查、白底預覽與整頁模擬、轉外框工具，以及提案前對照的做法清單。使用者說「畫一張簡報圖」「這頁要一張圖」「SVG 貼進
  PowerPoint 變方框」時套用。不適用於 Markdown 文件裡的圖（用
  mermaid-and-timestamp-standards）、網頁上的互動圖表，或產生整份 .pptx。
---
# 簡報 SVG 繪圖

產出：**去背 SVG**（貼進 PowerPoint）＋**透明 2x PNG**（備用），由一支 Python 產生器產生。使用者自己排 PowerPoint，而且會直接在 SVG 上改字。

這份 skill 的來源是 `.rulesync/skills/slide-svg/`；`.claude/` 等目錄底下是 rulesync 產生的副本，改規則只改來源那份，改完跑 `make rulesync`。以下的 `<skill 目錄>` 指執行時用的那份（例如 `.claude/skills/slide-svg`）。

這是專案內的副本，跟使用者的個人 skill `~/.claude/skills/slide-svg` 同名、分頭演進。同一台機器兩份並存時以專案需要為準：在這個專案畫圖照這一份的規則與工具；新的否決規則寫進這份的 `reference/lessons.md`（見〈跟使用者協作〉），不寫進個人版。

## 先讀

| 檔案 | 什麼時候讀 |
|---|---|
| `reference/lessons.md` | **每次提案前、回報前**。逐條對照的做法清單 |
| `reference/patterns.md` | 決定圖型時。要講的東西對到哪種圖、看哪個範例 |
| `reference/style.md` | 畫的時候。色盤、字型、字級、元件、版面、用詞的完整規則 |
| `examples/` | `gen-components*.py` 是 svgkit 寫法範例，`*.png` 是它們的白底預覽；內容都是虛構的示意 |
| 簡報資料夾裡的規格（如有） | 版面風格與「本簡報顏色意思」表（**每次畫圖前都要讀**，沒有就建一張，見 style.md〈色彩〉）；逐頁內容檔通常很大，**只讀要畫的那一頁**（例：`grep -n "^## 第 7 頁"` 找到位置再讀那一段） |

**簡報規格和這份 skill 說法不同時**：簡報規格決定每頁講什麼、放哪裡、圖的尺寸與放法；**怎麼畫**（色盤、字型、字級、元件、PowerPoint 相容）以這份 skill 為準。投影片實際尺寸以 pptx 檔為準：`check.py`、`mock.py` 加 `--pptx <簡報.pptx>` 會讀 `ppt/presentation.xml` 的 `sldSz`（只讀不改）。資料夾裡有「[自動儲存]」版本時，用不帶這幾個字的原檔。

## 檔案放哪裡

每份簡報一個資料夾，底下 `slides/src/` 放產生器（`gen-<頁碼>-<slug>.py`）、`slides/visuals/` 放輸出（`<頁碼>-<slug>.svg`、`@2x.png`、舊版 `.vX.Y`）。新簡報自己建這兩個目錄。以下指令的 `$SRC`、`$VIS` 指這兩個目錄的絕對路徑。

頁碼用 `p<兩位數>`（`p07`、`p28`）；同一頁有兩張圖加 `b`（`p32b`）。還不知道放第幾頁時用 `draft-<slug>`，定了頁碼再改名（產生器、SVG、PNG、舊版一起改）。

## 工作流程

1. **先講，等使用者說「好」才畫。** 提案前先用這張圖的關鍵詞與關鍵數字搜尋逐頁內容檔（例：`grep -n "3.2 秒\|p95" <逐頁內容檔>`），看有沒有已經畫過同一組數字的頁；有的話提案要說清楚新圖多講了什麼，或改成沿用。提案寫：
   - 圖型（對 `patterns.md`）與為什麼選它；
   - 版面：上／中／下或左／右各放什麼、哪一塊是重點、畫布寬（1600／960／600）與預估高度；
   - 要用的每個數字與出處（報告、量測、PR）；換算值標明是換算，報告沒交代的關係不要自己湊。**報告寫「實測」的數字，先回推算式**：能用別的數字算出來的就是換算，不是實測；
   - 用到的顏色各代表什麼（對「本簡報顏色意思」表；要用新的意思就提出來，畫完補進表裡）；
   - 對過 `lessons.md`、有可能踩到的那幾條。
   數字或事實不確定就先查 repo、報告、git，不要憑印象寫上圖。
2. **寫產生器**：從 `templates/gen-template.py` 複製到 `$SRC` 起手（開頭有 `sys.dont_write_bytecode = True`，避免在 skill 資料夾留下 `__pycache__`），`from svgkit import *`。docstring 寫這張圖講什麼、版面、數字出處。文字一律傳 `maxw`（超出就 AssertionError），不要等看圖才發現溢出。
3. **產生並檢查**（每一步都要跑）：
   ```bash
   S=<skill 目錄>/scripts
   PYTHONPATH=$S python3 $SRC/gen-p07-flow.py $VIS/p07-flow.svg       # 超出畫布會直接報錯
   uv run --no-project --with fonttools python $S/check.py $VIS/p07-flow.svg --pptx <簡報.pptx> --foot-lines 1   # 頁尾註記行數；錯誤一定修，警告逐條確認
   $S/render.sh $VIS/p07-flow.svg              # → p07-flow@2x.png（透明，交付）＋白底預覽（印出路徑）；失敗會 exit 1
   python3 -B $S/measure.py $VIS/p07-flow.svg  # 實測貼框、跨框、上下不對稱、文字／圓形重疊、壓到圓、壓到線、參考線被蓋住
   python3 -B $S/mock.py $VIS/p07-flow.svg --title "頁標題" --sub "副標" --foot "頁尾註記文字" --pptx <簡報.pptx> --out <暫存>/mock-p07.png
   ```
   - 產生器靠 `PYTHONPATH` 找到 `svgkit`；沒帶時會直接說找不到。
   - `mock.py` 依畫布寬自動判斷放法：1600 整頁、960 半頁（左圖右文）、600 右側小欄；手動給 `--place` 而寬度對不上會警告。超出可用區時 exit 1。
   - `uv` 一定加 `--no-project`：在有 `pyproject.toml` 的目錄底下跑，不加會先去同步那個專案的環境。
   - 白底預覽預設寫到 `${TMPDIR}/slide-svg-preview/`；要寫到別處就設 `SLIDE_SVG_PREVIEW_DIR`。Chrome 不在 macOS 預設位置時設 `CHROME_PATH`。
   - `measure.py` 列出的項目，除了「上下不對稱」都要修到不再列出：貼框、貼上下緣、跨框、重疊、圓形重疊、壓到圓、壓到線、參考線被蓋住、超出畫布。白字壓在色塊上、白底標籤框壓在線上、同心的圖示這幾種刻意的疊法，它本來就不列。「上下不對稱」若是刻意的（例如同一列卡片做成等高），可以留著，在回報裡說明。
   - 只想看既有的圖（例如前後頁的配色）：`$S/render.sh --preview-only <那張.svg>`，不會動到它旁邊的 PNG。
4. **自己看圖：用 Read 開 `render.sh` 印出的白底預覽與 `mock.py` 的整頁模擬，不要開透明的 `@2x.png`**（Read 顯示透明 PNG 時有時是黑底，深色字會看不到）。檢查置中、對齊、溢出、上下留白是否對稱、字在投影片上夠不夠大、顏色意思和前後頁一致。看到問題自己修完再交。
5. **回報**：檔名、尺寸、放法（整頁／半頁）、這版改了什麼、保留的舊版；有沒解決的取捨就直說。
6. **改版**：舊版先另存 `<名稱>.vX.Y.svg`／`@2x.vX.Y.png`（產生器也可存 `.vX.Y.py`），再改。

## 修改既有的圖

- **先確認使用者有沒有手改**：把產生器輸出到暫存檔，`diff` 現行的 SVG。有差異＝使用者手改過，**只做局部字串替換，不要重產**（重產會蓋掉手改）；需要重產就先問。
- 改字串前先 Read 該檔，替換後跑 `check.py`、重新 render。
- 頁碼異動時，圖檔、產生器跟著改名；文件裡的歷史描述（「原第 N 頁」）不要跟著改號。

## PowerPoint 相容的硬規則

`check.py` 會擋前五條，其他靠自己：

1. 根元素 `font-family` 以 `'Microsoft JhengHei'` 開頭（`svgkit` 已處理）。
2. 不用 PowerPoint 字型沒有的字元：`≥ ≤ − ≈ ⋯ ✓` → `≧ ≦ – ≒ …`、勾叉畫成圖形（`mark()`、`cross()`）。
3. 不用 `marker`、`dominant-baseline`、`foreignObject`；箭頭是 line＋polygon，置中靠 `text-anchor`＋手算 baseline。
4. 去背：沒有鋪滿畫布的底色矩形，根元素不帶背景。
5. 不用 emoji 與符號字元（⟲ ✕ ▶）；圈號 ①～⑩ 可以。
6. 文字裡的 `< > &` 要跳脫（`svgkit` 自動處理；手寫 SVG 時 `<PRD>` 沒跳脫會讓整張圖讀不出來）。
7. 不依賴前導空白排版，用 x 位移。
8. **字型都對了仍出現方框**：不追原因，直接轉外框：
   `uv run --no-project --with fonttools python $S/outline_text.py a.svg a.outlined.svg`（預設蘋方字形；不支援 transform 與 dy）。

## 版面的底線

數值都定義在 `svgkit.py` 開頭（`MAX_H`、`MIN_FONT`、`SLIDE_PT`…），`check.py`、`mock.py` 共用同一組。

- 整頁 1600 寬、高 ≦ 約 790（一行頁尾註記 ≦ 約 760、兩行 ≦ 約 725，約 2 : 1）；半頁 960 寬、建議高 600～720；右側小欄 600。所有寬度同一個縮放。
- 預設投影片 10 吋寬（720pt），每單位約 0.415pt：12 號約 5pt、14.5 號約 6pt。簡報較寬時用 `--pptx` 讀實際尺寸。
- 字級最小 12；內文目標 14.5～15，資訊密集的圖可到 13.5～14，**整張字級中位數不低於 13**（`check.py` 會警告）。字太小就減少列數、合併層級，不要等比例放大畫布。
- **頁標題在 PowerPoint 裡，SVG 不重複**；圖裡有兩個以上的區塊時，區塊左上加 16～17 號的區塊小標，寫這一塊是什麼，不改寫頁標題（細節見 style.md）。
- 不留大片空白；放不下就拆兩張 SVG。
- 低飽和色盤，同一份簡報內顏色意思固定；卡片不加左側色條。
- 講機制用一個具體實例走一遍；能沿用現成圖就沿用。

## 工具

| 檔案 | 用途 |
|---|---|
| `scripts/svgkit.py` | 色盤與尺寸常數、`w()` 寬度估算、`Canvas` 與元件函式；`save()` 自動算高度、超出畫布就報錯。各元件的函式名與規格見 style.md〈元件〉〈箭頭〉 |
| `scripts/check.py` | 交付前檢查（XML、字型順序、缺字、marker、去背、符號、色盤、字級與中位數、高度、超出畫布） |
| `scripts/render.sh` | 透明 2x PNG（交付）＋白底預覽（自己看）；先渲染到暫存檔，失敗 exit 1、不動原檔；`x.v0.1.svg` 輸出 `x@2x.v0.1.png`；`--preview-only` 只產預覽 |
| `scripts/measure.py` | Chrome 實測：文字貼框、貼上下緣、跨框、框內上下不對稱、文字重疊、圓形重疊、文字壓到圓、文字壓到線、參考線被蓋住、超出；`--all` 逐段列出（排圖例、膠囊間距時用） |
| `scripts/mock.py` | 整頁模擬（1440 × 810 白底，含標題與一到兩行頁尾），依畫布寬自動判斷放法；圖超出可用區會畫紅線並 exit 1 |
| `scripts/outline_text.py` | 文字轉外框路徑（PowerPoint 方框的最後手段） |
| `templates/gen-template.py` | 產生器骨架 |
| `examples/gen-components.py`、`-data.py`、`-flow.py` | 元件一覽。`-data` 是甘特與時間組成＋前後對照，`-flow` 是依角色分泳道的流程＋對應表＋底部膠囊列 |

改了 `svgkit.py` 之後，三支範例就是回歸測試：重跑三支（它們自己找得到 `scripts/`，輸出放暫存目錄），跑 `check.py`、`measure.py`，看白底預覽。

需要的環境：macOS、Google Chrome、`uv`（`check.py`、`outline_text.py` 用 fonttools）、PowerPoint（讀內建字型做缺字檢查；沒有時退回已知缺字清單）。

## 跟使用者協作

- **使用者要的圖在主對話畫**，分步回報，不交給 subagent：使用者要逐步確認，subagent 的中間產物看不到。測試這份 skill 本身時可以開 subagent 試畫。
- 使用者對圖提出新的要求或否決一個做法時，當下寫成一條做法補進 `reference/lessons.md`；色盤、字級、元件規格這類樣式規則補進 `reference/style.md`。寫法照 `writing-agent-instructions`〈規則怎麼寫〉。
