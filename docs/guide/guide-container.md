# 用容器跑 Floci 與轉接器

適用對象：想在自己電腦上用容器（Docker Desktop、Linux 的 Docker Engine 或 Podman）跑 Floci，並讓 Bedrock 的請求由 Claude Code 或 Codex CLI 回答的開發者。需要會用 `git` 與 `docker`（或 `podman`），並有 Claude 或 ChatGPT 的訂閱。

這份文件涵蓋：選 Floci 的 image、build 轉接器的 image、在容器裡登入 CLI、啟動、從程式呼叫，以及換 CLI、升級與常見問題。image 裡有什麼見 [`../spec/container.md`](../spec/container.md)。不用容器、直接在本機跑 Floci 的做法見 [`../../README.md`](../../README.md)。

**這個 image 只給一個人在自己的電腦上用**。登入資料是明文檔案，存在 Docker 的 volume 裡；也不要拿它當多人共用的伺服器或 CI，那違反 Anthropic 與 OpenAI 的條款，這類情境用 Floci 的 `proxy` 後端配 API key。

---

## 1. 選 Floci 的 image

Floci 2.7.0 是第一個有 `cli` 後端的正式版。兩種 image 都能當底：

| image | 怎麼拿 | 什麼時候用 |
|---|---|---|
| Floci 官方發布的原生版 `docker.io/floci/floci:2.7.0` | 不用準備，第 2 節會自己下載 | **預設用這個** |
| Floci 的 JVM 版 | Floci 沒有發布，要從原始碼 build，見下面 | 容器裡要用 Python、boto3 或 AWS CLI（例如 Floci 的 init hook），原生版沒有這些 |

用官方的就直接跳到第 2 節。更新的正式版應該也能用，沒有驗證過。

### 從原始碼 build JVM 版

```bash
git clone https://github.com/floci-io/floci.git
cd floci
git switch --detach 2.7.0
docker build -f docker/Dockerfile -t floci-cli-backend .
```

Floci 會在容器裡用 Maven 編譯，第一次要十分鐘左右。完成後 `docker image ls floci-cli-backend` 會列出這個 image，第 2 節的 `FLOCI_IMAGE` 就寫 `floci-cli-backend`。

**build 之前先確認 Docker 或 Podman 能用多少記憶體。** Floci 的 `docker/Dockerfile` 沒有設定 Maven 能用多少記憶體，Java 預設只拿容器能用的四分之一；給得太少，編譯會停在 `RUN mvn clean package`，log 有 `java.lang.OutOfMemoryError: Java heap space`。查自己的環境：

```bash
docker info --format '{{.MemTotal}}'
podman info --format '{{.Host.MemTotal}}'
```

印出的是 bytes。實測過的三個環境：

| 環境 | 能用的記憶體 | 照上面的指令 build |
|---|---|---|
| Windows 的 WSL2，Docker Desktop | 約 15.5 GiB | 成功 |
| x86_64 的 Linux，Docker Engine | 約 30.6 GiB | 成功 |
| macOS（Apple 晶片），Podman 預設的 VM | 約 5.8 GiB | 失敗，`OutOfMemoryError` |

記憶體不夠時，照你的環境選一個：

| 做法 | 適用 | 實測 |
|---|---|---|
| build 時讓 Maven 多拿一點記憶體：`podman build --env MAVEN_OPTS=-Xmx4g -f docker/Dockerfile -t floci-cli-backend .` | 只有 Podman；`docker build` 沒有 `--env` | macOS 的 Podman 預設 VM（約 5.8 GiB）上成功。這個變數會留在 Floci 的 image 裡，執行時用不到，沒有影響 |
| 在本機編譯，再包成 image：先 `./mvnw -B -q package -DskipTests -Dcheckstyle.skip`，再 `docker build -f docker/Dockerfile.jvm-package -t floci-cli-backend .` | Docker 與 Podman 都可以；本機要有 JDK 25 | macOS 的 Podman 預設 VM 上成功 |
| 把 Docker Desktop 或 Podman VM 的記憶體調大，再用上面原本的指令 | Docker 與 Podman 都可以 | 未驗證要調到多少；15.5 GiB 的環境沒有問題 |

---

## 2. build 轉接器的 image

在這個 repo 的根目錄：

```bash
docker build -f docker/Dockerfile --build-arg FLOCI_IMAGE=docker.io/floci/floci:2.7.0 -t floci-cli .
```

