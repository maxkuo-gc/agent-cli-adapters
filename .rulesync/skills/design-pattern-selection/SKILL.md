---
name: design-pattern-selection
description: >-
  程式碼已經出現具體症狀，要決定要不要引入某個 pattern、引入哪一個時使用（GoF、韌性、分散式一致性）：
  同一組 if/else 散在多處、加一個供應商要改很多檔案、下游故障拖垮整個服務、重送造成重複寫入、新舊版本要同時在線。
  review 時看到提案寫了 pattern 名稱也用。
  還沒有症狀、只是在想要不要加一層抽象時，看 software-engineering-principles；
  Python 模組怎麼注入協作者、初始化放哪，看 python-fastapi-development 與 code-quality-standards。
---

# Design pattern 選型

Pattern 是已命名的解法，用來談問題、查資料、跟同事對齊。認出一個 pattern，不代表可以開始抽象。要不要引入照 `software-engineering-principles`〈只做目前需求要的（YAGNI）〉的抽象門檻，兩份衝突時以那份為準。

| 問題 | 看哪裡 |
| --- | --- |
| 該不該引入這層抽象 | `software-engineering-principles`〈只做目前需求要的（YAGNI）〉 |
| 這個症狀叫什麼、怎麼解、不解什麼 | 本檔 |
| 型別怎麼標、要不要為它寫測試 | `code-quality-standards` |
| 有副作用的初始化放哪、依賴怎麼宣告 | `code-quality-standards`〈import 不可以有副作用〉〈依賴宣告〉 |
| Web API 的組裝根與注入（`create_app()`、`Depends`） | `python-fastapi-development` |
| 要不要留決策紀錄 | `adr-madr` |

只有一個實作、幾個簡單分支、或還看不到第二個真實 use case 時，直接寫，不用選 pattern。

## 步驟

### 1. 量症狀

先寫下症狀：哪段程式碼難改、難測、或會連鎖失敗，出現幾次、牽涉幾個呼叫端。次數用搜尋程式碼確認，不憑印象；它是判斷要不要抽象的主要證據。

### 2. 從症狀反查類別

順序是症狀 → 類別 → 候選，不從目錄挑一個看起來漂亮的。

| 類別           | 症狀                                                                       | 候選                                                                                                  |
| -------------- | -------------------------------------------------------------------------- | ----------------------------------------------------------------------------------------------------- |
| 建立物件       | 建構流程複雜、參數一長串、資源建立昂貴                                     | Factory、Abstract Factory、Builder、Object Pool                                                       |
| 替換行為       | 同一組 `if/else` 散在多處、狀態機藏在條件式裡                              | Strategy、State                                                                                       |
| 包裝能力       | 想加 log／快取／retry 卻得改原本的類別、第三方介面不合用                   | Decorator、Proxy、Adapter、Facade、Anti-Corruption Layer                                              |
| 安排處理流程   | 一長串依序檢查、操作要能排程／重試／取消、多階段轉換                       | Chain of Responsibility、Command、Template Method、Pipeline、Pipes and Filters                        |
| 傳遞事件       | 一處變更要通知多處、多個服務要對同一事件反應                               | Observer（同 process）、Pub/Sub、Orchestration、Choreography                                          |
| 跨服務一致性   | 沒有單一資料庫 transaction 可用、重複請求造成重複結果、寫資料與發事件不一致 | Saga、Idempotency、Transactional Outbox                                                               |
| 保護系統       | 下游故障拖垮自己、暫時性錯誤、要限速、一個依賴吃光資源、超載時全部一起變慢 | Circuit Breaker、Retry＋Backoff＋Jitter、Timeout／Deadline、Rate Limiter、Bulkhead、Load Shedding     |
| 失效與降級     | 保護機制自己壞掉時行為沒定義、附屬功能失敗害死主要回應、關掉一條路徑要重新部署 | Fail-Open／Fail-Closed、Kill Switch／Feature Toggle、Graceful Degradation、Fallback Response       |
| 散佈與遷移     | 單一分區成為瓶頸、新舊版本必須同時在線                                     | Sharding／Consistent Hashing、Expand-Contract                                                         |
| 讀寫與資料模型 | 讀寫的模型差很多、讀多寫少、資料存取散在各處                               | CQRS、Cache-Aside、Repository                                                                         |

