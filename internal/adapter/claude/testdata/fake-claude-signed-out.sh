#!/bin/sh
# Not signed in (observed: Claude Code 2.1.x with no credentials).
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_failure "Not logged in · Please run /login"
