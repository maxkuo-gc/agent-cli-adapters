---
name: database-design-management
description: >-
  用 SQLAlchemy 2.0 與 Alembic 操作關聯式資料庫時套用（範例以 PostgreSQL 為主）：engine 與 session 從哪裡取、
  連線參數、寫入怎麼確認真的 commit、主鍵與外鍵怎麼設計、時間欄位與時區、建立與合併 Alembic migration、
  schema 變更與部署順序、量查詢效能。使用者說「加一張表」「改 schema」「寫 migration」「alembic 多個 head」
  「寫進去了卻查不到」「連線池用完」「這個查詢很慢」時使用。
  不適用於需要真資料庫的測試怎麼寫（code-quality-standards）、一般程式碼的效能（performance-engineering）、
  SQL injection 與資料權限（security-hints）。
---

# 資料庫設計與 migration

## engine 與 session

- **一個 process 一個 engine**，在組裝根建立（`create_app()` 的 lifespan、worker 的 `main()`），結束時 `await engine.dispose()`。其他地方不呼叫 `create_engine()` 或 `create_async_engine()`：每個 engine 有自己的連線池，多建一個就多佔一份 `pool_size + max_overflow` 的連線，資料庫的連線上限會被吃光。
- 不在 module 層建 engine（見 code-quality-standards〈import 不可以有副作用〉）。
- API 請求用 `Depends` 取得 `AsyncSession`，一個請求一個 session。
- 背景工作與 CLI 腳本用資料庫模組提供的 session factory 或 context manager，不自己建 engine。

### 連線參數

連線經過中介層（PgBouncer、雲端代管的資料庫 proxy）時，可能不接受 libpq 的啟動參數，例如在 DSN 帶 `options=-c default_transaction_read_only=on`。症狀是連線被 `FATAL` 拒絕、連線池一直重連、最後 `PoolTimeout`，看起來像網路或帳密壞了。本機直連 PostgreSQL 沒有這個限制，所以只在部署環境出現。

要設 session 參數就連上之後再 `SET`。`SET` 跟著交易走，沒有 commit 的話，連線歸還連線池時的 rollback 會把它還原，所以在 `connect` 事件裡先切成 autocommit：

```python
@event.listens_for(engine.sync_engine, "connect")
def _read_only(dbapi_conn, _record):
    previous = dbapi_conn.autocommit
    dbapi_conn.autocommit = True
    cur = dbapi_conn.cursor()
    cur.execute("SET default_transaction_read_only = on")
    cur.close()
    dbapi_conn.autocommit = previous
```

## 寫入要確認真的 commit

- DB-API 的連線預設不是 autocommit，第一個 `SELECT` 就隱性開了交易。之後 psycopg 的 `conn.transaction()` 只是這個交易裡的 savepoint，離開區塊不會 commit。程式結束前沒有 commit，寫入全部 rollback。
- 在同一條連線上讀「寫入後的筆數」，讀到的包含還沒 commit 的資料：看起來完成了，其實什麼都沒留下。
- 做法：寫入用的連線開 `autocommit=True`（這時 psycopg 的 `transaction()` 才會真的 commit），或明確呼叫 `commit()`；SQLAlchemy 用 `async with session.begin():` 或 `await session.commit()`。
- **回報寫入完成之前，用另一條連線（例如 `psql`）查一次。**

## schema 設計

### 有範圍的資料：範圍欄位進主鍵

資料屬於某個範圍（租戶、店家、組織），而同一個業務 ID 可能在不同範圍各出現一次時：

- 主鍵含範圍欄位：`PRIMARY KEY (tenant_id, sku)`。
- 查詢一律帶範圍欄位。只用 `sku` 查會回每個範圍各一列，而且不會報錯。
- 關聯表自己帶範圍欄位，才能對主表建複合外鍵。只存 `sku` 就沒有外鍵指得過去，孤兒資料只能靠查核 SQL 發現。
- 有外鍵時想清楚刪除的連動：用「刪掉再重建」的方式更新主表的列時，`ON DELETE CASCADE` 會把關聯表的列一起刪掉，重建主表不會把它們帶回來。
- 範圍欄位也是資料權限的邊界，在資料存取層就帶進查詢（見 security-hints）。

### 時間

- 時間欄位用 `timestamptz`。
- 給人看的時間與分日統計，一律換成業務所在的時區（例如 `Asia/Taipei`），日期跟時刻用同一個時區轉換。`created_at::date` 依連線的 `TimeZone` 設定取日期，伺服器多半是 UTC；跟 `created_at AT TIME ZONE '<業務時區>'` 算出的時刻並列時，每天有一段時間的列日期會差一天：以 `Asia/Taipei`（UTC+8）為例，早上 8 點以前的列會早一天。錯的日期拿去對 log 或部署時間，整條推論都跟著錯。

  ```sql
  -- 以業務時區 Asia/Taipei 為例，換成專案實際的時區
  -- 給人看：一個運算式同時出日期與時刻
  SELECT to_char(created_at AT TIME ZONE 'Asia/Taipei', 'MM-DD HH24:MI') FROM orders;

  -- 分日統計
  SELECT (created_at AT TIME ZONE 'Asia/Taipei')::date AS day, count(*)
  FROM orders GROUP BY 1;
  ```

