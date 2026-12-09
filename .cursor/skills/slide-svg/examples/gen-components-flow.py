"""svgkit 版面元件範例：「依角色分泳道的流程圖＋關卡對應表＋底部膠囊列」。

**題目是虛構的申請審核流程，數字與名稱都是示意**，圖上也印了「示意資料」；只抄寫法，不要把內容搬進簡報。
示範的寫法：
  - lane() 預設的淡灰泳道，左欄放角色（人／檔案／程式／外部服務），節點自帶類別色
  - box(icon=...) 帶圖示的節點；box(mono=True／sub_mono=True) 用等寬字寫路徑
  - group() 回傳內容起點，框內有編號圓的節點再往下留 12，編號圓才不會撞到組名
  - 跨泳道的垂直箭頭：標籤寫在箭頭旁、某一條泳道內有空位的地方，不放在泳道之間的間隙
  - elbow() 轉彎；等待用 "7 6" 虛線、寫入用 WRITE_LINE "5 5" 細虛線；圖例的 dash 帶同樣的虛線樣式
  - table() 關卡對應表：編號圓用該列所指東西的類別色
  - pill_row() 底部重點列

用法：python3 gen-components-flow.py components-flow.svg && ../scripts/render.sh components-flow.svg
"""
import os
import sys

sys.dont_write_bytecode = True
sys.path.insert(0, os.path.join(os.path.dirname(os.path.abspath(__file__)), "..", "scripts"))
from svgkit import *  # noqa: E402,F403

c = Canvas(FULL_W)
c.legend([("人", TAUPE), ("程式", NAVY), ("檔案", GREEN), ("模型", TEAL), ("資料庫", SLATE),
          ("程式檢查", ("hex", OCHRE)), ("觸發", ("line", INK)), ("等待", ("dash", MUTED, "7 6")),
          ("寫入", ("dash", WRITE_LINE, "5 5"))], size=14, gap=18)
title = "示意：依角色分泳道的流程"
c.text(40, 39, title, 17, SUB, True)
c.chip(40 + w(title, 17, True) + 12, 22, "示意資料", NEUTRAL, size=13, h=24)

# ---- 四條泳道 --------------------------------------------------------------------------
L1, L2, L3, L4 = (60, 84), (152, 84), (244, 128), (380, 96)   # (y, h)，泳道間隙 8
c.lane(*L1, "人", "申請與審核")
c.lane(*L2, "檔案", "物件儲存")
c.lane(*L3, "程式", "事件觸發")
c.lane(*L4, "外部服務", "模型、資料庫")

# 人
c.box(250, 78, 190, 48, TAUPE, "送出申請", icon="person")
c.box(1040, 78, 200, 48, TAUPE, "人工審核", icon="person", num=3)
# 檔案（路徑用等寬字）
c.box(250, 170, 190, 48, GREEN, "inbox/<id>/", "申請檔", mono=True)
c.box(1340, 170, 200, 48, GREEN, "results/<id>.json", "結果", mono=True)
# 程式：檢查 Lambda 裡兩道程式檢查；組名下方留 12 給編號圓
top = c.group(500, 252, 500, 104, "檢查 Lambda", NAVY[1], NAVY[3], sub="check_app", sub_mono=True)
ny = top + 12
c.hexagon(520, ny, 200, 50, OCHRE, "格式檢查", "必填欄位齊全", num=1)
c.hexagon(760, ny, 200, 50, OCHRE, "重複檢查", "同一人七天內", num=2)
c.box(1100, ny, 200, 50, NAVY, "寫入結果", "一個交易", num=4)
# 外部服務
c.box(760, 400, 200, 50, TEAL, "分類模型", icon="ai")
c.cylinder(1130, 402, 140, 44, SLATE, "資料庫", ry=12)

# ---- 箭頭 ------------------------------------------------------------------------------
mid_hex = ny + 25
c.arrow(345, 126, 345, 170)                                   # 送出 → 放檔（垂直，跨泳道）
c.text(353, 139, "放檔", 13, SUB)                              # 標籤在起點泳道內、箭頭旁
c.elbow([(440, 194), (480, 194), (480, mid_hex), (520, mid_hex)], INK, 2)   # 檔案事件觸發檢查
c.text(460, 188, "觸發", 13, SUB, anchor="middle")
c.arrow(720, mid_hex, 760, mid_hex, width=2.2)
c.arrow(860, ny + 50, 860, 400, width=2)                       # 呼叫模型
c.text(868, 394, "呼叫", 13, SUB)                              # 起點泳道被組框占滿，寫在終點泳道的空位
c.elbow([(960, mid_hex), (1020, mid_hex), (1020, 102), (1040, 102)], MUTED, 1.6, dash="7 6")
c.text(1028, 198, "通過後等審核", 13, SUB)
c.arrow(1170, 126, 1170, ny, width=2)                          # 核准後寫入
c.text(1178, 200, "核准", 13, SUB)
c.elbow([(1300, mid_hex), (1440, mid_hex), (1440, 218)], WRITE_LINE, 1.6, dash="5 5")
c.text(1448, 300, "寫入", 13, SUB)
c.arrow(1200, ny + 50, 1200, 390, width=2)
c.text(1208, 362, "交易寫入", 13, SUB)

# ---- 關卡對應表 ------------------------------------------------------------------------
c.text(40, 512, "每道關卡擋什麼", 16, SUB, True)
yt = c.table(40, 524, [64, 190, 170, 520, 576], [None, "關卡", "誰判斷", "擋下什麼", "擋下之後"], [
    [{"badge": OCHRE[1], "t": "1"}, {"t": "格式檢查", "bold": True}, "檢查 Lambda", "必填欄位缺漏、檔案格式不對",
     {"runs": [("寫 ", {}), ("results/<id>.json", {"mono": True, "size": 13, "fill": NAVY[3]}), ("，不送審", {})]}],
    [{"badge": OCHRE[1], "t": "2"}, {"t": "重複檢查", "bold": True}, "檢查 Lambda", "同一人七天內重複申請", "同上"],
    [{"badge": TAUPE[1], "t": "3"}, {"t": "人工審核", "bold": True}, "審核者", "資料與事實不符", "退件並通知申請人"],
    [{"badge": NAVY[1], "t": "4"}, {"t": "寫入結果", "bold": True}, "寫入程式", "寫入途中出錯", "整筆不寫，可重送"],
], row_h=30)

# ---- 底部重點列 ------------------------------------------------------------------------
c.pill_row(yt + 16, ["程式檢查在送審前擋下", "人只看通過檢查的申請", "寫入一個交易，失敗整筆不寫"], h=44, size=15)

c.save(sys.argv[1])
