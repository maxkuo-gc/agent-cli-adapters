"""slide-svg 共用元件：色盤與尺寸常數、文字寬度估算、卡片與節點、泳道與分組、表格、時間軸與長條、標記與圖示、圖例、箭頭。

產生器開頭（執行時用 PYTHONPATH=<skill 目錄>/scripts 讓它找得到這個模組）：

    import sys
    sys.dont_write_bytecode = True     # 不要在 skill 資料夾留下 __pycache__
    from svgkit import *

    c = Canvas(FULL_W)                                     # 整頁 1600；半頁 HALF_W；小欄 NARROW_W
    c.card(40, 60, 300, 200, NAVY, "第一步", ["說明"], tag="誰來做", icon="code", num="①")
    c.save(sys.argv[1], foot_lines=0)   # 高度自動取內容下緣 + 6；foot_lines＝頁尾註記行數（偏高提醒照它算）

座標一律是 SVG 單位。文字預設會做 XML 跳脫（`<PRD>` 直接寫），已跳脫的字串加 raw=True。
文字寬度是估算值（中文＝字級、英數＝0.56 倍、等寬 0.6 倍、粗體再乘 1.04），偏保守；
要精確就用 measure.py 實測。傳 maxw 時超出直接 AssertionError，讓問題在產生時就暴露。
"""
import math
import os
import re
import sys
import zipfile
from xml.sax.saxutils import escape as _esc

SANS = "'Microsoft JhengHei','微軟正黑體','PingFang TC','Noto Sans TC','Heiti TC',sans-serif"
MONO = "Menlo,Consolas,monospace"

# 語意色盤：(底色, 框線, 標題, 標籤)
TAUPE = ("#F5F3EF", "#857A6E", "#574C40", "#6B6054")    # 人工操作、使用者、客戶
NAVY = ("#EEF2F7", "#2E4A6B", "#1F3A5F", "#3F5F86")     # 我方程式、服務、函式
TEAL = ("#EEF5F4", "#3F7A78", "#2E5E5C", "#2E5E5C")     # 模型、AI 服務
OCHRE = ("#F7F2E8", "#A8843F", "#6E5626", "#8A6A2C")    # 程式檢查、品質門檻、等待、目標與上限線、需要注意；外部 API 視簡報
GREEN = ("#F3F6F2", "#6F8F72", "#3F5C42", "#4D6A50")    # 資料、檔案、結果、使用者畫面、達標
SLATE = ("#F1F2F6", "#5B6787", "#3E4866", "#5B6787")    # 只代表資料庫
BRICK = ("#F4E7E5", "#A65A52", "#7A3B35", "#8C4A43")    # 失敗、警示（少量：比例條、結果標記）
NEUTRAL = ("#E5E7EB", "#6B7280", "#374151", "#6B7280")  # 對照組、未採用的做法
PLAIN = ("#FFFFFF", "#9CA3AF", "#374151", "#6B7280")    # 白底灰框：不屬於任何類別的節點（例：赭色已代表程式檢查時的外部 API）

INK = "#4B5563"      # 箭頭、連線
TEXT = "#1F2937"     # 內文
SUB = "#374151"      # 圖例、次標題
MUTED = "#6B7280"    # 補充說明、次要連線
FAINT = "#9CA3AF"    # 白卡框線、停用文字、引導線
LINE = "#D1D5DB"     # 淡框線、結論帶框線、直軌
SEP = "#E5E7EB"      # 分隔線、軌道
WHITE = "#FFFFFF"
INK_DARK = "#111827"  # 畫面內大標（少用）
CLAUDE = "#D97757"   # Claude 品牌色，只用在 Claude 圖示
HEADER_BAND = "#E7EEE6"  # 帶表頭卡片的表頭底色
HEADER_RULE = "#B9C7BA"  # 帶表頭卡片的表頭下緣
SECONDARY_DB = "#E3E6EE"  # 資料庫圓柱頂面
WRITE_LINE = "#8FA892"   # 寫入／附屬關係的細虛線
BG_SOFT = "#F9FAFB"      # 極淡灰底（表格斑馬列、程式碼區）
BG_GRAY = "#F3F4F6"      # 淡灰底（停用、背景區塊）

PALETTES = {"TAUPE": TAUPE, "NAVY": NAVY, "TEAL": TEAL, "OCHRE": OCHRE, "GREEN": GREEN,
            "SLATE": SLATE, "BRICK": BRICK, "NEUTRAL": NEUTRAL, "PLAIN": PLAIN}
ALLOWED_COLOURS = {c.upper() for p in PALETTES.values() for c in p} | {
    c.upper() for c in (INK, TEXT, SUB, MUTED, FAINT, LINE, SEP, WHITE, INK_DARK, CLAUDE,
                        HEADER_BAND, HEADER_RULE, SECONDARY_DB, WRITE_LINE, BG_SOFT, BG_GRAY, "#000000", "#DCE4EE")}

ON_NAVY = "#DCE4EE"      # 深藍實心底上的次要文字（等寬英文名）

# 圖例方塊、步驟卡圖示等共用尺寸
CARD_R = 14
CARD_SW = 2.2

# ---- 投影片與尺寸（check.py、mock.py 共用，改這裡就好）---------------------------------
# 投影片寬（pt）。預設 10 吋寬的 16:9（720 × 405pt，ppt/presentation.xml 的 sldSz cx=9144000）；
# PowerPoint 新建的 16:9 是 13.333 吋＝960pt。預設取較窄的 720：同一張圖在窄的投影片上字最小，照它訂的
# 字級下限放到寬的投影片只會更大。實際尺寸用 slide_pt_from_pptx() 讀，不要憑印象假設。
SLIDE_PT = 720
SLIDE_PX, SLIDE_H_PX = 1440, 810                        # 整頁模擬的投影片（px）
# 以下是一種常見的 16:9 版型（標題在上方約 136px 內）；簡報版型不同時改這幾個數字。
IMG_LEFT_PX, IMG_TOP_PX, FULL_IMG_PX = 56, 136, 1328   # 圖在投影片上的位置（以 1440 寬計）
BOTTOM_PAD_PX, FOOT_LINE_PX = 16, 28                   # 投影片下緣留白、每行頁尾註記占的高度
FULL_W, HALF_W, NARROW_W = 1600, 960, 600              # 整頁、半頁（左側約 58%）、右側小欄


def max_h(foot_lines=0):
    """圖的高度上限（SVG 單位）：標題下方到投影片下緣（扣掉頁尾註記）放得下的高度。"""
    return int((SLIDE_H_PX - BOTTOM_PAD_PX - FOOT_LINE_PX * foot_lines - IMG_TOP_PX) / (FULL_IMG_PX / FULL_W))


