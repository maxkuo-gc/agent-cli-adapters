#!/usr/bin/env bash
# Governance for docs/spec/: check the PRDs that the work-in-progress tags `[待實作: YYYY-MM-DD-slug]` point to, regenerate the dashboard.
#
# Usage:
#   bash scripts/docs-governance-spec.sh          pre-commit pipeline: check, remove the tags of implemented (已實作) PRDs, regenerate the dashboard
#   bash scripts/docs-governance-spec.sh check    for CI: check only, no changes; fails on a tag that should be removed or a stale dashboard
#
# The tag format is fixed and matched by the grep below (待實作 means "to be implemented"). The align-spec
# and prd-to-spec skills and docs/spec/_template.md write this format; change it and the dashboard and checks silently stop working.
set -euo pipefail

SPEC_DIR="docs/spec"
PRD_DIR="docs/PRD"
README_PATH="$SPEC_DIR/README.md"
BEGIN_MARK="<!-- BEGIN_SPEC_DASHBOARD -->"
END_MARK="<!-- END_SPEC_DASHBOARD -->"
# shellcheck disable=SC2016  # the backticks are part of the tag and are matched literally
TAG_RE='`\[待實作: [0-9]{4}-[0-9]{2}-[0-9]{2}-[a-z0-9-]+\]`'

MODE="${1:-fix}"
case "$MODE" in fix|check) ;; -h|--help) sed -n '2,9p' "$0"; exit 0 ;; *) echo "unknown mode: $MODE" >&2; exit 2 ;; esac

# All temp files go in one directory that is removed on EXIT (mktmp is often called in a subshell, where an array would not record them).
TMPD=$(mktemp -d)
trap 'rm -rf "$TMPD"' EXIT
mktmp() { mktemp "$TMPD/tmp.XXXXXX"; }

[ -d "$SPEC_DIR" ] || { echo "[ERROR] directory not found: $SPEC_DIR"; exit 1; }

ROWS=$(mktmp)
BAD=0
HEALED=()

while IFS= read -r file; do
    rel="${file#"$SPEC_DIR"/}"
    case "$rel" in README.md|_template.md) continue ;; esac

    # shellcheck disable=SC2016  # as above, the backticks in sed are literal
    slugs=$(grep -oE "$TAG_RE" "$file" | sed -E 's/`\[待實作: (.*)\]`/\1/' | sort -u || true)

    # A malformed tag (full-width colon, capitals, missing backticks) slips past the match above, and the
    # dashboard would show none with no error. So find every "[待實作" loosely and block any that is not strict.
    malformed=$(perl -Mutf8 -CSD -ne 'my $n = () = /\[待實作/g; my $ok = () = /`\[待實作: \d{4}-\d{2}-\d{2}-[a-z0-9-]+\]`/g; print "$.:$_" if $n > $ok' "$file")
    if [ -n "$malformed" ]; then
        echo "[ERROR] $file has malformed work-in-progress tags. The format is \`[待實作: YYYY-MM-DD-slug]\` (ASCII colon and one space, lowercase slug, backticks around it):"
        # shellcheck disable=SC2001  # indent each line of multi-line output
        echo "$malformed" | sed 's/^/  /'
        BAD=1
    fi
    pending=""

    while IFS= read -r slug; do
        [ -n "$slug" ] || continue

        prd=""
        if [ -f "$PRD_DIR/$slug.md" ]; then
            prd="$PRD_DIR/$slug.md"
        elif [ -f "$PRD_DIR/__ARCHIVED__/$slug.md" ]; then
            prd="$PRD_DIR/__ARCHIVED__/$slug.md"
        fi
        if [ -z "$prd" ]; then
            echo "[ERROR] a tag in $file points to a PRD that does not exist: $slug.md"
            BAD=1
            continue
        fi

        status=$(awk -F': ' '/^status:/{gsub(/["'\''\r]/, "", $2); sub(/[[:space:]]+$/, "", $2); print $2; exit}' "$prd" || true)
        case "$status" in
            已廢止)
                echo "[ERROR] PRD $slug is withdrawn (已廢止) but $file still has its tag. Remove the behavior that will not be built, and the tag, then commit."
                BAD=1
                ;;
            已實作)
                if [ "$MODE" = check ]; then
                    echo "[ERROR] PRD $slug is implemented (已實作) but $file still has its tag. Run bash scripts/docs-governance-spec.sh to remove it and commit the result."
                    BAD=1
                else
                    perl -pi -e "s/ ?\`\[待實作: \Q${slug}\E\]\`//g" "$file"
                    echo "Removed the tag of PRD $slug from $file (the PRD is implemented)."
                    HEALED+=("$file")
                fi
                ;;
            *)
                link="[\`$slug\`](../${prd#docs/})"
                if [ -z "$pending" ]; then pending="$link"; else pending="$pending, $link"; fi
                ;;
        esac
    done <<< "$slugs"

    title=$(awk '/^# /{sub(/^#[ \t]*/, ""); gsub(/\r/, ""); print; exit}' "$file" || true)
    [ -n "$title" ] || title="無標題"
    [ -n "$pending" ] || pending="無"
    printf '%s\t%s\t%s\n' "$rel" "$title" "$pending" >> "$ROWS"
done < <(find "$SPEC_DIR" -type f -name '*.md' | LC_ALL=C sort)

# The dashboard is part of a Chinese document, so its headings and fallback values stay in Chinese.
render_readme() {
    local dash
    dash=$(mktmp)
    if [ -s "$ROWS" ]; then
        {
            echo "| 領域檔案 | 標題 | 施工中的 PRD |"
            echo "|---|---|---|"
            while IFS="$(printf '\t')" read -r rel title pending; do
                echo "| [\`$rel\`](./$rel) | $title | $pending |"
            done < "$ROWS"
        } >> "$dash"
    else
        echo "目前還沒有任何領域規格。" >> "$dash"
    fi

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

OUT=$(mktmp)
render_readme > "$OUT"

if [ "$MODE" = check ]; then
    if ! cmp -s "$OUT" "$README_PATH"; then
        echo "[ERROR] the dashboard in $README_PATH is out of date. Run bash scripts/docs-governance-spec.sh and commit the result."
        diff -u "$README_PATH" "$OUT" | head -40 || true
        BAD=1
    else
        echo "[PASS] spec dashboard is up to date."
    fi
    [ "$BAD" = 0 ] && echo "[PASS] spec work-in-progress tags."
    exit "$BAD"
fi

[ "$BAD" = 0 ] || exit 1
if cmp -s "$OUT" "$README_PATH"; then
    echo "spec dashboard unchanged."
else
    cat "$OUT" > "$README_PATH"
    echo "Updated the dashboard in $README_PATH."
fi

# Do not stage the files whose tags were removed: they may hold changes the user does not mean to commit.
if [ ${#HEALED[@]} -gt 0 ]; then
    echo "Tags were removed from these files; review them and git add them yourself:"
    printf '  %s\n' "${HEALED[@]}"
    exit 3
fi
