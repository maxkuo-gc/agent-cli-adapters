#!/bin/sh
# Crashes before the result line, writing to stderr, exit code 3.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
echo "TypeError: something broke" >&2
exit 3
