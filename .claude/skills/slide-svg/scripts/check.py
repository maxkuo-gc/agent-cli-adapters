"""交付前檢查：把「貼進 PowerPoint 才會壞」與繪圖規範裡能自動判斷的規則自動化。

用法：uv run --no-project --with fonttools python <skill 目錄>/scripts/check.py <a.svg> [b.svg ...] [--pptx 簡報.pptx | --slide-pt 720] [--foot-lines 行數]
  --foot-lines：這頁的頁尾註記有幾行（0～2，預設 0），高度上限跟著變（約 792／759／725）。
  （mock.py 的 --foot 收的是頁尾文字，兩個不一樣。）

錯誤（exit 1）：
  - XML 解析失敗（例如文字裡的 <PRD> 沒跳脫，Chrome 會整張顯示破圖）
  - 根元素 font-family 不是以 'Microsoft JhengHei' 開頭（PowerPoint 在字型切換處插入方框）
  - 文字用到 PowerPoint 內建微軟正黑體沒有的字元（≥ ≤ − ≈ ⋯ ✓ 等）
  - 用了 marker、dominant-baseline、foreignObject（PowerPoint 不支援或渲染不穩）
  - 有鋪滿畫布的底色矩形（要去背；fill 屬性、style 裡的 fill、沒寫 fill 時的預設黑色都算），或根元素帶背景
  - emoji 與符號字元（⟲ ✕ ▶ 這類，要畫成圖形）
警告：
  - 色盤外的顏色（含 #abc、rgb()、色名）、字級小於 12、整張字級中位數小於 13、圖偏高、
    文字估算超出畫布左右或上下緣、文字開頭有空白（PowerPoint 會吃掉）

字級換算成 pt：所有寬度共用同一個縮放（整頁 1600 寬＝投影片標題下方 1328/1440 寬）。
預設投影片 720pt 寬（10 吋，每單位約 0.415pt）；別的簡報用 --pptx 讀實際尺寸，或 --slide-pt 指定。
門檻常數都在 svgkit.py（MAX_H、MIN_FONT…），和 svgkit、mock.py 共用。
"""
import os
import re
import statistics
import sys
import xml.etree.ElementTree as ET

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from svgkit import (ALLOWED_COLOURS, MIN_FONT, MIN_MEDIAN_FONT, SLIDE_PT, max_h,  # noqa: E402
                    slide_pt_from_pptx, unit_pt, w)

NS = "{http://www.w3.org/2000/svg}"
DFONTS = "/Applications/Microsoft PowerPoint.app/Contents/Resources/DFonts/"
# 讀不到 PowerPoint 字型檔時的後備清單（MSJH.ttf／MSJHBD.ttf 缺的字）
KNOWN_MISSING = set("≥≤−≈⋯✓✔✗✘")
SYMBOLS = re.compile("[←-⇿☀-➿⟰-⟿⤀-⥿■-◿\U0001F000-\U0001FAFF]")
SYMBOL_OK = set("→←↑↓⇄○●■□▲△▼▽◆◇")  # 這些在微軟正黑體裡都有、也不是 emoji
slide_pt = SLIDE_PT
foot_lines = 0
args = sys.argv[1:]
for opt in ("--pptx", "--slide-pt", "--foot-lines"):
    if opt in args:
        i = args.index(opt)
        if opt == "--pptx":
            slide_pt = slide_pt_from_pptx(args[i + 1])
        elif opt == "--slide-pt":
            slide_pt = float(args[i + 1])
        else:
            foot_lines = int(args[i + 1])
        del args[i:i + 2]
limit_h = max_h(foot_lines)
pt_per_unit = unit_pt(slide_pt)
NAMED_OK = {"none", "transparent", "currentcolor", "inherit"}


def style_fill(el):
    """fill 的實際值：style 裡的 fill 優先於屬性；都沒寫回傳 None（SVG 預設是黑色）。"""
    m = re.search(r"(?:^|;)\s*fill\s*:\s*([^;]+)", el.get("style") or "")
    if m:
        return m.group(1).strip().lower()
    v = el.get("fill")
    return v.strip().lower() if v is not None else None


