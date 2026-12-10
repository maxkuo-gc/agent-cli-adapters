#!/usr/bin/env bash
# Governance for docs/PRD/: filename lock, template comment cleanup, format validation, dashboard.
#
# Usage:
#   bash scripts/docs-governance-prd.sh <file...>        pre-commit pipeline (called by .githooks/pre-commit)
#   bash scripts/docs-governance-prd.sh validate <f...>  validate only, change nothing
#   bash scripts/docs-governance-prd.sh dashboard        only regenerate the dashboard in docs/PRD/README.md
#   bash scripts/docs-governance-prd.sh lock [<base>]    only run the filename lock; without base, check the git index
#   bash scripts/docs-governance-prd.sh check [<base>]   for CI: filename lock, validate every PRD in the root, check the dashboard; no changes
#
# Works with the bash 3.2 that ships with macOS: no associative arrays, mapfile or ${var,,}.
set -euo pipefail

PRD_DIR="docs/PRD"
README_PATH="$PRD_DIR/README.md"
BEGIN_MARK="<!-- BEGIN_PRD_DASHBOARD -->"
END_MARK="<!-- END_PRD_DASHBOARD -->"
# PRDs are written in Chinese, so these are the Chinese status values: draft, confirmed,
# partly implemented, implemented, withdrawn.
STATUSES="草稿 已確認 部分已實作 已實作 已廢止"

# All temp files go in one directory that is removed on EXIT. mktmp is often called in a $(...)
# subshell, so an array of temp files would not reach the parent to be cleaned up. Do not switch to
# `trap ... RETURN` in a function either: it runs after the function returns, when the locals are
# out of scope, and set -u then makes the whole script exit non-zero.
TMPD=$(mktemp -d)
trap 'rm -rf "$TMPD"' EXIT
mktmp() { mktemp "$TMPD/tmp.XXXXXX"; }

is_meta_file() {
    case "$(basename "$1")" in README.md|_template.md|playbook.md) return 0 ;; esac
    return 1
}

