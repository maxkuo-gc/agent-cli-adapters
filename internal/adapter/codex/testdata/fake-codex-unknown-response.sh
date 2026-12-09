#!/bin/sh
# Sends an error response for an ID the adapter never used, then answers.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
emit '{"id":99,"error":{"code":-32600,"message":"example"}}'
emit ""
delta msg_1 "Hello, "
delta msg_1 "world"
completed
stay_alive