這一步會用 Go 編轉接器、從官方來源下載 Claude Code 與 Codex CLI，然後疊在 Floci 的 image 上。確認三支程式都在：

```bash
docker run --rm --entrypoint /usr/local/bin/agent-cli-adapters floci-cli --version
docker run --rm --entrypoint /usr/local/bin/claude floci-cli --version
docker run --rm --entrypoint /usr/local/bin/codex floci-cli --version
```

三行依序印出轉接器、Claude Code、Codex CLI 的版本。

---

## 3. 啟動容器

建一個 volume 放登入資料，再啟動：

```bash
docker volume create floci-cli-logins
docker run -d --name floci -p 127.0.0.1:4566:4566 -v floci-cli-logins:/app/cli-logins floci-cli
```

預設用 Claude Code 回答。要改用 Codex，用下面這一行取代上面的 `docker run`（已經啟動過的話，先 `docker rm -f floci`）：

```bash
docker run -d --name floci -p 127.0.0.1:4566:4566 -v floci-cli-logins:/app/cli-logins \
  -e FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS=codex,--codex-home,/app/cli-logins/codex \
  floci-cli
```

`docker logs floci` 出現 `Listening on: http://0.0.0.0:4566` 就是啟動好了。

**port 只綁在 `127.0.0.1`**：寫成 `-p 4566:4566` 的話，Docker 會在所有網路介面上開 4566，同一個網路上的人都能透過 Floci 用你的訂閱。同樣的理由，不要用 `-P` 或 `--network host` 啟動，也不要把這個容器接到有其他人的服務在用的 Docker 網路。

---

## 4. 在容器裡登入

每支 CLI 登入一次就好，登入資料留在 `floci-cli-logins` 這個 volume，刪掉容器重建也還在。**一定要加 `-u 1001`**：不加的話是用 root 登入，Floci 讀不到。

Claude Code：

```bash
docker exec -it -u 1001 floci claude auth login
```

容器裡沒有瀏覽器，畫面會給一個網址。在你自己的瀏覽器打開、登入 Claude，把頁面給的授權碼貼回終端機（macOS 的 Podman、Linux 的 Docker Engine 與 WSL2 的 Docker Desktop 實測）。

Codex：

```bash
docker exec -it -u 1001 floci codex login --device-auth
```

畫面會給一個網址與一組代碼。在你自己的瀏覽器打開網址、輸入代碼並登入 ChatGPT（macOS 的 Podman、Linux 的 Docker Engine 與 WSL2 的 Docker Desktop 實測）。

確認登入狀態：

```bash
docker exec -u 1001 floci claude auth status
docker exec -u 1001 floci codex login status
```

---

## 5. 從程式呼叫

把 Bedrock Runtime 的 endpoint 指到 `http://localhost:4566`。boto3 的例子：

```python
import boto3
from botocore.config import Config

client = boto3.client(
    "bedrock-runtime",
    endpoint_url="http://localhost:4566",
    region_name="us-east-1",
    aws_access_key_id="test",  # EXAMPLE: Floci does not check credentials
    aws_secret_access_key="test",  # EXAMPLE
    config=Config(read_timeout=330, retries={"total_max_attempts": 1}),
)
response = client.converse(
    modelId="us.anthropic.claude-sonnet-5-5-v1:0",
    messages=[{"role": "user", "content": [{"text": "Hello"}]}],
)
print(response["output"]["message"]["content"][0]["text"])
```

用 Codex 時，`modelId` 寫 `openai.gpt-6-sol`。`read_timeout` 要比 Floci 的請求逾時（預設 300 秒）長，不然 boto3 60 秒就放棄並重試，又多開一支 CLI。不重試要寫 `total_max_attempts: 1`，`max_attempts: 1` 還會再試一次。型號 ID 怎麼換算見 [`../../README.md`](../../README.md)。

---

## 6. 換 CLI、升級、移除

| 要做的事 | 怎麼做 |
|---|---|
| 從 Claude Code 換成 Codex（或反過來） | `docker rm -f floci`，再照第 3 節用另一組 `FLOCI_SERVICES_BEDROCK_RUNTIME_CLI_ARGS` 啟動。兩支 CLI 的登入都留在同一個 volume |
| 升級 CLI | 照第 2 節重新 build。Claude Code 加上 `--build-arg CLAUDE_CODE_VERSION=<版本>` 與 `CLAUDE_CODE_SHA256_AMD64`、`CLAUDE_CODE_SHA256_ARM64`（值在 `https://downloads.claude.ai/claude-code-releases/<版本>/manifest.json`）；Codex 加上 `CODEX_VERSION`、`CODEX_SHA256_AMD64`、`CODEX_SHA256_ARM64`（值在 Codex 的 GitHub Release 頁面，每個檔案旁的 sha256）。然後刪掉容器、重新啟動 |
| 登出、清掉登入資料 | `docker rm -f floci` 之後 `docker volume rm floci-cli-logins` |

