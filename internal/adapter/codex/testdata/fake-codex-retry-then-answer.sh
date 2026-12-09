#!/bin/sh
# A retried 503, then an answer: the adapter must keep waiting.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"method":"error","params":{"error":{"message":"example failure","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":503}},"additionalDetails":null},"willRetry":true,"threadId":"thr_example","turnId":"turn_example"}}'
delta msg_1 "Hello, "
delta msg_1 "world"
completed
stay_alive
