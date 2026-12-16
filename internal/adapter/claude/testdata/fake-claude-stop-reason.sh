#!/bin/sh
# Answers "Hello, world" and ends the message with the stop_reason the test
# wrote to $HOME/stop-reason, as a JSON value ("max_tokens", null, ...).
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_text "Hello, "
emit_text "world"
emit_success "$(cat "$HOME/stop-reason")"
