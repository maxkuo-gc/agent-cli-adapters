#!/usr/bin/env bash
# Scans the files git tracks (staged ones included) for strings that look like real keys or credentials,
# local absolute paths and email addresses, plus the private terms in .hygiene-private-terms
# (customer names, internal code names and other words that cannot go in a public list).
#
# A last safety net, not secret management: treat a pushed key as leaked and rotate it at once;
# removing it from history is too late. Use the fake values from official docs and put EXAMPLE on that line.
# Rules: .rulesync/rules/open-source.md.
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"

# One name and ERE per line, separated by a TAB.
PATTERNS="AWS access key	AKIA[0-9A-Z]{16}
private key	-----BEGIN ([A-Z]+ )?PRIVATE KEY-----
GitHub token	gh[pousr]_[A-Za-z0-9]{36}
Slack token	xox[abpors]-[A-Za-z0-9-]{10,}
Google API key	AIza[0-9A-Za-z_-]{35}
Anthropic API key	sk-ant-[A-Za-z0-9_-]{20,}
OpenAI API key	sk-(proj-)?[A-Za-z0-9]{32,}
local absolute path	/(Users|home)/[A-Za-z][A-Za-z0-9._-]*"

# Email: GitHub's noreply addresses, the domains reserved for examples and git's SSH URL do not count.
EMAIL_REGEX='[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}'
EMAIL_ALLOWED='@users\.noreply\.github\.com|@example\.(com|org|net)|git@github\.com'
PRIVATE_TERMS_FILE=".hygiene-private-terms"

bad=0
while IFS="$(printf '\t')" read -r name regex; do
    [ -n "$regex" ] || continue
    # -e: a pattern may start with - (the private key one) and would otherwise be read as an option.
    # Exit code 1 means no match; any other non-zero code is a git grep error and must fail the check.
    status=0
    raw=$(git grep --cached -nIE -e "$regex" -- . ':!scripts/hygiene-check.sh') || status=$?
    if [ "$status" -gt 1 ]; then
        echo "[ERROR] git grep failed (exit code ${status}), pattern: $name"
        bad=1
        continue
    fi
    hits=$(printf '%s\n' "$raw" | grep -v 'EXAMPLE' | grep -v '^$' || true)
    if [ -n "$hits" ]; then
        echo "[ERROR] possible ${name}:"
        # shellcheck disable=SC2001  # indent each line of multi-line output
        echo "$hits" | sed 's/^/  /'
        bad=1
    fi
done <<< "$PATTERNS"

status=0
raw=$(git grep --cached -nIE -e "$EMAIL_REGEX" -- . ':!scripts/hygiene-check.sh') || status=$?
if [ "$status" -gt 1 ]; then
    echo "[ERROR] git grep failed (exit code ${status}), pattern: email"
    bad=1
else
    hits=$(printf '%s\n' "$raw" | grep -vE "$EMAIL_ALLOWED" | grep -v 'EXAMPLE' | grep -v '^$' || true)
    if [ -n "$hits" ]; then
        echo "[ERROR] possible email address:"
        # shellcheck disable=SC2001  # indent each line of multi-line output
        echo "$hits" | sed 's/^/  /'
        bad=1
    fi
fi

# Private terms: the file is not in version control and each person keeps their own; skip it when missing (it always is on CI).
private_checked=0
if [ -f "$PRIVATE_TERMS_FILE" ]; then
    while IFS= read -r term || [ -n "$term" ]; do
        case "$term" in ''|'#'*) continue ;; esac
        private_checked=$((private_checked + 1))
        status=0
        raw=$(git grep --cached -nIiF -e "$term" -- . ':!scripts/hygiene-check.sh') || status=$?
        if [ "$status" -gt 1 ]; then
            echo "[ERROR] git grep failed (exit code ${status}), private term ${private_checked}"
            bad=1
        elif [ -n "$raw" ]; then
            # Name the term only by its position, never print the list: terminal output may get pasted somewhere public.
            echo "[ERROR] found private term ${private_checked} from ${PRIVATE_TERMS_FILE}:"
            # shellcheck disable=SC2001  # indent each line of multi-line output
            echo "$raw" | sed 's/^/  /'
            bad=1
        fi
    done < "$PRIVATE_TERMS_FILE"
fi

if [ "$bad" = 0 ]; then
    echo "[PASS] no possible keys, credentials, local paths or email addresses; checked ${private_checked} private terms."
else
    echo "If the value is fake, put EXAMPLE on that line; if it is a real key, rotate it first, then remove it from the file."
fi
exit "$bad"
