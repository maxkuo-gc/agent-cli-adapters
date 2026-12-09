#!/bin/sh
# Fails with only a failed turn/completed carrying a 429, and no error notification first.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"method":"turn/completed","params":{"threadId":"thr_example","turn":{"id":"turn_example","status":"failed","error":{"message":"example failure","codexErrorInfo":{"responseStreamDisconnected":{"httpStatusCode":429}}}}}}'
stay_alive
