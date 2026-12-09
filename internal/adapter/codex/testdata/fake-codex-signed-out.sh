#!/bin/sh
# Not signed in (observed: codex-cli 0.170.0): a 401 that app-server would retry for about 16 seconds.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"method":"error","params":{"error":{"message":"example failure","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":401}},"additionalDetails":null},"willRetry":true,"threadId":"thr_example","turnId":"turn_example"}}'
stay_alive
