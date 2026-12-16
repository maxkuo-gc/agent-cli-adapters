#!/bin/sh
# Answers "Hello, world" in two text deltas, with a thinking delta to ignore.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit '{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Greeting."}}}'
emit_text "Hello, "
emit_text "world"
emit_success '"end_turn"'
