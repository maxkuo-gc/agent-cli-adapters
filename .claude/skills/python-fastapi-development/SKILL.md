---
name: python-fastapi-development
description: >-
  寫 FastAPI 服務時套用：import 路徑怎麼寫、`create_app()` 與 lifespan、依賴注入與 `app.state`、
  哪幾層不准 import FastAPI、SSE 串流回應。 使用者說「新增一個服務／端點」「這段初始化要放哪」「import 錯誤」「測試要
  monkeypatch 才換得掉」時使用。 不適用於 import
  時的副作用、依賴宣告、型別、錯誤處理與測試判準（code-quality-standards）、log（logging-standards）、
  檔名（file-naming-conventions）、資料庫 session 與
  migration（database-design-management）、 要不要定 Protocol 或引入某個 design
  pattern（software-engineering-principles、design-pattern-selection）。
---
# Python 與 FastAPI 開發規範

## import

- 程式碼在 `src/<套件>/`。範本的 `pyproject.toml` 是 `package = false`，專案不會被安裝；放進第一個套件之後，照 `[tool.uv]` 的註解把專案改成可安裝，`python -m <套件>` 與 uvicorn 才 import 得到它。
- 跨子套件一律寫完整的絕對路徑：`from <套件>.core.config import Settings`。
- 同一個子套件內部可以用相對 import：`from .dependencies import get_order_service`。
- **不用裸模組名 import**，例如 `from config import Settings`。它只在某個目錄剛好在 `sys.path` 上時成立，容器與測試會走兩條不同的路徑：本機能跑、部署後 `ModuleNotFoundError`，或反過來。
- **不在 `conftest.py` 或測試裡改 `sys.path`。** 需要改就代表套件邊界或安裝方式有問題，修那裡。`pyproject.toml` 裡 pytest 的 `pythonpath` 與 mypy 的 `mypy_path` 是專案還不可安裝時的過渡設定，改成可安裝時照同一段註解刪掉。
- 一個套件裡有多個可部署單元（例如 API 服務與背景 worker）時，共用層不 import 任何一個 app，app 之間也不互相 import。違反不會報錯，只會讓服務拆不開：一個服務的映像要把另一個整包裝進去。這條可以寫成掃描原始碼的測試。

## import 不可以有副作用

規則與判準見 code-quality-standards〈import 不可以有副作用〉。FastAPI 服務的初始化放進 `create_app()` 與 lifespan（見下一節），判準要 import 的進入點模組是 `<套件>.app`。

## 組裝根：`create_app()`

- 用 factory 啟動：`uvicorn --factory <套件>.app:create_app`。
- 依賴集中在一個結構裡，由 `build_deps()` 建立；測試把 fake 組成同一個結構，傳給 `create_app(deps)`。不要在 `create_app()` 加一串 optional 參數當注入點。
- 設定、engine、HTTP client 這類單例掛在 `app.state`，在 lifespan 建立、在 lifespan 結束時關閉，不用 module 層的全域變數。
- 連線重用交給 `httpx.AsyncClient`、SQLAlchemy engine 這些成熟實作的連線池，不要自己寫。

```python
@dataclass(frozen=True)
class AppDeps:
    order_service: OrderService
    http: httpx.AsyncClient

async def build_deps(settings: Settings) -> AppDeps: ...

def create_app(deps: AppDeps | None = None) -> FastAPI:
    setup_logging()  # 只設定一次，見 logging-standards

    @asynccontextmanager
    async def lifespan(app: FastAPI) -> AsyncIterator[None]:
        app.state.deps = deps or await build_deps(Settings())
        yield
        await app.state.deps.http.aclose()

    app = FastAPI(lifespan=lifespan)
    app.include_router(orders.router)
    return app
```

## `app.state` 與 `Depends`

- 寫入 `app.state` 只發生在 `create_app()` 與 lifespan。
- 請求期讀 `app.state` 只發生在一個 `dependencies.py`，由它提供型別明確的 dependency 函式：

  ```python
  def get_order_service(request: Request) -> OrderService:
      return request.app.state.deps.order_service
  ```

- 路由用 `Depends(get_order_service)` 拿它真正需要的那一個東西，不拿整個 `app.state` 或整個依賴結構。

## 分層：哪些模組不准碰 FastAPI

| 層 | 職責 | 可以 import FastAPI／Starlette |
|---|---|---|
| `app.py` | 組裝根 | 可以 |
| `dependencies.py` | 讀 `app.state`、提供 `Depends` | 可以 |
| `routers/` | 只做傳輸：讀 request、呼叫 service、包成 response | 可以 |
| `services/` 與其他業務邏輯 | 業務規則，回傳領域資料（dataclass、Pydantic model） | **不可以** |
| Protocol 定義 | 介面 | **不可以** |

- 「不可以」那幾層不出現 `fastapi`、`starlette`、`Request`、`JSONResponse`、`HTTPException`。這條可以機械檢查，寫成掃描 import 的測試。
- header 與設定值由路由讀出來當參數往下傳；功能開關由組裝根注入建構子。下層不自己去拿 request 或環境變數。
- service 回傳結果型別（例如 `Accepted | Rejected`），由路由決定 HTTP 狀態碼，不回傳 `Response` 物件。串流回傳 `AsyncIterator[bytes]`，由路由包成 `StreamingResponse`。

## Protocol 與接縫

- 業務層的協作者由組裝根建立，從建構子注入。
- 什麼時候為協作者定 Protocol、什麼時候建擴充點（plugin 註冊表、動態載入），見 software-engineering-principles〈只做目前需求要的（YAGNI）〉。要不要引入某個 pattern 照 design-pattern-selection。
- 判斷有沒有接縫：測試要替換協作者時，唯一的辦法是 monkeypatch 模組屬性，就是沒有接縫，改成從建構子注入。

## 依賴宣告

見 code-quality-standards〈依賴宣告〉。

## SSE 串流回應

```python
return StreamingResponse(
    event_stream(),
    media_type="text/event-stream",
    headers={
        "Cache-Control": "no-cache",
        "X-Accel-Buffering": "no",
    },
)
```

前面的反向代理可能把整段回應緩衝完才送出，使用者看到的是內容最後一次全部跳出來。`X-Accel-Buffering: no` 是 Nginx 認得的標頭；CDN、負載平衡器這類代理有各自的緩衝設定，要到那一層確認。

## 收尾清單

- [ ] 專案已改成可安裝之後，`python -c "import <套件>.app"` 在沒有網路與憑證的環境下成功，而且沒有副作用
- [ ] 沒有裸模組 import，沒有改 `sys.path`
- [ ] 業務層沒有 import FastAPI 或 Starlette
- [ ] 路由用 `Depends` 拿依賴，沒有直接讀 `app.state`
- [ ] 新的 Protocol 過了 software-engineering-principles〈只做目前需求要的（YAGNI）〉的門檻
- [ ] 新依賴照 code-quality-standards〈依賴宣告〉
