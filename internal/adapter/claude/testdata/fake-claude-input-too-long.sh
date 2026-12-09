#!/bin/sh
# Input too long. The wording is a guess; no real output has been seen.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_failure "Prompt is too long"
