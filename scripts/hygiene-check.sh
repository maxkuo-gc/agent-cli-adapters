#!/usr/bin/env bash
# 掃 git 追蹤（含已暫存）的檔案，找看起來像真實金鑰或憑證的字串、本機絕對路徑、email，
# 以及 .hygiene-private-terms 列出的私人詞彙（客戶名稱、內部代號這類不能寫進公開清單的詞）。
#
# 只是最後一道網，不取代 secret 管理：金鑰一旦 push 出去就要當成外洩、立刻輪替，
# 從歷史裡刪掉也來不及。範例值請用官方文件的假值，並讓那一行帶 EXAMPLE 字樣。
# 規則見 .rulesync/rules/open-source.md。
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# 名稱與 ERE 一行一組，以 TAB 分隔。
PATTERNS="AWS access key	AKIA[0-9A-Z]{16}
私鑰	-----BEGIN ([A-Z]+ )?PRIVATE KEY-----
GitHub token	gh[pousr]_[A-Za-z0-9]{36}
Slack token	xox[abpors]-[A-Za-z0-9-]{10,}
Google API key	AIza[0-9A-Za-z_-]{35}
Anthropic API key	sk-ant-[A-Za-z0-9_-]{20,}
OpenAI API key	sk-(proj-)?[A-Za-z0-9]{32,}
本機絕對路徑	/(Users|home)/[A-Za-z][A-Za-z0-9._-]*"

# email：GitHub 的匿名信箱、保留給範例的網域、git 的 SSH 網址不算。
EMAIL_REGEX='[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'
EMAIL_ALLOWED='@users\.noreply\.github\.com|@example\.(com|org|net)|git@github\.com'
PRIVATE_TERMS_FILE=".hygiene-private-terms"

bad=0
while IFS="$(printf '\t')" read -r name regex; do
    [ -n "$regex" ] || continue
    # -e：pattern 可能以 - 開頭（私鑰那條），不加會被當成選項。
    # 結束碼 1 是沒找到；其他非 0 是 git grep 本身出錯，要讓檢查失敗，不能當成通過。
    status=0
    raw=$(git grep --cached -nIE -e "$regex" -- . ':!scripts/hygiene-check.sh') || status=$?
    if [ "$status" -gt 1 ]; then
        echo "[錯誤] git grep 執行失敗（結束碼 ${status}），pattern：$name"
        bad=1
        continue
    fi
    hits=$(printf '%s\n' "$raw" | grep -v 'EXAMPLE' | grep -v '^$' || true)
    if [ -n "$hits" ]; then
        echo "[錯誤] 疑似 ${name}："
        # shellcheck disable=SC2001  # 多行輸出逐行縮排
        echo "$hits" | sed 's/^/  /'
        bad=1
    fi
done <<< "$PATTERNS"

status=0
raw=$(git grep --cached -nIE -e "$EMAIL_REGEX" -- . ':!scripts/hygiene-check.sh') || status=$?
if [ "$status" -gt 1 ]; then
    echo "[錯誤] git grep 執行失敗（結束碼 ${status}），pattern：email"
    bad=1
else
    hits=$(printf '%s\n' "$raw" | grep -vE "$EMAIL_ALLOWED" | grep -v 'EXAMPLE' | grep -v '^$' || true)
    if [ -n "$hits" ]; then
        echo "[錯誤] 疑似 email："
        # shellcheck disable=SC2001  # 多行輸出逐行縮排
        echo "$hits" | sed 's/^/  /'
        bad=1
    fi
fi

# 私人詞彙：檔案不進版控，每個人自己維護；沒有這個檔案就略過（CI 上一定沒有）。
private_checked=0
if [ -f "$PRIVATE_TERMS_FILE" ]; then
    while IFS= read -r term || [ -n "$term" ]; do
        case "$term" in ''|'#'*) continue ;; esac
        private_checked=$((private_checked + 1))
        status=0
        raw=$(git grep --cached -nIiF -e "$term" -- . ':!scripts/hygiene-check.sh') || status=$?
        if [ "$status" -gt 1 ]; then
            echo "[錯誤] git grep 執行失敗（結束碼 ${status}），私人詞彙第 ${private_checked} 個"
            bad=1
        elif [ -n "$raw" ]; then
            # 訊息只寫第幾個詞，不把整份詞彙清單印出來：終端機輸出可能被貼到公開的地方。
            echo "[錯誤] 出現 ${PRIVATE_TERMS_FILE} 第 ${private_checked} 個私人詞彙："
            # shellcheck disable=SC2001  # 多行輸出逐行縮排
            echo "$raw" | sed 's/^/  /'
            bad=1
        fi
    done < "$PRIVATE_TERMS_FILE"
fi

if [ "$bad" = 0 ]; then
    echo "[通過] 沒有找到疑似金鑰、憑證、本機路徑或 email；私人詞彙檢查了 ${private_checked} 個。"
else
    echo "確認是假值的話，讓那一行帶 EXAMPLE 字樣；是真的金鑰就先輪替，再從檔案移除。"
fi
exit "$bad"