MAX_H = max_h(0)               # 約 792：沒有頁尾註記
MAX_H_WITH_FOOT = max_h(1)     # 約 759：一行頁尾註記（兩行約 725，用 max_h(2)）
MIN_FONT = 12                  # 最小字級（圖示圓裡的白字例外）
BODY_FONT = 14.5               # 內文的目標字級
MIN_MEDIAN_FONT = 13           # 整張圖字級中位數的下限；資訊密集的圖約 13.5～14

# 渲染與實測用的 Chrome；不在預設位置時設環境變數 CHROME_PATH。
CHROME = os.environ.get("CHROME_PATH") or "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"


def unit_pt(slide_pt=SLIDE_PT):
    """每個 SVG 單位在投影片上約幾 pt（所有寬度共用同一個縮放）。720pt 的投影片約 0.415。"""
    return slide_pt * FULL_IMG_PX / SLIDE_PX / FULL_W


def slide_pt_from_pptx(path):
    """讀 pptx 的投影片寬（pt）。只讀，不改檔。"""
    with zipfile.ZipFile(path) as z:
        xml = z.read("ppt/presentation.xml").decode("utf-8")
    cx = int(re.search(r'<p:sldSz[^>]*\scx="(\d+)"', xml).group(1))
    return cx / 12700


def w(s, size, bold=False, mono=False):
    """估算文字寬度（SVG 單位）。中文與全形字＝字級；英數 0.56 倍（等寬 0.6）；粗體再乘 1.04。"""
    latin = 0.6 if mono else 0.56
    total = sum(size if ord(ch) > 0x2E7F else size * latin for ch in s)
    return total * (1.04 if bold else 1)


def f(v):
    """座標輸出：最多一位小數，去掉多餘的 0。"""
    return f"{v:.1f}".rstrip("0").rstrip(".")


def mid(y, h, size):
    """讓 size 號字在 y..y+h 之間垂直置中的 baseline（不用 dominant-baseline）。"""
    return y + h / 2 + size * 0.36


def _attr_dash(dash):
    return f' stroke-dasharray="{dash}"' if dash else ""


