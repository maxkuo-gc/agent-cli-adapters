#!/bin/sh
# Exits with code 3 before the result line, leaving a child that holds stdout open.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
sleep 300 &
echo "$!" >> "$HOME/pids"
exit 3
