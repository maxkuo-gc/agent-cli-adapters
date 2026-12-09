#!/bin/sh
# Sends a request with a string ID, which must be answered with the same ID.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"id":"req-1","method":"item/commandExecution/requestApproval","params":{"threadId":"thr_example","itemId":"call_example"}}'
read_rpc
delta msg_1 "Hello, "
delta msg_1 "world"
completed
stay_alive