class Canvas:
    def __init__(self, width=1600, font=SANS):
        self.W = width
        self.font = font
        self.out = []
        self.bottom = 0.0
        self.problems = []

    # ------------------------------------------------------------------ 基本
    def raw(self, s):
        self.out.append("  " + s)

    def comment(self, s):
        self.out.append("")
        self.out.append(f"  <!-- {s} -->")

    def extend(self, y):
        """手動告知內容下緣（path 這類算不出範圍的元素用）。"""
        self.bottom = max(self.bottom, y)

    def _span(self, x0, x1, y_bottom, what, y_top=None):
        self.bottom = max(self.bottom, y_bottom)
        if x0 < -0.5 or x1 > self.W + 0.5:
            self.problems.append(f"超出畫布左右（{f(x0)}..{f(x1)}）：{what}")
        if y_top is not None and y_top < -0.5:
            self.problems.append(f"超出畫布上緣（y {f(y_top)}）：{what}")

    def _path_extent(self, d, what):
        """估 path 的範圍：只取絕對座標指令（M L Q C S T 的座標對、H V）。相對指令（小寫）略過。"""
        xs, ys = [], []
        for cmd, args in re.findall(r"([MLQCSTHV])([^A-Za-z]*)", d):
            nums = [float(n) for n in re.findall(r"-?\d+(?:\.\d+)?", args)]
            if cmd == "H":
                xs += nums
            elif cmd == "V":
                ys += nums
            else:
                xs += nums[0::2]
                ys += nums[1::2]
        if xs and ys:
            self._span(min(xs), max(xs), max(ys), what, min(ys))

    def text(self, x, y, s, size=15, fill=TEXT, bold=False, anchor="start", mono=False, maxw=None,
             raw=False):
        """單行文字，回傳估算寬度。anchor：start／middle／end。"""
        plain = s if not raw else s.replace("&lt;", "<").replace("&gt;", ">").replace("&amp;", "&")
        tw = w(plain, size, bold, mono)
        if maxw is not None:
            assert tw <= maxw, f"文字超出 {f(maxw)}（估 {f(tw)}）：{plain}"
        body = s if raw else _esc(s)
        a = f'x="{f(x)}" y="{f(y)}" font-size="{size}" fill="{fill}"'
        if anchor != "start":
            a += f' text-anchor="{anchor}"'
        if bold:
            a += ' font-weight="700"'
        if mono:
            a += f' font-family="{MONO}"'
        self.raw(f"<text {a}>{body}</text>")
        x0 = x - (tw if anchor == "end" else tw / 2 if anchor == "middle" else 0)
        self._span(x0, x0 + tw, y + size * 0.3, plain, y - size * 0.85)
        return tw

    def rich(self, x, y, runs, size=15, fill=TEXT, anchor="start", maxw=None):
        """一行混排：runs＝[(字串, {"bold":True, "fill":..., "mono":True, "size":14}), ...]，回傳估算寬度。"""
        parts, tw = [], 0.0
        for s, o in runs:
            o = o or {}
            sz = o.get("size", size)
            tw += w(s, sz, o.get("bold", False), o.get("mono", False))
            a = ""
            if "fill" in o:
                a += f' fill="{o["fill"]}"'
            if o.get("bold"):
                a += ' font-weight="700"'
            if o.get("mono"):
                a += f' font-family="{MONO}"'
            if "size" in o:
                a += f' font-size="{sz}"'
            parts.append(f"<tspan{a}>{_esc(s)}</tspan>" if a else _esc(s))
        if maxw is not None:
            assert tw <= maxw, f"文字超出 {f(maxw)}（估 {f(tw)}）：{''.join(s for s, _ in runs)}"
        # 錨點自己算，tspan 混排時 text-anchor 在 PowerPoint 不可靠
        x0 = x - (tw if anchor == "end" else tw / 2 if anchor == "middle" else 0)
        self.raw(f'<text x="{f(x0)}" y="{f(y)}" font-size="{size}" fill="{fill}">{"".join(parts)}</text>')
        self._span(x0, x0 + tw, y + size * 0.3, "".join(s for s, _ in runs), y - size * 0.85)
        return tw

    def rect(self, x, y, wd, h, r=12, fill=WHITE, stroke=None, sw=1.5, dash=None, opacity=None):
        st = f' stroke="{stroke}" stroke-width="{sw}"' if stroke else ""
        op = f' fill-opacity="{opacity}"' if opacity is not None else ""
        self.raw(f'<rect x="{f(x)}" y="{f(y)}" width="{f(wd)}" height="{f(h)}" rx="{f(r)}" '
                 f'fill="{fill}"{op}{st}{_attr_dash(dash)}/>')
        self._span(x, x + wd, y + h, f"rect@{f(x)},{f(y)}", y)

    def line(self, x1, y1, x2, y2, colour=INK, width=2, dash=None, cap=None):
        c = f' stroke-linecap="{cap}"' if cap else ""
        self.raw(f'<line x1="{f(x1)}" y1="{f(y1)}" x2="{f(x2)}" y2="{f(y2)}" stroke="{colour}" '
                 f'stroke-width="{f(width)}"{_attr_dash(dash)}{c}/>')
        self._span(min(x1, x2), max(x1, x2), max(y1, y2), "line", min(y1, y2))

    def path(self, d, colour=INK, width=2, dash=None, fill="none"):
        self.raw(f'<path d="{d}" fill="{fill}" stroke="{colour}" stroke-width="{f(width)}"'
                 f'{_attr_dash(dash)} stroke-linejoin="round"/>')
        self._path_extent(d, "path")

    def polygon(self, pts, fill, stroke=None, sw=2.2, dash=None):
        st = f' stroke="{stroke}" stroke-width="{f(sw)}"' if stroke else ""
        ps = " ".join(f"{f(x)},{f(y)}" for x, y in pts)
        self.raw(f'<polygon points="{ps}" fill="{fill}"{st}{_attr_dash(dash)}/>')
        self._span(min(p[0] for p in pts), max(p[0] for p in pts), max(p[1] for p in pts), "polygon",
                   min(p[1] for p in pts))

    def circle(self, cx, cy, r, fill, stroke=None, sw=1.5):
        st = f' stroke="{stroke}" stroke-width="{f(sw)}"' if stroke else ""
        self.raw(f'<circle cx="{f(cx)}" cy="{f(cy)}" r="{f(r)}" fill="{fill}"{st}/>')
        self._span(cx - r, cx + r, cy + r, "circle", cy - r)

    # ------------------------------------------------------------------ 箭頭
    def head(self, x, y, direction="r", colour=INK, s=14):
        """箭頭三角形，尖端在 (x, y)。direction：r／l／u／d。"""
        h = s * 0.57
        pts = {"r": [(x, y), (x - s, y - h), (x - s, y + h)],
               "l": [(x, y), (x + s, y - h), (x + s, y + h)],
               "d": [(x, y), (x - h, y - s), (x + h, y - s)],
               "u": [(x, y), (x - h, y + s), (x + h, y + s)]}[direction]
        self.polygon(pts, colour)

    def arrow(self, x1, y1, x2, y2, colour=INK, width=2.4, dash=None, s=14):
        """水平或垂直的直線箭頭，箭頭在 (x2, y2)。不用 marker。斜向或要轉彎用 elbow()。"""
        if abs(y1 - y2) >= 0.01 and abs(x1 - x2) >= 0.01:
            raise ValueError(f"arrow() 只畫水平或垂直（{f(x1)},{f(y1)} → {f(x2)},{f(y2)}）；要轉彎用 elbow()")
        if abs(y1 - y2) < 0.01:
            d = "r" if x2 > x1 else "l"
            back = -12 if d == "r" else 12
            self.line(x1, y1, x2 + back, y2, colour, width, dash)
        else:
            d = "d" if y2 > y1 else "u"
            back = -12 if d == "d" else 12
            self.line(x1, y1, x2, y2 + back, colour, width, dash)
        self.head(x2, y2, d, colour, s)

    def elbow(self, pts, colour=INK, width=2, dash=None, r=8, head=True, s=12):
        """直角折線（圓角），箭頭在最後一點。pts 每段必須水平或垂直。"""
        d = f"M{f(pts[0][0])},{f(pts[0][1])}"
        for i in range(1, len(pts) - 1):
            (ax, ay), (bx, by), (cx, cy) = pts[i - 1], pts[i], pts[i + 1]
            l1, l2 = math.hypot(bx - ax, by - ay), math.hypot(cx - bx, cy - by)
            rr = min(r, l1 / 2, l2 / 2)
            p1 = (bx - (bx - ax) / l1 * rr, by - (by - ay) / l1 * rr)
            p2 = (bx + (cx - bx) / l2 * rr, by + (cy - by) / l2 * rr)
            d += f" L{f(p1[0])},{f(p1[1])} Q{f(bx)},{f(by)} {f(p2[0])},{f(p2[1])}"
        (px, py), (ex, ey) = pts[-2], pts[-1]
        if head:
            dirn = ("r" if ex > px else "l") if abs(ey - py) < 0.01 else ("d" if ey > py else "u")
            back = {"r": (-s + 2, 0), "l": (s - 2, 0), "d": (0, -s + 2), "u": (0, s - 2)}[dirn]
            d += f" L{f(ex + back[0])},{f(ey + back[1])}"
            self.path(d, colour, width, dash)
            self.head(ex, ey, dirn, colour, s)
        else:
            d += f" L{f(ex)},{f(ey)}"
            self.path(d, colour, width, dash)
        self.extend(max(p[1] for p in pts))

    def line_label(self, cx, cy, s, size=13.5, colour=SUB, stroke=LINE, bold=True):
        """線上的白底膠囊標籤（條件、迴圈說明）。"""
        bw = w(s, size, bold) + 22
        h = size + 13
        self.rect(cx - bw / 2, cy - h / 2, bw, h, h / 2, WHITE, stroke, 1.2)
        self.text(cx, mid(cy - h / 2, h, size), s, size, colour, bold, "middle")
        return bw

    # ------------------------------------------------------------------ 卡片與容器
    def card(self, x, y, wd, h, pal, title=None, lines=(), tag=None, icon=None, num=None,
             title_size=19, line_size=14.5, note=None, dash=None, cowork=False):
        """步驟卡：圓角、類別底色與框線；左上圖示＋標籤；置中標題（可加圈號）；說明行；底部灰字補充。

        icon：person／ai／code／lambda／api／card／None；cowork=True 時左上改放人形＋Claude（人與 AI 協作）。
        """
        self.rect(x, y, wd, h, CARD_R, pal[0], pal[1], CARD_SW, dash)
        lx = x + 24
        if cowork:
            self.person(x + 26, y + 26, 13, TAUPE[1])
            self.claude(x + 56, y + 26, 13)
            lx = x + 78
        elif icon:
            self.icon(x + 24, y + 24, icon, pal[1])
            lx = x + 44
        if tag:
            # 純英數且沒有空白的標籤（skill 名、程式名）用等寬；「AWS Lambda」這類用一般字型
            tag_mono = all(ord(ch) < 0x80 for ch in tag) and " " not in tag
            self.text(lx, y + 29 if not cowork else y + 31, tag, 13.5, pal[3], bold=True,
                      mono=tag_mono, maxw=x + wd - 16 - lx)
        ty = y + (78 if (tag or icon or cowork) else 44)
        if title:
            t = f"{num} {title}" if num else title
            self.text(x + wd / 2, ty, t, title_size, pal[2], True, "middle", maxw=wd - 32)
        for i, s in enumerate(lines):
            self.text(x + wd / 2, ty + 32 + i * 24, s, line_size, TEXT, anchor="middle", maxw=wd - 32)
        if note:
            self.text(x + wd / 2, y + h - 16, note, 13, MUTED, anchor="middle", maxw=wd - 32)

    def box(self, x, y, wd, h, pal, title, sub=None, title_size=15.5, dash=None, num=None, icon=None,
            mono=False, sub_mono=False):
        """精簡卡片（流程節點）：標題置中，可加一行說明；num 畫在左上角（編號圓壓在框線上，往上凸 9）。

        icon：person／ai／code／lambda／api／card，畫在左側、垂直置中，文字改在圖示右邊的區域置中。
        mono／sub_mono：標題／說明用等寬字（路徑、程式名，例如 inbox/<id>/）。
        """
        self.rect(x, y, wd, h, 12, pal[0], pal[1], 1.8, dash)
        tx0 = x
        if icon:
            self.icon(x + 24, y + h / 2, icon, pal[1])
            tx0 = x + 40
        cx, room = (tx0 + x + wd) / 2, x + wd - tx0 - 24
        if sub:
            self.text(cx, y + h / 2 - 3, title, title_size, pal[2], True, "middle", mono, maxw=room)
            self.text(cx, y + h / 2 + 17, sub, 13, SUB, anchor="middle", mono=sub_mono, maxw=room)
        else:
            self.text(cx, mid(y, h, title_size), title, title_size, pal[2], True, "middle", mono, maxw=room)
        if num:
            self.badge(x + 14, y + 2, num, pal[1], 11)

    def hexagon(self, x, y, wd, h, pal, title, sub=None, num=None, dash=None):
        """六角形：程式檢查、閘門（一份簡報內固定一個意思）。num 的編號圓壓在左上、往上凸 9；
        放進 group() 時，從 group() 回傳的 y 再往下留 12。"""
        k = h / 2
        pts = [(x + k * 0.6, y), (x + wd - k * 0.6, y), (x + wd, y + k), (x + wd - k * 0.6, y + h),
               (x + k * 0.6, y + h), (x, y + k)]
        self.polygon(pts, pal[0], pal[1], 2.2, dash)
        if sub:
            self.text(x + wd / 2, y + h / 2 - 3, title, 15.5, pal[2], True, "middle", maxw=wd - k * 1.4)
            self.text(x + wd / 2, y + h / 2 + 17, sub, 13, pal[3], anchor="middle", maxw=wd - k * 1.4)
        else:
            self.text(x + wd / 2, mid(y, h, 15.5), title, 15.5, pal[2], True, "middle", maxw=wd - k * 1.4)
        if num:
            self.badge(x + 14, y + 2, num, pal[1], 11)

    def white_card(self, x, y, wd, h, stroke=FAINT, r=12, sw=1.5):
        """白卡：不屬於任何類別的資訊框（沒有標題）。要當流程節點時用 box(..., PLAIN, ...)。"""
        self.rect(x, y, wd, h, r, WHITE, stroke, sw)

    def header_card(self, x, y, wd, h, title, sub=None, pal=GREEN, band=HEADER_BAND, rule=HEADER_RULE):
        """帶表頭的卡片：白底、只圓上方兩角的表頭帶（高 38）。回傳內容區起點 y。"""
        self.rect(x, y, wd, h, 12, WHITE, pal[1], 1.5)
        hb = 38
        self.path(f"M{f(x + 0.75)},{f(y + hb)} V{f(y + 12)} a11.25,11.25 0 0 1 11.25,-11.25 "
                  f"H{f(x + wd - 12)} a11.25,11.25 0 0 1 11.25,11.25 V{f(y + hb)} Z", colour="none", width=0, fill=band)
        self.line(x, y + hb, x + wd, y + hb, rule, 1.2)
        tw = self.text(x + 16, y + 25, title, 16, pal[2], True, maxw=wd - 32)
        if sub:
            self.text(x + 16 + tw + 10, y + 25, sub, 13.5, pal[3], maxw=wd - 42 - tw)
        return y + hb

    def form(self, x, y, wd, rows, title, sub=None, pal=GREEN, key_w=170, row_h=56):
        """設定表單：灰綠表頭，左欄欄位名（中文粗體＋等寬英文鍵），右欄填值。和「工具」卡片刻意不同樣式。

        rows＝[(中文欄名, 英文鍵或 None, 值), ...]；回傳下緣 y。
        """
        h = 38 + len(rows) * row_h
        top = self.header_card(x, y, wd, h, title, sub, pal)
        self.line(x + key_w, top, x + key_w, y + h, SEP, 1.2)
        for i, (zh, en, val) in enumerate(rows):
            ry = top + i * row_h
            if i:
                self.line(x + 1, ry, x + wd - 1, ry, SEP, 1.2)
            if en:
                self.text(x + 16, ry + 24, zh, 15, pal[2], True, maxw=key_w - 24)
                self.text(x + 16, ry + 44, en, 12.5, MUTED, mono=True, maxw=key_w - 24)
            else:
                self.text(x + 16, mid(ry, row_h, 15), zh, 15, pal[2], True, maxw=key_w - 24)
            self.text(x + key_w + 18, mid(ry, row_h, 15), val, 15, TEXT, maxw=wd - key_w - 34)
        return y + h

    def group(self, x, y, wd, h, label=None, stroke=FAINT, colour=SUB, sub=None, fill=WHITE, opacity=None,
              label_size=14, mono=False, sub_mono=False):
        """分組容器：虛線圓角框，名稱在框內左上。用來把同用途的東西框在一起。

        回傳框內內容可以開始的 y（名稱下方）。框內的節點若有編號圓（box／hexagon 的 num，往上凸 9），
        節點上緣要再往下留 12，否則編號圓會撞到名稱。
        """
        self.rect(x, y, wd, h, 11, fill, stroke, 1.4, "6 4", opacity)
        if label:
            tw = self.text(x + 12, y + label_size + 6, label, label_size, colour, True, mono=mono, maxw=wd - 24)
            if sub:
                self.text(x + 12 + tw + 8, y + label_size + 6, sub, 12.5, MUTED, mono=sub_mono, maxw=wd - 32 - tw)
            return y + label_size + 6 + 12
        return y + 12

    def lane(self, y, h, title, sub=None, x=40, wd=None, label_w=170, pal=None, title_size=18):
        """泳道：整寬，左欄層級名稱＋說明，右側放內容。回傳內容區左緣 x。

        預設畫極淡灰底、淡灰虛線框（`BG_SOFT`／`LINE`），裡面的節點自己帶類別色；
        pal 只在整條泳道就是同一類時給（底色會淡淡塗上該類別色，和裡面同色的節點會分不清，少用）。
        泳道之間留 8～12 的間隙；跨泳道的箭頭標籤寫在箭頭旁、起點或終點那條泳道裡有空位的地方，不放在間隙。
        """
        wd = wd or (self.W - 2 * x)
        if pal:
            self.rect(x, y, wd, h, 14, pal[0], pal[1], 1.4, "6 5", 0.6)
        else:
            self.rect(x, y, wd, h, 14, BG_SOFT, LINE, 1.4, "6 5")
        tc = (pal or NEUTRAL)[2]
        self.text(x + 18, y + 20 + title_size, title, title_size, tc, True, maxw=label_w - 28)
        if sub:
            for i, s in enumerate(sub if isinstance(sub, (list, tuple)) else [sub]):
                self.text(x + 18, y + 20 + title_size + 22 + i * 19, s, 13, MUTED, maxw=label_w - 28)
        self.line(x + label_w, y + 12, x + label_w, y + h - 12, SEP, 1.2)
        return x + label_w + 18

    def chip(self, x, y, s, pal, size=14, h=30, bold=True, mono=False, dash=None, fill=None):
        """膠囊標籤，回傳右緣 x。"""
        cw = w(s, size, bold, mono) + 24
        self.rect(x, y, cw, h, h / 2, fill or pal[0], pal[1], 1.3, dash)
        self.text(x + cw / 2, mid(y, h, size), s, size, pal[2], bold, "middle", mono)
        return x + cw

    def tool_chip(self, x, y, zh, en, pal, wd=None, h=30, size=14.5):
        """工具清單：左側中文用途（粗體、標題色），右側等寬英文名稱（標籤色）。回傳右緣 x。"""
        need = w(zh, size, True) + 14 + w(en, 12.5, mono=True) + 28
        wd = wd or need
        assert wd >= need - 0.5, f"工具膠囊太窄：{zh} {en}"
        self.rect(x, y, wd, h, h / 2, pal[0], pal[1], 1.3)
        self.text(x + 14, mid(y, h, size), zh, size, pal[2], True)
        self.text(x + wd - 14, mid(y, h, 12.5), en, 12.5, pal[3], anchor="end", mono=True)
        return x + wd

    def cylinder(self, x, top, wd, h, pal=SLATE, title=None, sub=None, ry=18):
        """資料庫圓柱。top 是頂面橢圓的中心 y，h 是柱身高（頂面中心到底面中心）；整體範圍 top−ry 到 top＋h＋ry。

        標題與說明放在頂面以下的柱身中間；柱身太矮放不下時報錯（矮的圓柱用小一點的 ry 或不放說明）。
        """
        bottom = top + h
        self.raw(f'<path d="M{f(x)},{f(top)} L{f(x)},{f(bottom)} A{f(wd / 2)},{f(ry)} 0 0 0 {f(x + wd)},{f(bottom)} '
                 f'L{f(x + wd)},{f(top)} Z" fill="{pal[0]}" stroke="{pal[1]}" stroke-width="2.5"/>')
        self.raw(f'<ellipse cx="{f(x + wd / 2)}" cy="{f(top)}" rx="{f(wd / 2)}" ry="{f(ry)}" fill="{SECONDARY_DB}" '
                 f'stroke="{pal[1]}" stroke-width="2.5"/>')
        self._span(x, x + wd, bottom + ry, "cylinder", top - ry)
        body_top, body_bottom = top + ry, bottom + ry * 0.6
        need = 17 + (6 + 13 if sub else 0) + 8
        if (title or sub) and body_bottom - body_top < need:
            self.problems.append(f"圓柱柱身 {f(body_bottom - body_top)} 放不下標題與說明（要 {f(need)}）：{title}")
        if title:
            ty = (body_top + body_bottom) / 2 + 6 - (10 if sub else 0)
            self.text(x + wd / 2, ty, title, 17, pal[2], True, "middle", maxw=wd - 20)
            if sub:
                self.text(x + wd / 2, ty + 21, sub, 13, pal[3], anchor="middle", mono=True, maxw=wd - 20)

    # ------------------------------------------------------------------ 標記與圖示
    def badge(self, cx, cy, n, colour, r=11, size=13):
        """編號圓：步驟編號、畫面元素對應編號。"""
        self.circle(cx, cy, r, colour)
        self.text(cx, cy + size * 0.36, str(n), size, WHITE, True, "middle")

    def mark(self, cx, cy, kind="ok", r=11):
        """結果標記：ok 綠勾、bad 磚紅叉、warn 赭色驚嘆號。畫成圖形，不用字元。"""
        if kind == "ok":
            self.circle(cx, cy, r, GREEN[1])
            k = r / 10
            self.raw(f'<polyline points="{f(cx - 4.5 * k)},{f(cy + 0.5 * k)} {f(cx - 1.2 * k)},{f(cy + 3.8 * k)} '
                     f'{f(cx + 5 * k)},{f(cy - 4 * k)}" fill="none" stroke="#FFFFFF" stroke-width="2.4" '
                     f'stroke-linecap="round" stroke-linejoin="round"/>')
        elif kind == "bad":
            self.circle(cx, cy, r, BRICK[1])
            k = r / 11 * 4
            for dx in (1, -1):
                self.line(cx - k * dx, cy - k, cx + k * dx, cy + k, WHITE, 2.4, cap="round")
        else:
            self.circle(cx, cy, r, OCHRE[1])
            self.rect(cx - 1.5, cy - r * 0.5, 3, r * 0.64, 1.2, WHITE)
            self.circle(cx, cy + r * 0.42, 1.6, WHITE)

    def cross(self, x, y, s=1.0, colour=None):
        """「不要做」的小叉（兩條線），左下角在 (x, y)。"""
        colour = colour or BRICK[1]
        self.line(x, y - 9 * s, x + 8 * s, y - 1, colour, 2)
        self.line(x + 8 * s, y - 9 * s, x, y - 1, colour, 2)

    def icon(self, cx, cy, kind, colour, r=13):
        """圓內白色圖形：person／ai／code／lambda（函式）／api（外部服務）／card。"""
        if kind == "person":
            self.person(cx, cy, r, colour)
            return
        self.circle(cx, cy, r, colour)
        if kind == "ai":
            self.text(cx, cy + 4, "AI", 11, WHITE, True, "middle")
        elif kind == "code":
            self.text(cx, cy + 4, "{ }", 11, WHITE, True, "middle", mono=True)
        elif kind == "lambda":
            self.text(cx, cy + 5, "λ", 15, WHITE, True, "middle")
        elif kind == "api":
            self.text(cx, cy + 3.5, "API", 9, WHITE, True, "middle")
        elif kind == "card":
            self.rect(cx - 7, cy - 5.5, 14, 11, 2, WHITE)
            self.line(cx - 4, cy - 1.5, cx + 4, cy - 1.5, colour, 1.4)
            self.line(cx - 4, cy + 2, cx + 2, cy + 2, colour, 1.4)

    def person(self, cx, cy, r, colour):
        self.circle(cx, cy, r, colour)
        self.circle(cx, cy - r * 0.28, r * 0.3, WHITE)
        self.raw(f'<path d="M{f(cx - r * 0.55)},{f(cy + r * 0.62)} a{f(r * 0.55)},{f(r * 0.5)} 0 0 1 '
                 f'{f(r * 1.1)},0 Z" fill="#FFFFFF"/>')

    def claude(self, cx, cy, r):
        """Claude 圖示：12 道長短不一的圓頭光芒＋中心小圓，品牌色。只代表開發時協作的 Claude Code。"""
        lens = [1.0, 0.8, 0.94, 0.76, 1.0, 0.84, 0.9, 0.78, 0.98, 0.82, 0.92, 0.77]
        for k, ln in enumerate(lens):
            a = math.radians(k * 30 + (7 if k % 2 else -4) - 90)
            x2, y2 = cx + math.cos(a) * r * ln, cy + math.sin(a) * r * ln
            x1, y1 = cx + math.cos(a) * r * 0.16, cy + math.sin(a) * r * 0.16
            self.raw(f'<line x1="{f(x1)}" y1="{f(y1)}" x2="{f(x2)}" y2="{f(y2)}" stroke="{CLAUDE}" '
                     f'stroke-width="{f(r * 0.24)}" stroke-linecap="round"/>')
        self.circle(cx, cy, r * 0.22, CLAUDE)

    def cowork(self, cx, cy, r=15, label=None):
        """人與 Claude 互相確認（卡與卡之間的確認點）：Claude ⇄ 人形，下方可加兩行說明。"""
        self.claude(cx - 27, cy, r)
        self.person(cx + 27, cy, r, TAUPE[1])
        for dy, sgn in ((-4, 1), (4, -1)):
            xa, xb = (cx - 8, cx + 5) if sgn > 0 else (cx + 8, cx - 5)
            self.line(xa, cy + dy, xb, cy + dy, MUTED, 1.4)
            self.polygon([(xb + 3 * sgn, cy + dy), (xb - 2 * sgn, cy + dy - 3), (xb - 2 * sgn, cy + dy + 3)], MUTED)
        for i, s in enumerate(label or []):
            self.text(cx, cy + 42 + i * 21, s, 14.5, TAUPE[2], True, "middle")

    # ------------------------------------------------------------------ 圖例與數據
    def legend(self, items, right=None, y=24, size=15, gap=24, x=None):
        """圖例。預設在右上角、最右邊對齊 right（預設畫布寬 − 40）；給 x 時改成從 x 開始靠左排（放在區塊內、列名下方時用）。

        items＝[(文字, 樣式), ...]；樣式：
          色盤 tuple            淡底加框線的方塊（對應卡片、節點）
          ("solid", 色盤)       實心方塊（對應 hbar()、bar() 這類實心長條）
          ("line", 顏色)、("dash", 顏色[, 虛線樣式，預設 "4 3"；等待用 "7 6"、寫入用 "5 5"])、
          ("hex", 色盤)、("group", 色盤)、("mark", "ok"/"bad"/"warn")
        """
        right = self.W - 40 if right is None else right
        widths = [18 + 8 + w(s, size) for s, _ in items]
        if x is None:
            x = right - (sum(widths) + gap * (len(items) - 1))
        for (s, style), iw in zip(items, widths):
            if isinstance(style, tuple) and len(style) == 4:
                self.rect(x, y, 18, 18, 4, style[0], style[1], 2)
            elif style[0] == "solid":
                self.rect(x, y, 18, 18, 4, style[1][1])
            elif style[0] == "line":
                self.line(x, y + 9, x + 18, y + 9, style[1], 3.2)
            elif style[0] == "dash":
                self.line(x, y + 9, x + 18, y + 9, style[1], 2.2, style[2] if len(style) > 2 else "4 3")
            elif style[0] == "hex":
                p = style[1]
                self.polygon([(x + 4, y + 1), (x + 14, y + 1), (x + 18, y + 9), (x + 14, y + 17), (x + 4, y + 17),
                              (x, y + 9)], p[0], p[1], 1.8)
            elif style[0] == "group":
                self.rect(x, y, 18, 18, 4, WHITE, style[1][1], 1.6, "3 2")
            elif style[0] == "mark":
                self.mark(x + 9, y + 9, style[1], 9)
            self.text(x + 26, y + 15, s, size, SUB)
            x += iw + gap

    def hbar(self, x, y, h, segments, label_size=14, gap=2):
        """橫向堆疊長條。segments＝[(寬, 色盤, 文字或 None), ...]，寬度合計就是長條總長（段間空隙從段寬扣）。

        段內放白字；放不下的文字改放在該段下方（色盤標題色，最後一段靠右對齊），
        和前一個下方標籤會重疊時自動換到下一行，並印出提醒。圖例要用 ("solid", 色盤)。
        回傳 (右緣 x, 下緣 y)。
        """
        bottom = y + h
        rows = []  # 每一行下方標籤目前的右緣
        size = label_size - 1
        for i, (wd, pal, s) in enumerate(segments):
            last = i == len(segments) - 1
            self.rect(x, y, wd - (0 if last else gap), h, 4, pal[1])
            if s:
                if w(s, label_size, True) + 16 <= wd - gap:
                    self.text(x + 10, mid(y, h, label_size), s, label_size, WHITE, True)
                else:
                    tw = w(s, size, True)
                    left = x + wd - tw if last else x
                    row = next((k for k, r in enumerate(rows) if left >= r + 10), len(rows))
                    if row == len(rows):
                        rows.append(0)
                    rows[row] = left + tw
                    ly = y + h + size + 6 + row * (size + 8)
                    self.text(x + wd if last else x, ly, s, size, pal[2], True, "end" if last else "start")
                    bottom = max(bottom, ly + 4)
                    print(f"提醒：hbar 段內放不下，改放在下方：{s}", file=sys.stderr)
            x += wd
        return x, bottom

    def bar(self, x, y, wd, h, pal, label=None, sub=None, label_size=14.5, r=4, align="center"):
        """實心長條段（甘特列、時間組成）。白字，預設置中，align="left" 靠左（離左緣 10）；放不下就不放並印提醒。
        圖例要用 ("solid", 色盤)。"""
        self.rect(x, y, wd, h, r, pal[1])
        if label:
            if w(label, label_size, True) + 10 > wd:
                print(f"提醒：bar 寬 {f(wd)} 放不下文字：{label}", file=sys.stderr)
                return
            tx, anc = (x + 10, "start") if align == "left" else (x + wd / 2, "middle")
            if sub and h >= label_size + 13 + 14 and w(sub, 12.5) + 10 <= wd:
                self.text(tx, y + h / 2 - 2, label, label_size, WHITE, True, anc)
                self.text(tx, y + h / 2 + 16, sub, 12.5, WHITE, anchor=anc)
            else:
                if sub:
                    print(f"提醒：bar 高 {f(h)}／寬 {f(wd)} 放不下第二行，已略過：{sub}", file=sys.stderr)
                self.text(tx, mid(y, h, label_size), label, label_size, WHITE, True, anc)

    def axis(self, x0, x1, y, vmin, vmax, ticks, fmt=None, grid_top=None, size=13):
        """數值或時間的水平軸：基線、刻度字（軸下方）、可選的垂直格線（grid_top 到 y）。不加箭頭。

        回傳換算函式 sx(v) → x，甘特列與長條用同一個 sx，保證對齊同一個比例尺。
        """
        fmt = fmt or (lambda v: f"{v:g}")

        def sx(v):
            return x0 + (v - vmin) / (vmax - vmin) * (x1 - x0)

        for v in ticks:
            tx = sx(v)
            if grid_top is not None:
                self.line(tx, grid_top, tx, y, SEP, 1.2)
            self.line(tx, y, tx, y + 5, FAINT, 1.2)
            self.text(tx, y + 5 + size + 4, fmt(v), size, MUTED, anchor="middle")
        self.line(x0, y, x1, y, FAINT, 1.4)
        return sx

    def note_card(self, x, y, wd, h, pal, title, lines=(), num=None, title_size=17, line_size=14.5, gap=28):
        """結論卡：類別底色與框線，標題與條列都靠左（步驟卡 card() 是置中）。內容整塊垂直置中，上下留白相同。
        lines 的每一行可以是字串，或 rich() 的 runs（混排等寬字時用）。"""
        self.rect(x, y, wd, h, CARD_R, pal[0], pal[1], 1.8)
        n = len(lines)
        # 可見範圍：標題字頂（baseline − 0.78 字級）到最後一行字底（baseline ＋ 0.22 字級）
        block = title_size * 0.78 + ((18 + line_size + (n - 1) * gap + line_size * 0.22) if n else title_size * 0.22)
        pad = (h - block) / 2
        if pad < 14:
            self.problems.append(f"結論卡內容高 {f(block)} 放不進卡高 {f(h)}（上下留白 {f(pad)} < 14）：{title}")
        tb = y + pad + title_size * 0.78
        t = f"{num} {title}" if num else title
        self.text(x + 20, tb, t, title_size, pal[2], True, maxw=wd - 40)
        for i, s in enumerate(lines):
            ly = tb + 18 + line_size + i * gap
            if isinstance(s, (list, tuple)):   # 一行混排，同 rich() 的 runs
                self.rich(x + 20, ly, s, line_size, maxw=wd - 40)
            else:
                self.text(x + 20, ly, s, line_size, TEXT, maxw=wd - 40)

    def ref_line(self, x, y_top, y_bottom, label=None, pal=OCHRE, dash="7 5", width=1.6, size=13, pos="top"):
        """垂直參考線（目標、上限、門檻）：預設赭色虛線，線端寫標籤（色盤標題色粗體，置中）。

        要畫在長條之後（文件順序在後），才不會被長條蓋住；measure.py 會抓「參考線被蓋住」。
        pos：top 標籤在線的上端、bottom 在下端。
        """
        self.line(x, y_top, x, y_bottom, pal[1], width, dash)
        if label:
            ly = y_top - 6 if pos == "top" else y_bottom + size + 4
            self.text(x, ly, label, size, pal[2], True, "middle")

    def bar_row(self, y, label, sub, x0, length, pal, value=None, value_x=None, mark=None, inside=None,
                label_x=40, h=30, value_size=17, value_fill=TEXT):
        """對照長條列（前後對照、多列比較）：左側兩行列名（15 號粗體＋12.5 號灰字）、實心長條、數值、結果標記。

        y 是長條上緣；列名的第一行和長條垂直置中。value_x 給定時數值對齊固定欄（多列對照時用，數值才會上下對齊，
        也不會壓到參考線）；不給就接在長條後 10。inside 是長條內靠左的白字（放不下就不放）。
        mark：ok／warn／bad，畫在數值右側。回傳 (長條右緣, 數值或標記的右緣)。
        """
        if label:   # 同一列的第二欄不用再寫列名，label 給空字串
            self.text(label_x, mid(y, h, 15) - (8 if sub else 0), label, 15, TEXT, True, maxw=x0 - label_x - 12)
        if sub:
            self.text(label_x, mid(y, h, 15) + 11, sub, 12.5, MUTED, maxw=x0 - label_x - 12)
        self.rect(x0, y, length, h, 4, pal[1])
        if inside:
            if w(inside, 14, True) + 20 <= length:
                self.text(x0 + 10, mid(y, h, 14), inside, 14, WHITE, True)
            else:
                print(f"提醒：bar_row 長條 {f(length)} 放不下：{inside}", file=sys.stderr)
        right = x0 + length
        if value is not None:
            vx = value_x if value_x is not None else x0 + length + 10
            right = vx + self.text(vx, mid(y, h, value_size), value, value_size, value_fill, True)
        if mark:
            self.mark(right + 18, y + h / 2, mark)
            right += 18 + 11
        return x0 + length, right

    def total_marker(self, x, y_top, y_bottom, value, label="全程", sub=None, value_size=28):
        """時長圖的終點：灰色虛線（y_top 到 y_bottom）＋右側小標、大字總長、可選的灰字補充。回傳文字右緣 x。"""
        self.line(x, y_top, x, y_bottom, MUTED, 1.4, "5 4")
        tx = x + 12
        self.text(tx, y_top + 22, label, 13, MUTED)
        r = self.text(tx, y_top + 22 + 10 + value_size, value, value_size, TEXT, True)
        if sub:
            r = max(r, self.text(tx, y_top + 22 + 10 + value_size + 22, sub, 13, MUTED))
        return tx + r

    def gap_label(self, x0, x1, y, s, pal=OCHRE, size=12.5):
        """空檔標籤：寫在空檔正上方（y 是 baseline），色盤標題色粗體。回傳 (左緣, 右緣) 供檢查相鄰標籤重疊。"""
        cx = (x0 + x1) / 2
        tw = self.text(cx, y, s, size, pal[2], True, "middle")
        return cx - tw / 2, cx + tw / 2

    def table(self, x, y, cols, header, rows, row_h=34, header_h=34, size=14, header_size=14, pad=14):
        """表格：外框 `LINE` 圓角、表頭淡灰底（`BG_GRAY`）粗體、列間 `SEP` 細線。回傳下緣 y。

        cols＝各欄寬；header＝表頭文字（None 表示該欄無標題）；rows＝每列的格子。格子可以是：
          字串                                一般文字
          {"t": 字串, "bold", "mono", "fill"}  帶格式的文字
          {"badge": 顏色, "t": "1"}            編號圓（置中）；顏色用該列所指東西的類別色
          {"chip": 色盤, "t": 字串}            膠囊（靠左）
          {"runs": [...]}                      一行混排（同 rich()）
        SVG 裡的表格用這個中性樣式；PowerPoint 原生表格照專案規格。
        """
        wd = sum(cols)
        h = header_h + len(rows) * row_h
        self.rect(x, y, wd, h, 10, WHITE, LINE, 1.2)
        self.path(f"M{f(x + 0.6)},{f(y + header_h)} V{f(y + 10)} a9.4,9.4 0 0 1 9.4,-9.4 "
                  f"H{f(x + wd - 10)} a9.4,9.4 0 0 1 9.4,9.4 V{f(y + header_h)} Z", colour="none", width=0, fill=BG_GRAY)
        self.line(x, y + header_h, x + wd, y + header_h, LINE, 1.2)
        cx = x
        for cw, hd in zip(cols, header):
            if hd:
                self.text(cx + pad, mid(y, header_h, header_size), hd, header_size, SUB, True, maxw=cw - 2 * pad)
            cx += cw
        for i, row in enumerate(rows):
            ry = y + header_h + i * row_h
            if i:
                self.line(x + 1, ry, x + wd - 1, ry, SEP, 1.1)
            cx = x
            for cw, cell in zip(cols, row):
                if isinstance(cell, str):
                    cell = {"t": cell}
                if "badge" in cell:
                    self.badge(cx + cw / 2, ry + row_h / 2, cell["t"], cell["badge"], 11)
                elif "chip" in cell:
                    ch = min(26, row_h - 8)
                    self.chip(cx + pad, ry + (row_h - ch) / 2, cell["t"], cell["chip"], size=size - 1, h=ch)
                elif "runs" in cell:
                    self.rich(cx + pad, mid(ry, row_h, size), cell["runs"], size, maxw=cw - 2 * pad)
                elif cell.get("t"):
                    self.text(cx + pad, mid(ry, row_h, size), cell["t"], size, cell.get("fill", TEXT),
                              cell.get("bold", False), mono=cell.get("mono", False), maxw=cw - 2 * pad)
                cx += cw
        return y + h

    def pill_row(self, y, texts, x0=40, x1=None, h=56, size=16, gap=20, bold=False):
        """底部重點列（版型 C）：一排等寬白底膠囊，框線 `LINE`，文字置中。回傳下緣 y。"""
        x1 = self.W - 40 if x1 is None else x1
        pw = (x1 - x0 - gap * (len(texts) - 1)) / len(texts)
        for i, s in enumerate(texts):
            px = x0 + i * (pw + gap)
            self.rect(px, y, pw, h, h / 2, WHITE, LINE, 1.4)
            self.text(px + pw / 2, mid(y, h, size), s, size, TEXT, bold, "middle", maxw=pw - 32)
        return y + h

    # ------------------------------------------------------------------ 輸出
    def save(self, path, height=None, pad=6, foot_lines=0):
        """寫出 SVG。height 省略時取內容下緣 + pad。有超出畫布的文字或元素就報錯（先修再交）。
        foot_lines：這頁的頁尾註記行數（0～2），偏高的提醒照它算上限。"""
        h = int(math.ceil(height if height is not None else self.bottom + pad))
        if height is not None and self.bottom > height + 0.5:
            self.problems.append(f"內容下緣 {f(self.bottom)} 超出指定高度 {h}")
        head = (f'<svg xmlns="http://www.w3.org/2000/svg" width="{self.W}" height="{h}" '
                f'viewBox="0 0 {self.W} {h}" font-family="{self.font}">\n'
                "  <!-- 去背：沒有任何底色矩形，投影片的背景會透出來 -->\n")
        with open(path, "w", encoding="utf-8") as fh:
            fh.write(head + "\n".join(self.out) + "\n</svg>\n")
        for p in self.problems:
            print("問題：" + p, file=sys.stderr)
        limit = max_h(foot_lines)
        if h > limit:
            print(f"注意：{self.W}×{h} 偏高（頁尾 {foot_lines} 行時高度上限約 {limit}），"
                  "放進投影片會被縮小；用 mock.py 確認", file=sys.stderr)
        print(path, self.W, h)
        if self.problems:
            raise SystemExit(1)
        return h


# f 是內部的座標格式化，不匯出（避免 import * 蓋掉產生器裡的變數）；w、mid 是公開的工具函式
__all__ = [n for n in dir() if not n.startswith("_") and n not in ("math", "os", "re", "sys", "zipfile", "f")]
