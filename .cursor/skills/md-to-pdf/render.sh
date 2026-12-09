#!/usr/bin/env bash
# 把任意一份 Markdown 轉成 A4 PDF。排版管線在本目錄的 tool/ 底下；只依賴這個 skill
# 目錄裡的檔案，不依賴任何專案結構。
#
# 用法：
#   ./render.sh <來源.md> <輸出.pdf> [選項]
#
# 封面（全部選填；一個都不給就只有大標，給 --no-cover 則完全不產封面）：
#   --logo <png|svg|jpg>  最上方的 logo，內嵌進 PDF。不給就不放
#   --cover-eyebrow "…"   logo 下方那行，例如專案名
#   --cover-title "…"     兩條橫線之間的大標，用 \n 換行。不給就取來源 md 的第一個 `# `
#   --cover-sub "…"       大標下方的副標
#   --cover-meta "…"      底部那行，用 | 分隔，例如 "2026 年 1 月 | 作者 | 部門"
#   --cover-note "…"      最底下的斜體聲明，例如 "內部文件，請勿外流"
#   --no-cover            不要封面
#
# 每一頁（封面以外）：
#   --version "v1"        頁首右上角的版本字樣。不給就不印
#   --copyright "…"       頁尾左下角那一句。不給就留空
#   --watermark "…"       斜向浮水印，自動縮到整串放得下。不給就沒有
#
# PDF metadata：
#   --title "…"           /Title。不給就取來源 md 的第一個 `# `
#   --author "…"          /Author。不給就不寫這個欄位
#   --subject "…"         /Subject。不給就不寫
#   --keywords "…"        /Keywords。不給就不寫
#
# 來源 md 要有 `# ` 標題與 `## 目錄` 區塊，章節標題要數字編號（`## 1. …`）目錄才有頁碼。
# 原因見同目錄的 SKILL.md。
set -euo pipefail

die() { echo "[render] ERROR: $*" >&2; exit 1; }
log() { echo "[render] $*" >&2; }

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
TOOL="${HERE}/tool"

[ $# -ge 2 ] || die "用法：$0 <來源.md> <輸出.pdf> [選項]"

SRC_MD="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"; shift
OUT_ARG="$1"; shift
mkdir -p "$(dirname "$OUT_ARG")"
OUT_PDF="$(cd "$(dirname "$OUT_ARG")" && pwd)/$(basename "$OUT_ARG")"

WANT_COVER=1
DOC_TITLE=""; DOC_AUTHOR=""; DOC_SUBJECT=""; DOC_KEYWORDS=""
DOC_VERSION=""; DOC_COPYRIGHT=""; DOC_WATERMARK=""
LOGO=""
COVER_EYEBROW=""; COVER_TITLE=""; COVER_SUB=""; COVER_META=""; COVER_NOTE=""
while [ $# -gt 0 ]; do
  case "$1" in
    --no-cover)      WANT_COVER=0; shift ;;
    --logo)          LOGO="${2:-}"; shift 2 ;;
    --title)         DOC_TITLE="${2:-}"; shift 2 ;;
    --author)        DOC_AUTHOR="${2:-}"; shift 2 ;;
    --subject)       DOC_SUBJECT="${2:-}"; shift 2 ;;
    --keywords)      DOC_KEYWORDS="${2:-}"; shift 2 ;;
    --version)       DOC_VERSION="${2:-}"; shift 2 ;;
    --copyright)     DOC_COPYRIGHT="${2:-}"; shift 2 ;;
    --watermark)     DOC_WATERMARK="${2:-}"; shift 2 ;;
    --cover-eyebrow) COVER_EYEBROW="${2:-}"; shift 2 ;;
    --cover-title)   COVER_TITLE="${2:-}"; shift 2 ;;
    --cover-sub)     COVER_SUB="${2:-}"; shift 2 ;;
    --cover-meta)    COVER_META="${2:-}"; shift 2 ;;
    --cover-note)    COVER_NOTE="${2:-}"; shift 2 ;;
    # 不認得的選項直接失敗：被安靜忽略的封面欄位不會有任何症狀，只會產出一份少了那一行的 PDF。
    *) die "不認得的選項：$1" ;;
  esac
done

[ -f "$SRC_MD" ] || die "來源不存在：$SRC_MD"
[ -z "$LOGO" ] || [ -f "$LOGO" ] || die "找不到 logo：$LOGO"
for f in build.mjs print.css merge.py package.json package-lock.json; do
  [ -f "${TOOL}/${f}" ] || die "找不到 ${TOOL}/${f}"
done

