---
name: md-to-pdf
description: >-
  把一份 Markdown 轉成 A4 排版、可交付的 PDF 時使用（封面、目錄頁碼、PDF
  書籤、表格欄寬、提示框、數學式、浮水印、版權頁尾）。使用者說「這份轉成 PDF」「印一份給客戶」「產一份交付用的 PDF」，或要產出一份 `.pdf`
  交付物時套用。不適用於只想預覽 Markdown、要 Word 或投影片格式，或要修改既有的 PDF。
---
# Markdown 轉 PDF

把任意一份 Markdown 轉成 A4 排版的 PDF：封面、目錄頁碼、PDF 書籤、表格欄寬加權、跨頁重複表頭、提示框、數學式、浮水印、版權頁尾。

整個 skill 是自足的：`render.sh` 是入口，`tool/` 底下是排版管線。除了系統上要有 node、Chrome、`uv`（見〈依賴〉），它不依賴任何專案結構。

```
md-to-pdf/
  SKILL.md
  render.sh            入口：解析選項、組封面設定、呼叫下面兩支
  sample.md            煙霧測試用的樣本（配 sample-figure.svg）
  reference/
    maintenance.md     管線怎麼運作、改 tool/ 或這個 skill 之前要知道的
  tool/ build.mjs      Markdown -> HTML -> cover.pdf / main.pdf
        print.css      A4 列印樣式
        merge.py       合併兩份 PDF、寫 metadata
        package.json、package-lock.json
```

## 一句話版本

```bash
<skill 目錄>/render.sh <來源.md> <輸出.pdf> [選項]
```

在用 rulesync 的 repo 裡，`<skill 目錄>` 用產生出來的副本（例如 `.claude/skills/md-to-pdf`），不要用 `.rulesync/` 底下的來源。`node_modules` 會裝在那份的 `tool/` 底下（`.gitignore` 已排除），不會混進來源；`make rulesync` 重建副本時會把它清掉，下一次轉檔自動重裝，多花幾十秒。

## 來源 md 要長什麼樣

不符合的話不是排版醜，是會失敗，或安靜地少東西。

1. **要有 `# 標題`，後面接 `## 目錄` 區塊。** `build.mjs` 用 `## 目錄` 把文件切成目錄與內文，大標取目錄之前的第一個 `# `。缺了任一個，`render.sh` 會先擋下來並說明。
2. **目錄每一項是連到標題的連結**，用 `-` 條列或 `1.` 有序清單都可以（有序清單的編號會被換掉，不會印成「1. 1. 概觀」）：

   ```markdown
   ## 目錄

   - [1. 成本](#1-成本)
   - [2. 規格對照](#2-規格對照)
     - [2.1 子節](#21-子節)
   ```

3. **章節標題要數字編號，目錄才有頁碼。** 只有數字開頭的目錄項會配頁碼，因為更深、沒編號的標題（`error`、`範例`）在內文到處都是，會配到錯的頁。附錄也要編號，例如 `## 7. 附錄 A：測試資料`。
   注意：這個失敗是安靜的。寫「## 第一章 概觀」不會報錯，只會印出 `目錄標註頁碼：0 項`，拿到一份目錄沒有頁碼的 PDF。**跑完看那一行。**
   專案的文件慣例若是標題不編號，要轉 PDF 時另存一份，加上編號與 `## 目錄` 再轉。
4. **標題與 anchor 要對得上**：`## 3. 發送請求` 配 `#3-發送請求`。工具從目錄的連結反推每個標題的 id，內文的交叉連結才接得上。

## 排版功能（自動處理，照常寫就好）

| 你寫的 | PDF 上變成 |
|---|---|
| 段落開頭 `關鍵：` | 「關鍵」提示框，後續連續行一起收進框內 |
| 段落開頭 `注意：`（或 `**注意：**`） | 「注意」提示框 |
| 段落開頭 `安全性：` | 「安全性」提示框 |
| 程式碼區塊、行內程式碼 | 原樣保留；裡面的「注意：」、圖片語法都不處理 |
| 長表格 | 跨頁時重複表頭；欄寬依內容加權，不會被單一長儲存格壓垮 |
| 整欄都很短的格子 | 不換行，`E2-05` 這類編號不會在連字號後斷開 |
| 長 code block | 允許斷頁；短的不允許 |
| `## ` 章 | 新起一頁 |
| `[文字](https://…)` | 可點的 PDF 連結。裸 URL 不會自動變連結（`linkify` 是關的） |
| `$…$`／`$$…$$` | KaTeX 排版的數學式，字型內嵌，不需要連外 |
| `![alt](圖.png)` | 縮到版面寬度、不跨頁切開。相對路徑由工具自己解，見下 |