---

## 7. 用 Podman

指令都一樣，把 `docker` 換成 `podman`。差別有兩處：

- 從原始碼 build JVM 版時，Podman 預設的 VM 記憶體不夠編譯 Floci，要加 `--env MAVEN_OPTS=-Xmx4g`（見第 1 節的記憶體說明）。
- 自己 build 的 image 名稱前面要加 `localhost/`，所以用 JVM 版時第 2 節的引數寫 `--build-arg FLOCI_IMAGE=localhost/floci-cli-backend`。

---

## 8. 常見問題

| 症狀 | 原因 | 怎麼確認與修 |
|---|---|---|
| 呼叫回 `AccessDeniedException`，訊息是 `... is not signed in on this machine` | 還沒在容器裡登入，或用 root 登入 | `docker exec -u 1001 floci claude auth status`。沒登入就照第 4 節登入；用 root 登入過的話，執行 `docker exec -u 0 floci chown -R 1001:0 /app/cli-logins` 再試 |
| 呼叫回 `ValidationException`，訊息是 `... cannot use model ...` | 你的訂閱用不了這個型號 | 換一個型號 ID |
| 呼叫回 `ValidationException`，訊息是 `... does not name a current Claude model ...` | 型號 ID 是已經退役的型號，轉接器不會自己換一個型號回答 | 換一個目前的型號 ID，或在 `CLI_ARGS` 加 `--model-map` 規則或 `--default-model`（見 [`../../README.md`](../../README.md)） |
| boto3 `ReadTimeoutError` | boto3 的讀取逾時比 Floci 短 | 照第 5 節把 `read_timeout` 調到 330 秒 |
| `docker build` 停在 Codex 那一步，訊息有 `sha256sum: WARNING: 1 computed checksum did NOT match` | `CODEX_VERSION` 與 SHA-256 對不上 | 從 Codex 的 GitHub Release 頁面重新抄兩個架構的 sha256 |
| `docker build` 失敗，訊息是 `no Codex CLI build for architecture ...` 或 `no Claude Code build for architecture ...` | 只支援 amd64 與 arm64 | 換一台 amd64 或 arm64 的機器 |
| `docker build` 一開始就失敗，訊息是 `base name (${FLOCI_IMAGE}) should not be blank` | 沒給 `FLOCI_IMAGE` | 照第 2 節加上 `--build-arg FLOCI_IMAGE=docker.io/floci/floci:2.7.0` |
| 只有 Codex 失敗，`ModelErrorException` 的訊息是 `Codex CLI failed: it reported other.`，Claude Code 正常 | image 裡沒有 CA 憑證，Codex 連不上 HTTPS。v0.4.0 與更早的 `docker/Dockerfile` 配 Floci 官方的原生版 image 就會這樣 | 用最新的 `docker/Dockerfile` 重新 build |
| `docker build` 停在 Claude Code 那一步，訊息有 `computed checksum did NOT match` | `CLAUDE_CODE_VERSION` 與 SHA-256 對不上 | 從 `https://downloads.claude.ai/claude-code-releases/<版本>/manifest.json` 抄 `linux-x64` 與 `linux-arm64` 的 `checksum` |
| 從原始碼 build Floci 時停在 `RUN mvn clean package`，log 有 `java.lang.OutOfMemoryError: Java heap space` | Docker 或 Podman 能用的記憶體不夠 Floci 編譯（Podman 預設的 VM 約 5.8 GiB，實測會這樣） | 照第 1 節的表選一個做法：Podman 加 `--env MAVEN_OPTS=-Xmx4g`，或改成本機編譯再用 `docker/Dockerfile.jvm-package` 包 |
| Floci 啟動後立刻停下，log 說找不到指令 | `FLOCI_IMAGE` 指到的不是有 `cli` 後端的 Floci，或第 2 節的 build 沒有成功 | 重做第 1、2 節，確認第 2 節的三行版本都印得出來 |