- 拿這些時間去查以 UTC 記錄的 log 時，另外換算。

### JSON 欄位

`JSONB` 欄位在 Python 端的型別寫 `dict[str, Any]` 並加註解，這是 code-quality-standards 允許的 `Any`。

## Alembic migration

### 建立

1. 先更新到最新的 `dev`，本機資料庫升到 head：`uv run alembic upgrade head`。
2. 在 `alembic.ini` 所在的目錄產生：`uv run alembic revision --autogenerate -m "add_orders_table"`。
3. 逐行讀產生出來的檔案。autogenerate 認不出表或欄位改名（會產生 drop 加 add，資料就沒了），預設也不比對 server default，enum 值與一部分約束的變更也不一定抓得到。
4. 在乾淨的資料庫跑一次 `upgrade head`。

Alembic 的 `env.py` 預設會重設 logging，在同一個 process 裡呼叫 migration 時見 logging-standards。

### 一條鏈只能有一個 head

`uv run alembic heads` 的輸出只能有一行。下面兩種情況會多出來，而且 git 都不會報衝突，因為檔名不同：

- 兩支分支各自從同一個 revision 長出 migration：出現兩個不同的 head。
- 用流水號當 revision id（`--rev-id 0027`），兩支分支拿了同一個號碼：`alembic heads` 印出兩行一樣的 id，外加一條 `Revision 0027 is present more than once` 警告，結束碼仍是 0；`upgrade head` 則直接失敗。

怎麼處理：

- 兩個不同的 head：`uv run alembic merge heads -m "merge_heads"`，或改新 migration 的 `down_revision`。
- 流水號撞號：改號、改 `down_revision`、改所有引用那個編號的地方（測試、文件），再到實際資料庫重跑一次。
- **merge 前再對一次。** PR 的 CI 跑在開 PR 當時的 base 上，看不到後來才先合併的 migration。合併前 `git fetch`，再用 `git ls-tree --name-only origin/dev <migration 版本目錄>/` 對一次最新的編號；只開一天的 PR 也會撞。長命分支合併 `dev` 時同樣要查。
- 範本的 `make check` 沒有這一項。專案開始用 Alembic 時，加一個 target 檢查 `alembic heads` 只有一行、並把 `present more than once` 警告當成失敗，接進 `make check`。

### schema 變更與部署順序

很多部署流程先換程式、再跑 migration，而且 migration 可能晚跑或被跳過，所以「新程式＋舊 schema」一定會出現；先跑 migration 的流程則會出現「舊程式＋新 schema」。先確認專案的部署路徑是哪一種，兩種都可能出現時，兩個方向都要相容。

做法是 expand-then-contract：

1. 第一支 migration 只「加」：新欄位允許 null 或有預設值、新表、新索引。新程式要能在還沒跑這支 migration 的 schema 上執行。
2. 程式全部換上新版、資料回填完成之後，第二支 migration 才「收」：設 NOT NULL、刪舊欄位、改約束。

驗證時，在「前一版 schema」的資料庫副本上，用新程式實際跑一次寫入。只看產生的 SQL 的離線測試抓不到這類錯，例如新程式用 `ON CONFLICT (tenant_id, sku)`，而那個唯一索引要等下一支 migration 才建，在舊 schema 上會直接失敗：`no unique or exclusion constraint matching the ON CONFLICT specification`。

## 量查詢效能

量測的一般原則見 performance-engineering。資料庫查詢另外有幾個坑，會讓數字看起來合理、方向卻是錯的：

- **合成資料的每一列內容要不同。** 拿一批樣本複製成大量資料時，重複的內容會讓 planner 加上 `Memoize` 這類快取節點而且大量命中，量到的速度比真實資料快。複製時在每一列（以及 JSON 裡的每個項目）塞流水號。
- **比較兩種寫法時關掉平行查詢**（`SET max_parallel_workers_per_gather = 0`），每種跑三次取最小值。開著平行查詢會把差異攤平，兩種寫法看起來一樣快。
- **看節點，不只看總時間。** 用 `EXPLAIN (ANALYZE, BUFFERS)`，看 `Memoize` 的 Hits 與 Misses、`shared hit` 是基準查詢的幾倍。總時間看不出快取命中是不是假的。
- **`jsonb` 一列只解開一次。** 同一個欄位在查詢裡展開幾次，成本就跟著乘幾倍。LATERAL 子查詢引用資料表欄位，不引用前面算出來的 `jsonb` 值：planner 對算出來的值沒有統計，可能誤加 `Memoize`，遇到真實資料全部 miss，反而變慢。

## 需要真資料庫的測試

放 `tests/live/`，寫法見 code-quality-standards。

## 收尾清單

- [ ] 沒有新增 `create_engine()`；session 從組裝根提供的 factory 取
- [ ] 寫入有 commit，並從另一條連線核對過
- [ ] 有範圍的資料：主鍵、查詢、關聯表都帶範圍欄位
- [ ] 給人看的時間與分日統計換成業務所在的時區，日期與時刻用同一個時區
- [ ] autogenerate 產生的 migration 逐行讀過
- [ ] `alembic heads` 只有一行，合併前對過 `origin/dev`
- [ ] 新程式在前一版 schema 上實際跑過寫入
