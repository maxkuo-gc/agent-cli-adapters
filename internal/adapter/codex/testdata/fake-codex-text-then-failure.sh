#!/bin/sh
# Streams some text, then fails on the usage limit.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
delta msg_1 "Hel"
fail '"usageLimitExceeded"'
stay_alive
