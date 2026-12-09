"""把 SVG 裡的 <text> 轉成外框路徑（<path>），貼進 PowerPoint 時不再依賴字型。

預設用系統的蘋方 TC 取字形（一般體／半粗體，與瀏覽器渲染的預覽一致）；加 --jhenghei 改用
PowerPoint 內建的微軟正黑體（DFonts 的 MSJH.ttf／MSJHBD.ttf，筆畫較細）。
支援 x、y、font-size、font-weight="700"、fill、text-anchor（start／middle／end）、
font-family 含 Menlo／Consolas 的等寬字（改用系統的 Menlo）、以及一層 <tspan>（繼承父層屬性，
只覆寫 font-size、font-weight、fill、font-family）。不支援 transform、letter-spacing、多行 dy。
字型裡沒有的字元會印警告並留空一個字寬。

用法：uv run --no-project --with fonttools python <skill 目錄>/scripts/outline_text.py <in.svg> <out.svg> [--jhenghei]
"""
import re
import sys
import xml.etree.ElementTree as ET

from fontTools.pens.svgPathPen import SVGPathPen
from fontTools.pens.transformPen import TransformPen
from fontTools.ttLib import TTFont

import glob

# 預設用蘋方 TC（一般體 2、半粗體 10），和瀏覽器渲染的預覽 PNG 一致；
# --jhenghei 改用 PowerPoint 內建的微軟正黑體（筆畫較細，貼進投影片看起來偏淡）。
USE_JHENGHEI = "--jhenghei" in sys.argv
if USE_JHENGHEI:
    sys.argv.remove("--jhenghei")
    D = "/Applications/Microsoft PowerPoint.app/Contents/Resources/DFonts/"
    SANS_REG, SANS_BOLD = TTFont(D + "MSJH.ttf"), TTFont(D + "MSJHBD.ttf")
else:
    PF = sorted(glob.glob("/System/Library/AssetsV2/com_apple_MobileAsset_Font*/*/AssetData/PingFang.ttc"))[-1]
    SANS_REG, SANS_BOLD = TTFont(PF, fontNumber=2), TTFont(PF, fontNumber=10)
FONTS = {
    ("sans", False): SANS_REG,
    ("sans", True): SANS_BOLD,
    ("mono", False): TTFont("/System/Library/Fonts/Menlo.ttc", fontNumber=0),
    ("mono", True): TTFont("/System/Library/Fonts/Menlo.ttc", fontNumber=1),
}
CMAPS = {k: f.getBestCmap() for k, f in FONTS.items()}
GSETS = {k: f.getGlyphSet() for k, f in FONTS.items()}
UPM = {k: f["head"].unitsPerEm for k, f in FONTS.items()}
HMTX = {k: f["hmtx"] for k, f in FONTS.items()}
SVG_NS = "http://www.w3.org/2000/svg"
ET.register_namespace("", SVG_NS)
missing = set()
# full-width punctuation classes for the adjacent-pair trim Chrome applies (text-spacing-trim: normal)
OPEN = set("「『（〔【《〈“‘")
CLOSE_BRACKETS = set("」』）〕】》〉”’")
CLOSE = CLOSE_BRACKETS | set("，。、：；！？")


def runs_of(el, inherited):
    """(text, attrs) runs in document order for a <text> with optional <tspan> children."""
    attrs = dict(inherited)
    attrs.update(el.attrib)
    out = []
    if el.text:
        out.append((el.text, attrs))
    for child in el:
        if child.tag.endswith("tspan"):
            ca = dict(attrs)
            ca.update(child.attrib)
            if child.text:
                out.append((child.text, ca))
        if child.tail:
            out.append((child.tail, attrs))
    return out


def font_key(a):
    fam = a.get("font-family", "")
    kind = "mono" if ("Menlo" in fam or "Consolas" in fam or "mono" in fam.lower()) else "sans"
    return kind, a.get("font-weight") in ("700", "bold")


def advance(ch, key, size):
    cm = CMAPS[key]
    if ord(ch) not in cm:
        missing.add(ch)
        return size
    return HMTX[key][cm[ord(ch)]][0] * size / UPM[key]


def glyph_path(ch, key, size, x, y):
    cm = CMAPS[key]
    if ord(ch) not in cm:
        return ""
    pen = SVGPathPen(GSETS[key])
    s = size / UPM[key]
    tp = TransformPen(pen, (s, 0, 0, -s, x, y))
    GSETS[key][cm[ord(ch)]].draw(tp)
    return pen.getCommands()


def convert(src, dst):
    tree = ET.parse(src)
    root = tree.getroot()
    root_attrs = {k: v for k, v in root.attrib.items() if k in ("font-family",)}
    parent_of = {c: p for p in root.iter() for c in p}
    texts = [el for el in root.iter() if el.tag == f"{{{SVG_NS}}}text"]
    for el in texts:
        inherited = dict(root_attrs)
        # inherit from <g> ancestors
        chain = []
        p = parent_of.get(el)
        while p is not None and p is not root:
            chain.append(p)
            p = parent_of.get(p)
        for g in reversed(chain):
            inherited.update({k: v for k, v in g.attrib.items() if k.startswith("font") or k in ("fill", "text-anchor")})
        runs = runs_of(el, inherited)
        a0 = dict(inherited)
        a0.update(el.attrib)
        x = float(a0.get("x", 0))
        y = float(a0.get("y", 0))
        anchor = a0.get("text-anchor", "start")
        # lay out every glyph first (with the browser's adjacent-punctuation trim), then anchor
        flat = [(c, font_key(a), float(a.get("font-size", 16)), i) for i, (t, a) in enumerate(runs) for c in t]
        pos = []
        cx = 0.0
        for k, (c, key, size, i) in enumerate(flat):
            prev = flat[k - 1][0] if k else ""
            nxt = flat[k + 1][0] if k + 1 < len(flat) else ""
            if c in OPEN and prev and (prev in OPEN or prev in CLOSE):
                cx -= size / 2          # opening mark after another full-width mark: drop its leading half
            pos.append(cx)
            adv = advance(c, key, size)
            if c in CLOSE_BRACKETS and nxt in CLOSE_BRACKETS:
                adv -= size / 2         # closing bracket followed by another closing one: drop its trailing half
            cx += adv
        total = cx
        if anchor == "middle":
            x -= total / 2
        elif anchor == "end":
            x -= total
        g = ET.Element(f"{{{SVG_NS}}}g")
        for i, (t, a) in enumerate(runs):
            fill = a.get("fill", "#000000")
            d = [glyph_path(c, key, size, x + pos[k], y) for k, (c, key, size, ri) in enumerate(flat) if ri == i]
            d = " ".join(p for p in d if p)
            if d:
                ET.SubElement(g, f"{{{SVG_NS}}}path", {"d": d, "fill": fill})
        parent = parent_of[el]
        idx = list(parent).index(el)
        parent.remove(el)
        parent.insert(idx, g)
    tree.write(dst, encoding="utf-8", xml_declaration=False)
    if missing:
        print("字型裡沒有、留空的字元：", "".join(sorted(missing)), file=sys.stderr)
    print(dst)


if __name__ == "__main__":
    convert(sys.argv[1], sys.argv[2])
