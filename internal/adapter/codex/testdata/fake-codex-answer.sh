#!/bin/sh
# Answers "Hello, world" in two deltas of one agent message.
. "$(dirname "$0")/fake-codex-lib.sh"
record_call "$@"
handshake
delta msg_1 "Hello, "
delta msg_1 "world"
usage
completed
stay_alive
