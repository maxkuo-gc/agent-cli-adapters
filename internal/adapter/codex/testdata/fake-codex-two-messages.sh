#!/bin/sh
# Answers in two agent messages, which the adapter separates with a blank line.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
delta msg_1 "Hello."
delta msg_2 "World."
completed
stay_alive