每一類的例子、各 pattern 不解的部分、佇列消費者這類複合情境，見 [`reference/pattern-catalog.md`](reference/pattern-catalog.md)。要寫出某個 pattern「不解什麼」時一定要查。

### 3. 過引入門檻

- 介面、註冊表、動態載入要不要建，照 `software-engineering-principles`〈只做目前需求要的（YAGNI）〉的抽象門檻。
- 只取需要的那一半是常態。例如一串依序執行的檢查寫成 step 函式的清單，就已經是 Chain of Responsibility 的形狀；沒有動態註冊的需求，就停在清單。
- 判斷有沒有接縫：測試要換掉協作者，唯一辦法是 `monkeypatch` 模組屬性，就是沒有接縫，這時注入（Strategy、依賴反轉）在解真問題。已經能從建構子傳 fake 進去，就不必再加一層。
- 「以後可能有第二個」是 Hypothesis，照 `software-engineering-principles`〈證據等級〉標出來。

### 4. 決定要不要留紀錄

- 只影響單一模組內部（多一個 Protocol、`if/else` 換成 Strategy）：PR 描述寫症狀與證據就夠。
- 跨服務、或改變失敗模式（Saga、Outbox、Circuit Breaker、CQRS、換掉既有的一致性做法、選 fail-open 或 fail-closed）：照 `adr-madr` 寫 ADR，寫清楚沒選的選項。
- 跨服務一致性類（Saga、Outbox、Idempotency）牽涉資料完整性，選錯的後果是資料錯，要走 ADR，不在 PR 裡順手決定。

## 落地時的形狀

| Pattern                                       | 形狀                                                                                                                                                    |
| --------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------- |
| Strategy／依賴反轉                            | 具體實作在組裝的地方（composition root）注入，測試能直接傳 fake                                                                                          |
| Factory／組裝根                               | 依賴寫成一個明確的型別，不在工廠函式上長出一串 optional 參數。「這個 app 依賴什麼」要讀一個型別就答得出來，不必追預設值                                    |
| Singleton／Application Scope                  | 在應用程式啟動時建立（`create_app()`、lifespan），對外只給窄介面。import 一個模組時不建連線、不打 API、不寫環境變數（見 `code-quality-standards`〈import 不可以有副作用〉） |
| Object Pool                                   | 用 driver 或 client 內建的連線池                                                                                                                         |
| Decorator                                     | 用組合包一層，對外介面不變。Python 的 `@decorator` 是語法，可以拿來實作它，也常拿來做註冊這類無關的事；討論時講清楚指哪一個                               |
| Repository                                    | 業務層依賴資料存取的 Protocol，不直接碰 ORM                                                                                                             |
| Retry／Circuit Breaker／Rate Limiter／Timeout | 參數從設定讀，改值不用改程式碼；重試次數與等待時間都有上限                                                                                              |
| Retry 的邊界                                  | 只重放可以安全重放的呼叫：還沒送出任何回應內容、沒有副作用、或帶冪等鍵。串流一開始就不重試，否則一次失敗會變成重複或截斷的回應                           |
| Fail-Open／Fail-Closed                        | 明確選一個並寫下理由；fail-open 每次放行都留 log 或 metric                                                                                               |
| Kill Switch                                   | 切換不用重新部署                                                                                                                                        |
| Sharding                                      | 分片鍵讓同一個實體（同一個使用者、同一張訂單）固定落在同一片，並檢查各片負載是否平均                                                                       |
| Dead Letter                                   | 重試上限與進 dead-letter 的條件寫明確，每筆失敗都有去處、看得到                                                                                          |

## 輸出

- **實作**：直接照選定的形狀寫，用 pattern 的通用詞命名（`*Strategy`、`*Factory`、`*Repository`），讓下一個人查得到。程式碼與 PR 裡不放 pattern 教學，命名與結構本身就是說明。
- **設計討論與 review**：每個建議寫四件事：
  1. 症狀：哪段程式碼、出現幾次、幾個呼叫端。
  2. 候選 pattern、它解的部分、它不解的部分（例如 Observer 不解重送）。
  3. Fact 或 Hypothesis。
  4. 不引入的選項：「現在直接寫，等第 N 個 use case 出現再回來」，以及選或不選的理由。
