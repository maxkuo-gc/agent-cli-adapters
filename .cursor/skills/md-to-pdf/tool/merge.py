"""封面 ＋ 內文 -> 指定的輸出 PDF。由 render.sh 以環境變數驅動。

用 pypdf 而不是 poppler 的 pdfunite：pdfunite 合併時會把 outline（PDF 書籤）
整個丟掉，pypdf 的 append 會保留並自動平移頁碼。

pypdf 以 `uv run --with pypdf` 取得，刻意不進任何專案的依賴清單：這是文件
工具，不是服務的依賴。

metadata 全部由呼叫端給，沒有寫死的預設。寫死的值會讓每一份產出的文件都自稱
同一個作者或主題，而開啟 PDF 時看不出來，只有查 metadata 才會發現。

讀這些環境變數：
  BUILD_DIR      cover.pdf / main.pdf 所在目錄（必要）
  OUT_PDF        輸出路徑（必要）
  DOC_TITLE      /Title
  DOC_AUTHOR     /Author，沒給就省略
  DOC_SUBJECT    /Subject，沒給就省略
  DOC_KEYWORDS   /Keywords，沒給就省略
  WANT_COVER     "0" 表示不要併封面
"""

import os
from pathlib import Path

from pypdf import PdfReader, PdfWriter


def must(name: str) -> str:
    value = os.environ.get(name)
    if not value:
        raise SystemExit(f"merge.py 需要環境變數 {name}，由 render.sh 設定")
    return value


BUILD = Path(must("BUILD_DIR"))
FINAL = Path(must("OUT_PDF"))

writer = PdfWriter()
if os.environ.get("WANT_COVER") != "0":
    writer.append(str(BUILD / "cover.pdf"))
writer.append(str(BUILD / "main.pdf"))

meta = {}
for key, env in (("/Title", "DOC_TITLE"), ("/Author", "DOC_AUTHOR"), ("/Subject", "DOC_SUBJECT"),
                 ("/Keywords", "DOC_KEYWORDS")):
    if os.environ.get(env):
        meta[key] = os.environ[env]
writer.add_metadata(meta)

writer.page_mode = "/UseOutlines"  # 開啟時展開書籤面板
FINAL.parent.mkdir(parents=True, exist_ok=True)
with FINAL.open("wb") as fh:
    writer.write(fh)

reader = PdfReader(str(FINAL))
print(f"{FINAL.name}：{len(reader.pages)} 頁，書籤 {len(reader.outline)} 項")