def norm_colour(c):
    c = c.strip()
    if re.fullmatch(r"#[0-9A-Fa-f]{3}", c):
        return "#" + "".join(ch * 2 for ch in c[1:]).upper()
    return c.upper()


def load_cmap():
    try:
        from fontTools.ttLib import TTFont
    except ImportError:
        return None, "（沒有 fontTools，改用後備缺字清單；用 uv run --with fonttools 執行可做完整檢查）"
    if not os.path.exists(DFONTS + "MSJH.ttf"):
        return None, "（找不到 PowerPoint 內建字型，改用後備缺字清單）"
    cm = set(TTFont(DFONTS + "MSJH.ttf").getBestCmap()) & set(TTFont(DFONTS + "MSJHBD.ttf").getBestCmap())
    return cm, ""


CMAP, CMAP_NOTE = load_cmap()


def texts_with_size(root):
    """(文字, 字級, 是否等寬, 所屬元素) for every text run, with font-size/font-family inherited."""
    out = []

    def walk(el, size, mono):
        size = float(el.get("font-size", size)) if el.get("font-size") else size
        fam = el.get("font-family")
        if fam:
            mono = "Menlo" in fam or "Consolas" in fam or "mono" in fam.lower()
        tag = el.tag.replace(NS, "")
        if tag in ("text", "tspan") and el.text:
            out.append((el.text, size, mono, el))
        for ch in el:
            walk(ch, size, mono)
            if ch.tail and ch.tail.strip() and tag in ("text", "tspan"):
                out.append((ch.tail, size, mono, el))

    walk(root, 16.0, False)
    return out


