#!/bin/sh
# Fails with the unauthorized error info and willRetry false.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
fail '"unauthorized"'
stay_alive