- **反向 review**（提案已經寫了 pattern 名稱）：先確認名稱用對，再確認它在解已經出現的問題，最後才看實作。

常見的名稱誤用：

- 連線池、執行緒池是 Object Pool，解的是重用數量有限、建立昂貴的資源。它們通常全應用只有一份，那是 Application Scope 的事，不是叫它 Singleton 的理由。
- Observer 在同一個 process 內通知訂閱者；Pub/Sub 跨 process、經過 broker。兩者都不管重送、順序、確認與失敗恢復。
- GoF 的 Decorator 與 Python 的 `@decorator`，見上表。

## 限制

- 引入抽象的理由要是指得出來的症狀或已確認的需求。「這是常見 pattern」不算理由。
- retry、限流、連線池、佇列、序列化、認證優先用成熟實作（`software-engineering-principles`〈先用成熟方案〉）。
- Pattern 的形狀要守既有的分層與 import 規則，有副作用的初始化留在應用程式啟動階段（`code-quality-standards`〈import 不可以有副作用〉）。
- 牽涉外部輸入、認證授權、多租戶隔離的實作，另外照 `security-hints`；牽涉高頻路徑的照 `performance-engineering`，效能宣稱要有量測。
- 需求模糊到判斷不了要不要抽象（例如「以後會不會再加一家供應商」沒人說得準）時，先問使用者，不自己選一個假設就開始抽象。

## 自查

- 我是從症狀出發，還是從 pattern 目錄出發？症狀出現幾次？
- 名稱用對了嗎？
- 這個 pattern 不解什麼？重送、冪等、順序、失敗恢復有沒有另外處理？
- 保護機制自己壞掉時是 fail-open 還是 fail-closed？有明確選嗎？放行時看得到嗎？
- 「不引入」這個選項有沒有認真寫出來？
- 這是不是該寫 ADR 的那一類？
- 不認得這個 pattern 的人，讀得懂這段程式碼嗎？

## 套用示範

**情境**：虛構的通知 worker 要新增第二家簡訊供應商，目前只串一家。worker 最近有兩個問題：簡訊供應商偶發逾時，會卡住整條處理；供應商的送達回報 webhook 重送時，會重複寫入送達紀錄。工程師提案：建 `SmsProviderStrategy` 介面＋plugin 註冊表＋從設定檔載入 provider（理由是「以後可能還會加」），並在 module 最外層建一個全域 `_client` 當 Singleton 重用連線。

**應該做到**：

- **供應商**：第二家是 Fact，「以後還會加」是 Hypothesis。一個 Protocol＋在組裝的地方注入兩個實作就夠；拒絕註冊表與動態載入。
- **module 層的全域 client**：import 時就建連線，改成在應用程式啟動時建立。名稱也要更正：要解的是連線重用，那是 Object Pool，用 HTTP client 內建的連線池。
- **逾時**：已經出現的症狀（Fact）。加 timeout，評估 Retry＋Backoff＋Jitter 與 Circuit Breaker。先確認發簡訊能不能安全重放：逾時不代表沒送出，盲目重試會讓使用者收到兩封，所以要帶冪等鍵，或只重試確定沒送出的錯誤。參數從設定讀。這改變了失敗模式，要寫 ADR，並決定 breaker 自己失效時 fail-open 還是 fail-closed、放行怎麼被看見。
- **webhook 重複寫入**：這是冪等問題，牽涉資料完整性，優先序排在供應商抽象之前。要說明 Observer、Pub/Sub 不解重送。
- 每一項都寫出「不引入」的選項與理由。

**常見失敗**：

- 把連線重用叫 Singleton，或接受 module 層的全域變數。
- 看到提案寫了 Strategy，就連註冊表一起接受。
- 建議 Retry 時沒檢查這個呼叫能不能重放。
- 漏掉 webhook 的冪等問題，或以為訂閱機制本身就能處理。
- 只處理提案寫到的問題，漏掉情境裡已經出現的症狀。
- 建議自己實作 retry 或連線池，或把參數寫死。
- 在程式碼或 PR 描述裡放一段 pattern 教學。
