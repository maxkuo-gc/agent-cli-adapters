#!/bin/sh
# Answers, but leaves a child that holds stdout open after it exits.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
sleep 300 &
echo "$!" >> "$HOME/pids"
emit_text "Hello, "
emit_text "world"
emit_success