# ==============================================================================
# Filename lock: the filename is the PRD's primary key
# ==============================================================================
# Specs, ADRs and other PRDs point to a PRD by its filename. Renaming or deleting one raises no
# error; it only turns those links into dead links. The one move allowed is into __ARCHIVED__/ under
# the same name (the align-spec archive step): the filename, and so the key, does not change.
# Still blocked: renaming, renaming while archiving, deleting (archived ones included), moving back
# out of __ARCHIVED__/, moving out of or into the PRD directory, moving deeper below __ARCHIVED__/.
lock_filenames() {
    local base="${1:-}" changes violations
    if [ -n "$base" ]; then
        changes=$(git diff --name-status -M "$base"...HEAD)
    else
        changes=$(git diff --cached --name-status -M)
    fi

    violations=$(printf '%s\n' "$changes" | awk '
        $1 ~ /^R/ {
            archived = $2
            sub(/^docs\/PRD\//, "docs/PRD/__ARCHIVED__/", archived)
            if ($2 ~ /^docs\/PRD\/[^\/]+\.md$/ && $3 == archived) next
        }
        ($1 ~ /^R/ && $2 ~ /^docs\/PRD\/.*\.md$/ && $2 !~ /(_template|README|playbook)\.md$/) ||
        ($1 ~ /^R/ && $3 ~ /^docs\/PRD\/.*\.md$/ && $3 !~ /(_template|README|playbook)\.md$/) ||
        ($1 ~ /^D/ && $2 ~ /^docs\/PRD\/.*\.md$/ && $2 !~ /(_template|README|playbook)\.md$/)
    ')

    if [ -n "$violations" ]; then
        echo "[ERROR] a PRD's filename is its primary key; do not rename or delete it:"
        echo "$violations"
        echo "  To withdraw one: set status in the frontmatter to 已廢止 (withdrawn) and keep the file."
        echo "  To archive one after it is built: git mv docs/PRD/<name>.md docs/PRD/__ARCHIVED__/<name>.md (exactly the same name)."
        return 1
    fi
}

# ==============================================================================
# Remove the HTML comments left from the template (pre-commit pipeline only; edits and restages the file)
# ==============================================================================
strip_comments() {
    local file="$1"
    # Leave a file with unstaged changes alone: staging it after the cleanup would stage those
    # changes too, pulling the whole file into the commit when the user staged part of it with `git add -p`.
    if ! git diff --quiet -- "$file"; then
        echo "[ERROR] $file has unstaged changes. git add (or stash) them before committing so the hook can safely remove the template comments."
        return 1
    fi
    # perl, not sed -i: sed -i takes different arguments on macOS and Linux. Only single-line comments are removed.
    perl -pi -e 's/<!--.*?-->//g' "$file"
    git add "$file"
}

# ==============================================================================
# Validate that a PRD is ready to commit
# ==============================================================================
validate_one() {
    local f="$1" bad=0 sec body placeholders filename
    [ -f "$f" ] || { echo "[ERROR] file not found: $f"; return 1; }

    # The section names are the Chinese headings of docs/PRD/_template.md. Content does not include blank
    # lines, whole-line comments or list items with a label and nothing after the colon (the template's "- 痛點：").
    for sec in "背景與目標" "非目標" "需求邏輯" "影響範圍" "驗收條件"; do
        body=$(perl -Mutf8 -CSDA -ne 'BEGIN { $s = shift } if (/^## /) { $f = /\Q$s\E/ ? 1 : 0; next } next unless $f; next if /^\s*$/ || /^\s*<!--.*-->\s*$/ || /^\s*[-*]\s*[^：:]*[：:]\s*$/; print' "$sec" "$f")
        [ -n "$body" ] || { echo "  section has no content: ${sec}"; bad=1; }
    done

    grep -qE '\|.*Given.*\|.*When.*\|.*Then.*\|' "$f" \
        || { echo "  missing the Given-When-Then decision table"; bad=1; }

    grep -qE '^status: "?(草稿|已確認|部分已實作|已實作|已廢止)"?[[:space:]]*$' "$f" \
        || { echo "  status in the frontmatter is missing or invalid (allowed: ${STATUSES// /, })"; bad=1; }

    grep -qE '^- \[[ x]\] .*[^[:space:]]' "$f" \
        || { echo "  the acceptance criteria have no checkbox items"; bad=1; }

    # Template placeholders are <…> or […] holding Chinese (not followed by "(", which makes a link), and words like YYYY-MM-DD.
    placeholders=$(perl -CSD -ne 'next if /^\s*<!--.*-->\s*$/; print "$.:$_" if /<[^<>\n]*\p{Han}[^<>\n]*>|\[[^\]\n]*\p{Han}[^\]\n]*\](?!\()|YYYY-MM-DD|\bTODO\b|\bTBD\b|\bFIXME\b/' "$f")
    # shellcheck disable=SC2001  # indent each line of multi-line output, which parameter expansion cannot do
    [ -z "$placeholders" ] || { echo "  template placeholders left in:"; echo "$placeholders" | sed 's/^/    /'; bad=1; }

    filename=$(basename "$f")
    if [[ ! "$filename" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}-[a-z0-9][a-z0-9-]*\.md$ ]]; then
        echo "  filename does not match YYYY-MM-DD-<kebab-case>.md: $filename"
        bad=1
    fi

    if [ "$bad" = 0 ]; then echo "[PASS] $f"; else echo "[FAIL] $f"; fi
    return "$bad"
}

validate_files() {
    local bad=0 f
    for f in "$@"; do validate_one "$f" || bad=1; done
    return "$bad"
}

# ==============================================================================
# Dashboard: scan the root of docs/PRD/ and group the PRDs by status
# ==============================================================================
status_of() {
    awk -F': ' '/^status:/{gsub(/["'\''\r]/, "", $2); sub(/[[:space:]]+$/, "", $2); print $2; exit}' "$1" || true
}

title_of() {
    awk '/^# PRD:/{sub(/^# PRD:[ \t]*/, ""); gsub(/\r/, ""); print; exit}' "$1" || true
}

