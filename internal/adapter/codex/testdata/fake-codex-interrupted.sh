#!/bin/sh
# Ends the turn as interrupted.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"method":"turn/completed","params":{"threadId":"thr_example","turn":{"id":"turn_example","status":"interrupted","error":null}}}'
stay_alive
