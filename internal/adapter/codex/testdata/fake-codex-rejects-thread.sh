#!/bin/sh
# Answers thread/start with a JSON-RPC error.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
read_rpc
emit '{"id":1,"result":{"userAgent":"codex_example/0.170.0"}}'
read_rpc
read_rpc
emit '{"id":2,"error":{"code":-32600,"message":"example"}}'
stay_alive
