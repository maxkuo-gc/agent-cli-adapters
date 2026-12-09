#!/bin/sh
# Prints a line that is not JSON, then answers.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit "this is not json"
emit_text "Hello, "
emit_text "world"
emit_success
