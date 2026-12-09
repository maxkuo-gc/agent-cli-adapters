"""用 headless Chrome 實測 SVG 裡每段文字的實際範圍，找出估算抓不到的問題：

  貼框        文字左右離所在的框小於 --pad（預設 10；高度 40 以下的膠囊用 5）
  貼上下緣    字形（baseline 上 0.8、下 0.15 字級）離所在的框上下小於 2
  跨框        文字和某個框部分重疊、又不在它裡面（白字除外：編號圓、長條內標籤本來就壓在色塊上）
  上下不對稱  一個框裡的內容（文字＋框內的子框）整塊的上留白和下留白差太多（差 > 16 且 > 框高 20%）
  重疊        兩段文字互相重疊
  圓形重疊    兩個圓（編號圓、圖示、結果標記，半徑 6 以上）互相重疊（同心的圖示內部不算）
  壓到圓      文字和圓部分重疊（白字、以及整段寫在圓裡的編號不算）
  參考線被蓋住  虛線（目標線、上限線）被畫在它後面的彩色色塊蓋住一段（參考線要畫在長條之後；白底標籤框刻意壓線不算）
  壓到線      文字被一條深色直線穿過（箭頭、連線、參考線；白字也查，3 個字以內的白字除外）。淡色的格線與分隔線、淡灰虛線、寬度不到 1 的點線（刻度）不算；
              線若畫在文字所在的框底下（例如白底膠囊標籤壓在線上），被框蓋住，也不算
  超出畫布    文字超出畫布左右或上下

「所在的框」：蓋住文字至少 60% 的最小框（rect、封閉的 path、polygon、ellipse；fill="none" 的 path 是線，不算框）。
白字（長條、色塊上的字）只查左右留白與壓到線，不查上下緣與跨框；3 個字以內的白字（編號圓、圖示）都不查。

最後一行的數字是 <text> 元素的個數；check.py 數的是文字片段（含 tspan 與接在 tspan 後的文字），兩者會不同。

用法：python3 -B measure.py <a.svg> [--pad 10] [--all]
  --all  逐段印出文字的實際範圍與所在的框（排間距一致的圖例、膠囊時用）

實測的字型是瀏覽器找得到的那一套（macOS 上是蘋方），和 PowerPoint 的微軟正黑體寬度略有差異；
左右留白抓 10 以上就不會因字型差異貼框。文字的範圍是字型的行框（含上下的行距），所以上下留白比肉眼看到的小。
"""
import argparse
import html
import os
import subprocess
import sys
import tempfile

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from svgkit import CHROME  # noqa: E402

ap = argparse.ArgumentParser()
ap.add_argument("svg")
ap.add_argument("--pad", type=float, default=10)
ap.add_argument("--all", action="store_true")
a = ap.parse_args()

