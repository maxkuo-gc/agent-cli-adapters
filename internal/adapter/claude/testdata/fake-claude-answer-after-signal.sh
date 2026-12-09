#!/bin/sh
# Sends the first delta, then waits for $HOME/continue before finishing.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_text "Hello, "
wait_for_file "$HOME/continue"
emit_text "world"
emit_success
