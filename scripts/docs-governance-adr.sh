#!/usr/bin/env bash
# Governance for docs/adr/: history cannot change, filename format, consecutive numbers, required frontmatter; then the index dashboard.
#
# Usage:
#   bash scripts/docs-governance-adr.sh                  pre-commit pipeline: check, then regenerate the dashboard
#   bash scripts/docs-governance-adr.sh validate [<base>] check only, no changes
#   bash scripts/docs-governance-adr.sh dashboard         only regenerate the dashboard in docs/adr/README.md
#   bash scripts/docs-governance-adr.sh check [<base>]    for CI: check, and check the dashboard is current; no changes
#
# <base> is where to start looking for deleted or renamed ADRs (CI passes the PR's base). Without it,
# use the merge-base closest to HEAD among the local dev, main, origin/dev and origin/main.
set -euo pipefail

ADR_DIR="docs/adr"
README_PATH="$ADR_DIR/README.md"
BEGIN_MARK="<!-- BEGIN_ADR_DASHBOARD -->"
END_MARK="<!-- END_ADR_DASHBOARD -->"

# All temp files go in one directory that is removed on EXIT (mktmp is often called in a subshell, where an array would not record them).
TMPD=$(mktemp -d)
trap 'rm -rf "$TMPD"' EXIT
mktmp() { mktemp "$TMPD/tmp.XXXXXX"; }

adr_files() {
    find "$ADR_DIR" -maxdepth 1 -type f -name '[0-9][0-9][0-9][0-9]-*.md' | LC_ALL=C sort
}

# Read one frontmatter field. Only a `---` block starting on the first line counts; trim whitespace and
# outer quotes, and unescape \". Not xargs: it parses quotes in the value, so a value with double quotes comes back empty with no error.
fm_field() {
    awk -v key="$2" '
        NR == 1 { if ($0 != "---") exit; next }
        /^---[[:space:]]*$/ { exit }
        index($0, key ":") == 1 {
            v = substr($0, length(key) + 2)
            sub(/^[[:space:]]+/, "", v); sub(/[[:space:]]+$/, "", v)
            if (v ~ /^".*"$/ || v ~ /^'\''.*'\''$/) v = substr(v, 2, length(v) - 2)
            gsub(/\\"/, "\"", v)
            print v
            exit
        }
    ' "$1"
}

# Whether the staged changes delete or rename an existing ADR (for pre-commit).
# validate_adr compares committed history and cannot see changes that are only staged.
lock_staged() {
    local altered
    altered=$(git diff --cached --name-status -M -- "$ADR_DIR" \
        | grep -E '^[DR]' | grep -E '[0-9]{4}-[a-z0-9-]+\.md' || true)
    if [ -n "$altered" ]; then
        echo "[ERROR] this commit deletes or renames an existing ADR:"
        echo "$altered"
        echo "  When a decision changes, write a new ADR and set the old one's status to superseded by ADR-NNNN."
        return 1
    fi
}

fork_point() {
    local best="" best_dist=999999 cand mb dist
    for cand in dev main origin/dev origin/main; do
        git rev-parse -q --verify "$cand" >/dev/null 2>&1 || continue
        mb=$(git merge-base "$cand" HEAD 2>/dev/null || true)
        [ -n "$mb" ] || continue
        dist=$(git rev-list --count "$mb"..HEAD 2>/dev/null || echo 999999)
        if [ "$dist" -lt "$best_dist" ]; then best="$mb"; best_dist="$dist"; fi
    done
    echo "$best"
}

