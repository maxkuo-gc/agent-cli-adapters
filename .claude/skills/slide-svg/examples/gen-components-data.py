"""svgkit 數據元件一覽，同時是「時間花在哪」（時長型時間軸／甘特）的寫法範例。

**題目與數字全部是虛構的示意**（一條假想的部署流程），圖上也印了「示意資料」。不要把這裡的數字或結論搬進任何簡報；
要抄的是寫法：axis() 回傳換算函式 sx，甘特列 bar()、合計長條 hbar()、終點 total_marker() 都用同一個 sx，
保證對齊同一個比例尺；空檔用 gap_label() 標；圖例用 ("solid", 色盤) 對應實心長條；下方 note_card() 是靠左、
上下置中的結論卡。上色依「時間的種類」：主要工作深藍、等待赭色、另一種工作灰綠（style.md〈時間軸〉）。
最下方是「前後對照」：bar_row() 對照長條列（數值對齊固定欄、結果標記）、ref_line() 目標線（畫在長條之後）、
legend(x=...) 靠左的圖例、欄名標方向（越少越好／越多越好）與「換算」。

用法：python3 gen-components-data.py components-data.svg && ../scripts/render.sh components-data.svg
"""
import os
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "scripts"))
from svgkit import *  # noqa: E402,F403

c = Canvas(FULL_W)
c.legend([("建置", ("solid", NAVY)), ("等待", ("solid", OCHRE)), ("部署", ("solid", GREEN))])
c.text(40, 39, "示意：一條部署流程的時間花在哪", 17, SUB, True)
c.chip(40 + w("示意：一條部署流程的時間花在哪", 17, True) + 12, 22, "示意資料，非量測", NEUTRAL, size=13, h=24)

# 時間軸：0–50 分，每 10 分一格
X0, X1 = 220, 1400
AXIS_Y = 262
sx = c.axis(X0, X1, AXIS_Y, 0, 50, range(0, 51, 10), fmt=lambda v: f"{v:g} 分", grid_top=86)

# 甘特列：每段是 (開始分, 結束分)
c.text(40, 128, "建置", 16, NAVY[2], True)
c.text(40, 150, "一次只跑一個", 13.5, MUTED)
jobs = [(0, 9, "A"), (9.5, 18.5, "B"), (21, 30, "C"), (33, 42, "D")]
prev_end = None
for a, b, name in jobs:
    c.bar(sx(a), 104, sx(b) - sx(a), 56, NAVY, name, "9 分")
    if prev_end is not None and a - prev_end > 0:
        c.bar(sx(prev_end), 104, sx(a) - sx(prev_end), 56, OCHRE)
        c.gap_label(sx(prev_end), sx(a), 96, f"{(a - prev_end) * 60:.0f} 秒")
    prev_end = b
c.text(40, 206, "部署", 16, GREEN[2], True)
c.text(40, 228, "每次約 2 分", 13.5, MUTED)
for a, b, _ in jobs:
    c.bar(sx(b), 188, sx(b + 2) - sx(b), 40, GREEN)
c.total_marker(sx(44), 86, AXIS_Y, "44 分", sub="第一個開始到最後一個部署完")

# 合計長條：寬度用同一個 sx 換算，總長＝時間軸上 0 到 44 分
c.text(40, 330, "接在一起看", 16, SUB, True)
c.text(40, 352, "標籤放不下會自動移到下方", 13.5, MUTED)
total = [(36, NAVY, "建置 36 分　82%"), (6, OCHRE, "等待 6 分　14%"), (2, GREEN, "部署　4%")]
right, bottom = c.hbar(X0, 308, 34, [(sx(v) - sx(0), p, s) for v, p, s in total])

# 結論卡：靠左條列、內容上下置中
y = max(bottom, 360) + 28
cw = (1520 - 2 * 24) / 3
cards = [(NAVY, "①", "建置佔八成", ["每次時間幾乎相同", "要更快得減少建置內容"]),
         (OCHRE, "②", "等待夾在中間", ["排隊不照送出順序", "有相依時要一個一個送"]),
         (GREEN, "③", "部署不是瓶頸", ["和下一次建置重疊", "只有最後一次算進總長"])]
for pal, num, title, lines in cards:
    c.note_card(40 + cards.index((pal, num, title, lines)) * (cw + 24), y, cw, 120, pal, title, lines, num=num)

# 前後對照：兩欄各自標方向，數值對齊固定欄，目標線畫在長條之後
y = y + 120 + 40
c.text(40, y, "前後對照", 16, SUB, True)
c.text(40 + w("前後對照", 16, True) + 10, y, "改一個設定前後，同一組指標（示意）", 13.5, MUTED)
COL1, COL2 = 260, 900                  # 兩欄長條的起點
c.text(COL1, y + 34, "每次花費", 14, SUB, True)
c.text(COL1 + w("每次花費", 14, True) + 8, y + 34, "越少越好", 12.5, MUTED)
c.text(COL2, y + 34, "每秒處理量", 14, SUB, True)
c.text(COL2 + w("每秒處理量", 14, True) + 8, y + 34, "換算・越多越好", 12.5, MUTED)
k1, k2 = 300 / 800, 360 / 200          # 兩欄各自的比例尺（單位／值）
rows = [("改動前", "設定 A", 780, NEUTRAL, 120, "warn"), ("改動後", "設定 B（換算）", 520, GREEN, 180, "ok")]
for i, (lab, sub, cost, pal, rate, mk) in enumerate(rows):
    ry = y + 50 + i * 52
    c.bar_row(ry, lab, sub, COL1, cost * k1, NEUTRAL, f"{cost}", value_x=COL1 + 320, label_x=40)
    c.bar_row(ry, "", None, COL2, rate * k2, pal, f"{rate}", value_x=COL2 + 380, mark=mk)
c.ref_line(COL2 + 150 * k2, y + 44, y + 50 + 52 + 34, "目標 150", pos="bottom")
c.legend([("改動前", ("solid", NEUTRAL)), ("改動後、達標", ("solid", GREEN))], x=40, y=y + 50 + 2 * 52 + 22, size=13.5)

c.save(sys.argv[1])
