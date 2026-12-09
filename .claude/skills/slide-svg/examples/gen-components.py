"""svgkit 元件一覽（版面元件）：每個元件畫一次，當作目錄，也當作 svgkit 改動後的回歸測試。
內容是虛構的申請審核流程，只示範元件，不要把文字搬進簡報。泳道、表格、底部膠囊列在 gen-components-flow.py。
數據元件（時間軸、甘特列、堆疊長條、結論卡、實心圖例、前後對照的對照長條列與參考線）在 gen-components-data.py。

用法：python3 gen-components.py components.svg && ../scripts/render.sh components.svg
"""
import os
import sys

sys.dont_write_bytecode = True   # 不要在 skill 資料夾留下 __pycache__
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "scripts"))
from svgkit import *  # noqa: E402,F403

c = Canvas(1600)
c.legend([("程式", NAVY), ("模型", TEAL), ("人工操作", TAUPE), ("程式檢查", ("hex", OCHRE)),
          ("依 SOP 由模型執行", ("group", TEAL)), ("主路徑", ("line", NAVY[1]))])
c.text(40, 39, "svgkit 元件一覽", 20, SUB, True)

# row 1: step cards（內容是虛構的申請審核流程，只示範元件）--------------------------------
y = 70
c.card(40, y, 290, 200, TAUPE, "送出申請", ["填寫表單", "附上文件"], tag="申請人", icon="person",
       num="①", note="card(icon=person)")
c.arrow(338, y + 100, 392, y + 100)
c.text(365, y + 88, "觸發", 13.5, SUB, anchor="middle")
c.card(400, y, 290, 200, NAVY, "自動檢查", ["格式與必填欄位"], tag="AWS Lambda", icon="lambda", num="②",
       note="card(icon=lambda)")
c.arrow(698, y + 100, 752, y + 100, dash="7 6")
c.text(725, y + 88, "排隊", 13.5, SUB, anchor="middle")
c.text(725, y + 122, "示意", 12.5, MUTED, anchor="middle")
c.card(760, y, 290, 200, GREEN, "審核", ["人與 Claude 一起看"], tag="review", cowork=True, num="③",
       note="card(cowork=True)")
c.cowork(1135, y + 100, label=["審核者", "確認結果"])
c.text(1135, y + 60, "確認", 14, TAUPE[3], True, "middle")
c.cylinder(1240, y + 40, 150, 120, SLATE, "資料庫", "applications")
c.card(1420, y, 140, 200, TEAL, "模型", ["分類"], icon="ai", note="ai")

# row 2: flow nodes, hexagon, elbow, labels -----------------------------------------
y = 310
c.box(40, y, 180, 60, TAUPE, "收到申請", icon="person")
c.arrow(220, y + 30, 268, y + 30)
c.hexagon(270, y - 5, 230, 70, OCHRE, "格式檢查", "必填欄位齊全", num=3)
c.arrow(500, y + 30, 548, y + 30)
c.box(550, y, 200, 60, NAVY, "建立案件", "cases/<id>.json", num=4, sub_mono=True)
c.elbow([(650, y + 60), (650, y + 110), (155, y + 110), (155, y + 62)], MUTED, 1.6, dash="7 6")
c.line_label(400, y + 110, "不通過時退回原因")
c.box(800, y, 200, 60, NEUTRAL, "對照組", "未採用", dash="6 4")
top = c.group(1030, y - 10, 530, 130, "依用途分群：group()", TEAL[1], TEAL[3], sub="回傳內容起點 y")
x = 1046
for zh, en in (("查詢案件", "find_case"), ("比較", "compare")):
    x = c.tool_chip(x, top + 6, zh, en, NAVY) + 10
c.tool_chip(1046, top + 48, "通知申請人", "notify_user", OCHRE, wd=300)

# row 3: header card, form, chips, marks, bars ---------------------------------------
y = 470
c.header_card(40, y, 360, 150, "帶表頭的卡片", "header_card()")
c.text(56, y + 70, "內容從表頭下緣開始", 15)
c.text(56, y + 98, "新增區塊沿用這個樣式", 15)
c.text(56, y + 126, "內容排到下緣，上下留白一致", 15)
c.form(420, y, 520, [("審核期限", "deadline", "送出後 3 個工作天內（示意）"),
                     ("退件文案", "reject_text", "「資料不齊，請補件。」")],
       "流程設定", "form()：設定和工具用不同樣式")
x = 960
for s, p in (("膠囊 chip()", NAVY), ("赭色", OCHRE), ("灰綠", GREEN)):
    x = c.chip(x, y, s, p) + 8
x = 960
for s, mono in (("create-prd", True), ("align-spec", True)):
    x = c.chip(x, y + 40, s, NAVY, mono=mono) + 8
for k, (kind, s) in enumerate((("ok", "達標"), ("warn", "接近上限"), ("bad", "未達"))):
    c.mark(972 + k * 130, y + 100, kind)
    c.text(990 + k * 130, y + 105, s, 14.5, SUB)
c.cross(1360, y + 108)
c.text(1376, y + 105, "不要做", 14.5, SUB)
for k in range(1, 4):
    c.badge(1460 + (k - 1) * 30, y + 100, k, [NAVY, OCHRE, GREEN][k - 1][1])
c.text(960, y + 160, "數據元件（axis、bar、hbar、note_card）見 gen-components-data.py", 14, MUTED)

# row 4: icons ----------------------------------------------------------------------
y = 690
for k, kind in enumerate(("person", "ai", "code", "lambda", "api", "card")):
    c.icon(60 + k * 110, y + 20, kind, [TAUPE, TEAL, NAVY, NAVY, OCHRE, GREEN][k][1])
    c.text(60 + k * 110, y + 58, kind, 13, MUTED, anchor="middle", mono=True)
c.claude(740, y + 20, 13)
c.text(740, y + 58, "claude", 13, MUTED, anchor="middle", mono=True)
c.rich(800, y + 26, [("rich()：一行混排 ", {}), ("粗體", {"bold": True}), ("、", {}),
                     ("mono_name", {"mono": True, "size": 14, "fill": NAVY[3]}), ("、", {}),
                     ("灰字", {"fill": MUTED})], 15)
c.text(800, y + 58, "<PRD> 會自動跳脫", 15, TEXT)

c.save(sys.argv[1])
