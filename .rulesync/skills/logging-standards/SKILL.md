---
name: logging-standards
description: >-
  寫或審 log 呼叫、新增會寫 log 的服務或進入點、設定 logging、在測試裡斷言 log 時套用：
  logger 從哪裡取、event name 與欄位怎麼寫、level 怎麼選、哪些東西不能進 log、logging 在哪裡設定、只設定一次、
  查「最新一筆」log 要寫明排序。
  使用者說「log 查不到」「metric 一直是 0」「log 格式不對」「查到的是舊 log」「測試的 warning 暴增」「capture_logs 抓不到」時一定要用。
  不適用於在 log 平台上怎麼查的操作步驟（runbook）、哪些安全事件要留稽核紀錄的判斷（security-hints）、
  型別與測試判準（code-quality-standards）。
---

# Logging 規範

範例以 structlog 為準：程式碼寫結構化事件，正式環境渲染成一行一筆 JSON，log 平台用欄位查詢與設告警。換成別的 logging 函式庫，這裡的規則照樣成立。

## 取得 logger

<!-- 開新專案時填：logger 模組的實際路徑（下面範例的 `<套件>.observability.logging`），填完刪掉這行註解。 -->

只從專案的 logging 模組取 logger：

```python
from <套件>.observability.logging import get_logger

logger = get_logger(__name__)
```

範本沒有這個模組，依賴裡也沒有 structlog。第一次需要寫 log 時，把 structlog 加進執行期依賴（見 code-quality-standards〈依賴宣告〉），再建立 logging 模組：提供 `get_logger()` 與一個設定函式，設定照〈在哪裡設定 logging〉寫。

寫 log 不用 `logging.getLogger()`，也不直接呼叫 `structlog.get_logger()`。它們繞過專案設定的 processor，寫出來的那一行不帶 `trace_id`、`service` 這類共用欄位，事後對不上 trace。例外只有 logging 模組本身：它要設定 stdlib 的 root logger。

## 呼叫寫法

第一個參數是 event name：**snake_case 字面值，不嵌變數**。值一律用 keyword arguments 傳。

```python
logger.info("order_created", order_id=order.id, amount=order.total)
logger.warning("inventory_lookup_fallback", sku=sku, reason="timeout")

# 不要這樣寫
logger.info(f"Order {order.id} created")          # f-string
logger.info("Order {} created".format(order.id))  # .format()
logger.info("Order created: " + order.id)         # 字串串接
logger.info("Order %s created", order.id)         # 句子當 event name
```

- 變數嵌進 event name 之後，log 平台沒辦法用 event name 分組或設告警，那個值也不是能查詢的欄位。
- f-string 在 level 被過濾掉時仍然會先算一次。

錯誤場景帶上定位得到問題的欄位：

```python
except PaymentGatewayError as e:
    logger.error(
        "payment_charge_failed",
        order_id=order.id,
        error_type=type(e).__name__,
        error_detail=str(e),
    )
```

## Level

| Level | 用途 | 例子 |
|---|---|---|
| `debug` | 開發除錯，正式環境不開 | 外部 API 完整的 request 與 response、內部狀態 dump |
| `info` | 關鍵的生命週期事件 | 收到請求、工作完成、排程啟動 |
| `warning` | 非致命，有 fallback 可走，服務沒中斷 | 快取失效改查資料庫、重試後成功 |
| `error` | 功能受損，需要有人處理 | 外部 API 逾時、寫入失敗 |
| `exception` | 預期之外的例外，自動附 traceback | 請求處理中未預期的例外 |

- `warning` 與 `error` 的分界：有 fallback 可走是 `warning`，功能受損是 `error`。
- `logger.exception()` 只在 `except` 區塊裡用。不要用 `logger.error(..., exc_info=True)` 代替它。

## 不能進 log 的東西

密碼、token、session cookie、API key、完整的個資。需要關聯時記 ID 或雜湊值。使用者輸入要寫進 log 時放在欄位值裡，不要拼進 event name，避免換行偽造整行 log。完整清單見 security-hints。

稽核類的紀錄（一次操作的結果、耗時、狀態）在 `finally` 寫，發生例外時也留得下紀錄：

```python
started = time.monotonic()
outcome = "error"
try:
    result = await handle(request)
    outcome = "ok"
    return result
finally:
    logger.info(
        "checkout_audit",
        order_id=request.order_id,
        outcome=outcome,
        duration_ms=round((time.monotonic() - started) * 1000),
    )
```

## 欄位沒有值就不要出現