# build.mjs 用 `## 目錄` 把文件切成目錄與內文，大標取目錄之前的第一個 `# `。
# 兩者缺一，node 會丟一個看不出原因的 JS 例外，所以先在這裡擋下來。
grep -q '^## 目錄' "$SRC_MD" \
  || die "來源缺少 '## 目錄' 區塊，build.mjs 用它切文件。見 SKILL.md〈來源 md 要長什麼樣〉"
awk '/^## 目錄/{exit} /^# /{found=1} END{exit !found}' "$SRC_MD" \
  || die "'## 目錄' 之前要有一行 '# 標題'。見 SKILL.md〈來源 md 要長什麼樣〉"

# /Title 沒給就取第一個 `# `。留空的話，閱讀器與檔案總管會改顯示檔名，看起來像做壞了。
[ -n "$DOC_TITLE" ] || DOC_TITLE="$(sed -n 's/^#[[:space:]]\{1,\}//p' "$SRC_MD" | head -1)"

command -v node >/dev/null || die "需要 node"
command -v npm  >/dev/null || die "需要 npm"
command -v uv   >/dev/null || die "需要 uv（跑 merge.py 的 pypdf）"
command -v pdfinfo >/dev/null 2>&1 || log "警告：沒有 poppler，目錄不會有頁碼（錨點連結仍可用）。macOS：brew install poppler"

# node_modules 不進版控，第一次跑會裝。檢查的是每個套件的 package.json 在不在，不是目錄
# 在不在：目錄在、套件不全時（例如被同步工具清掉一半），只看目錄會通過檢查，接著 node 才報
# ERR_MODULE_NOT_FOUND；更糟的是少了 katex 時公式會安靜變成字面文字。
need_install=0
for pkg in markdown-it markdown-it-anchor @vscode/markdown-it-katex katex puppeteer-core; do
  [ -f "${TOOL}/node_modules/${pkg}/package.json" ] || need_install=1
done
if [ "$need_install" -eq 1 ]; then
  log "安裝 node 依賴到 ${TOOL}/node_modules …"
  (cd "$TOOL" && npm ci --no-audit --no-fund --silent)
fi

WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

COVER_JSON=""
if [ "$WANT_COVER" -eq 1 ]; then
  COVER_JSON="${WORK}/cover.json"
  LOGO="$LOGO" EYEBROW="$COVER_EYEBROW" TITLE="$COVER_TITLE" SUB="$COVER_SUB" \
  META="$COVER_META" NOTE="$COVER_NOTE" SRC_MD="$SRC_MD" \
  python3 - "$COVER_JSON" <<'PY'
import json, os, re, sys

# 大標沒給就取來源 md 的第一個 `# `，所以最常見的用法是兩個位置參數就好。
title = os.environ.get("TITLE") or ""
if not title:
    for line in open(os.environ["SRC_MD"], encoding="utf-8"):
        m = re.match(r"^#\s+(.+)$", line)
        if m:
            title = m.group(1).strip()
            break

cfg = {"title": title}
if os.environ.get("LOGO"):
    cfg["logo"] = os.environ["LOGO"]
for key, env in (("eyebrow", "EYEBROW"), ("sub", "SUB"), ("note", "NOTE")):
    if os.environ.get(env):
        cfg[key] = os.environ[env]
if os.environ.get("META"):
    cfg["meta"] = [p.strip() for p in os.environ["META"].split("|") if p.strip()]

json.dump(cfg, open(sys.argv[1], "w", encoding="utf-8"), ensure_ascii=False)
PY
fi

log "來源 $SRC_MD"
log "輸出 $OUT_PDF"
# COVER_JSON 一律送出，空字串就是「不要封面」，build.mjs 判斷的是真假值。
# 不要用 ${VAR:+NAME=VAL} 當指令前綴有條件地傳：那個展開發生在 bash 解析完賦值之後，
# 整串會被當成指令名稱，錯誤訊息是看起來毫不相干的「No such file or directory」。
SRC_MD="$SRC_MD" BUILD_DIR="$WORK" DOC_VERSION="$DOC_VERSION" \
  DOC_COPYRIGHT="$DOC_COPYRIGHT" DOC_WATERMARK="$DOC_WATERMARK" \
  COVER_JSON="$COVER_JSON" node "${TOOL}/build.mjs"
BUILD_DIR="$WORK" OUT_PDF="$OUT_PDF" WANT_COVER="$WANT_COVER" \
  DOC_TITLE="$DOC_TITLE" DOC_AUTHOR="$DOC_AUTHOR" DOC_SUBJECT="$DOC_SUBJECT" DOC_KEYWORDS="$DOC_KEYWORDS" \
  uv run --no-project --with pypdf python3 "${TOOL}/merge.py"