既有文件裡的 emoji：段落開頭的紅圈、警告、鎖頭三種也會轉成提示框，表格裡的勾與叉 emoji 轉成 `✓`／`×`，其他 emoji 一律刪除。交付的 PDF 不會出現 emoji。

## 圖片

**照常寫相對路徑就好**，以來源 md 所在目錄為基準。`build.mjs` 會在轉檔前把它改寫成百分比編碼的絕對路徑。

會這麼麻煩是因為 HTML 產在暫存目錄、以 `file://` 載入，四種寫法只有最後一種可用：

| 寫法 | 結果 |
|---|---|
| `![x](fig.png)` | 找不到圖，PDF 上是破圖，不報錯 |
| `![x](/abs/path with space/fig.png)` | 路徑含空白就不會被當成圖，整行原樣印出 |
| `![x](file:///abs/path/fig.png)` | markdown-it 的 `validateLink` 預設封鎖 `file:`，同樣原樣印出 |
| `![x](/abs/path%20with%20space/fig.png)` | 可用，工具產出的就是這種 |

`http(s):` 與 `data:` 開頭的原樣放行。

**圖檔不存在會直接中止轉檔**，訊息印出原始寫法、來源檔與解析後的絕對路徑。這是刻意的：交付物上的破圖沒有人會在轉檔當下發現，而〈產完要檢查的〉那條 `grep '!\['` 抓不到它（markdown-it 仍然產出了 `<img>`，只是 `src` 指向不存在的檔案）。

注意：`print.css` 的 `img` 規則不要拿掉。沒有 `max-width:100%`，圖會以原始像素寬度渲染而溢出 A4，右半邊被裁掉且不報錯；沒有 `break-inside:avoid`，一張圖會被分頁切成兩半。

## 選項

封面由上而下是：logo、專案行、橫線、大標、橫線、副標、留白、資訊行、斜體聲明。每一塊都選填，沒給就不渲染。

| 選項 | 封面上的位置 | 不給的話 |
|---|---|---|
| `--logo <png\|svg\|jpg>` | 最上方，寬 62mm，內嵌進 PDF | 不放 logo |
| `--cover-eyebrow "…"` | logo 下方那行藍字（專案名） | 不渲染 |
| `--cover-title "…"` | 兩條橫線之間的大標，`\n` 換行 | 取來源 md 的第一個 `# ` |
| `--cover-sub "…"` | 大標下方的副標 | 不渲染 |
| `--cover-meta "A \| B \| C"` | 下方那行，用 `\|` 分隔 | 不渲染 |
| `--cover-note "…"` | 最下方的斜體聲明 | 不渲染 |
| `--no-cover` | 整頁不產 | — |

大標會自動縮到排得下：32pt 起跳，太長就往下縮（下限約 21pt），縮了會印 `封面大標縮到排得下：32pt -> 25.8pt`；縮到下限還排不下會印警告。要控制斷點就用 `\n` 自己斷，不要靠它。

每一頁（封面以外）：

| 選項 | 做什麼 | 不給的話 |
|---|---|---|
| `--version "v1"` | 頁首右上角（頁首左邊固定是來源 md 的 `# ` 標題） | 不印 |
| `--copyright "…"` | 頁尾左下角 | 留空 |
| `--watermark "…"` | 斜向浮水印，每一頁都有，自動縮到整串鋪得下 | 不渲染 |

metadata：

| 選項 | 做什麼 | 不給的話 |
|---|---|---|
| `--title "…"` | `/Title` | 取來源 md 的第一個 `# ` |
| `--author "…"` | `/Author` | 不寫這個欄位 |
| `--subject "…"` | `/Subject` | 不寫這個欄位 |
| `--keywords "…"` | `/Keywords` | 不寫這個欄位 |

`/Author`、`/Subject`、`/Keywords` 沒有預設值是刻意的：寫死的值會讓每一份產出的文件都自稱同一個作者或主題，開啟 PDF 時看不出來，只有查 metadata 才會發現。

封面文案可用 HTML 實體，例如 `&nbsp;&middot;&nbsp;`。

## 兩個例子

**只想要一份能看的 PDF**：兩個位置參數就夠。大標與 `/Title` 都取來源的第一個 `# `，沒有 logo、浮水印與頁尾版權。

```bash
<skill 目錄>/render.sh 報告.md 報告.pdf
```

**交付給客戶**：封面與 metadata 都寫滿，年份明寫。logo 這類要長期留著的檔案放在專案自己的目錄，不要放進 skill 目錄：副本裡的檔案在下一次 `make rulesync` 會消失，症狀是轉檔時「找不到 logo」。