沒有作用中的 span 時，`trace_id` 這類欄位直接不寫，不要用隨機產生的值補上。補了之後「每一行都有 `trace_id`」看起來成立，但那些 ID 對不到任何真的 trace：出事時拿它去 join 會查到空集合，分不出是 span 掉了還是 ID 本來就是假的。一個欄位只在它的值有意義時出現。

## 在哪裡設定 logging

- **在進入點設定，不在 import 時設定**：`create_app()`、`__main__`、serverless handler 的第一行。module 層不能有副作用（見 code-quality-standards〈import 不可以有副作用〉）。
- **每個 process 只設定一次**，用模組層的旗標擋掉第二次呼叫。structlog 開了 `cache_logger_on_first_use=True` 時，用過的 logger 會固定在第一次的設定上，第二次 `structlog.configure()` 對它們不生效。症狀是測試裡 `structlog.testing.capture_logs()` 什麼都抓不到，`caplog` 卻看得到那一行，讀起來像程式少寫了一行 log。app factory 在測試裡會被呼叫很多次，一定會遇到。
- **正式環境輸出 JSON。** log 平台用 JSON 欄位比對的篩選（例如以 `$.event` 建 metric）只對得上能解析成 JSON 的行。設定走到 console renderer 時，事件照樣寫進 log，比對卻一筆都對不上：metric 停在 0、告警停在正常，跟「從來沒發生過」看起來一樣。新增會寫 log 的進入點時，實際跑一次、看渲染出來的那一行；能的話寫測試斷言進入點輸出的是 JSON。
- **root logger 已經有 handler 時，`logging.basicConfig()` 什麼都不做。** 有些執行環境（serverless runtime 是常見的一種）啟動時就在 root 掛好 handler，並把 level 設成 `WARNING`。這時 `basicConfig()` 不生效，level 留在 `WARNING`，`info` 全部在 stdlib 那一層被丟掉，log 一行都不會出現。用 `logging.basicConfig(..., force=True)` 先拆掉既有的 handler。
- **注意會改 logging 設定的函式庫。** Alembic 預設的 `env.py` 會呼叫 `fileConfig(config.config_file_name)`：把 root level 設成 `alembic.ini` 寫的值、換掉 root handler，並停用呼叫當下已經存在的所有 logger（`disable_existing_loggers` 預設是 `True`）。同一個 process 先跑 migration 再做別的事時（例如一個工作先升級 schema 再處理資料），之後的 log 全部消失。做法是程式內呼叫 Alembic 時不讓 `env.py` 跑 `fileConfig`（例如用 `config.attributes` 傳一個旗標），或跑完之後重設 root handler，並把被停用的 logger 打開。

## 查「最新一筆」要寫明排序

查 log 的「最新一筆」時，在查詢裡寫明排序，例如 CloudWatch Logs Insights 的 `sort @timestamp desc | limit 1`，不要依賴工具的預設順序。有些 CLI 的「只取 1 筆」回的是時間窗內最早那筆（例如 `aws logs filter-log-events --max-items 1`）：拿它確認新版有沒有上線，看到的會是舊的那一行。

## 測試裡的 logging

- **import 時會掛 handler 的模組要隔離。** 有些進入點模組或第三方 SDK 一 import 就把 handler 掛到某個具名 logger 上，不一定是 root。測試 import 它之後，整個測試 session 的 log 都會經過那個 handler；如果它的 formatter 用了 deprecated 的 API，每一行 log 都多一條 warning，套件的 warning 數從個位數變成幾百條，真正的訊號被淹掉。需要 import 這類模組的測試，用 fixture 快照並還原**那個 logger** 的 `handlers` 與 `level`。先用 `logging.getLogger("<name>").handlers` 查 handler 掛在哪個 logger 上，只還原 root 沒有用。
- 斷言 log 用 `structlog.testing.capture_logs()`，斷言 event name 與欄位值，不斷言渲染後的字串。
- 「取得 logger」與「呼叫寫法」兩節可以靜態判定。專案有程式碼之後，把它們寫成 AST 測試（logger 從哪裡 import、event name 是不是 snake_case 字面值）；既有違反怎麼列 allowlist 見 code-quality-standards。

## 收尾清單

- [ ] logger 從專案 logging 模組的 `get_logger` 取；還沒有這個模組時照〈取得 logger〉建立
- [ ] event name 是 snake_case 字面值，值用 keyword arguments
- [ ] level 照上表；`logger.exception()` 只在 `except` 裡
- [ ] 沒有密碼、token、完整個資
- [ ] 沒有用假值補欄位
- [ ] 新的進入點有設定 logging、只設定一次、正式環境輸出 JSON，而且實際看過渲染出來的那一行
