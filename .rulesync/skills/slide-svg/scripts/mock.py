"""整頁模擬：把 SVG 放進一張 16:9 投影片（標題、副標、頁尾註記），看字縮到投影片上夠不夠大、
圖會不會超出標題下方的可用區。輸出 1440×810 的 PNG（白底，自己檢查時看這張，不要看透明的 @2x.png）。

用法：python3 -B mock.py <a.svg> --title "標題" [--sub "副標"] [--foot "頁尾第一行" [--foot "第二行"]]
                     [--place full|left|right] [--out mock.png] [--pptx 簡報.pptx | --slide-pt 720]

放法預設依畫布寬自動判斷：1600 → full（整頁）、700～1100 → left（半頁，左圖右文）、700 以下 → right（右側小欄）。
手動給 --place 會覆蓋；寬度和放法對不上（例如 960 寬卻給 full）會印警告：full 會把圖撐滿 1328 寬，字被放大、
高度也被放大，「超出可用區」的警告就是假的。圖超出可用區時 exit 1。

版面（一種常見的 16:9 版型，數字在 svgkit.py 開頭）：標題 left 56、top 30、34px；副標 top 84、19px；圖 top 136。
全幅圖寬 1328（1600 單位 → 每單位 0.83px）；left／right 依同一比例縮放，放在左側或右側，
另一側畫灰框代表文字區。圖底超過可用區會在 PNG 上畫紅線並印警告。
pt 換算依投影片寬：預設 720pt（10 吋），別的簡報用 --pptx 讀實際尺寸。
"""
import argparse
import html as _html
import os
import re
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from svgkit import (BOTTOM_PAD_PX, CHROME, FOOT_LINE_PX, FULL_IMG_PX, FULL_W, IMG_LEFT_PX,  # noqa: E402
                    IMG_TOP_PX, SLIDE_H_PX, SLIDE_PT, SLIDE_PX, slide_pt_from_pptx)

ap = argparse.ArgumentParser()
ap.add_argument("svg")
ap.add_argument("--title", default="（標題）")
ap.add_argument("--sub", default="")
ap.add_argument("--foot", action="append", default=[], help="頁尾註記，一行一個 --foot（最多兩行）")
ap.add_argument("--place", choices=["full", "left", "right"], help="預設依畫布寬自動判斷")
ap.add_argument("--out")
ap.add_argument("--pptx")
ap.add_argument("--slide-pt", type=float, default=SLIDE_PT)
a = ap.parse_args()
slide_pt = slide_pt_from_pptx(a.pptx) if a.pptx else a.slide_pt

svg = os.path.abspath(a.svg)
head = open(svg, encoding="utf-8").read(2000)
W = float(re.search(r'<svg[^>]*\swidth="([\d.]+)"', head).group(1))
H = float(re.search(r'<svg[^>]*\sheight="([\d.]+)"', head).group(1))
auto = "full" if W >= 1400 else ("left" if W >= 700 else "right")
if a.place is None:
    a.place = auto
elif a.place != auto:
    print(f"警告：畫布寬 {W:g} 通常是 {auto}，你指定了 {a.place}；"
          + ("full 會把圖撐滿 1328 寬，字級與高度都會被放大，超出警告不可信" if a.place == "full" else "確認放法"),
          file=sys.stderr)
scale = FULL_IMG_PX / FULL_W
iw, ih = W * scale, H * scale
if a.place == "full" and W != FULL_W:
    iw, ih = FULL_IMG_PX, H * FULL_IMG_PX / W
left = IMG_LEFT_PX if a.place != "right" else SLIDE_PX - IMG_LEFT_PX - iw
top = IMG_TOP_PX
limit = SLIDE_H_PX - BOTTOM_PAD_PX - FOOT_LINE_PX * len(a.foot)
over = top + ih - limit
side = ""
if a.place != "full":
    sx = left + iw + 32 if a.place == "left" else IMG_LEFT_PX
    sw = SLIDE_PX - IMG_LEFT_PX - sx if a.place == "left" else left - 32 - IMG_LEFT_PX
    side = (f'<div style="position:absolute;left:{sx}px;top:{top}px;width:{sw}px;height:{ih}px;'
            f'border:2px dashed #D1D5DB;border-radius:12px;color:#9CA3AF;font-size:16px;'
            f'display:flex;align-items:center;justify-content:center">文字區</div>')
red = (f'<div style="position:absolute;left:0;top:{limit}px;width:{SLIDE_PX}px;height:0;border-top:2px solid #DC2626"></div>'
       if over > 0 else "")
html = f"""<!doctype html><html><head><meta charset="utf-8"><style>
body{{margin:0;width:{SLIDE_PX}px;height:{SLIDE_H_PX}px;background:#fff;font-family:'Microsoft JhengHei','PingFang TC',sans-serif;position:relative;overflow:hidden}}
h1{{position:absolute;left:56px;top:30px;margin:0;font-size:34px;color:#1F2937}}
.sub{{position:absolute;left:56px;top:84px;font-size:19px;color:#6B7280}}
img{{position:absolute;left:{left:.0f}px;top:{top}px;width:{iw:.0f}px}}
.ft{{position:absolute;left:56px;bottom:22px;font-size:13px;line-height:20px;color:#9CA3AF}}
</style></head><body>
<h1>{_html.escape(a.title)}</h1><div class="sub">{_html.escape(a.sub)}</div>
<img src="file://{svg}">{side}{red}
<div class="ft">{"<br>".join(_html.escape(t) for t in a.foot)}</div>
</body></html>"""
tmp = tempfile.NamedTemporaryFile("w", suffix=".html", delete=False, encoding="utf-8")
tmp.write(html)
tmp.close()
out = a.out or os.path.join(tempfile.gettempdir(), "mock-" + os.path.basename(svg).replace(".svg", ".png"))
subprocess.run([CHROME, "--headless=new", "--disable-gpu",
                "--hide-scrollbars", f"--window-size={SLIDE_PX},{SLIDE_H_PX}", f"--screenshot={out}", f"file://{tmp.name}"],
               capture_output=True)
os.unlink(tmp.name)
print(out, f"放法 {a.place}；圖在投影片上 {iw:.0f}×{ih:.0f}px（投影片 {slide_pt:g}pt 寬，每單位約 {iw / W * slide_pt / SLIDE_PX:.3f}pt）")
if over > 0:
    print(f"警告：圖底超出可用區 {over:.0f}px（紅線），要降低高度或減少列數")
    sys.exit(1)
