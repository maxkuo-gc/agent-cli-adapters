#!/bin/sh
# Prints 2000 deltas and the result as fast as it can, then exits at once.
. "$(dirname "$0")/fake-claude-lib.sh"
record_call "$@"
emit_init
i=0
while [ "$i" -lt 2000 ]; do
	emit_text "x"
	i=$((i + 1))
done
emit_success