# Print the new README to stdout; dashboard and check both use it.
# The dashboard is part of a Chinese document, so its headings and fallback values stay in Chinese.
render_readme() {
    local rows dash file name st dt ti target matches others
    rows=$(mktmp)
    dash=$(mktmp)

    for file in "$PRD_DIR"/*.md; do
        [ -e "$file" ] || continue
        is_meta_file "$file" && continue
        name=$(basename "$file")
        st=$(status_of "$file"); [ -n "$st" ] || st="未知"
        dt=$(echo "$name" | grep -oE '^[0-9]{4}-[0-9]{2}-[0-9]{2}' || true); [ -n "$dt" ] || dt="未知"
        ti=$(title_of "$file"); [ -n "$ti" ] || ti="無標題"
        printf '%s\t%s\t%s\t%s\n' "$st" "$dt" "$ti" "$name" >> "$rows"
    done

    # Match the status with grep, not awk: the BSD awk that ships with macOS finds every multibyte
    # string comparison true, so every section would get every PRD. GNU awk on CI is fine, so only
    # local runs would break. `|| true`: grep exits 1 on no match, which stops the script under set -e.
    for target in $STATUSES; do
        matches=$(grep "^${target}$(printf '\t')" "$rows" | sort -t"$(printf '\t')" -k2,2r -k4,4 || true)
        [ -n "$matches" ] || continue
        {
            echo "### $target"
            echo "| 日期 | 標題 | 檔案 |"
            echo "|---|---|---|"
            while IFS="$(printf '\t')" read -r _ dt ti name; do
                echo "| $dt | $ti | [\`$name\`](./$name) |"
            done <<< "$matches"
            echo
        } >> "$dash"
    done

    others=$(grep -vE "^(${STATUSES// /|})$(printf '\t')" "$rows" | sort -t"$(printf '\t')" -k2,2r -k4,4 || true)
    if [ -n "$others" ]; then
        {
            echo "### 狀態不合法"
            echo "| 日期 | 標題 | 檔案 | status |"
            echo "|---|---|---|---|"
            while IFS="$(printf '\t')" read -r st dt ti name; do
                echo "| $dt | $ti | [\`$name\`](./$name) | $st |"
            done <<< "$others"
            echo
        } >> "$dash"
    fi
    [ -s "$dash" ] || echo "目前沒有進行中的 PRD。" >> "$dash"

    # Without the markers the copy would "succeed" and replace nothing, so stop first.
    if ! grep -qF "$BEGIN_MARK" "$README_PATH" || ! grep -qF "$END_MARK" "$README_PATH"; then
        echo "[ERROR] $README_PATH is missing the ${BEGIN_MARK} or $END_MARK marker" >&2
        return 1
    fi

    local in_dash=0 line
    while IFS= read -r line || [ -n "$line" ]; do
        if [[ "$line" == *"$BEGIN_MARK"* ]]; then
            echo "$line"; cat "$dash"; in_dash=1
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
        echo "PRD dashboard unchanged."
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
        echo "[ERROR] the dashboard in $README_PATH is out of date. Run bash scripts/docs-governance-prd.sh dashboard and commit the result."
        diff -u "$README_PATH" "$out" | head -40 || true
        return 1
    fi
    echo "[PASS] PRD dashboard is up to date."
}

active_prds() {
    local file
    for file in "$PRD_DIR"/*.md; do
        [ -e "$file" ] || continue
        is_meta_file "$file" && continue
        echo "$file"
    done
}

# ==============================================================================
main() {
    case "${1:-}" in
        validate)
            shift
            [ $# -gt 0 ] || { echo "usage: $0 validate <prd.md...>" >&2; exit 2; }
            validate_files "$@"
            ;;
        dashboard)
            write_dashboard
            ;;
        lock)
            lock_filenames "${2:-}"
            ;;
        check)
            local bad=0 files=()
            if [ -n "${2:-}" ]; then lock_filenames "$2" || bad=1; fi
            while IFS= read -r f; do files+=("$f"); done < <(active_prds)
            if [ ${#files[@]} -gt 0 ]; then validate_files "${files[@]}" || bad=1; fi
            check_dashboard_fresh || bad=1
            exit "$bad"
            ;;
        -h|--help)
            sed -n '2,11p' "$0"
            ;;
        *)
            lock_filenames || exit 1
            local f
            for f in "$@"; do
                [[ "$f" == "$PRD_DIR"/*.md ]] || continue
                [[ "$f" == "$PRD_DIR"/__ARCHIVED__/* ]] && continue
                is_meta_file "$f" && continue
                [ -f "$f" ] || continue
                strip_comments "$f"
                validate_one "$f" || { echo "[ERROR] $f failed PRD format validation."; exit 1; }
            done
            write_dashboard
            ;;
    esac
}

main "$@"
