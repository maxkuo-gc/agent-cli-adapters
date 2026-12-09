#!/bin/sh
# Asks for an approval mid-turn; the adapter must refuse it.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"id":100,"method":"execCommandApproval","params":{"conversationId":"thr_example","callId":"call_example","command":["ls"],"cwd":"/tmp/example"}}'
read_rpc
delta msg_1 "Hello, "
delta msg_1 "world"
completed
stay_alive