svg = open(a.svg, encoding="utf-8").read()
page = """<!doctype html><meta charset="utf-8"><body style="margin:0">""" + svg + """
<pre id="out"></pre>
<script>
const PAD = __PAD__, ALL = __ALL__;
const svg = document.querySelector('svg');
const vb = svg.viewBox.baseVal;
const area = b => Math.max(0, b.width) * Math.max(0, b.height);
const inter = (p, q) => ({x: Math.max(p.x, q.x), y: Math.max(p.y, q.y),
  width: Math.min(p.x + p.width, q.x + q.width) - Math.max(p.x, q.x),
  height: Math.min(p.y + p.height, q.y + q.height) - Math.max(p.y, q.y)});
const shapes = [...svg.querySelectorAll('rect, path, polygon, ellipse')]
  .filter(e => !(e.tagName === 'path' && (e.getAttribute('fill') || '').toLowerCase() === 'none'))
  .map(e => ({e, b: e.getBBox()}))
  .filter(s => s.b.width > 30 && s.b.height > 12 && !(s.b.width >= vb.width * 0.95 && s.b.height >= vb.height * 0.95));
const isWhite = t => (t.getAttribute('fill') || '').toUpperCase() === '#FFFFFF';
const glyph = (t, b) => {  // 字形的上下範圍（行框含行距，用它量上下會誤報）
  const fs = parseFloat(getComputedStyle(t).fontSize), y = parseFloat(t.getAttribute('y'));
  return {top: y - fs * 0.8, bottom: y + fs * 0.15};
};
const texts = [...svg.querySelectorAll('text')].map(t => ({t, b: t.getBBox(), s: t.textContent}));
const boxOf = new Map();  // 文字 → 所在的框（給「壓到線」判斷線是不是被框蓋住）
const out = [];
const members = new Map();
for (const {t, b, s} of texts) {
  const ta = area(b) || 1;
  const cands = shapes.map(h => ({h, cover: area(inter(b, h.b)) / ta}))
                      .filter(c => c.cover >= 0.6)
                      .sort((p, q) => area(p.h.b) - area(q.h.b));
  const box = cands[0] && cands[0].h;
  let msg = `「${s}」 x ${b.x.toFixed(1)}..${(b.x + b.width).toFixed(1)} y ${b.y.toFixed(1)}..${(b.y + b.height).toFixed(1)}`;
  const flags = [];
  const white = isWhite(t), tiny = s.trim().length <= 3;
  if (box) {
    const g = glyph(t, b);
    const l = b.x - box.b.x, r = box.b.x + box.b.width - (b.x + b.width);
    const tp = g.top - box.b.y, bt = box.b.y + box.b.height - g.bottom;
    msg += `  在 ${box.e.tagName} ${box.b.x.toFixed(0)}..${(box.b.x + box.b.width).toFixed(0)}`
         + ` 內，左右留白 ${l.toFixed(1)} / ${r.toFixed(1)}，上下 ${tp.toFixed(1)} / ${bt.toFixed(1)}`;
    const pad = box.b.height <= 40 ? Math.min(PAD, 5) : PAD;
    if (Math.min(l, r) < pad && !(white && tiny)) flags.push('貼框');
    if (Math.min(tp, bt) < 2 && !white) flags.push('貼上下緣');
    boxOf.set(t, box);
    if (!members.has(box)) members.set(box, []);
    members.get(box).push({x: b.x, y: g.top, width: b.width, height: g.bottom - g.top});
  }
  if (!white) {
    for (const h of shapes) {
      if (h === box) continue;
      const i = inter(b, h.b);
      const cover = area(i) / (area(b) || 1);
      const inside = b.x >= h.b.x && b.x + b.width <= h.b.x + h.b.width && b.y >= h.b.y && b.y + b.height <= h.b.y + h.b.height;
      if (i.width > 1 && i.height > 1 && cover > 0.05 && cover < 0.6 && !inside) {
        flags.push(`跨框（壓到 ${h.e.tagName} ${h.b.x.toFixed(0)},${h.b.y.toFixed(0)}）`);
        break;
      }
    }
  }
  if (b.x < vb.x - 0.5 || b.x + b.width > vb.x + vb.width + 0.5 ||
      b.y < vb.y - 0.5 || b.y + b.height > vb.y + vb.height + 0.5) flags.push('超出畫布');
  if (flags.length || ALL) out.push((flags.length ? flags.join('、') + '：' : '') + msg);
}
for (const [box, bs0] of members) {
  if (box.b.height < 60) continue;
  // 框內的子框（例如卡片底部的目的框、面板裡的長條）也算內容
  const kids = shapes.filter(h => h !== box && h.b.x >= box.b.x - 0.5 && h.b.y >= box.b.y - 0.5 &&
    h.b.x + h.b.width <= box.b.x + box.b.width + 0.5 && h.b.y + h.b.height <= box.b.y + box.b.height + 0.5 &&
    area(h.b) < area(box.b) * 0.9).map(h => h.b);
  const bs = bs0.concat(kids);
  if (bs.length < 2) continue;
  const top = Math.min(...bs.map(b => b.y)) - box.b.y;
  const bottom = box.b.y + box.b.height - Math.max(...bs.map(b => b.y + b.height));
  const diff = Math.abs(top - bottom);
  if (diff > 16 && diff > box.b.height * 0.2)
    out.push(`上下不對稱：${box.e.tagName} ${box.b.x.toFixed(0)},${box.b.y.toFixed(0)}（${box.b.width.toFixed(0)}×${box.b.height.toFixed(0)}）`
             + ` 內文字整塊上留白 ${top.toFixed(1)}、下留白 ${bottom.toFixed(1)}`);
}
for (let i = 0; i < texts.length; i++) for (let j = i + 1; j < texts.length; j++) {
  const p = texts[i].b, q = texts[j].b;
  const ox = Math.min(p.x + p.width, q.x + q.width) - Math.max(p.x, q.x);
  const oy = Math.min(p.y + p.height, q.y + q.height) - Math.max(p.y, q.y);
  if (ox > 1 && oy > Math.min(p.height, q.height) * 0.3) out.push(`重疊：「${texts[i].s}」與「${texts[j].s}」`);
}
// 圓：編號圓、圖示、結果標記
const circles = [...svg.querySelectorAll('circle')].map(c => ({cx: +c.getAttribute('cx'), cy: +c.getAttribute('cy'), r: +c.getAttribute('r')}))
  .filter(c => c.r >= 6);
for (let i = 0; i < circles.length; i++) for (let j = i + 1; j < circles.length; j++) {
  const p = circles[i], q = circles[j];
  const d = Math.hypot(p.cx - q.cx, p.cy - q.cy);
  const big = Math.max(p.r, q.r), small = Math.min(p.r, q.r);
  if (d + small <= big + 0.5) continue;               // 一個圓在另一個圓裡（圖示內部）
  if (d < p.r + q.r - 1) out.push(`圓形重疊：(${p.cx.toFixed(0)},${p.cy.toFixed(0)}) r${p.r} 與 (${q.cx.toFixed(0)},${q.cy.toFixed(0)}) r${q.r}`);
}
for (const {t, b, s} of texts) {
  if (isWhite(t)) continue;
  const g = glyph(t, b);
  const tcx = b.x + b.width / 2, tcy = (g.top + g.bottom) / 2;
  for (const c of circles) {
    if (Math.hypot(tcx - c.cx, tcy - c.cy) < c.r) continue;   // 整段寫在圓裡（編號）
    const nx = Math.max(b.x, Math.min(c.cx, b.x + b.width)), ny = Math.max(g.top, Math.min(c.cy, g.bottom));
    if (Math.hypot(nx - c.cx, ny - c.cy) < c.r - 0.5) { out.push(`壓到圓：「${s}」與 (${c.cx.toFixed(0)},${c.cy.toFixed(0)}) r${c.r}`); break; }
  }
}
// 深色直線穿過文字（箭頭、連線）；淡色的格線、分隔線、框線不算
const LIGHT = new Set(['#E5E7EB', '#D1D5DB', '#F3F4F6', '#F9FAFB', '#FFFFFF', 'NONE']);
const lines = [...svg.querySelectorAll('line')].filter(l => {
    const st = (l.getAttribute('stroke') || 'none').toUpperCase();
    const dashed = !!l.getAttribute('stroke-dasharray'), sw = parseFloat(l.getAttribute('stroke-width') || '1');
    return !LIGHT.has(st) && !(dashed && (st === '#9CA3AF' || sw < 1));   // 淡灰虛線、細點線（刻度）當背景
  })
  .map(l => ({el: l, x1: +l.getAttribute('x1'), y1: +l.getAttribute('y1'), x2: +l.getAttribute('x2'), y2: +l.getAttribute('y2')}))
  .filter(l => Math.hypot(l.x2 - l.x1, l.y2 - l.y1) >= 12 && (Math.abs(l.x1 - l.x2) < 0.5 || Math.abs(l.y1 - l.y2) < 0.5));
for (const {t, b, s} of texts) {
  if (isWhite(t) && s.trim().length <= 3) continue;   // 編號圓、圖示裡的字
  const g = glyph(t, b);
  const box = boxOf.get(t);
  for (const l of lines) {
    // 線畫在文字所在的框之前（文件順序在前）＝被框蓋住
    if (box && (box.e.compareDocumentPosition(l.el) & Node.DOCUMENT_POSITION_PRECEDING)) continue;
    let hit;
    if (Math.abs(l.y1 - l.y2) < 0.5) hit = l.y1 > g.top + 1 && l.y1 < g.bottom - 1 && Math.min(l.x1, l.x2) < b.x + b.width - 1 && Math.max(l.x1, l.x2) > b.x + 1;
    else hit = l.x1 > b.x + 1 && l.x1 < b.x + b.width - 1 && Math.min(l.y1, l.y2) < g.bottom - 1 && Math.max(l.y1, l.y2) > g.top + 1;
    if (hit) { out.push(`壓到線：「${s}」被 (${l.x1},${l.y1})–(${l.x2},${l.y2}) 穿過`); break; }
  }
}
// 參考線（虛線）被後畫的不透明色塊蓋住
const opaque = [...svg.querySelectorAll('rect, polygon, path')].filter(e => {
  const fill = (e.getAttribute('fill') || '#000').toLowerCase();
  const op = parseFloat(e.getAttribute('fill-opacity') || e.getAttribute('opacity') || '1');
  // 白底與極淡底的框是刻意壓在線上的標籤，不算；只抓彩色色塊（長條、節點）
  return fill !== 'none' && fill !== 'transparent' && op >= 0.95 && !['#ffffff', '#fff', 'white', '#f9fafb', '#f3f4f6'].includes(fill);
}).map(e => ({e, b: e.getBBox()}));
for (const l of lines) {
  if (!l.el.getAttribute('stroke-dasharray')) continue;
  for (const o of opaque) {
    if (!(l.el.compareDocumentPosition(o.e) & Node.DOCUMENT_POSITION_FOLLOWING)) continue;
    let cover = 0;
    if (Math.abs(l.x1 - l.x2) < 0.5 && l.x1 > o.b.x + 0.5 && l.x1 < o.b.x + o.b.width - 0.5)
      cover = Math.min(Math.max(l.y1, l.y2), o.b.y + o.b.height) - Math.max(Math.min(l.y1, l.y2), o.b.y);
    else if (Math.abs(l.y1 - l.y2) < 0.5 && l.y1 > o.b.y + 0.5 && l.y1 < o.b.y + o.b.height - 0.5)
      cover = Math.min(Math.max(l.x1, l.x2), o.b.x + o.b.width) - Math.max(Math.min(l.x1, l.x2), o.b.x);
    if (cover > 4) { out.push(`參考線被蓋住：(${l.x1},${l.y1})–(${l.x2},${l.y2}) 被後畫的 ${o.e.tagName} ${o.b.x.toFixed(0)},${o.b.y.toFixed(0)} 蓋住 ${cover.toFixed(0)}`); break; }
  }
}
out.push(`共 ${texts.length} 個 <text> 元素，列出 ${out.length} 項`);
document.getElementById('out').textContent = out.join('\\n');
</script>""".replace("__PAD__", str(a.pad)).replace("__ALL__", "true" if a.all else "false")
tmp = tempfile.NamedTemporaryFile("w", suffix=".html", delete=False, encoding="utf-8")
tmp.write(page)
tmp.close()
r = subprocess.run([CHROME, "--headless=new", "--disable-gpu",
                    "--dump-dom", f"file://{tmp.name}"], capture_output=True, text=True)
os.unlink(tmp.name)
dom = r.stdout
print(html.unescape(dom[dom.index('<pre id="out">') + 14: dom.index("</pre>")]))
