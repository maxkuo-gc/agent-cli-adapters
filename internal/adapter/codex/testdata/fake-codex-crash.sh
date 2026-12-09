#!/bin/sh
# Exits with code 3 in the middle of a turn.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
delta msg_1 "Hel"
exit 3
