#!/usr/bin/env bash
# 把 SVG 渲染成透明背景的 2x PNG（貼進 PowerPoint 的備用檔），另產一張白底預覽給自己看。
#
# 用法：render.sh [--preview-only] <a.svg> [輸出.png]
#   --preview-only：只產白底預覽（看既有的圖、別人的圖時用，不會動到旁邊的 @2x.png）
#   預設輸出 <名稱>@2x.png，放在 SVG 旁邊；舊版 <名稱>.v0.1.svg 會輸出成 <名稱>@2x.v0.1.png（與命名慣例一致）。
#   先渲染到暫存檔，成功才換上；失敗時 exit 1，原本的 PNG 不動，也不會被當成新的交出去。
#
# 白底預覽：自己檢查時用 Read 開這張（透明 PNG 用 Read 打開有時顯示成黑底，深色字會看不到）。
#   位置：環境變數 SLIDE_SVG_PREVIEW_DIR，沒設就用 ${TMPDIR}/slide-svg-preview。
#   檔名：<名稱>-<SVG 所在目錄的雜湊前 6 碼>.preview.png，不同簡報的同名圖不會互相覆蓋。
set -euo pipefail
preview_only=0
if [ "${1:-}" = "--preview-only" ]; then preview_only=1; shift; fi
svg="$1"
abs=$(python3 -c 'import os,sys; print(os.path.abspath(sys.argv[1]))' "$svg")
[ -f "$abs" ] || { echo "找不到 SVG：${abs}" >&2; exit 1; }
name=$(basename "${abs%.svg}")
if [[ "$name" =~ ^(.+)\.(v[0-9][0-9.]*(-draft)?)$ ]]; then
  default_out="$(dirname "$abs")/${BASH_REMATCH[1]}@2x.${BASH_REMATCH[2]}.png"
else
  default_out="$(dirname "$abs")/${name}@2x.png"
fi
out="${2:-$default_out}"
out_dir=$(dirname "$out")
[ "$preview_only" = 1 ] || [ -d "$out_dir" ] || { echo "輸出目錄不存在：${out_dir}" >&2; exit 1; }

read -r W H < <(python3 - "$abs" <<'PY'
import re, sys
head = open(sys.argv[1], encoding="utf-8").read(2000)
w = re.search(r'<svg[^>]*\swidth="([\d.]+)"', head).group(1)
h = re.search(r'<svg[^>]*\sheight="([\d.]+)"', head).group(1)
print(int(float(w) + 0.999), int(float(h) + 0.999))
PY
)
CHROME="${CHROME_PATH:-/Applications/Google Chrome.app/Contents/MacOS/Google Chrome}"
[ -x "$CHROME" ] || { echo "找不到 Chrome：${CHROME}（用環境變數 CHROME_PATH 指定）" >&2; exit 1; }
if [ -n "${SLIDE_SVG_PREVIEW_DIR:-}" ]; then
  preview_dir="${SLIDE_SVG_PREVIEW_DIR%/}"
else
  base="${TMPDIR:-/tmp}"
  preview_dir="${base%/}/slide-svg-preview"
fi
mkdir -p "$preview_dir"
tag=$(python3 -c 'import hashlib,sys; print(hashlib.md5(sys.argv[1].encode()).hexdigest()[:6])' "$(dirname "$abs")")
preview="${preview_dir}/${name}-${tag:-x}.preview.png"

render() {  # $1 背景色 $2 輸出
  local tmp="${2%.png}.rendering.$$.png"
  rm -f "$tmp"
  "$CHROME" --headless=new --disable-gpu --hide-scrollbars --default-background-color="$1" \
    --force-device-scale-factor=2 --window-size="$W,$H" --screenshot="$tmp" "file://$abs" >/dev/null 2>&1 || true
  if [ ! -s "$tmp" ]; then
    rm -f "$tmp"
    echo "渲染失敗：沒有產生 ${2}" >&2
    return 1
  fi
  mv -f "$tmp" "$2"
}
if [ "$preview_only" = 0 ]; then
  render 00000000 "$out"
  echo "${out} ${W}x${H}（@2x，透明底，交付用）"
fi
render FFFFFFFF "$preview"
echo "預覽：${preview}（白底，用 Read 看這張）"