validate_adr() {
    local base="${1:-}" bad=0 f name ids id val expected st

    [ -d "$ADR_DIR" ] || { echo "[ERROR] directory not found: $ADR_DIR"; return 1; }
    [ -f "$README_PATH" ] || { echo "[ERROR] index file not found: $README_PATH"; return 1; }

    # 1. Existing ADRs cannot be deleted or renamed. When a decision changes, write a new one and mark the old one superseded.
    [ -n "$base" ] || base=$(fork_point)
    if [ -n "$base" ]; then
        local altered
        altered=$(git diff --name-status -M "$base"...HEAD -- "$ADR_DIR" \
            | grep -E '^[DR]' | grep -E '[0-9]{4}-[a-z0-9-]+\.md' || true)
        if [ -n "$altered" ]; then
            echo "[ERROR] existing ADRs were deleted or renamed:"
            echo "$altered"
            bad=1
        fi
    fi

    # 2. Filename format
    for f in "$ADR_DIR"/*.md; do
        [ -e "$f" ] || continue
        name=$(basename "$f")
        case "$name" in README.md|_template.md) continue ;; esac
        if [[ ! "$name" =~ ^[0-9]{4}-[a-z0-9][a-z0-9-]*\.md$ ]]; then
            echo "[ERROR] filename does not match NNNN-kebab-case.md: $name"
            bad=1
        fi
    done

    # 3. Numbers start at 0001 and run on with no gaps or repeats
    ids=$(adr_files | sed 's|.*/\([0-9]\{4\}\)-.*|\1|')
    expected=1
    for id in $ids; do
        val=$((10#$id))
        if [ "$val" -ne "$expected" ]; then
            echo "[ERROR] ADR numbers skip or repeat: expected $(printf '%04d' "$expected"), found $id"
            bad=1
            expected=$val
        fi
        expected=$((expected + 1))
    done

    # 4. Frontmatter: the first line is ---, status is valid, date is YYYY-MM-DD, outcome and notes are not empty
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        if [ "$(head -n1 "$f")" != "---" ]; then
            echo "[ERROR] the first line of $f is not --- (nothing may come before the frontmatter, HTML comments included)"
            bad=1
            continue
        fi
        st=$(fm_field "$f" status)
        if [[ ! "$st" =~ ^(proposed|accepted|rejected|deprecated|superseded\ by\ ADR-[0-9]{4})$ ]]; then
            echo "[ERROR] invalid status in $f: '${st}'"
            bad=1
        elif [[ "$st" == superseded* ]]; then
            local target="${st##*ADR-}"
            if [ -z "$(find "$ADR_DIR" -maxdepth 1 -name "${target}-*.md")" ]; then
                echo "[ERROR] $f points to ADR-${target}, which does not exist"
                bad=1
            fi
        fi
        if [[ ! "$(fm_field "$f" date)" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}$ ]]; then
            echo "[ERROR] date in $f is not YYYY-MM-DD"
            bad=1
        fi
        [ -n "$(fm_field "$f" outcome)" ] || { echo "[ERROR] outcome in $f is empty"; bad=1; }
        [ -n "$(fm_field "$f" notes)" ] || { echo "[ERROR] notes in $f is empty"; bad=1; }
    done < <(adr_files)

    return "$bad"
}

# The dashboard is part of a Chinese document, so its headings and fallback values stay in Chinese.
render_readme() {
    local table f name id title st outcome notes
    table=$(mktmp)
    if [ -n "$(adr_files)" ]; then
        {
            echo "| ADR | 標題 | 狀態 | 結論 | 影響與備註 |"
            echo "|---|---|---|---|---|"
        } >> "$table"
        while IFS= read -r f; do
            name=$(basename "$f")
            id="${name%%-*}"
            title=$(grep -m1 '^# ' "$f" | sed 's/^#[[:space:]]*//' || true)
            [ -n "$title" ] || title="無標題"
            st=$(fm_field "$f" status); [ -n "$st" ] || st="proposed"
            [[ "$st" =~ ^(proposed|accepted|rejected|deprecated)$ ]] && st="\`$st\`"
            outcome=$(fm_field "$f" outcome | sed 's/|/\\|/g')
            notes=$(fm_field "$f" notes | sed 's/|/\\|/g')
            echo "| [$id](./$name) | $title | $st | $outcome | $notes |" >> "$table"
        done < <(adr_files | LC_ALL=C sort -r)
    else
        echo "目前還沒有 ADR。" >> "$table"
    fi

    if ! grep -qF "$BEGIN_MARK" "$README_PATH" || ! grep -qF "$END_MARK" "$README_PATH"; then
        echo "[ERROR] $README_PATH is missing the ${BEGIN_MARK} or $END_MARK marker" >&2
        return 1
    fi

    local in_dash=0 line
    while IFS= read -r line || [ -n "$line" ]; do
        if [[ "$line" == *"$BEGIN_MARK"* ]]; then
            echo "$line"; cat "$table"; in_dash=1
        elif [[ "$line" == *"$END_MARK"* ]]; then
            in_dash=0; echo "$line"
        elif [ "$in_dash" -eq 0 ]; then
            echo "$line"
        fi
    done < "$README_PATH"
}

write_dashboard() {
    local out
    out=$(mktmp)
    render_readme > "$out"
    if cmp -s "$out" "$README_PATH"; then
        echo "ADR dashboard unchanged."
    else
        cat "$out" > "$README_PATH"
        echo "Updated the dashboard in $README_PATH."
    fi
}

check_dashboard_fresh() {
    local out
    out=$(mktmp)
    render_readme > "$out"
    if ! cmp -s "$out" "$README_PATH"; then
        echo "[ERROR] the dashboard in $README_PATH is out of date. Run bash scripts/docs-governance-adr.sh dashboard and commit the result."
        diff -u "$README_PATH" "$out" | head -40 || true
        return 1
    fi
    echo "[PASS] ADR dashboard is up to date."
}

main() {
    case "${1:-all}" in
        validate)
            validate_adr "${2:-}" || { echo "[FAIL] ADR check"; exit 1; }
            echo "[PASS] ADR check"
            ;;
        dashboard)
            write_dashboard
            ;;
        check)
            local bad=0
            validate_adr "${2:-}" || bad=1
            check_dashboard_fresh || bad=1
            [ "$bad" = 0 ] && echo "[PASS] ADR check"
            exit "$bad"
            ;;
        all)
            lock_staged || exit 1
            validate_adr || { echo "[FAIL] ADR check; the dashboard was not regenerated."; exit 1; }
            write_dashboard
            ;;
        -h|--help)
            sed -n '2,11p' "$0"
            ;;
        *)
            echo "unknown subcommand: $1 (use validate, dashboard or check)" >&2
            exit 2
            ;;
    esac
}

main "$@"
