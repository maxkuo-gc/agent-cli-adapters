#!/bin/sh
# Fails with the text in $HOME/failure-text, which the test writes.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_failure "$(cat "$HOME/failure-text")"
