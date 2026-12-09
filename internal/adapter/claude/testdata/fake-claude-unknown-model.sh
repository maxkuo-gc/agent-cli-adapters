#!/bin/sh
# Unknown model (observed: Claude Code 2.1.x).
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_failure "There's an issue with the selected model (claude-example). It may not exist or you may not have access to it."