def check(path):
    errors, warns, info = [], [], []
    if not os.path.isfile(path):
        return [f"找不到 SVG（產生器是不是失敗了？）：{path}"], [], []
    try:
        tree = ET.parse(path)
    except ET.ParseError as e:
        return [f"XML 解析失敗：{e}（文字裡的 < > & 要寫成 &lt; &gt; &amp;）"], [], []
    root = tree.getroot()
    vb = root.get("viewBox", "").split()
    W = float(vb[2]) if len(vb) == 4 else float(root.get("width", 0))
    H = float(vb[3]) if len(vb) == 4 else float(root.get("height", 0))
    runs = texts_with_size(root)
    outlined = not runs

    if not outlined:
        fam = root.get("font-family", "")
        if not fam.lstrip("'\"").startswith("Microsoft JhengHei"):
            errors.append(f"根元素 font-family 要以 'Microsoft JhengHei' 開頭，現在是：{fam or '（沒有）'}")

    alltext = "".join(r[0] for r in runs)
    if CMAP is not None:
        missing = sorted({ch for ch in alltext if ord(ch) > 127 and ord(ch) not in CMAP})
    else:
        missing = sorted({ch for ch in alltext if ch in KNOWN_MISSING})
    if missing:
        errors.append("PowerPoint 字型沒有這些字元：" + " ".join(missing) +
                      "（≥→≧、≤→≦、−→–、≈→≒、⋯→…；勾叉改用 mark()／cross() 畫）" + CMAP_NOTE)
    syms = sorted({ch for ch in alltext if SYMBOLS.match(ch) and ch not in SYMBOL_OK and ch not in missing})
    if syms:
        errors.append("emoji 或符號字元要改畫成圖形：" + " ".join(syms))

    raw = open(path, encoding="utf-8").read()
    for bad, why in (("marker", "箭頭畫成 line＋polygon"), ("dominant-baseline", "用 text-anchor＋手算 baseline"),
                     ("foreignObject", "PowerPoint 不支援")):
        if re.search(rf"<{bad}\b|\b{bad}(-end|-start|-mid)?=", raw):
            errors.append(f"用了 {bad}：{why}")

    for el in root.iter(NS + "rect"):
        try:
            x, y = float(el.get("x", 0)), float(el.get("y", 0))
            rw, rh = float(str(el.get("width", 0)).rstrip("%")), float(str(el.get("height", 0)).rstrip("%"))
        except ValueError:
            continue
        if str(el.get("width", "")).endswith("%"):
            rw, rh = rw / 100 * W, rh / 100 * H
        fill = style_fill(el)
        op = el.get("fill-opacity") or el.get("opacity")
        if x <= 1 and y <= 1 and rw >= W * 0.95 and rh >= H * 0.95 and fill not in NAMED_OK \
                and not (op is not None and float(op) == 0):
            errors.append(f"有鋪滿畫布的底色矩形（fill={fill or '沒寫，預設黑色'}），要去背")
    if re.search(r"background", root.get("style") or ""):
        errors.append("根元素 style 帶背景，要去背")

    colours = set(re.findall(r'(?:fill|stroke)\s*(?:=\s*"|:\s*)\s*(#[0-9A-Fa-f]{3,6}\b|rgba?\([^)]*\)|[A-Za-z]+)', raw))
    off = sorted({c for c in colours if c.lower() not in NAMED_OK and norm_colour(c) not in ALLOWED_COLOURS})
    if off:
        warns.append("色盤外的顏色：" + " ".join(off) + "（確認是刻意的，例如沿用的現成圖）")

    if runs:
        sizes = [s for _, s, _, _ in runs]
        # 圖示圓裡的白字（AI、API、{ }、λ）本來就小，不算
        small = sorted({s for t, s, _, el in runs if s < MIN_FONT
                        and not (len(t.strip()) <= 3 and (el.get("fill") or "").upper() == "#FFFFFF")})
        if small:
            warns.append(f"字級小於 {MIN_FONT}：{', '.join(f'{s:g}' for s in small)}")
        body = [s for t, s, _, el in runs
                if not (len(t.strip()) <= 3 and (el.get("fill") or "").upper() == "#FFFFFF")] or sizes
        lo = min(body)
        med = statistics.median(body)
        info.append(f"最小字級 {lo:g}（投影片上約 {lo * pt_per_unit:.1f}pt）；中位數 {med:g}；"
                    f"14 號以下 {sum(1 for s in sizes if s < 14)} 處／共 {len(sizes)} 個文字片段（含 tspan，和 measure.py 數的 <text> 個數不同）")
        if med < MIN_MEDIAN_FONT:
            warns.append(f"字級中位數 {med:g} 小於 {MIN_MEDIAN_FONT}：整張圖的字偏小，減少內容或拆圖，不要再縮字")

    if H > limit_h:
        warns.append(f"{W:g}×{H:g} 偏高（頁尾 {foot_lines} 行時高度上限約 {limit_h}），放進投影片會被縮小")

    for el in root.iter(NS + "text"):
        first = el.text if el.text else (el[0].text if len(el) and el[0].tag == NS + "tspan" else "")
        if first and first.startswith(" "):
            warns.append(f"文字開頭有空白（PowerPoint 會吃掉，改用 x 位移）：「{''.join(el.itertext())}」")
    for el in root.iter(NS + "text"):
        if el.get("x") is None:
            continue
        x = float(el.get("x"))
        s = "".join(el.itertext())
        size = float(el.get("font-size", 16))
        tw = w(s, size, el.get("font-weight") in ("700", "bold"), "Menlo" in (el.get("font-family") or ""))
        anchor = el.get("text-anchor", "start")
        x0 = x - (tw if anchor == "end" else tw / 2 if anchor == "middle" else 0)
        if x0 < -1 or x0 + tw > W + 1:
            warns.append(f"文字估算超出畫布（{x0:.0f}..{x0 + tw:.0f}／{W:g}）：「{s}」")
        y = float(el.get("y", 0))
        if y - size * 0.85 < -1 or y + size * 0.3 > H + 1:
            warns.append(f"文字超出畫布上下緣（baseline {y:g}，字級 {size:g}，畫布高 {H:g}）：「{s}」")
    if outlined:
        info.append("外框版（沒有 <text>），略過字型相關檢查")
    info.insert(0, f"{W:g}×{H:g}（投影片 {slide_pt:g}pt 寬）")
    return errors, warns, info


rc = 0
for p in args:
    e, wn, inf = check(p)
    status = "FAIL" if e else ("WARN" if wn else "OK")
    print(f"[{status}] {p}  " + "；".join(inf))
    for m in e:
        print("  錯誤：" + m)
    for m in wn:
        print("  警告：" + m)
    rc |= bool(e)
sys.exit(1 if rc else 0)
