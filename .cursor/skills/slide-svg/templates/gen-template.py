"""p<頁碼> <這張圖講什麼>（一句話）。

版面：<上／中／下各放什麼；哪一塊是重點>。
數字與出處：<每個數字從哪份報告、哪次量測、哪個 PR 來；換算值註明是換算>。

用法：PYTHONPATH=<slide-svg skill 目錄>/scripts python3 gen-p<頁碼>-<slug>.py <輸出.svg>
"""
import sys

sys.dont_write_bytecode = True   # 不要在 skill 資料夾留下 __pycache__
try:
    from svgkit import *  # noqa: F403
except ModuleNotFoundError:
    sys.exit("找不到 svgkit：用 PYTHONPATH=<slide-svg skill 目錄>/scripts 執行這支產生器")

OUT = sys.argv[1]
c = Canvas(FULL_W)        # 整頁 1600；半頁（左側約 55%）HALF_W＝960；右側小欄 NARROW_W＝600
X0, X1 = 40, c.W - 40     # 左右邊界（跟著畫布寬，改成半頁時不用另外改）

# ---- 圖例（右上，最右對齊 X1；放在區塊內靠左時給 x=）-------------------------------
c.legend([("程式", NAVY), ("模型", TEAL), ("人工操作", TAUPE)])

# ---- 主體（以下是佔位內容，換成這頁真正要講的東西）------------------------------------
c.comment("① 第一步")
c.card(X0, 70, 300, 210, TAUPE, "第一步", ["說明第一行"], tag="誰來做", icon="person", num="①",
       note="補充")
c.arrow(X0 + 300 + 8, 175, X0 + 300 + 70, 175)
c.text(X0 + 300 + 39, 162, "觸發", 14, SUB, anchor="middle")

# ---- 輸出 ----------------------------------------------------------------------
c.save(OUT, foot_lines=0)  # 高度自動；foot_lines＝這頁頁尾註記行數，偏高提醒照它算（約 792／759／725）
