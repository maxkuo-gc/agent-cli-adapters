#!/bin/sh
# An API error that matches no other kind.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
emit_failure "API Error: 500 Internal server error"