```bash
<skill 目錄>/render.sh 驗收報告.md out/驗收報告.pdf \
  --logo docs/assets/logo.png \
  --title "系統驗收報告" --author "〇〇團隊" --version "v1" \
  --subject "正式環境驗收" --keywords "驗收, 正式環境" \
  --copyright "© 2026 〇〇公司" \
  --watermark "CONFIDENTIAL" \
  --cover-eyebrow "客戶名 &nbsp;｜&nbsp; 專案名" \
  --cover-title "系統驗收報告" \
  --cover-meta "2026 年 1 月 | 正式環境 | 〇〇團隊" \
  --cover-note "本報告含測試資料，僅供雙方內部使用"
```

浮水印與封面聲明的立場要一致：封面寫「僅供雙方內部使用」，浮水印就不要寫成只屬於某一方的字樣。

## 依賴

| 需要 | 用途 | 沒有的話 |
|---|---|---|
| Node + npm | markdown-it、KaTeX、puppeteer-core | 失敗（第一次跑時 `render.sh` 會自動 `npm ci`） |
| Chrome／Chromium | 列印 PDF | 失敗。`CHROME_PATH` 可指定執行檔 |
| `uv` | 跑 `merge.py`（`uv run --no-project --with pypdf`） | 失敗 |
| poppler（`pdfinfo`、`pdftotext`） | 量每章落在第幾頁，回填目錄頁碼 | 不失敗，只是目錄沒頁碼。macOS：`brew install poppler` |

注意：`node_modules` 殘缺時，公式會安靜退化成字面文字。`render.sh` 逐一檢查五個套件的 `package.json` 在不在，缺任何一個就重裝；不要改成只看 `node_modules` 目錄在不在。症狀是 PDF 上看得到 `$$` 或 `\frac` 這類原始標記，手動修法：

```bash
cd <skill 目錄>/tool && npm ci
```

## 產完要檢查的

1. **看 `render.sh` 印的那幾行**，安靜的失敗只會在這裡露出來：

   | 印出來的 | 意思 |
   |---|---|
   | `目錄標註頁碼：N 項` | N 是實際填上頁碼的目錄項數，要等於目錄裡有編號的章與節的項數；是 0 就是章節標題沒編號 |
   | `封面大標縮到排得下：A -> B` | 大標太長被自動縮小，正常 |
   | `警告：封面大標縮到下限 … 仍排不下` | 縮到底還是會折行，用 `\n` 自己斷 |
   | `poppler 不在` | 目錄不會有頁碼 |

2. **PDF 進版控的話，重產後看 `git status`。** 同一份 md 與同一組選項重產，PDF 的 SHA-256 不變，所以「重產後工作區乾淨」等於「版控裡的 PDF 是最新的」；有 diff 就是 md 改過而 PDF 沒跟上。
3. **有圖的話，開 PDF 確認圖沒有被裁掉**，並掃一次整行沒被當成圖、原樣印出的情形（抓不到指向錯檔案的 `<img>`，那種會直接中止轉檔）：

   ```bash
   pdftotext out.pdf - | grep -c '!\['   # 應該是 0
   ```

   來源本來就有示範圖片語法的程式碼時，這條會算到它們，逐筆看。
4. **有公式的話，確認它不是字面文字**：

   ```bash
   pdftotext out.pdf - | grep -cE '\$\$|\\;|\\frac'   # 應該是 0
   ```

   這兩條 `grep -c` 找不到時 exit 1，接在 `&&` 後面會像是失敗；要串起來就補 `|| true`。
5. **有外部連結的話**，確認它是可點的註記而不只是藍字：

   ```bash
   uv run --no-project --with pypdf python3 -c "
   from pypdf import PdfReader
   for i,p in enumerate(PdfReader('out.pdf').pages,1):
       for a in (p.get('/Annots') or []):
           u=(a.get_object().get('/A') or {}).get('/URI')
           if u: print(i,u)"
   ```

## 交付前確認 PDF 跟 md 是同一版

PDF 進版控時，改了 md 的同一個 PR 就要重產 PDF、一起 commit。只改 md 的 PR 照樣能合併，PDF 落後也不會有任何檢查報錯，直接交出去就少了已經寫進 md 的內容。

交付前比對兩者最後一次修改的 commit：

```bash
git log -1 --format=%h -- <pdf>
git log -1 --format=%h -- <md>
```

兩個 commit 一樣，PDF 就是跟 md 一起更新的。不一樣時，列出 PDF 上次更新之後 md 又改了什麼；有列出東西就是 md 比較新，先重產再交付：

```bash
git log --oneline "$(git log -1 --format=%h -- <pdf>)..HEAD" -- <md>
```

`git log` 看不到還沒 commit 的修改，比對前先用 `git status -- <md>` 確認 md 沒有改到一半。PDF 不進版控時，交付前一律重產。

## 要改這個 skill 時

管線怎麼運作、改了 `tool/` 之後怎麼驗、只改 `.rulesync/` 來源的規則，見 `reference/maintenance.md`。
