# md-to-pdf 維護說明

要改 `render.sh`、`tool/` 底下的檔案，或改這個 skill 本身時讀這份；只是轉檔用不到。以下路徑都相對於 skill 目錄。

## 它怎麼運作

```
render.sh
  <- 解析選項，把封面欄位寫成一份 cover.json（放在 mktemp 目錄）
  <- 確保 tool/node_modules 完整（缺就 npm ci）
  node tool/build.mjs
       SRC_MD / BUILD_DIR / DOC_VERSION / DOC_COPYRIGHT / DOC_WATERMARK / COVER_JSON
                                              ->  <work>/cover.pdf、main.pdf
  uv run tool/merge.py
       BUILD_DIR / OUT_PDF / WANT_COVER / DOC_TITLE / DOC_AUTHOR / DOC_SUBJECT / DOC_KEYWORDS
                                              ->  你指定的輸出
```

- **目錄頁碼印兩次才算得出來**：第一次印出 PDF，用 poppler 找每章落在第幾頁，第二次把頁碼填回目錄。每一章從前一章所在的頁往後找，所以內文前面提到後面章節的完整標題，不會把那一章的頁碼拉到前面。
- **封面的 HTML** 由 `build.mjs` 的 `coverHtml()` 依 `cover.json` 組出來，每一塊都可以不存在。加一個封面欄位是在 JSON 多一個 key，不必另寫樣板。浮水印加在 `shell()`，封面與內文共用。
- **`COVER_JSON` 一律送出，空字串代表不要封面。** 不要用 `${VAR:+NAME=VAL}` 當指令前綴去有條件地傳：那個展開發生在 bash 解析完賦值之後，整串會被當成指令名稱，錯誤訊息是看起來毫不相干的 `No such file or directory`。
- **清除 emoji 時不要改成用 codepoint 區間掃**：`✓`（U+2713）落在 U+2600–27BF 裡面，掃掉整段會連表格裡的勾一起吃掉。`build.mjs` 的 `EMOJI` 是逐一列舉的，維持這樣。
- **改了 `tool/` 底下任何一個檔，就用 `sample.md` 跑一次。** 它刻意含提示框、表格、程式碼、公式、圖片、外部連結與一個提前引用後面章節標題的句子，正是壞掉時不會報錯的部分。產物放暫存目錄，不要留在 skill 目錄。

## 改這個 skill 之前（用 rulesync 的 repo）

```
.rulesync/skills/md-to-pdf/     <- 只改這裡
.claude/skills/md-to-pdf/       <- make rulesync 產生的副本
.cursor/skills/md-to-pdf/       <- 同上
```

- **只改 `.rulesync/` 底下那一份。** 改副本會在下一次 `make rulesync` 被覆蓋回去，CI 的 `rulesync-check` 也會擋。改完跑 `make rulesync`，把來源與副本一起 commit。
- 轉檔從產生的副本跑、logo 不放進 skill 目錄，這兩條是使用時的規則，寫在 SKILL.md〈一句話版本〉與〈兩個例子〉。
